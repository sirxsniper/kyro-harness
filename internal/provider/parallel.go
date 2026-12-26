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
// known: an answer that carries the others without x-kyro-pool-tokens says
// the pool's size is not known (a shared pool whose engine prints none),
// and a size an answer gave counts only for the model in use when it was
// said. A card that says two or more chats but not whether they share a
// pool is planned as a shared pool of a size not known; one that says one
// chat has that chat's window to itself, whatever it says of a pool. A
// Kyro console's card (it carries "controls" or "loaded") that says
// nothing of its chats runs as many as its engine's "kyro": {"slots": N}
// says (Kyro's engine itself), else counts as one chat, with the card's
// own context as its window and a shared pool of a size not known; a
// figure its "parallel" leaves out is filled the same way. A llama.cpp server says
// how many slots it has and each one's window in /props (and /slots). With
// such a plan:
//
//   - at most the model's limit of calls run at once, counted for that
//     model alone, the main conversation's included: a helper's call waits
//     in Kyro until one ends (the gate), in the order they came, and
//     helpers wait to start (HelperSeat), in order too; with a limit of one
//     they run one after another. The limit is the model's chats; one for a
//     member of a Kyro console (GET /me says the account's role), whose
//     requests the console runs one at a time; one fewer for each time a
//     shared pool was found full (poolFull). The main conversation itself
//     never waits: the person is talking to it, so its call goes at once
//     and the engine queues it when every chat is busy;
//   - a helper's call also waits while the server's newest figure, said in
//     the last BusyFresh, has every chat busy, anyone's (allBusy);
//   - each conversation keeps inside ContextPerChat, which is the model's
//     Context: a longer prompt is refused, never cut;
//   - with a shared pool every agent on the model keeps inside its share of
//     a budget (Budget, Share), and a helper starts only when the pool has
//     room for it within that budget, else later, and the largest helper is
//     asked to compact; with a window of its own for each chat the pool
//     figures plan nothing;
//   - one conversation at a time sends a long fresh prompt (BigRead): while
//     one chat reads a long prompt, the others' answers slow down. The main
//     conversation's long read holds the others' back, but never waits for
//     one.
//
// The list is read again on every request to a server that reports which
// model is loaded (loaded.go), when the model in use changes (Switched),
// when an answer names another model than the one asked for or gives
// another pool size than the card of the model in use, a size where the
// card gives none or none where it gives one (sizeOff, readAgain), and at
// least every PlanRefresh while agents run (keepFresh). Without a plan the
// gate learns whether the server keeps one cache or several, as it always
// has.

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
	// ModeSaid: the card said whether the chats share a pool
	// (parallel.pool.shared). Without it PoolShared is what Kyro plans by.
	ModeSaid bool
	// Guaranteed: the card says every chat can hold its whole window at
	// the same time (meta.context_guaranteed).
	Guaranteed bool
}

// FromCard reports a plan whose window comes from a model's card (its
// parallel fields, or a console card's own context), not from /props.
func (p Parallel) FromCard() bool { return !p.FromProps && p.ContextPerChat > 0 }

// Budget is what all the conversations of the model may hold together in
// the pool its chats share: the pool's size (size when the answers say it,
// else the card's), else one chat's window; 0 with a window of its own for
// each chat, which needs no budget.
func (p Parallel) Budget(size int) int {
	if !p.PoolShared || p.Chats <= 0 {
		return 0
	}
	if size <= 0 {
		size = p.PoolTokens
	}
	if size <= 0 {
		size = p.ContextPerChat
	}
	return size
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

// PlanRefresh is how often, at the least, the model list is read again
// while agents run on a server that plans its chats, so a plan changed in
// the console is followed.
var PlanRefresh = 3 * time.Minute

// SizeRecheck is how long an answer's pool size that the card still
// disagrees with after it was read for that size waits before it has the
// card read again: the card is read once for each size the answers give,
// not on every answer, and again later in case it was read too soon.
var SizeRecheck = time.Minute

// BusyFresh is how long the server's figure of its busy chats
// (x-kyro-chats-busy, parallel_live.chats_busy) holds helpers back when it
// says no chat is free: after it, a helper's call goes and its answer says
// how busy the server is now.
var BusyFresh = 10 * time.Second

// Roles of an account on a Kyro console (GET /me: account.plan.role).
const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

// poolNoteStart is how the console's note starts while a request waits
// for room in a pool the chats share ("Waiting for memory: 4 agents are
// using ...").
const poolNoteStart = "Waiting for memory"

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
	beside  map[string]int       // of them, those beside the main conversation on the same model
	queue   map[string][]int     // helpers waiting to start, by model, by ticket, in the order they asked
	tickets int                  // the last ticket given
	changed chan struct{}        // closed when helpers or the live figures change
	readAt  time.Time            // when the list was last read
	fresh   bool                 // a loop reads the list again while agents run (keepFresh)
	again   bool                 // a read of the list asked by an answer is under way (readAgain)
	notes   []PlanNote           // the latest plan notes, oldest first
	seq     int                  // the last note's number
	notedAt map[string]time.Time // when each model's plan was last noted

	role   string         // the account's role (RoleOwner, RoleMember), "" when not known
	cuts   map[string]int // by model: one agent fewer for each full pool met (poolFull)
	busyAt time.Time      // when the server last said how many chats are busy
	busyT  *time.Timer    // lets helpers held by that figure go once it is old (BusyFresh)

	liveFor string // the model in use when the pool's figures were last said ("" when none was known)
	// answers counts the answers whose live figures were taken: a list
	// read sent before one of them says older figures than it (setPlans).
	answers int
	asked   int       // the pool size an answer last had the card read for (-1: none said, 0: nothing asked)
	askedAt time.Time // when it did
}

func newPlanState() planState {
	return planState{plans: map[string]Parallel{}, live: noLive, helpers: map[string]int{}, beside: map[string]int{},
		queue: map[string][]int{}, notedAt: map[string]time.Time{}, cuts: map[string]int{}}
}

// limit is how many calls of model Kyro sends at once by plan p: its
// chats; one for a member, whose requests the console runs one at a time
// on every model (more would only wait in its queue); one fewer for each
// full pool met on the model; never fewer than one. Call with g.mu held.
func (g *gate) limit(model string, p Parallel) int {
	n := p.Chats
	if g.plan.role == RoleMember {
		n = 1
	}
	return max(n-g.plan.cuts[model], 1)
}

// limitWhy says why model runs fewer calls at once than its chats, for a
// line about a wait or the plan ("" when it runs as many). Call with g.mu
// held.
func (g *gate) limitWhy(model string, p Parallel) string {
	switch lim := g.limit(model, p); {
	case lim >= p.Chats:
		return ""
	case g.plan.role == RoleMember:
		return "a member's requests run one at a time"
	default:
		return fmt.Sprintf("at most %d at once since the shared pool filled", lim)
	}
}

// allBusy reports whether the server's newest figure of its busy chats,
// said within BusyFresh, has every chat of model busy (anyone's: members,
// the console's own chat, other programs, Kyro's own calls): a helper's
// call then waits in Kyro rather than in the engine's queue, until a newer
// figure says a chat is free or this one is old. Call with g.mu held.
func (g *gate) allBusy(model string, p Parallel) bool {
	l := g.plan.live
	return model == g.plan.model && l.ChatsBusy >= 0 && l.ChatsBusy >= p.Chats &&
		!g.plan.busyAt.IsZero() && time.Since(g.plan.busyAt) < BusyFresh
}

// liveSize is the pool's size the answers last said, for model when it is
// the model in use (0: not said). A size said for another model, or under
// an earlier card of this one, has been dropped (useModel, setPlans). Call
// with g.mu held.
func (g *gate) liveSize(model string) int {
	if model == g.plan.model && g.plan.live.PoolTokens > 0 {
		return g.plan.live.PoolTokens
	}
	return 0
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
		g.useModel(c.opt.model)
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

// useModel makes model the one in use ("" while none is known), reporting
// whether it changed. The pool's figures said while another model was in
// use are dropped: they say nothing of this one's pool, and its own come
// with its next answer. Call with g.mu held.
func (g *gate) useModel(model string) bool {
	if model == g.plan.model {
		return false
	}
	g.plan.model = model
	if model == "" {
		return true
	}
	g.plan.asked = 0
	if g.plan.liveFor != "" && g.plan.liveFor != model {
		g.plan.live.PoolTokens, g.plan.live.PoolUsed = -1, -1
		g.plan.liveFor = ""
	}
	return true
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
	p, ok := g.planFor(o.model)
	if !ok {
		return ""
	}
	if lim := g.limit(o.model, p); g.inFlight(o.model) >= lim {
		switch {
		case g.plan.role == RoleMember && p.Chats > 1:
			return "Waiting for its turn: the console runs a member's requests one at a time"
		case lim < p.Chats:
			return fmt.Sprintf("Waiting for a free chat: Kyro runs %d at once on this model since its shared pool filled", lim)
		case p.Chats > 1:
			return fmt.Sprintf("Waiting for a free chat on the server: all %d are in use", p.Chats)
		}
		return ""
	}
	if g.allBusy(o.model, p) {
		return fmt.Sprintf("Waiting for a free chat on the server: all %d are busy", p.Chats)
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

// answersSeen is how many answers have had their live figures taken so
// far, for a list read to say when it was sent (setPlans).
func (g *gate) answersSeen() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.plan.answers
}

// setPlans keeps the plans of a list the server gave, and the live figures
// of its cards. A plan read for the first time, or changed, is noted for
// the session log, and so is the plan of the model in use when it was last
// noted PlanRefresh ago or more. When the plan of the model in use changed,
// the pool size its answers gave under the old one is dropped. sent is
// answersSeen as the list was asked for: when an answer's figures came
// after that, they are newer than the cards' and stay.
func (g *gate) setPlans(models []ModelInfo, sent int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	plans := map[string]Parallel{}
	for _, m := range models {
		if m.Parallel != nil {
			plans[m.ID] = *m.Parallel
		}
	}
	old := g.plan.plans
	g.plan.plans = plans
	g.plan.readAt = time.Now()
	if _, ok := plans[g.plan.model]; !ok {
		// Until a call names one, the loaded model's plan holds (or the only
		// plan there is).
		model := ""
		for _, m := range models {
			if m.Parallel != nil && (m.LoadReported && m.Loaded || len(plans) == 1) {
				model = m.ID
				break
			}
		}
		g.useModel(model)
	}
	for _, m := range models {
		if m.Live != nil && g.plan.answers == sent {
			g.mergeLive(*m.Live, false)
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
			if m.ID == g.plan.model {
				g.plan.live.PoolTokens, g.plan.asked = -1, 0
			}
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
	NoteRole    = "role"    // the account's role was read, or changed
	NoteLowered = "lowered" // a full pool lowered the model's limit by one
)

// PlanNote is a model's plan as it was read, for the session log.
type PlanNote struct {
	Seq    int // the note's number on its server, rising
	At     time.Time
	Model  string
	Plan   Parallel
	Live   Live   // the server's live figures, for the model in use (else nothing said)
	Change string // NoteFirst, NoteChanged, NoteRead, NoteSwitch, NoteRole or NoteLowered
	// Limit is how many calls of the model Kyro sends at once (see limit);
	// Role is the account's role, "" when not known.
	Limit int
	Role  string
	// Budget is what the model's agents may hold together in a shared pool
	// (Parallel.Budget; 0: none, each chat has its own window).
	Budget int
	// Why says what lowered the limit (NoteLowered): "a pool note" or
	// "kv_pool_full".
	Why string
}

// maxNotes is how many plan notes a server keeps.
const maxNotes = 64

// note keeps a plan note. Call with g.mu held.
func (g *gate) note(model string, p Parallel, change string) { g.noteWhy(model, p, change, "") }

// noteWhy keeps a plan note that says why it was made. Call with g.mu
// held.
func (g *gate) noteWhy(model string, p Parallel, change, why string) {
	live := noLive
	if model == g.plan.model {
		live = g.plan.live
	}
	lim := 0
	if p.Chats > 0 {
		lim = g.limit(model, p)
	}
	g.plan.seq++
	g.plan.notes = append(g.plan.notes, PlanNote{Seq: g.plan.seq, At: time.Now(), Model: model, Plan: p, Live: live, Change: change,
		Limit: lim, Role: g.plan.role, Budget: p.Budget(g.liveSize(model)), Why: why})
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
	if g.useModel(model) {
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

// mergeLive takes the figures l says, for the model in use. unsized: l
// comes from an answer that carries the live figures but no pool size, so
// the size is not known now (a shared pool whose engine prints none),
// whatever an earlier answer said. Call with g.mu held.
func (g *gate) mergeLive(l Live, unsized bool) {
	said := false
	if l.ChatsBusy >= 0 {
		g.plan.live.ChatsBusy, said = l.ChatsBusy, true
		g.plan.busyAt = time.Now()
		// Helpers this figure holds back go once it is old, if nothing
		// newer comes before.
		if g.plan.busyT != nil {
			g.plan.busyT.Stop()
		}
		g.plan.busyT = time.AfterFunc(BusyFresh, func() {
			g.mu.Lock()
			g.next()
			g.mu.Unlock()
		})
	}
	pool := false
	if l.PoolUsed >= 0 {
		g.plan.live.PoolUsed, said, pool = l.PoolUsed, true, true
	}
	switch {
	case l.PoolTokens > 0:
		g.plan.live.PoolTokens, said, pool = l.PoolTokens, true, true
	case unsized:
		g.plan.live.PoolTokens, pool = -1, true
	}
	if pool {
		g.plan.liveFor = g.plan.model
	}
	if said {
		g.plan.live.At = time.Now()
		g.wake()
	}
}

// noteLive keeps the live figures headers carry, and lets the calls
// waiting go that the new figures allow. With check (an answer's headers,
// not the list's), it reports whether the answer gives another pool size
// than the card of the model in use (sizeOff): the card is to be read
// again.
func (c *Client) noteLive(h http.Header, check bool) bool {
	return c.noteLiveSince(h, check, -1)
}

// noteLiveSince is noteLive for headers of a list read sent when sent
// answers had been seen (-1: an answer's own headers): when an answer's
// figures came after it was sent, the list's are older and are not taken.
func (c *Client) noteLiveSince(h http.Header, check bool, sent int) bool {
	l, ok, unsized := liveFromHeaders(h)
	if !ok {
		return false
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	if sent >= 0 && g.plan.answers != sent {
		return false
	}
	if sent < 0 {
		g.plan.answers++
	}
	g.mergeLive(l, unsized)
	off := check && g.sizeOff(l, unsized)
	g.next()
	return off
}

// sizeOff reports an answer whose pool size disagrees with the card of the
// model in use: a size the card does not give, another one, or none where
// the card gives one. Own windows always give a size (chats x context per
// chat) and a shared pool whose engine prints none never does, so the owner
// changing a model's preset, or the engine starting again, shows here
// first. An answer that says nothing of the pool's size (no live figures
// at all, as on the console's own refusals) disagrees with nothing. Each
// size has the card read once, and again after SizeRecheck if the card
// still disagrees. Call with g.mu held.
func (g *gate) sizeOff(l Live, unsized bool) bool {
	said := -1 // no size
	switch {
	case l.PoolTokens > 0:
		said = l.PoolTokens
	case !unsized:
		return false
	}
	p, ok := g.plan.plans[g.plan.model]
	if !ok {
		return false
	}
	want := p.PoolTokens
	if want <= 0 {
		want = -1
	}
	if said == want || said == g.plan.asked && time.Since(g.plan.askedAt) < SizeRecheck {
		return false
	}
	g.plan.asked, g.plan.askedAt = said, time.Now()
	return true
}

// readAgain reads a Kyro console's model list again in the background,
// once at a time: an answer said something the plan does not (another
// model answered, or the pool's size is not the card's). Another server's
// answers may name its model otherwise than its list does, so they read
// nothing.
func (c *Client) readAgain() {
	if c == nil || !c.console() {
		return
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	if g.plan.again || len(g.plan.plans) == 0 {
		g.mu.Unlock()
		return
	}
	g.plan.again = true
	g.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		c.Models(ctx)
		cancel()
		g.mu.Lock()
		g.plan.again = false
		g.mu.Unlock()
	}()
}

// liveFromHeaders reads x-kyro-pool-used, x-kyro-chats-busy and
// x-kyro-pool-tokens, or x-kyro-pool-positions and x-kyro-pool-free where
// the console sends those instead; ok is false when none is there.
// unsized: the headers carry the live figures but no pool size, which says
// the size is not known (the console leaves it out for a shared pool whose
// engine prints none).
func liveFromHeaders(h http.Header) (l Live, ok, unsized bool) {
	l = noLive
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
	unsized = l.PoolTokens <= 0 && (l.PoolUsed >= 0 || l.ChatsBusy >= 0)
	return l, ok, unsized
}

// count is a whole positive number from JSON (0 when it is not one).
func count(v any) int {
	if f, ok := v.(float64); ok && f > 0 {
		return int(f)
	}
	return 0
}

// parseParallel reads a card's "parallel" (nil when it says nothing). Two
// or more chats that it does not say share a pool or not are planned as a
// shared pool of a size not known; one chat has its window to itself,
// whatever it says of a pool, as nothing shares it.
func parseParallel(v any) *Parallel {
	d, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	p := &Parallel{Chats: count(d["chats"]), ContextPerChat: count(d["context_per_chat"])}
	if pool, ok := d["pool"].(map[string]any); ok {
		p.PoolShared, p.ModeSaid = pool["shared"].(bool)
		p.PoolTokens = count(pool["tokens"])
	}
	switch {
	case p.Chats == 1:
		p.PoolShared = false
	case !p.ModeSaid && p.Chats >= 2:
		p.PoolShared = true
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
// for a card without the field: the chats its engine runs, as Kyro's
// engine says on its own card ("kyro": {"slots": 4}), else one chat
// (Assumed); each chat's window is the card's meta.n_ctx, else its
// context_length (0 when it gives neither); two or more chats share a
// pool of a size not known. A card that says one chat has that chat's
// window to itself (parseParallel).
func consolePlan(p *Parallel, d map[string]any) *Parallel {
	if p == nil {
		p = &Parallel{}
	}
	if p.Chats == 0 {
		if k, ok := d["kyro"].(map[string]any); ok {
			p.Chats = count(k["slots"])
		}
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
	if !p.ModeSaid {
		p.PoolShared = p.Assumed || p.Chats >= 2
	}
	return p
}

// guaranteed marks a plan whose card says every chat can hold its whole
// window at the same time (meta.context_guaranteed): each chat has a
// window of its own, whatever else the card leaves out.
func guaranteed(p *Parallel, d map[string]any) {
	meta, _ := d["meta"].(map[string]any)
	if g, _ := meta["context_guaranteed"].(bool); g && p != nil {
		p.Guaranteed, p.PoolShared = true, false
	}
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
// live figures, the pool's size only as Budget and Share count it (for the
// model in use: liveSize); ok is false when it said nothing of the model.
func (c *Client) Plan(model string) (Parallel, Live, bool) {
	if c == nil {
		return Parallel{}, noLive, false
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.plan.plans[model]
	l := g.plan.live
	if g.liveSize(model) <= 0 {
		l.PoolTokens = -1
	}
	return p, l, ok
}

// PlanLine says a plan in one short line, for /context and the sidebar:
// the chats, the mode the card gives, and for a shared pool the budget the
// agents keep inside together and what the pool holds now: "4 chats at
// once · own 1.0M each, guaranteed", "2 at once · shared pool · budget
// 1.0M, 380k used · 2 chats busy", "2 at once · pool not said, planned as
// shared · budget 512k (one chat's window)", "1 chat at a time (assumed) ·
// shared pool"; "" when the server says nothing of how many chats it runs.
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
	switch {
	case p.PoolShared:
		if p.ModeSaid || p.Assumed {
			line += " · shared pool"
		} else {
			line += " · pool not said, planned as shared"
		}
		if b := p.Budget(l.PoolTokens); b > 0 && p.Chats > 1 { // one chat holds no more than its window anyway
			line += " · budget " + shortTokens(b)
			if p.PoolTokens <= 0 && l.PoolTokens <= 0 {
				line += " (one chat's window)"
			}
		}
		if l.PoolUsed >= 0 {
			line += ", " + shortTokens(l.PoolUsed) + " used"
		}
	case p.ContextPerChat > 0 && p.Chats == 1:
		line += " · own " + shortTokens(p.ContextPerChat)
	case p.ContextPerChat > 0:
		line += " · own " + shortTokens(p.ContextPerChat) + " each"
	}
	if p.Guaranteed && !p.PoolShared {
		line += ", guaranteed"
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
			if h.WithMain {
				g.plan.beside[h.Model]++
			}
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
					if h.WithMain {
						if g.plan.beside[h.Model]--; g.plan.beside[h.Model] <= 0 {
							delete(g.plan.beside, h.Model)
						}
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
	lim := g.limit(h.Model, p)
	seats := lim
	if h.WithMain {
		seats--
	}
	seats = max(seats, 1)
	running := g.plan.helpers[h.Model]
	if running >= seats {
		switch {
		case g.plan.role == RoleMember && p.Chats > 1:
			return "waiting for its turn: the console runs a member's requests one at a time", false
		case lim < p.Chats:
			why := fmt.Sprintf("waiting for a free chat: Kyro runs %d at once on this model since its shared pool filled", lim)
			if h.WithMain {
				why += ", the main conversation included"
			}
			return why, false
		case p.Chats == 1:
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
	// Beside other helpers, it starts only when what the pool holds now and
	// what it will hold soon stay inside the budget.
	l := g.plan.live
	if b := p.Budget(g.liveSize(h.Model)); b > 0 && l.PoolUsed >= 0 && l.PoolUsed+h.Need > b {
		return fmt.Sprintf("waiting for room in the shared pool: %s of %s used", shortTokens(l.PoolUsed), shortTokens(b)), true
	}
	return "", false
}

// Share is the part of the model's budget (Parallel.Budget) one of its
// agents may hold: the budget divided by the agents running there, the
// main conversation counted when a helper runs beside it, and at most as
// many as the model has chats; 0 when the model has no budget (each chat
// has its own window, or the server says nothing of its chats).
func (c *Client) Share(model string) int {
	if c == nil {
		return 0
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.planFor(model)
	if !ok {
		return 0
	}
	b := p.Budget(g.liveSize(model))
	if b <= 0 {
		return 0
	}
	n := g.plan.helpers[model]
	if g.plan.beside[model] > 0 || n == 0 {
		n++ // the main conversation
	}
	return b / min(n, p.Chats)
}

// Limit is how many calls of model Kyro sends at once, and in a few words
// why it is fewer than the model's chats ("" when it is not); 0 when the
// server says nothing of the model's chats.
func (c *Client) Limit(model string) (int, string) {
	if c == nil {
		return 0, ""
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.planFor(model)
	if !ok {
		return 0, ""
	}
	return g.limit(model, p), g.limitWhy(model, p)
}

// Role is the account's role on the server as GET /me last said it
// (RoleOwner, RoleMember), "" when not known.
func (c *Client) Role() string {
	if c == nil {
		return ""
	}
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.plan.role
}

// ReadRole asks a Kyro console whose key this is (GET <base>/me) and keeps
// the account's role (account.plan.role) for the server's plan: a member's
// requests run one at a time on every model. It is read when Kyro connects,
// and again on every new connection. A server whose list is no console's
// is not asked; an answer that gives no role (an older console) leaves it
// not known, and a request that fails leaves it as it was.
func (c *Client) ReadRole(ctx context.Context) error {
	if !c.console() {
		return nil
	}
	req, err := c.newReq(ctx, http.MethodGet, "/me", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return &ConnError{URL: c.BaseURL, Err: err}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode/100 == 5:
		return &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	case resp.StatusCode/100 != 2:
		c.setRole("") // no such route here
		return nil
	}
	var me struct {
		Account struct {
			Plan struct {
				Role string `json:"role"`
			} `json:"plan"`
		} `json:"account"`
	}
	role := ""
	if json.Unmarshal(b, &me) == nil {
		switch r := strings.ToLower(strings.TrimSpace(me.Account.Plan.Role)); r {
		case RoleOwner, RoleMember:
			role = r
		}
	}
	c.setRole(role)
	return nil
}

// setRole keeps the account's role; a role that changed is noted with the
// plan of the model in use, and the calls waiting go that it allows.
func (c *Client) setRole(role string) {
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.plan.role == role {
		return
	}
	g.plan.role = role
	if p, ok := g.planFor(g.plan.model); ok {
		g.note(g.plan.model, p, NoteRole)
	}
	g.wake()
	g.next()
}

// poolFull lowers model's limit by one for the rest of the session, for a
// call that met a full shared pool (why: "a pool note" or "kv_pool_full"),
// and notes it; never below one. at is the number of cuts when the call
// went out: calls that met the same full pool together lower it once.
// Call with g.mu held.
func (g *gate) poolFull(model string, at int, why string) {
	p, ok := g.planFor(model)
	if !ok || g.plan.cuts[model] != at || g.limit(model, p) <= 1 {
		return
	}
	g.plan.cuts[model]++
	g.noteWhy(model, p, NoteLowered, why)
	g.wake()
}

// poolHit is what a call of model tells when it meets a full shared pool,
// once however often it meets it: a console's note that the request waits
// for memory, or a kv_pool_full answer (see poolFull).
func (g *gate) poolHit(model string) func(why string) {
	g.mu.Lock()
	at := g.plan.cuts[model]
	g.mu.Unlock()
	var once sync.Once
	return func(why string) {
		once.Do(func() {
			g.mu.Lock()
			g.poolFull(model, at, why)
			g.mu.Unlock()
		})
	}
}

// poolFullError reports an answer of a full shared pool: one it cut
// mid-way, or a 503 kv_pool_full after the console held it.
func poolFullError(err error) bool {
	if errors.Is(err, errPoolFull) {
		return true
	}
	var ae *APIError
	if errors.As(err, &ae) {
		code, typ, _ := ae.parts()
		return code == "kv_pool_full" || typ == "kv_pool_full"
	}
	return false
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
