package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// When the model finishes a change, Kyro runs the project's own checks
// itself (its build, tests and linter, as KYRO.md lists them or as found
// from its files) instead of asking the model, or the user, to: the work is
// done when they pass. A failure goes back to the model to fix. A folder
// with nothing to run is said once, never asked about again.

type checkOutcome int

const (
	checkPassed checkOutcome = iota
	checkFailed
	checkNone      // the project has no checks to run
	checkNeedsShot // the checks passed; a changed screen still needs a screenshot
	checkStopped   // the checks did not finish (Esc, or paused for the user's message): no verdict
	checkFlowEnded // a workflow's final checks failed, which stopped it: nothing is fixed after them
)

// checksFailedNote is what the model is told when the checks Kyro ran
// after its change failed; %s is verify's output.
const checksFailedNote = "[Kyro] Kyro ran the project's checks after your change, and they failed:\n\n%s\n\nIf your change caused this, fix the cause: Kyro runs them again after your next change. If it did not (the failing check fails the same on the last commit: try_checks with that command and where head), leave it unless the user asked you to fix it, and say in your reply that it was already failing."

// What verify says when it stopped its checks to let the model read the
// user's message, and when a workflow's check script was changed.
const (
	verifyPaused       = "verify paused for your message"
	checkScriptChanged = " changed since the checks were agreed with the plan"
)

// autoCheck runs the project's checks after a change; when they fail, note
// is what the model is told. A check whose command is not installed here is
// said once and left out from then on; the others still run, and the
// verdict is theirs.
func (a *Agent) autoCheck(ctx context.Context) (checkOutcome, string) {
	all := tools.ProjectChecks(a.env)
	a.mu.Lock()
	cannot := a.checksCannotRun
	skip := make(map[string]bool, len(a.checksMissing))
	for c := range a.checksMissing {
		skip[c] = true
	}
	a.mu.Unlock()
	if cannot {
		return checkNone, "" // said once already
	}
	if len(all) == 0 {
		a.mu.Lock()
		said := a.noChecksSaid
		a.noChecksSaid = true
		a.mu.Unlock()
		if !said {
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "This folder has no build or tests Kyro can run, so it cannot check changes here by itself. A \"## Checks\" list in KYRO.md tells it what to run."})
		}
		return checkNone, ""
	}
	e := *a.env
	if len(skip) > 0 {
		var run []string
		for _, c := range all {
			if !skip[c] {
				run = append(run, c)
			}
		}
		e.Checks = run
	}
	// The screen shows how far the checks are while they run.
	id := autoCallID()
	e.Progress = func(line string) { a.ui.Event(Event{Kind: EvToolProgress, Tool: "verify", CallID: id, Text: line}) }
	env := &e
	checks := tools.ProjectChecks(env)
	summary := strings.Join(checks, " · ")
	a.ui.Event(Event{Kind: EvToolStart, Tool: "verify", CallID: id, Args: map[string]any{"checks": anyList(checks)}, Summary: summary, Auto: true})
	start := time.Now()
	res := tools.Verify{}.Run(ctx, env, map[string]any{})
	if ctx.Err() != nil || res.IsError && res.Display == verifyPaused {
		// Stopped, not failed: nothing for the model to fix.
		disp := res.Display
		if ctx.Err() != nil {
			disp = "stopped"
		}
		a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", CallID: id, Took: time.Since(start), Summary: summary, Display: disp, IsError: true, Auto: true})
		a.cfg.Log.Event("auto_check", map[string]any{"checks": checks, "stopped": true, "ms": time.Since(start).Milliseconds()})
		return checkStopped, ""
	}
	// Checks that could not run because their command is not here are not
	// the model's to fix: the verdict is the others'. A check script changed
	// since a workflow's checks were agreed is a failure of its own.
	onlyMissing := res.IsError && res.Failed > 0 && len(res.Missing) == res.Failed &&
		!strings.Contains(res.Content, checkScriptChanged)
	var passed []string
	if onlyMissing {
		gone := map[string]bool{}
		for _, c := range res.Missing {
			gone[c] = true
		}
		for _, c := range checks {
			if !gone[c] {
				passed = append(passed, c)
			}
		}
	}
	out, disp, failed := res.Content, res.Display, res.IsError
	if onlyMissing && len(passed) > 0 {
		out, disp, failed = "", plural(len(passed), "check")+" passed", false
	}
	if !failed {
		out = "" // passing: the line says it; the detail is for failures
	}
	a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", CallID: id, Took: time.Since(start), Summary: summary, Display: disp, Output: out, IsError: failed, Auto: true})
	a.cfg.Log.Event("auto_check", map[string]any{"checks": checks, "ok": !failed, "ms": time.Since(start).Milliseconds()})
	if res.IsError && len(res.Missing) > 0 {
		var fresh []string // not said yet
		a.mu.Lock()
		if a.checksMissing == nil {
			a.checksMissing = map[string]bool{}
		}
		for _, c := range res.Missing {
			if !a.checksMissing[c] {
				a.checksMissing[c] = true
				fresh = append(fresh, c)
			}
		}
		none := onlyMissing && len(passed) == 0
		if none {
			a.checksCannotRun = true
		}
		a.mu.Unlock()
		if none {
			// Nothing the model can fix: the checks' commands are not here.
			a.checksKnown.Store(0)
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "Kyro cannot run this project's checks here: " + missingTools(res.Missing) + " not installed, so changes are not checked. Install it, or set the checks in KYRO.md's \"## Checks\"."})
			return checkNone, ""
		}
		if len(fresh) > 0 {
			what, left := "one of this project's checks", "it is"
			if len(fresh) > 1 {
				what, left = fmt.Sprintf("%d of this project's checks", len(fresh)), "they are"
			}
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "Kyro cannot run " + what + " here: " + missingTools(fresh) + " not installed, so " + left + " left out and the others decide. Install it, or set the checks in KYRO.md's \"## Checks\"."})
		}
	}
	if onlyMissing {
		// The checks that ran all passed: that is the verdict.
		tree := ""
		if a.env.Tree != nil {
			tree = a.env.Tree()
		}
		a.state.RecordChecks(true, tree, passedProof(passed))
	}
	switch {
	case failed && res.Display == tools.FinalChecksFailedDisplay:
		a.state.MarkChecksFailed()
		return checkFlowEnded, "[Kyro] Kyro ran the checks in the workflow's final checks, and they failed:\n\n" + res.Content
	case failed:
		// Not run again until a file changes (see turn).
		a.state.MarkChecksFailed()
		return checkFailed, fmt.Sprintf(checksFailedNote, res.Content)
	case a.state.Unverified() && a.state.UIChanged():
		return checkNeedsShot, "[Kyro] The project's checks pass. A file you changed draws a screen: take a screenshot of it (screenshot tool) and look at it before finishing."
	}
	return checkPassed, ""
}

// passedProof is the short proof that checks passed, as verify leaves it:
// the check itself when it reads at a glance, else how many passed.
func passedProof(passed []string) string {
	example := ""
	for _, p := range passed {
		if p = strings.TrimSpace(p); len(p) <= 48 && !strings.ContainsAny(p, "\n;|$`'\"") {
			example = p
			break
		}
	}
	switch {
	case len(passed) == 1 && example != "":
		return example + " passed"
	case len(passed) == 1:
		return "1 check passed"
	case example == "":
		return fmt.Sprintf("%d checks passed", len(passed))
	}
	return fmt.Sprintf("%d checks passed (%s and %d more)", len(passed), example, len(passed)-1)
}

// setChecksLocked takes the project's checks as KYRO.md now lists them.
// What was learnt about the old ones (a command not installed) is
// forgotten. Call with a.mu held.
func (a *Agent) setChecksLocked(checks []string) {
	if slices.Equal(checks, a.cfg.Checks) {
		return
	}
	a.cfg.Checks = checks
	a.env.Checks = checks
	a.checksCannotRun = false
	a.checksMissing = nil
	a.checksKnown.Store(0)
}

// hasChecks reports whether the project has checks to run, looked up at
// most every few seconds (the status bar asks on every event).
func (a *Agent) hasChecks() bool {
	if t := a.checksKnown.Load(); t != 0 && time.Since(time.Unix(0, t)) < 5*time.Second {
		return a.checksFound.Load()
	}
	a.mu.Lock()
	cannot := a.checksCannotRun
	a.mu.Unlock()
	found := !cannot && len(tools.ProjectChecks(a.env)) > 0
	a.checksFound.Store(found)
	a.checksKnown.Store(time.Now().UnixNano())
	return found
}

// HasChecks reports whether the project has checks Kyro can run.
func (a *Agent) HasChecks() bool { return a.hasChecks() }

// missingTools names the commands of checks that could not run: "go is",
// "go and pytest are".
func missingTools(checks []string) string {
	var names []string
	seen := map[string]bool{}
	for _, c := range checks {
		f := strings.Fields(c)
		if len(f) == 0 || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		names = append(names, "`"+f[0]+"`")
	}
	switch len(names) {
	case 0:
		return "their command is"
	case 1:
		return names[0] + " is"
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " are"
}
