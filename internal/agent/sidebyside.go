package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// maxSideBySide is how many calls of one reply run at the same time.
const maxSideBySide = 4

// stoppedNote answers a call that did not run because the user stopped.
const stoppedNote = "Not run: the user stopped you."

// lookingTools only look: they change nothing, ask no one and decide
// nothing, so calls of them can run side by side. Writes, commands,
// questions, decisions (ask_user, approve_plan, workflow, checks) and
// agents are never among them.
var lookingTools = map[string]bool{
	"read_file": true, "glob": true, "grep_search": true, "repo_map": true, "lsp": true,
	"web_search": true, "web_fetch": true, "screenshot": true,
	"session_search": true, "mcp_search": true, "skill": true,
}

// lookingCalls counts the calls at the start of calls that can run side by
// side: each only looks, and the permission checker lets it run without
// asking the user.
func (a *Agent) lookingCalls(calls []provider.ToolCall) int {
	n := 0
	for _, tc := range calls {
		if !a.looksOnly(tc) {
			break
		}
		n++
	}
	return n
}

// looksOnly reports whether a call only looks and runs without asking. Its
// arguments are read as execTool reads them, so the checker's answer here
// is the one execTool gets.
func (a *Agent) looksOnly(tc provider.ToolCall) bool {
	name := tc.Function.Name
	if !lookingTools[name] || !a.mayUse(name) || a.turnTools != nil && !a.turnTools[name] {
		return false
	}
	tool, ok := a.reg.Get(name)
	if !ok {
		return false
	}
	var args map[string]any
	if strings.TrimSpace(tc.Function.Arguments) != "" {
		if json.Unmarshal([]byte(tc.Function.Arguments), &args) != nil {
			return false // execTool says what is wrong with them, in order
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	fitArgs(args, tool.Schema(), a.Model().Client.TextCalls())
	a.scratchArgs(name, args)
	a.perm.RLock()
	v := a.checker.Tool(name, args)
	a.perm.RUnlock()
	return v.Decision == permission.Allow
}

// runSideBySide runs calls that only look at the same time, at most
// maxSideBySide at once, and puts their results in outs and imgs in call
// order. Their checks are made first, in order. The screen gets each
// call's events in call order too, as if they ran one after another: a
// call's events are held until those before it have all been shown, and
// the call shown working is always the first unfinished one. Esc stops the
// calls running; those that have not started get stoppedNote.
func (a *Agent) runSideBySide(ctx context.Context, calls []provider.ToolCall, outs []provider.Message, imgs [][]tools.Image) {
	type slot struct {
		p       *pendingCall
		held    *heldUI
		stopped bool
		began   chan struct{} // closed when it starts, or stopped is set
		done    chan struct{} // closed when it has run
	}
	slots := make([]*slot, len(calls))
	for i, tc := range calls {
		s := &slot{held: &heldUI{UI: a.ui}, began: make(chan struct{}), done: make(chan struct{})}
		slots[i] = s
		if ctx.Err() != nil {
			s.stopped = true
		} else {
			s.p = a.prepTool(ctx, tc, &outs[i], s.held)
		}
		if s.p == nil { // stopped, or answered by its checks
			close(s.began)
			close(s.done)
		}
	}
	// The calls start in order, as places come free.
	places := make(chan struct{}, maxSideBySide)
	go func() {
		for _, s := range slots {
			if s.p == nil {
				continue
			}
			select {
			case places <- struct{}{}:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				s.stopped = true
				close(s.began)
				close(s.done)
				continue
			}
			close(s.began)
			go func(s *slot) {
				defer close(s.done)
				defer func() { <-places }()
				s.p.run(ctx)
			}(s)
		}
	}()
	for i, s := range slots {
		<-s.began
		if s.stopped {
			outs[i] = provider.Message{Role: "tool", ToolCallID: calls[i].ID, Name: calls[i].Function.Name, Content: stoppedNote}
			continue
		}
		s.held.flush()
		<-s.done
		if s.p != nil {
			imgs[i] = a.finishTool(ctx, s.p)
		}
	}
}

// heldUI keeps a call's screen events until it is that call's turn to be
// shown; questions and approvals go straight through.
type heldUI struct {
	UI
	mu     sync.Mutex
	events []Event
	open   bool // shown: events now go straight through
}

func (h *heldUI) Event(e Event) {
	h.mu.Lock()
	if !h.open {
		h.events = append(h.events, e)
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	h.UI.Event(e)
}

// flush shows the events held so far, and lets later ones through.
func (h *heldUI) flush() {
	h.mu.Lock()
	evs := h.events
	h.events, h.open = nil, true
	h.mu.Unlock()
	for _, e := range evs {
		h.UI.Event(e)
	}
}
