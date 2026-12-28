package agent

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// prepareExtensions registers the tools that became ready since the last
// turn (MCP servers, the skill tool) and, before the first turn, adds the
// session_start hooks' output to the end of the system prompt. Tools are
// added only between turns, so the list the model sees stays the same within
// a turn and the system prompt stays the same after the first one.
func (a *Agent) prepareExtensions(ctx context.Context) {
	ex := a.cfg.Ext
	if ex == nil {
		return
	}
	ready := ex.Tools(ctx)
	var mcp []tools.Tool
	for _, t := range ready {
		if isMCPTool(t.Name()) {
			mcp = append(mcp, t)
		}
	}
	hide := len(mcp) > 0 && a.hideMCP(mcp)
	a.mu.Lock()
	kept := maps.Clone(a.mcpKept) // a resumed conversation lists the MCP tools it listed
	if kept == nil {
		kept = map[string]bool{}
	}
	for _, d := range a.toolsSent {
		kept[d.Function.Name] = true // and one connected again is still in the list sent
	}
	a.mu.Unlock()
	for _, t := range ready {
		_, known := a.reg.Get(t.Name())
		a.reg.Add(t)
		if hide && isMCPTool(t.Name()) && !known && !kept[t.Name()] {
			a.reg.Hide(t.Name())
		}
		if c, ok := t.(interface{ Category() permission.Category }); ok && c.Category() != "" {
			a.perm.Lock()
			if a.checker.ToolCategories == nil {
				a.checker.ToolCategories = map[string]permission.Category{}
			}
			a.checker.ToolCategories[t.Name()] = c.Category()
			a.perm.Unlock()
		}
	}
	if a.sessionStarted {
		// A conversation that started again (/new, a reopen, a compaction):
		// imported plugins' session_start hooks run again with Claude Code's
		// word for why, and what they print now goes on its next message in
		// place of what they printed before.
		if why := a.takeHookStartAgain(); why != "" && ex.Hooks.ImportedStarts() > 0 {
			out := ex.Hooks.SessionStartAgain(ctx, why)
			a.hookNotices(out.Notices)
			a.mu.Lock()
			a.hookStartNote = strings.TrimSpace(out.Imported)
			a.mu.Unlock()
		}
		return
	}
	a.sessionStarted = true
	out := ex.Hooks.SessionStart(ctx)
	a.hookNotices(out.Notices)
	if s := strings.TrimSpace(out.Imported); s != "" {
		// What imported plugins' hooks print never goes into the system
		// prompt: it rides on the conversation's first message.
		a.mu.Lock()
		a.hookStartNote = s
		a.mu.Unlock()
	}
	if s := strings.TrimSpace(out.Output); s != "" {
		a.mu.Lock()
		a.hookSystem = "\n# Session start\n" + s + "\n"
		if a.sysKept {
			// A resumed conversation keeps the prompt it was sent with,
			// which holds its own session start: this one is told as a
			// change, and is in the prompt from the next fresh start.
			a.setSystemLocked(a.systemNowLocked() + a.hookSystem)
		} else {
			a.cfg.System += a.hookSystem
		}
		a.mu.Unlock()
	}
}

// hookBlocked runs the pre_tool hooks; when one refuses the call it answers
// the model with the hook's reason and reports true. The screen's events go
// to ui.
func (a *Agent) hookBlocked(ctx context.Context, ui UI, callID, name, summary string, args map[string]any, reply func(string)) bool {
	if a.cfg.Ext == nil {
		return false
	}
	out := a.cfg.Ext.Hooks.PreTool(ctx, name, args)
	for _, n := range out.Notices {
		ui.Event(Event{Kind: EvNotice, Text: n, Level: "warn", Sub: a.sub})
	}
	if !out.Block {
		return false
	}
	reply("Blocked by the user's hook: " + out.Reason + "\nDo not try to reach the same effect another way; change the approach or ask the user.")
	ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: callID, Summary: summary, Display: "blocked by a hook: " + firstLine(out.Reason, 70), IsError: true, Sub: a.sub})
	a.cfg.Log.Event("hook_blocked", map[string]any{"tool": name, "args": args, "reason": out.Reason})
	return true
}

// postToolNote runs the post_tool hooks and returns what to add to the
// tool's result ("" when they printed nothing).
func (a *Agent) postToolNote(ctx context.Context, name string, args map[string]any, result string, failed bool) string {
	if a.cfg.Ext == nil {
		return ""
	}
	out := a.cfg.Ext.Hooks.PostTool(ctx, name, args, result)
	a.hookNotices(out.Notices)
	note := ext.PostToolNote(out.Output)
	if failed {
		out = a.cfg.Ext.Hooks.ToolFailed(ctx, name, args, result)
		a.hookNotices(out.Notices)
		note += ext.PostToolNote(out.Output)
	}
	return note
}

// preCompactFocus runs the pre_compact hooks and adds what they printed to
// what the summary must keep. A subagent's own conversation is not told.
func (a *Agent) preCompactFocus(ctx context.Context, focus, trigger string) string {
	if a.cfg.Ext == nil || a.sub != "" {
		return focus
	}
	out := a.cfg.Ext.Hooks.PreCompact(ctx, trigger)
	a.hookNotices(out.Notices)
	return strings.TrimSpace(focus + "\n" + ext.CutNote(out.Output))
}

// agentEndHooks tells the agent_end hooks that a subagent ended.
func (a *Agent) agentEndHooks(role, task, state, report string) {
	if a.cfg.Ext != nil {
		a.cfg.Ext.Hooks.AgentEnd(role, task, state, report, a.hookNotices)
	}
}

// stopHooks runs the stop hooks at the end of a turn. They get their own
// time limit, so they also run after the user pressed Esc.
func (a *Agent) stopHooks() {
	if a.cfg.Ext == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	out := a.cfg.Ext.Hooks.Stop(ctx)
	a.hookNotices(out.Notices)
	if s := strings.TrimSpace(out.Output); s != "" {
		a.ui.Event(Event{Kind: EvNotice, Text: "[hook] " + s, Level: "info"})
	}
}

func (a *Agent) hookNotices(ns []string) {
	for _, n := range ns {
		a.ui.Event(Event{Kind: EvNotice, Text: n, Level: "warn", Sub: a.sub})
	}
}
