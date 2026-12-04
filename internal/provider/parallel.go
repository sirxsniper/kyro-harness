package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A server may say on each /models card how many conversations its engine
// runs at once and how much room each has:
//
//	"parallel": {"chats": 4, "context_per_chat": 524288,
//	             "pool": {"shared": true, "tokens": 700000}}
//	"parallel_live": {"chats_busy": 2, "pool_used": 380000}
//
// and the live figures on its answers, in x-kyro-pool-used,
// x-kyro-chats-busy and x-kyro-pool-tokens. A figure that is missing is not
// known. A Kyro console's card (it carries "controls" or "loaded") that
// says nothing of its chats counts as one chat, with the card's own
// context as its window and a shared pool of a size not known; a figure
// its "parallel" leaves out is filled the same way.
// A llama.cpp server says how many slots it has and each one's window in
// /props (and /slots). With such a plan:
//
//   - at most Chats calls of the model run at once, counted for that model
//     alone, the main conversation's included: a helper's call waits in
//     Kyro until one ends (the gate), in the order they came, and helpers
//     wait to start (HelperSeat), in order too; with one chat they run one
//     after another. The main conversation itself never waits: the person
//     is talking to it, so its call goes at once and the engine queues it
//     when every chat is busy;
//   - each conversation keeps inside ContextPerChat, which is the model's
//     Context: a longer prompt is refused, never cut;
//   - with a shared pool, a helper starts only when the pool has room for
//     it, else later, and the largest helper is asked to compact; with a
//     window of its own for each chat the pool figures plan nothing;
//   - one conversation at a time sends a long fresh prompt (BigRead): while
//     one chat reads a long prompt, the others' answers slow down. The main
//     conversation's long read holds the others' back, but never waits for
//     one.
//
// The list is read again on every request to a server that reports which
// model is loaded (loaded.go), when the model in use changes (Switched),
// and at least every PlanRefresh while agents run (keepFresh). Without a
// plan the gate learns whether the server keeps one cache or several, as
// it always has.

// Parallel is what a server says it runs at once for a model.
type Parallel struct {
	Chats          int  // conversations that run at the same time (0: not said)
	ContextPerChat int  // each conversation's window, prompt and reply together (0: not said)
	PoolShared     bool // the chats share one pool of PoolTokens instead of a window each
	PoolTokens     int  // the shared pool's size (0: not said)
	FromProps      bool // read from a llama.cpp server's /props, not a card
	// Assumed: a Kyro console's card did not say how many chats it runs,
	// so one is assumed (see consolePlan).
	Assumed bool
}

// FromCard reports a plan whose window comes from a model's card (its
// parallel fields, or a console card's own context), not from /props.
func (p Parallel) FromCard() bool { return !p.FromProps && p.ContextPerChat > 0 }

// Live is what a server last said of its load. -1 is a figure it did not
// say.
type Live struct {
	ChatsBusy  int       // chats answering now, anyone's
	PoolUsed   int       // tokens the engine's chats hold in the shared pool
	PoolTokens int       // the shared pool's size, when the answer says it
	At         time.Time // when it was said (zero: never)
}

// noLive is a Live with nothing said.
var noLive = Live{ChatsBusy: -1, PoolUsed: -1, PoolTokens: -1}

// BigRead is how many fresh prompt tokens make a long read: a call that
// sends this many tokens the server has not read before in its
// conversation (a large file, a document, a reopened session) waits while
// another conversation reads one, on a planned server.
var BigRead = 32768

// SeatPoll is how often a helper waiting to start looks again when nothing
// told it the server changed.
var SeatPoll = 5 * time.Second

// PoolWaitMax is the longest a helper waits for room in a shared pool
// before it starts anyway: the console then holds its requests until there
// is room, which is a normal wait, not a failure.
var PoolWaitMax = 10 * time.Minute

// PlanRefresh is how often, at the least, the model list is read again
// while agents run on a server that plans its chats, so a plan changed in
// the console is followed.
var PlanRefresh = 3 * time.Minute

// callOpts is what the gate knows of a call beyond its conversation.
type callOpts struct {
	model string
	big   bool             // it sends a long fresh prompt (Request.Fresh)
	hold  func(why string) // told why it waits for the server's plan
}

// callOpts are the gate's options for r.
func (c *Client) callOpts(r Request) callOpts {
	return callOpts{model: r.Model, big: r.Fresh >= BigRead, hold: r.OnHold}
}

// planState is what a gate knows of the server's own plan.
type planState struct {
	plans   map[string]Parallel // by model, from the last list
	live    Live
	model   string               // the model in use: the latest call's, or the one switched to
	readers []*call              // the calls reading a long fresh prompt now, oldest first
	helpers map[string]int       // helpers running, by model
	queue   map[string][]int     // helpers waiting to start, by model, by ticket, in the order they asked
	tickets int                  // the last ticket given
	changed chan struct{}        // closed when helpers or the live figures change
	readAt  time.Time            // when the list was last read
	fresh   bool                 // a loop reads the list again while agents run (keepFresh)
	notes   []PlanNote           // the latest plan notes, oldest first
	seq     int                  // the last note's number
	notedAt map[string]time.Time // when each model's plan was last noted
}

func newPlanState() planState {
	return planState{plans: map[string]Parallel{}, live: noLive, helpers: map[string]int{},
		queue: map[string][]int{}, notedAt: map[string]time.Time{}}
}

// planFor is model's plan, when the server says how many chats it runs.
// Call with g.mu held.
func (g *gate) planFor(model string) (Parallel, bool) {
	p, ok := g.plan.plans[model]
	return p, ok && p.Chats > 0
}

// side reports whether calls of model run side by side: the server says it
// runs several chats at once, or, saying nothing, was seen keeping several
// caches. Call with g.mu held.
func (g *gate) side(model string) bool {
	if p, ok := g.planFor(model); ok {
		return p.Chats > 1
	}
	return g.multi
}

// began notes a call that went out: its model is the one in use from now
// on, and a long read keeps others' long reads waiting until it has been
// read. Call with g.mu held.
func (g *gate) began(c *call, st *Start) {
	if c.opt.model != "" {
		g.plan.model = c.opt.model
	}
	if !c.opt.big {
		return
	}
	g.plan.readers = append(g.plan.readers, c)
	st.read = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.dropReader(c) {
			g.next()
		}
	}
}

// dropReader ends c's long read, reporting whether it was one. Call with
// g.mu held.
func (g *gate) dropReader(c *call) bool {
	for i, r := range g.plan.readers {
		if r == c {
			g.plan.readers = append(g.plan.readers[:i], g.plan.readers[i+1:]...)
			return true
		}
	}
	return false
}

// inFlight is how many calls of model run now, anyone's. Call with g.mu
// held.
func (g *gate) inFlight(model string) int {
	n := 0
	for _, c := range g.running {
		if c.opt.model == model {
			n++
		}
	}
	return n
}

// holdWhy says why a call waits for the server's plan, for the working
// line; "" when it waits for its turn on a server, or a model, that runs
// one conversation at a time (the line then says who has it). Call with
// g.mu held.
func (g *gate) holdWhy(o callOpts) string {
	if o.big && len(g.plan.readers) > 0 {
		who := g.plan.readers[0].label
		if who == "" {
			who = "another agent"
		}
		return "Waiting while " + who + " reads a long prompt (one long read at a time)"
	}
	if p, ok := g.planFor(o.model); ok && p.Chats > 1 && g.inFlight(o.model) >= p.Chats {
		return fmt.Sprintf("Waiting for a free chat on the server: all %d are in use", p.Chats)
	}
	return ""
}

// untilRead has the call's long read end at the first piece of its reply
// (the prompt has been read then); a console's note while it waits is not
// one. Without a long read, or with no onDelta, it changes nothing: the
// read then ends with the call.
func (st Start) untilRead(onDelta func(Delta)) func(Delta) {
	if st.read == nil || onDelta == nil {
		return onDelta
	}
	var once sync.Once
	return func(d Delta) {
		if d.Note == "" {
			once.Do(st.read)
		}
		onDelta(d)
	}
}

// wake tells everything waiting on the plan that it changed. Call with
// g.mu held.
func (g *gate) wake() {
	if g.plan.changed != nil {
		close(g.plan.changed)
		g.plan.changed = nil
	}
}

// changedCh closes when the plan next changes. Call with g.mu held.
func (g *gate) changedCh() chan struct{} {
	if g.plan.changed == nil {
		g.plan.changed = make(chan struct{})
	}
	return g.plan.changed
}

// setPlans keeps the plans of a list the server gave, and the live figures
// of its cards. A plan read for the first time, or changed, is noted for
// the session log, and so is the plan of the model in use when it was last
// noted PlanRefresh ago or more.
func (g *gate) setPlans(models []ModelInfo) {
	g.mu.Lock()
	defer g.mu.Unlock()
	plans := map[string]Parallel{}
	for _, m := range models {
		if m.Parallel != nil {
			plans[m.ID] = *m.Parallel
		}
		if m.Live != nil {
			g.mergeLive(*m.Live)
		}
	}
	old := g.plan.plans
	g.plan.plans = plans
	g.plan.readAt = time.Now()
	if _, ok := plans[g.plan.model]; !ok {
		// Until a call names one, the loaded model's plan holds (or the only
		// plan there is).
		g.plan.model = ""
		for _, m := range models {
			if m.Parallel != nil && (m.LoadReported && m.Loaded || len(plans) == 1) {
				g.plan.model = m.ID
				break
			}
		}
	}
	for _, m := range models {
		p, ok := plans[m.ID]
		if !ok {
			continue
		}
		was, had := old[m.ID]
		switch {
		case !had:
			g.note(m.ID, p, NoteFirst)
		case was != p:
			g.note(m.ID, p, NoteChanged)
		case m.ID == g.plan.model && time.Since(g.plan.notedAt[m.ID]) >= PlanRefresh:
			g.note(m.ID, p, NoteRead)
		}
	}
	g.wake()
	g.next() // more chats than before let waiters go
}

// What a plan note says of the plan.
const (
	NoteFirst   = "first"   // read for the first time
	NoteChanged = "changed" // read again, and it changed
	NoteRead    = "read"    // read again, the same
	NoteSwitch  = "switch"  // the model in use changed to this one
)

// PlanNote is a model's plan as it was read, for the session log.
type PlanNote struct {
	Seq    int // the note's number on its server, rising
	At     time.Time
	Model  string
	Plan   Parallel
	Live   Live   // the server's live figures, for the model in use (else nothing said)
	Change string // NoteFirst, NoteChanged, NoteRead or NoteSwitch
}

// maxNotes is how many plan notes a server keeps.
const maxNotes = 64

// note keeps a plan note. Call with g.mu held.
func (g *gate) note(model string, p Parallel, change string) {
	live := noLive
	if model == g.plan.model {
		live = g.plan.live
	}
	g.plan.seq++
	g.plan.notes = append(g.plan.notes, PlanNote{Seq: g.plan.seq, At: time.Now(), Model: model, Plan: p, Live: live, Change: change})
	if n := len(g.plan.notes); n > maxNotes {
		g.plan.notes = append([]PlanNote(nil), g.plan.notes[n-maxNotes:]...)
	}
	g.plan.notedAt[model] = time.Now()
}

// PlanNotes are the plan notes of the server after the one numbered after
// (0: all it keeps), oldest first.
func (c *Client) PlanNotes(after int) []PlanNote {
	if c == nil {
		return nil
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []PlanNote
	for _, n := range g.plan.notes {
		if n.Seq > after {
			out = append(out, n)
		}
	}
	return out
}

// Switched tells the server's plan that the conversation runs on model
// now, which is noted when the server plans it, and reads the model list
// again in the background where the server plans its chats: the new
// model's plan may differ from the last one's.
func (c *Client) Switched(model string) {
	if c == nil || model == "" {
		return
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	planned := len(g.plan.plans) > 0
	if g.plan.model != model {
		g.plan.model = model
		if p, ok := g.plan.plans[model]; ok {
			g.note(model, p, NoteSwitch)
		}
		g.wake()
	}
	g.mu.Unlock()
	if planned && c.Kind != KindAnthropic {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c.Models(ctx)
		}()
	}
}

// busy reports whether anything of Kyro's own runs on the server: a call,
// one waiting, or a helper. Call with g.mu held.
func (g *gate) busy() bool {
	return len(g.running) > 0 || len(g.waiters) > 0 || len(g.plan.helpers) > 0
}

// keepFresh has the model list read again at least every PlanRefresh while
// anything of Kyro's own runs on a server that plans its chats: the owner
// may change a plan in the console while agents work. One loop runs per
// server; it ends once nothing runs. Call with g.mu held.
func (g *gate) keepFresh(c *Client) {
	if g.plan.fresh || len(g.plan.plans) == 0 || c == nil || c.Kind == KindAnthropic {
		return
	}
	g.plan.fresh = true
	go func() {
		var tried time.Time // a read that failed counts as a read, so a server that fails is not asked again at once
		for {
			g.mu.Lock()
			if !g.busy() {
				g.plan.fresh = false
				g.mu.Unlock()
				return
			}
			due := g.plan.readAt
			if tried.After(due) {
				due = tried
			}
			wait := time.Until(due.Add(PlanRefresh))
			g.mu.Unlock()
			if wait > 0 {
				time.Sleep(min(wait, PlanRefresh))
				continue
			}
			tried = time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			c.Models(ctx)
			cancel()
		}
	}()
}

// mergeLive takes the figures l says. Call with g.mu held.
func (g *gate) mergeLive(l Live) {
	said := false
	if l.ChatsBusy >= 0 {
		g.plan.live.ChatsBusy, said = l.ChatsBusy, true
	}
	if l.PoolUsed >= 0 {
		g.plan.live.PoolUsed, said = l.PoolUsed, true
	}
	if l.PoolTokens > 0 {
		g.plan.live.PoolTokens, said = l.PoolTokens, true
	}
	if said {
		g.plan.live.At = time.Now()
		g.wake()
	}
}

// noteLive keeps the live figures an answer's headers carry.
func (c *Client) noteLive(h http.Header) {
	if l, ok := liveFromHeaders(h); ok {
		g := gateFor(c.BaseURL)
		g.mu.Lock()
		g.mergeLive(l)
		g.mu.Unlock()
	}
}

// liveFromHeaders reads x-kyro-pool-used, x-kyro-chats-busy and
// x-kyro-pool-tokens, or x-kyro-pool-positions and x-kyro-pool-free where
// the console sends those instead; ok is false when none is there.
func liveFromHeaders(h http.Header) (Live, bool) {
	l := noLive
	ok := false
	read := func(name string, to *int) {
		if v := strings.TrimSpace(h.Get(name)); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				*to, ok = n, true
			}
		}
	}
	read("x-kyro-pool-used", &l.PoolUsed)
	read("x-kyro-chats-busy", &l.ChatsBusy)
	read("x-kyro-pool-tokens", &l.PoolTokens)
	// An engine that prints its pool's size gives it as positions, with
	// what is free beside it; one that prints none (Qwen4) gives neither.
	if l.PoolTokens < 0 {
		read("x-kyro-pool-positions", &l.PoolTokens)
	}
	if free := noLive; l.PoolUsed < 0 && l.PoolTokens > 0 {
		read("x-kyro-pool-free", &free.PoolUsed)
		if free.PoolUsed >= 0 && free.PoolUsed <= l.PoolTokens {
			l.PoolUsed = l.PoolTokens - free.PoolUsed
		}
	}
	return l, ok
}

// count is a whole positive number from JSON (0 when it is not one).
func count(v any) int {
	if f, ok := v.(float64); ok && f > 0 {
		return int(f)
	}
	return 0
}

// parseParallel reads a card's "parallel" (nil when it says nothing).
func parseParallel(v any) *Parallel {
	d, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	p := &Parallel{Chats: count(d["chats"]), ContextPerChat: count(d["context_per_chat"])}
	if pool, ok := d["pool"].(map[string]any); ok {
		p.PoolShared, _ = pool["shared"].(bool)
		p.PoolTokens = count(pool["tokens"])
	}
	if p.Chats == 0 && p.ContextPerChat == 0 && p.PoolTokens == 0 && !p.PoolShared {
		return nil
	}
	return p
}

// consoleCardRow reports a Kyro console's model card: it carries
// "controls" or "loaded". A llama.cpp row is never one, whatever it
// carries: its slots and window are read from /props.
func consoleCardRow(d map[string]any) bool {
	if llamaRow(d) {
		return false
	}
	_, controls := d["controls"].(map[string]any)
	_, loaded := d["loaded"].(bool)
	return controls || loaded
}

// consolePlan is the plan of a Kyro console's card, p being what its
// "parallel" says (nil: nothing). A figure it does not say is filled as
// for a card without the field: one chat (Assumed), whose window is the
// card's meta.n_ctx, else its context_length (0 when it gives neither),
// from a pool the chats share, of a size not known.
func consolePlan(p *Parallel, d map[string]any) *Parallel {
	if p == nil {
		p = &Parallel{}
	}
	if p.Chats == 0 {
		p.Chats, p.Assumed = 1, true
	}
	if p.ContextPerChat == 0 {
		if meta, ok := d["meta"].(map[string]any); ok {
			p.ContextPerChat = count(meta["n_ctx"])
		}
	}
	if p.ContextPerChat == 0 {
		p.ContextPerChat = count(d["context_length"])
	}
	par, _ := d["parallel"].(map[string]any)
	if _, said := par["pool"].(map[string]any); !said {
		p.PoolShared = true
	}
	return p
}

// parseLive reads a card's "parallel_live" (nil when it says nothing).
func parseLive(v any) *Live {
	d, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	l := noLive
	said := false
	for key, to := range map[string]*int{"chats_busy": &l.ChatsBusy, "pool_used": &l.PoolUsed} {
		if f, ok := d[key].(float64); ok && f >= 0 {
			*to, said = int(f), true
		}
	}
	if !said {
		return nil
	}
	return &l
}

// Plan is what the server last said it runs at once for model, and its
// live figures; ok is false when it said nothing of the model.
func (c *Client) Plan(model string) (Parallel, Live, bool) {
	if c == nil {
		return Parallel{}, noLive, false
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.plan.plans[model]
	return p, g.plan.live, ok
}

// PlanLine says a plan in one short line, for /context: "4 chats at once ·
// own 512k each", "2 at once · shared 1.0M, 380k used · 2 chats busy",
// "1 chat at a time (assumed) · shared pool"; "" when the server says
// nothing of how many chats it runs.
func PlanLine(p Parallel, l Live) string {
	if p.Chats <= 0 {
		return ""
	}
	var line string
	switch {
	case p.Chats == 1:
		line = "1 chat at a time"
	case p.PoolShared:
		line = fmt.Sprintf("%d at once", p.Chats)
	default:
		line = fmt.Sprintf("%d chats at once", p.Chats)
	}
	if p.Assumed {
		line += " (assumed)"
	}
	pool := p.PoolTokens
	if l.PoolTokens > 0 {
		pool = l.PoolTokens
	}
	switch {
	case p.PoolShared && pool > 0:
		line += " · shared " + shortTokens(pool)
		if l.PoolUsed >= 0 {
			line += ", " + shortTokens(l.PoolUsed) + " used"
		}
	case p.PoolShared:
		line += " · shared pool"
		if l.PoolUsed >= 0 {
			line += ", " + shortTokens(l.PoolUsed) + " used"
		}
	case p.ContextPerChat > 0 && p.Chats == 1:
		line += " · own " + shortTokens(p.ContextPerChat)
	case p.ContextPerChat > 0:
		line += " · own " + shortTokens(p.ContextPerChat) + " each"
	}
	if l.ChatsBusy == 1 {
		line += " · 1 chat busy"
	} else if l.ChatsBusy >= 0 {
		line += fmt.Sprintf(" · %d chats busy", l.ChatsBusy)
	}
	return line
}

// shortTokens is a token count in a few characters: 380k, 1.0M.
func shortTokens(n int) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.1fM", float64(n)/1048576)
	case n >= 1000:
		return fmt.Sprintf("%dk", (n+512)/1024)
	}
	return strconv.Itoa(n)
}

// Helper is a helper agent about to start on a model.
type Helper struct {
	Model string
	// WithMain: the main conversation runs on the same model and server,
	// so it is one of the chats.
	WithMain bool
	// Need is how many tokens of a shared pool the helper is expected to
	// hold soon after it starts.
	Need int
	// OnWait is told why the helper waits, and "" when it starts (may be
	// nil).
	OnWait func(why string)
	// OnShort is told once when a shared pool is short of room while other
	// helpers run: the largest of them may compact to make room (may be
	// nil).
	OnShort func()
}

// HelperSeat waits until a helper may start on the server, by what it says
// it runs at once, and returns what to call when the helper ends. Helpers
// of one model start in the order they asked. A server that says nothing
// lets every helper start at once.
func (c *Client) HelperSeat(ctx context.Context, h Helper) (func(), error) {
	g := gateFor(c.BaseURL)
	said, short := "", false
	since := time.Now()
	tell := func(why string) {
		if why != said && h.OnWait != nil {
			h.OnWait(why)
		}
		said = why
	}
	g.mu.Lock()
	g.plan.tickets++
	t := g.plan.tickets // its place among the helpers waiting to start
	g.plan.queue[h.Model] = append(g.plan.queue[h.Model], t)
	g.mu.Unlock()
	for {
		g.mu.Lock()
		why, pool := g.seatWhy(h, t, time.Since(since) >= PoolWaitMax)
		if why == "" {
			g.leaveQueue(h.Model, t)
			g.plan.helpers[h.Model]++
			g.keepFresh(c)
			g.wake()
			g.mu.Unlock()
			tell("")
			var once sync.Once
			return func() {
				once.Do(func() {
					g.mu.Lock()
					if g.plan.helpers[h.Model]--; g.plan.helpers[h.Model] <= 0 {
						delete(g.plan.helpers, h.Model)
					}
					g.wake()
					g.mu.Unlock()
				})
			}, nil
		}
		ch := g.changedCh()
		g.mu.Unlock()
		tell(why)
		if pool && !short {
			short = true
			if h.OnShort != nil {
				h.OnShort()
			}
		}
		select {
		case <-ch:
		case <-time.After(SeatPoll):
		case <-ctx.Done():
			g.mu.Lock()
			g.leaveQueue(h.Model, t)
			g.wake() // the next one in line may go
			g.mu.Unlock()
			tell("")
			return nil, ctx.Err()
		}
	}
}

// leaveQueue takes ticket t out of the helpers waiting to start on model.
// Call with g.mu held.
func (g *gate) leaveQueue(model string, t int) {
	q := g.plan.queue[model]
	for i, x := range q {
		if x == t {
			q = append(q[:i], q[i+1:]...)
			break
		}
	}
	if len(q) == 0 {
		delete(g.plan.queue, model)
	} else {
		g.plan.queue[model] = q
	}
}

// seatWhy says why h, waiting with ticket t, may not start yet ("" when it
// may); pool is true when it waits for room in a shared pool. late: it has
// waited for room long enough. Call with g.mu held.
func (g *gate) seatWhy(h Helper, t int, late bool) (why string, pool bool) {
	p, ok := g.planFor(h.Model)
	if !ok {
		return "", false
	}
	seats := p.Chats
	if h.WithMain {
		seats--
	}
	seats = max(seats, 1)
	running := g.plan.helpers[h.Model]
	if running >= seats {
		if p.Chats == 1 {
			return "waiting for its turn: the server runs one chat at a time", false
		}
		why := fmt.Sprintf("waiting for a free chat: the server runs %d at once", p.Chats)
		if h.WithMain {
			why += ", the main conversation included"
		}
		return why, false
	}
	if q := g.plan.queue[h.Model]; len(q) > 0 && q[0] != t {
		return "waiting for its turn: an agent that asked earlier starts first", false
	}
	if !p.PoolShared || running == 0 || late {
		return "", false
	}
	l := g.plan.live
	size := p.PoolTokens
	if l.PoolTokens > 0 {
		size = l.PoolTokens
	}
	if size > 0 && l.PoolUsed >= 0 && size-l.PoolUsed < h.Need {
		return fmt.Sprintf("waiting for room in the shared pool: %s of %s used", shortTokens(l.PoolUsed), shortTokens(size)), true
	}
	return "", false
}

// llamaSlots is what a llama.cpp server says of its slots in /props, and
// in /slots when /props does not say how many: how many conversations it
// runs at once, and each one's window (0 when not said).
func (c *Client) llamaSlots(ctx context.Context) (slots, nctx int) {
	base := strings.TrimSuffix(c.BaseURL, "/v1")
	var p struct {
		Settings struct {
			NCtx      int `json:"n_ctx"`
			NParallel int `json:"n_parallel"`
		} `json:"default_generation_settings"`
		TotalSlots int `json:"total_slots"`
		NParallel  int `json:"n_parallel"`
		NCtx       int `json:"n_ctx"`
	}
	if !c.getLocal(ctx, base+"/props", &p) {
		return 0, 0
	}
	nctx = p.Settings.NCtx
	if nctx == 0 {
		nctx = p.NCtx
	}
	for _, n := range []int{p.TotalSlots, p.NParallel, p.Settings.NParallel} {
		if slots == 0 && n > 0 {
			slots = n
		}
	}
	if slots == 0 {
		var list []struct {
			NCtx int `json:"n_ctx"`
		}
		if c.getLocal(ctx, base+"/slots", &list) && len(list) > 0 {
			slots = len(list)
			if nctx == 0 {
				nctx = list[0].NCtx
			}
		}
	}
	return slots, nctx
}

// getLocal reads a small JSON answer of a llama.cpp server's own routes,
// within a few seconds, without the key (they are not part of its API).
func (c *Client) getLocal(ctx context.Context, url string, into any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", userAgent)
	cl := &http.Client{Timeout: 3 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into) == nil
}

// llamaRow reports a /models row of llama.cpp's server, whose live window
// and slots are in /props.
func llamaRow(d map[string]any) bool {
	if o, _ := d["owned_by"].(string); o == "llamacpp" {
		return true
	}
	meta, _ := d["meta"].(map[string]any)
	_, train := meta["n_ctx_train"]
	return train
}

// planFromProps fills the rows of a server that has no plan on its cards
// from llama.cpp's /props: each row's window is a slot's, and the plan says
// how many slots run at once (a window each; whether they share a pool is
// not said). It reports whether /props answered.
func (c *Client) planFromProps(ctx context.Context, rows []ModelInfo, llama bool) bool {
	need := llama
	for _, m := range rows {
		if m.Parallel != nil {
			return false
		}
		need = need || m.Context == 0
	}
	if !need || len(rows) == 0 {
		return false
	}
	slots, nctx := c.llamaSlots(ctx)
	if slots == 0 && nctx == 0 {
		return false
	}
	for i := range rows {
		if nctx > 0 {
			rows[i].Context = nctx
		}
		if slots > 0 {
			rows[i].Parallel = &Parallel{Chats: slots, ContextPerChat: nctx, FromProps: true}
		}
	}
	return true
}

// errPoolFull is an answer a shared pool cut mid-way: it ran out of room
// while the answer was written. The engine keeps the conversation, so the
// same request is sent again.
var errPoolFull = errors.New("the shared pool ran out of room mid-answer")

// resendOnly reports an error after which the request is sent again from
// the start, never picked up from the stream the server kept: a cut by a
// full shared pool is kept as it ended, so a resume only meets the same
// cut, or its end alone.
func resendOnly(err error) bool { return errors.Is(err, errPoolFull) }

// streamError is an error event inside a stream: a cut by a full shared
// pool (kv_pool_full) is tried again, as a broken stream is; any other
// ends the call.
func streamError(code, typ, msg string) error {
	if code == "kv_pool_full" || typ == "kv_pool_full" {
		return &BrokenError{Err: errPoolFull}
	}
	return errors.New("model server error: " + msg)
}
