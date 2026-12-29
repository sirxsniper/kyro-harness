package agent

import (
	"slices"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The start of every request, the system prompt and then the tool list,
// stays byte for byte the same for the whole of a conversation: a server
// reads a conversation from its cache only up to the first byte that
// changed, so a change there has it read everything again. Changes to the
// instructions (KYRO.md, memory, /reload, a new day) reach the model as
// notes while the prompt itself is kept (sysupdate.go). The tool list is
// the one the conversation was first sent with until it starts afresh (a
// compaction or a new conversation, which the server reads in full
// anyway): a tool that became ready since joins the list then, and one
// that went away stays listed and answers that it is not there. The model
// is told of both in a note.

// fixedTools is the tool list for a request of this conversation: the one
// it was first sent with, or the tools as they are now before it starts.
func (a *Agent) fixedTools() []provider.ToolDef {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.toolsFixed {
		return a.toolsSent
	}
	defs := a.reg.Defs(nil)
	if len(a.msgs) > 0 {
		a.toolsSent, a.toolsFixed, a.toolsTold = defs, true, ""
	}
	return defs
}

// fixedToolsLocked is the list this conversation is held to, for a
// subagent to start with (nil, false before it is sent). Call with a.mu
// held.
func (a *Agent) fixedToolsLocked() ([]provider.ToolDef, bool) {
	return a.toolsSent, a.toolsFixed
}

// unfixToolsLocked lets the next request take the tools as they are then:
// the conversation starts afresh. Call with a.mu held.
func (a *Agent) unfixToolsLocked() {
	a.toolsSent, a.toolsFixed, a.toolsTold = nil, false, ""
	a.cloudToolsLocked() // Kyro Cloud's tools follow its state at a fresh start only
}

// toolsNoteLocked says how the tools differ from the list the conversation
// is held to, once for each change; "" when they do not. Call with a.mu
// held.
func (a *Agent) toolsNoteLocked() string {
	if !a.toolsFixed {
		return ""
	}
	listed := map[string]bool{}
	told, _, _ := strings.Cut(a.toolsTold, "|")
	toldGone := strings.Split(told, ",")
	var gone, back, added []string
	for _, d := range a.toolsSent {
		listed[d.Function.Name] = true
		if _, ok := a.reg.Get(d.Function.Name); !ok {
			gone = append(gone, d.Function.Name)
		} else if slices.Contains(toldGone, d.Function.Name) {
			back = append(back, d.Function.Name)
		}
	}
	mcp := false
	for _, d := range a.reg.Defs(nil) {
		if !listed[d.Function.Name] {
			added = append(added, d.Function.Name)
			mcp = mcp || isMCPTool(d.Function.Name)
		}
	}
	key := strings.Join(gone, ",") + "|" + strings.Join(added, ",")
	if len(gone)+len(back)+len(added) == 0 || key == a.toolsTold {
		a.toolsTold = key
		return ""
	}
	a.toolsTold = key
	var b strings.Builder
	b.WriteString("[Kyro] Your tool list stays as this conversation began, so the server keeps reading it from its cache.")
	if len(gone) > 0 {
		b.WriteString(" No longer available, though still listed: " + strings.Join(gone, ", ") + ".")
	}
	if len(back) > 0 {
		b.WriteString(" Available again: " + strings.Join(back, ", ") + ".")
	}
	if len(added) > 0 {
		b.WriteString(" Ready now, and in your list once the conversation starts afresh (after a compaction or in a new conversation): " + strings.Join(added, ", ") + ".")
		if mcp && listed["mcp_call"] {
			b.WriteString(" Run an MCP tool among them with mcp_call.")
		}
	}
	return b.String()
}
