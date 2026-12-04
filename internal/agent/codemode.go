package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The codemode tool (the codemode setting, off by default) runs a short
// script that calls the read-only tools. Each call the script makes goes
// through scriptCall: the same limits, permission rules and hooks as a call
// from the model, without a question to the user, which a running script
// cannot wait for.

// setupCodemode lists the codemode tool when the setting is on, and lets
// this agent's scripts call tools either way, so turning it on later needs
// nothing more.
func (a *Agent) setupCodemode() {
	a.env.Nested = a.scriptCall
	if a.cfg.Codemode {
		a.reg.Add(tools.CodeMode{})
	}
}

// SetCodemode turns the codemode tool on or off for the rest of the
// session.
func (a *Agent) SetCodemode(on bool) {
	a.mu.Lock()
	a.cfg.Codemode = on
	a.mu.Unlock()
	if on {
		a.reg.Add(tools.CodeMode{})
	} else {
		a.reg.Remove(tools.CodeMode{}.Name())
	}
}

// Codemode reports whether the codemode tool is listed.
func (a *Agent) Codemode() bool {
	_, ok := a.reg.Get(tools.CodeMode{}.Name())
	return ok
}

// scriptCall runs one tool a script calls and returns its result, or why
// it was refused.
func (a *Agent) scriptCall(ctx context.Context, name string, args map[string]any) (tools.Result, string) {
	if !tools.IsScriptTool(name) {
		return tools.Result{}, name + " cannot be called from a script: scripts only read and search"
	}
	tool, ok := a.reg.Get(name)
	if !ok {
		return tools.Result{}, name + " is not available here"
	}
	if !a.mayUse(name) {
		return tools.Result{}, fmt.Sprintf("%s is not one of your tools as the %s", name, a.sub)
	}
	if a.turnTools != nil && !a.turnTools[name] {
		return tools.Result{}, fmt.Sprintf("/%s does not allow %s", a.turnCmd, name)
	}
	if args == nil {
		args = map[string]any{}
	}
	a.scratchArgs(name, args)
	summary := SummariseIn(a.cfg.Root, name, args)
	a.perm.RLock()
	v := a.checker.Tool(name, args)
	a.perm.RUnlock()
	switch v.Decision {
	case permission.Deny:
		a.cfg.Log.Event("blocked", map[string]any{"tool": name, "args": args, "reason": v.Reason, "in": "codemode"})
		return tools.Result{}, fmt.Sprintf("blocked: this %s (%s); it is never allowed, do not try another way", v.Reason, v.Detail)
	case permission.AskUser:
		a.cfg.Log.Event("script_refused", map[string]any{"tool": name, "args": logArgs(args), "reason": v.Reason})
		return tools.Result{}, fmt.Sprintf("this %s and needs the user's approval, which a script cannot ask for; call %s directly instead", v.Reason, name)
	}
	if a.cfg.Ext != nil {
		out := a.cfg.Ext.Hooks.PreTool(ctx, name, args)
		a.hookNotices(out.Notices)
		if out.Block {
			a.cfg.Log.Event("hook_blocked", map[string]any{"tool": name, "args": args, "reason": out.Reason, "in": "codemode"})
			return tools.Result{}, "blocked by the user's hook: " + out.Reason
		}
	}
	if a.sub == "" {
		// The script's calls show one by one under its tool line.
		a.ui.Event(Event{Kind: EvToolProgress, Tool: tools.CodeMode{}.Name(), Text: strings.TrimSpace(label(name) + " " + summary)})
	}
	start := time.Now()
	res := tool.Run(ctx, a.env, args)
	if len(res.Images) > 0 {
		// A script's result is text: the picture would be lost unseen.
		res.Images = nil
		res.Content = strings.TrimSpace(res.Content) + " A script cannot pass a picture on: call " + name + " directly to see it."
	}
	res.Content = a.env.Secrets.Scrub(res.Content)
	res.Content += a.postToolNote(ctx, name, args, res.Content)
	ev := map[string]any{"tool": name, "ms": time.Since(start).Milliseconds(), "error": res.IsError, "args": logArgs(args)}
	if a.sub != "" {
		ev["sub"] = a.sub
	}
	a.cfg.Log.Event("script_call", ev)
	return res, ""
}

// codemodeSummary is a codemode call's line on the screen: how long the
// script is.
func codemodeSummary(code string) string {
	n := len(strings.Split(strings.TrimRight(code, "\n"), "\n"))
	if strings.TrimSpace(code) == "" {
		n = 0
	}
	return plural(n, "line") + " of JavaScript"
}
