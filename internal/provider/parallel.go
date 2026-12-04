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
// known. A llama.cpp server says how many slots it has and each one's
// window in /props (and /slots). With such a plan:
//
//   - at most Chats conversations of the model run at once, the main one
//     included: other calls wait in Kyro (the gate), and helpers wait to
//     start (HelperSeat); with one chat they run one after another;
//   - each conversation keeps inside ContextPerChat, which is the model's
//     Context: a longer prompt is refused, never cut;
//   - with a shared pool, a helper starts only when the pool has room for
//     it, else later, and the largest helper is asked to compact; with a
//     window of its own for each chat the pool figures plan nothing;
//   - one conversation at a time sends a long fresh prompt (BigRead): while
//     one chat reads a long prompt, the others' answers slow down.
//
// Without a plan the gate learns whether the server keeps one cache or
// several, as it always has.

// Parallel is what a server says it runs at once for a model.
type Parallel struct {
	Chats          int  // conversations that run at the same time (0: not said)
	ContextPerChat int  // each conversation's window, prompt and reply together (0: not said)
	PoolShared     bool // the chats share one pool of PoolTokens instead of a window each
	PoolTokens     int  // the shared pool's size (0: not said)
	FromProps      bool // read from a llama.cpp server's /props, not a card
}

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
	model   string         // the model of the latest call: its plan says whether calls run side by side
	reading *call          // the call reading a long fresh prompt now (nil: none)
	helpers map[string]int // helpers running, by model
	changed chan struct{}  // closed when helpers or the live figures change
}

func newPlanState() planState {
	return planState{plans: map[string]Parallel{}, live: noLive, helpers: map[string]int{}}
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

// began notes a call that went out: its model's plan holds from now on,
// and a long read keeps others' long reads waiting until it has been
// read. Call with g.mu held.
func (g *gate) began(c *call, st *Start) {
	if c.opt.model != "" {
		g.plan.model = c.opt.model
	}
	if !c.opt.big {
		return
	}
	g.plan.reading = c
	st.read = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.plan.reading == c {
			g.plan.reading = nil
			g.next()
		}
	}
}

// holdWhy says why a call waits for the server's plan, for the working
// line; "" when it waits for its turn on a server with one cache. Call
// with g.mu held.
func (g *gate) holdWhy(o callOpts) string {
	if o.big && g.plan.reading != nil {
		who := g.plan.reading.label
		if who == "" {
			who = "another agent"
		}
		return "Waiting while " + who + " reads a long prompt (one long read at a time)"
	}
	if p, ok := g.planFor(o.model); ok && p.Chats > 1 && len(g.running) >= p.Chats {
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
// of its cards.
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
	g.plan.plans = plans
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
	g.wake()
	g.next() // more chats than before let waiters go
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
// own 512k each", "2 at once · shared 1.0M, 380k used", "1 chat at a time
// · own 1.0M"; "" when the server says nothing of how many chats it runs.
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
// it runs at once, and returns what to call when the helper ends. A server
// that says nothing lets every helper start at once.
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
	for {
		g.mu.Lock()
		why, pool := g.seatWhy(h, time.Since(since) >= PoolWaitMax)
		if why == "" {
			g.plan.helpers[h.Model]++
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
			tell("")
			return nil, ctx.Err()
		}
	}
}

// seatWhy says why h may not start yet ("" when it may); pool is true when
// it waits for room in a shared pool. late: it has waited for room long
// enough. Call with g.mu held.
func (g *gate) seatWhy(h Helper, late bool) (why string, pool bool) {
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
