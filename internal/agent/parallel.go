package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// What a server says it runs at once (provider/parallel.go) plans the
// agents: helpers wait for a free chat before they start, and with a pool
// the chats share, for room in it; each conversation's window is a chat's
// own; and a long fresh prompt waits while another conversation reads one.
// On a model whose window comes from its card, compaction keeps the next
// request and the room for its reply under 90% of that window, and each
// request asks for no more reply than the window has room for. What the
// plan said and why each call waited go to the session log, and the
// latest waits show in /context.

// poolRoom is the room a helper is expected to need in a shared pool
// beyond its first prompt: the files it reads and its replies.
const poolRoom = 32768

// reportedLocked is the window the server gives one conversation of the
// model: a chat's own as it last said, else the model's context. Call with
// a.mu held.
func (a *Agent) reportedLocked() int {
	m := a.cfg.Main
	if p, _, ok := m.Client.Plan(m.Info.ID); ok && p.ContextPerChat > 0 {
		return p.ContextPerChat
	}
	return m.Info.Context
}

// cardWindow is the window m's card gives one conversation
// (parallel.context_per_chat, or a console card's own context when it says
// nothing of its chats); 0 when the window comes from anywhere else.
func cardWindow(m Model) int {
	if p, _, ok := m.Client.Plan(m.Info.ID); ok && p.FromCard() {
		return p.ContextPerChat
	}
	return 0
}

// cardWindowLocked is the main model's cardWindow. Call with a.mu held.
func (a *Agent) cardWindowLocked() int { return cardWindow(a.cfg.Main) }

// fromCard reports a model whose window comes from its card.
func (a *Agent) fromCard() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cardWindowLocked() > 0
}

// poolShare is this agent's share of what the agents on its model may hold
// together in a pool the model's chats share (provider.Client.Share): the
// budget divided by the agents running there now. 0 where each chat has a
// window of its own.
func (a *Agent) poolShare() int {
	a.mu.Lock()
	m := a.cfg.Main
	a.mu.Unlock()
	return m.Client.Share(m.Info.ID)
}

// cardShare is the part of a card's window, in tenths, the next request
// and the room for its reply may fill before Kyro compacts.
const cardShare = 9

// cardReplyRoom is the least room for a reply in a card's window w: what
// compaction keeps free for it, and the least max_tokens asked for.
func cardReplyRoom(w int) int { return max(min(16384, w/8), 1024) }

// cardMargin is room kept in a card's window beyond the prompt's estimate:
// a console puts a short text of its own before every prompt, which its
// usage figures leave out, and the estimate is not exact.
func cardMargin(w int) int { return min(4096, w/32) }

// replyCap is the max_tokens of a request on the main model whose prompt
// is about prompt tokens, in the window the conversation works in
// (replyCapFor). On a Kyro console the reply gets the rest of the context,
// unless the user's context limit is smaller than the model's window: then
// it gets the room the prompt leaves in that limit, less a margin.
func (a *Agent) replyCap(prompt int) int {
	a.mu.Lock()
	m := a.cfg.Main
	reported := a.reportedLocked()
	w := windowOf(reported, a.limitLocked())
	limited := a.cfg.ContextLimit > 0 && (reported <= 0 || a.cfg.ContextLimit < reported)
	a.mu.Unlock()
	if limited && m.Client.ConsolePreset() {
		return max(w-prompt-cardMargin(w), cardReplyRoom(w))
	}
	return replyCapFor(m, w, prompt)
}

// replyCapFor is the max_tokens of a request on m whose prompt is about
// prompt tokens, in a window of w: on a Kyro console
// provider.RestOfContext, the rest of the context (the console lowers it
// itself near a weekly limit), else roomFor.
func replyCapFor(m Model, w, prompt int) int {
	if m.Client.ConsolePreset() {
		return provider.RestOfContext
	}
	return roomFor(m, w, prompt)
}

// roomFor is the max_tokens of a request on m whose prompt is about prompt
// tokens, in a window of w. On a model whose window comes from its card it
// is the room the prompt leaves in the window, less a margin, never more
// than the largest reply the card allows nor less than cardReplyRoom: a
// console's card gives the whole context as its largest reply, so asking
// for that would always pass the window. Any other model's is the largest
// reply its server reports (0: none sent).
func roomFor(m Model, w, prompt int) int {
	if cardWindow(m) == 0 {
		return m.Info.MaxOutput
	}
	most := m.Info.MaxOutput
	if row, ok := m.Client.Listed(m.Info.ID); ok && row.MaxOutput > 0 {
		most = row.MaxOutput // the card as last read
	}
	n := max(w-prompt-cardMargin(w), cardReplyRoom(w))
	if most > 0 {
		n = min(n, most)
	}
	return n
}

// Wait is a call, or a helper about to start, that waited before it went
// on: what waited, why, and for how long.
type Wait struct {
	At    time.Time // when the wait began
	Agent string    // "main", or the helper's role
	Why   string
	Took  time.Duration
}

// planLog is what an agent and its helpers keep of the server's plan: the
// latest waits, and how far the session log has the plan notes of each
// server.
type planLog struct {
	mu    sync.Mutex
	waits []Wait
	seen  map[string]int // each server's last plan note logged, by its address
	// decisions are the latest made in the user's place in Bypass, for
	// /context (bypass.go).
	decisions []Decision
}

func newPlanLog() *planLog { return &planLog{seen: map[string]int{}} }

// maxWaits is how many waits are kept for /context.
const maxWaits = 20

// agentName is the agent as the log names it: "main", or its role.
func (a *Agent) agentName() string {
	if a.sub == "" {
		return "main"
	}
	return a.sub
}

// turnWhy says why a call waits for its turn while holder has the server.
func turnWhy(holder string) string {
	if holder == "" {
		holder = "another agent"
	}
	return "waiting for its turn: " + holder + " has the server"
}

// watchWaits has req note each wait of this agent's call (noteWait): one
// before it goes out, at Kyro's gate or by the server's plan, from when it
// began until the call goes; and each pause a server asked for before
// another try, for as long as it really lasted. Hooks req already has are
// kept, and told first.
func (a *Agent) watchWaits(req *provider.Request) {
	var from time.Time
	why := ""
	waiting := func(w string) {
		if w != "" && from.IsZero() {
			from, why = time.Now(), w
		}
	}
	hold, queue, start, paused := req.OnHold, req.OnQueue, req.OnStart, req.OnPaused
	req.OnHold = func(w string) {
		if hold != nil {
			hold(w)
		}
		waiting(w)
	}
	req.OnQueue = func(holder string) {
		if queue != nil {
			queue(holder)
		}
		if holder != "" {
			waiting(turnWhy(holder))
		}
	}
	req.OnStart = func(s provider.Start) {
		if start != nil {
			start(s)
		}
		if !from.IsZero() {
			a.noteWait(why, time.Since(from))
			from = time.Time{}
		}
	}
	req.OnPaused = func(r provider.Retry, slept time.Duration) {
		if paused != nil {
			paused(r, slept)
		}
		if r.Asked {
			a.noteWait("the server asked to wait ("+r.Cause+")", slept)
		}
	}
}

// noteWait keeps a wait of this agent's that took took and ended now, and
// records it in the session log.
func (a *Agent) noteWait(why string, took time.Duration) {
	why = strings.TrimSpace(why)
	if why == "" {
		return
	}
	why = strings.ToLower(why[:1]) + why[1:]
	w := Wait{At: time.Now().Add(-took), Agent: a.agentName(), Why: why, Took: took}
	if a.dec != nil {
		a.dec.mu.Lock()
		a.dec.waits = append(a.dec.waits, w)
		if n := len(a.dec.waits); n > maxWaits {
			a.dec.waits = append([]Wait(nil), a.dec.waits[n-maxWaits:]...)
		}
		a.dec.mu.Unlock()
	}
	a.cfg.Log.Event("agent_wait", map[string]any{"agent": w.Agent, "why": why, "waited_ms": took.Milliseconds()})
}

// RecentWaits are the latest n waits of this agent and its helpers, the
// latest first.
func (a *Agent) RecentWaits(n int) []Wait {
	if a.dec == nil || n <= 0 {
		return nil
	}
	a.dec.mu.Lock()
	defer a.dec.mu.Unlock()
	var out []Wait
	for i := len(a.dec.waits) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, a.dec.waits[i])
	}
	return out
}

// logPlans records in the session log the plan notes of c's server not
// recorded yet: a plan read for the first time, changed, read again, or
// the model in use switched to.
func (a *Agent) logPlans(c *provider.Client) {
	if c == nil || a.dec == nil {
		return
	}
	a.dec.mu.Lock()
	notes := c.PlanNotes(a.dec.seen[c.BaseURL])
	if len(notes) > 0 {
		a.dec.seen[c.BaseURL] = notes[len(notes)-1].Seq
	}
	a.dec.mu.Unlock()
	for _, n := range notes {
		a.cfg.Log.Event("plan", planRecord(n))
	}
}

// planRecord is a plan note as the session log keeps it: a figure the
// server did not say is null.
func planRecord(n provider.PlanNote) map[string]any {
	said := func(v int) any {
		if v < 0 {
			return nil
		}
		return v
	}
	mode := "own"
	if n.Plan.PoolShared {
		mode = "shared"
	}
	var pool any
	switch {
	case n.Live.PoolTokens > 0:
		pool = n.Live.PoolTokens
	case n.Plan.PoolTokens > 0:
		pool = n.Plan.PoolTokens
	}
	var window, budget, role any
	if n.Plan.ContextPerChat > 0 {
		window = n.Plan.ContextPerChat
	}
	if n.Budget > 0 {
		budget = n.Budget
	}
	if n.Role != "" {
		role = n.Role
	}
	r := map[string]any{
		"model": n.Model, "change": n.Change, "chats": n.Plan.Chats, "window": window, "mode": mode,
		"mode_said": n.Plan.ModeSaid, "guaranteed": n.Plan.Guaranteed, "budget": budget, "limit": n.Limit, "role": role,
		"assumed": n.Plan.Assumed, "chats_busy": said(n.Live.ChatsBusy), "pool_used": said(n.Live.PoolUsed), "pool_size": pool,
		"read_at": n.At.Format(time.RFC3339),
	}
	if n.Why != "" {
		r["why"] = n.Why
	}
	return r
}

// freshTokens is about how many tokens of the next prompt the server has
// not read in this conversation: what was added since the last call, or
// all of it before the first call and after a compaction.
func (a *Agent) freshTokens() int {
	est := a.estimate()
	a.mu.Lock()
	last := a.lastPrompt
	a.mu.Unlock()
	if last > 0 {
		return max(est-last, 0)
	}
	return est
}

// helperSeat waits until child may start on its model's server, by what
// the server says it runs at once, and returns what to call when it ends.
// waiting is told why it waits, and "" when it starts.
func (a *Agent) helperSeat(ctx context.Context, child *Agent, task string, waiting func(string)) (func(), error) {
	cm, main := child.Model(), a.Model()
	if cm.Client == nil {
		return func() {}, nil
	}
	with := main.Client != nil && main.Client.BaseURL == cm.Client.BaseURL && main.Info.ID == cm.Info.ID
	need := child.estimate() + estTokens(len(task)+len(child.role)) + poolRoom
	var from time.Time
	first := ""
	leave, err := cm.Client.HelperSeat(ctx, provider.Helper{
		Model: cm.Info.ID, WithMain: with, Need: need,
		OnWait: func(why string) {
			if why != "" && from.IsZero() {
				from, first = time.Now(), why
			}
			waiting(why)
		},
		OnShort: func() { a.compactLargest(cm) },
	})
	if !from.IsZero() {
		why := "before it started, " + first
		if err != nil {
			why = "stopped before it started, " + first
		}
		child.noteWait(why, time.Since(from))
	}
	child.logPlans(cm.Client)
	return leave, err
}

// showWaiting puts why a helper the main agent waits for has not started
// on the working line: "The reviewer is waiting for a free chat: …" (""
// clears it).
func (a *Agent) showWaiting(role, why string) {
	st := a.stats()
	st.Working = true
	if why != "" {
		why = "The " + role + " is " + why
	}
	st.Waiting = why
	a.ui.Event(Event{Kind: EvStats, Stats: st})
}

// compactLargest asks the largest helper running on m's model to compact
// at its next step, to make room in a shared pool for one about to start.
// A helper holding too little to be worth it is left as it is.
func (a *Agent) compactLargest(m Model) {
	if m.Client == nil {
		return
	}
	a.crewMu.Lock()
	var kids []*Agent
	for _, r := range a.crew {
		if r.child != nil && r.State == "running" {
			kids = append(kids, r.child)
		}
	}
	a.crewMu.Unlock()
	var big *Agent
	size := 0
	for _, c := range kids {
		cm := c.Model()
		if cm.Client == nil || cm.Client.BaseURL != m.Client.BaseURL || cm.Info.ID != m.Info.ID {
			continue
		}
		if n := c.estimate(); n > size && c.IdleCompactWorth(0) {
			big, size = c, n
		}
	}
	if big == nil || big.poolAsk.Swap(true) {
		return
	}
	a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: fmt.Sprintf("The server's shared pool is short of room: the %s compacts its context (%s) before the next helper starts.", big.sub, kTok(size))})
}

// poolCompactDue reports a helper asked to compact for room in a shared
// pool that holds enough to be worth it; the ask is used up either way.
func (a *Agent) poolCompactDue() bool {
	return a.poolAsk.Swap(false) && a.IdleCompactWorth(0)
}

// PlanLine says in one short line what the main model's server runs at
// once ("4 chats at once · own 512k each"), and why Kyro runs fewer at
// once where it does ("a member's requests run one at a time"); "" when
// the server says nothing.
func (a *Agent) PlanLine() string {
	m := a.Model()
	p, l, ok := m.Client.Plan(m.Info.ID)
	if !ok {
		return ""
	}
	line := provider.PlanLine(p, l)
	if _, why := m.Client.Limit(m.Info.ID); why != "" && line != "" {
		line += " · " + why
	}
	return line
}

// quietWhy says what a server that answered but has not started writing
// may be doing, for the working line: with a pool the chats share, the
// console holds a request until there is room, which is a normal wait.
func quietWhy(m Model) string {
	if p, _, ok := m.Client.Plan(m.Info.ID); ok && p.PoolShared {
		return "reading the prompt, or holding it until the shared pool has room, a normal wait"
	}
	return "reading the prompt, or busy with another request"
}
