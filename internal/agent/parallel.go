package agent

import (
	"context"
	"fmt"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// What a server says it runs at once (provider/parallel.go) plans the
// agents: helpers wait for a free chat before they start, and with a pool
// the chats share, for room in it; each conversation's window is a chat's
// own; and a long fresh prompt waits while another conversation reads one.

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
	return cm.Client.HelperSeat(ctx, provider.Helper{
		Model: cm.Info.ID, WithMain: with, Need: need, OnWait: waiting,
		OnShort: func() { a.compactLargest(cm) },
	})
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
// once ("4 chats at once · own 512k each"); "" when it says nothing.
func (a *Agent) PlanLine() string {
	m := a.Model()
	p, l, ok := m.Client.Plan(m.Info.ID)
	if !ok {
		return ""
	}
	return provider.PlanLine(p, l)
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
