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
	summary := "the project's checks: " + strings.Join(checks, " · ")
	a.ui.Event(Event{Kind: EvToolStart, Tool: "verify", Summary: summary, Auto: true})
	start := time.Now()
	res := tools.Verify{}.Run(ctx, a.env, map[string]any{})
	a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", Summary: summary, Display: res.Display, Output: res.Content, IsError: res.IsError, Auto: true})
	a.cfg.Log.Event("auto_check", map[string]any{"checks": checks, "ok": !res.IsError, "ms": time.Since(start).Milliseconds()})
	switch {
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
	found := len(tools.ProjectChecks(a.env)) > 0
	a.checksFound.Store(found)
	a.checksKnown.Store(time.Now().UnixNano())
	return found
}

// HasChecks reports whether the project has checks Kyro can run.
func (a *Agent) HasChecks() bool { return a.hasChecks() }
