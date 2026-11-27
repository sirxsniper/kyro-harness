package agent

import (
	"context"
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
)

// autoCheck runs the project's checks after a change; when they fail, note
// is what the model is told.
func (a *Agent) autoCheck(ctx context.Context) (checkOutcome, string) {
	checks := tools.ProjectChecks(a.env)
	a.mu.Lock()
	cannot := a.checksCannotRun
	a.mu.Unlock()
	if cannot {
		return checkNone, "" // said once already
	}
	if len(checks) == 0 {
		a.mu.Lock()
		said := a.noChecksSaid
		a.noChecksSaid = true
		a.mu.Unlock()
		if !said {
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "This folder has no build or tests Kyro can run, so it cannot check changes here by itself. A \"## Checks\" list in KYRO.md tells it what to run."})
		}
		return checkNone, ""
	}
	summary := strings.Join(checks, " · ")
	a.ui.Event(Event{Kind: EvToolStart, Tool: "verify", Summary: summary, Auto: true})
	start := time.Now()
	res := tools.Verify{}.Run(ctx, a.env, map[string]any{})
	out := res.Content
	if !res.IsError {
		out = "" // passing: the line says it; the detail is for failures
	}
	a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", Summary: summary, Display: res.Display, Output: out, IsError: res.IsError, Auto: true})
	a.cfg.Log.Event("auto_check", map[string]any{"checks": checks, "ok": !res.IsError, "ms": time.Since(start).Milliseconds()})
	switch {
	case res.IsError && res.Failed > 0 && len(res.Missing) == res.Failed:
		// Nothing the model can fix: the checks' commands are not here.
		a.mu.Lock()
		a.checksCannotRun = true
		a.mu.Unlock()
		a.checksKnown.Store(0)
		a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "Kyro cannot run this project's checks here: " + missingTools(res.Missing) + " not installed, so changes are not checked. Install it, or set the checks in KYRO.md's \"## Checks\"."})
		return checkNone, ""
	case res.IsError:
		return checkFailed, "[Kyro] Kyro ran the project's checks after your change, and they failed:\n\n" + res.Content + "\n\nFix the cause, then finish: Kyro runs them again."
	case a.state.Unverified() && a.state.UIChanged():
		return checkNeedsShot, "[Kyro] The project's checks pass. A file you changed draws a screen: take a screenshot of it (screenshot tool) and look at it before finishing."
	}
	return checkPassed, ""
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
