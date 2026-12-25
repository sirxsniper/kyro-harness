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
// with nothing to run makes the model prove the change itself: run it, test
// it, picture its screen, or say it is not verified. A trivial change (the
// docs, a comment, two lines in one file) is never gated.

type checkOutcome int

const (
	checkPassed checkOutcome = iota
	checkFailed
	checkNone      // nothing to run and nothing to ask: a trivial change
	checkNeedsShot // the checks passed (the project's, or the model's own where it has none); a changed screen still needs its pictures
	checkStopped   // the checks did not finish (Esc, or paused for the user's message): no verdict
	checkFlowEnded // a workflow's final checks failed, which stopped it: nothing is fixed after them
	checkProveIt   // the project has no checks Kyro can run: the model proves the change itself
)

// checksFailedNote is what the model is told when the checks Kyro ran
// after its change failed; %s is verify's output.
const checksFailedNote = "[Kyro] Kyro ran the project's checks after your change, and they failed:\n\n%s\n\nIf your change caused this, fix the cause: Kyro runs them again after your next change. If it did not (the failing check fails the same on the last commit: try_checks with that command and where head), leave it unless the user asked you to fix it, and say in your reply that it was already failing."

// builderFixes is how the two notes on failing checks end in a workflow
// step a builder makes: the main agent changes no files in it, so a
// failure goes back to the builder.
const builderFixes = "In this step the builder makes the changes, not you: start the builder again (agent, role builder) with what failed. If it failed before the change (the failing check fails the same on the last commit: try_checks with that command and where head), ask the user (ask_user) whether to fix it in this work."

// checksFailedText is checksFailedNote with verify's output, worded for who
// fixes what failed.
func (a *Agent) checksFailedText(out string) string {
	if a.sub == "" && tools.StepToBuilder(a.env) {
		return "[Kyro] Kyro ran the project's checks after the change, and they failed:\n\n" + out + "\n\n" + builderFixes
	}
	return fmt.Sprintf(checksFailedNote, out)
}

// failedAgainText is failedAgainNote, worded for who fixes what failed.
func (a *Agent) failedAgainText() string {
	if a.sub == "" && tools.StepToBuilder(a.env) {
		return "[Kyro] The checks still fail on the files as they are, and nothing changed since they failed. " + builderFixes + " If neither can be done, end your reply with \"Not verified:\" and why."
	}
	return failedAgainNote
}

// The notices of an ask for proof and of one for pictures, as the screen
// shows them and the bench counts them.
const (
	NoticeProofAsked = "Nothing has proved the change yet; the model is asked to run or test it."
	NoticeShotAsked  = "A changed screen has not been pictured since the last change; the model is asked to picture it."
)

// failedAgainNote is the one note on a reply that leaves the checks failing
// on the files as they are, unproven to have failed before the change.
const failedAgainNote = "[Kyro] The checks still fail on the files as they are, and nothing changed since they failed. Fix the cause and finish; or, if it failed before your change, show it: try_checks with the failing command and where head. If neither can be done, end your reply with \"Not verified:\" and why."

// What verify says when it stopped its checks to let the model read the
// user's message, and when a workflow's check script was changed.
const (
	verifyPaused       = "verify paused for your message"
	checkScriptChanged = " changed since the checks were agreed with the plan"
)

// SaysNotVerified reports whether a reply says plainly that the work is not
// verified, as a run that ends unverified must.
func SaysNotVerified(reply string) bool { return notVerifiedSaid(reply) }

// proveNote is what the model is told when the project has no checks Kyro
// can run and the change is not trivial: prove it, or say it is not
// verified. host adds that a change made on a host is tested there.
func proveNote(st *tools.State, root string, host bool) string {
	n := "[Kyro] This project has no checks Kyro can run, so nothing has proved your change yet"
	if files := fewFiles(root, st.SinceProof()); files != "" {
		n += " (" + files + ")"
	}
	switch {
	case st.PagesOnly() && st.ShotsOwed():
		// Pictures of a changed page prove it.
		n += ". Prove it by picturing it after your last change: " + shotWhat(st) + ". Use what the request asks for (click, type, play) with browser, and picture each state it names."
	default:
		n += ". Prove it with verify: give it as checks the commands that use what you built and compare the output, e.g. `python app.py 2 3 | grep -qx 5`, `curl -fsS localhost:$KYRO_PORT/ | grep -q '<text>'`, or a small test under $KYRO_TMP that imports and calls the new code. Start a server or an app with run_shell_command is_background first; never give it to verify. Checks that only look at files or the syntax prove nothing."
		if st.UIChanged() || st.WindowChanged() {
			n += " A changed screen needs its pictures after your last change too: " + shotWhat(st) + "."
		}
		if st.DrawsWindow() {
			n += " A window's picture shows how it looks, not what its buttons do: test those by calling what they call."
		}
	}
	if host {
		n += " A change made on the host is tested on the host: run it there."
	}
	return n + " If it truly cannot run here, end your reply with \"Not verified:\" and why."
}

// shotNote asks for the pictures a changed screen still needs.
func shotNote(st *tools.State, root string, checked bool) string {
	n := "[Kyro] A file you changed draws a screen"
	if files := screenFiles(st, root); files != "" {
		n += " (" + files + ")"
	}
	if checked {
		n = "[Kyro] The project's checks pass. " + strings.TrimPrefix(n, "[Kyro] ")
	}
	if len(st.ShotsMissing()) == 0 {
		// Taken, and not looked at: the reply that says what they show
		// completes them.
		return n + ", and its pictures are taken but not reviewed: " + strings.Join(st.ShotsUnreviewed(), "; ") + ". Write your reply again with, for each page and width, seen:, wrong: and missing: (none where none) before its Checked: block; a picture counts as proof only with them. Fix what they show wrong and picture it again."
	}
	return n + ": picture it after your last change, " + shotWhat(st) + ". Picture each state the request names too (a form's error and its success, sent in the browser). Fix what they show and picture it again. If it cannot be pictured here, end your reply with \"Not verified:\" and why."
}

// shotAgainNote asks once more for the pictures asked for already, when the
// reply took none and changed nothing since: take them, or say why not.
func shotAgainNote(st *tools.State) string {
	return "[Kyro] A file you changed draws a screen, and the pictures asked for are still missing: " + shotWhat(st) + ". Take them now and write what each shows, or end your reply with \"Not verified:\" and why."
}

// unprovenNote is the one note on a reply that would end the turn with the
// work unproven once the asks for proof are used up: the reply says so.
func unprovenNote(st *tools.State) string {
	what := "nothing has run or tested it since your last change"
	miss, todo := st.ShotsMissing(), " of the changed screen are still to take"
	if seen := st.ShotsUnreviewed(); len(seen) > 0 {
		miss, todo = append(miss, unreviewed(seen)...), " of the changed screen are still to take or write"
	}
	switch {
	case st.ShotDue():
		what = "its checks passed, but " + strings.Join(miss, " and ") + todo
	case len(miss) > 0:
		what += ", and " + strings.Join(miss, " and ") + todo
	}
	return "[Kyro] Your reply ends the turn, but the work is not proven: " + what + ". Prove it now, or write your reply again ending with \"Not verified:\" and why."
}

// shotWhat says which pictures are still to take, and with what, and which
// taken are still to review.
func shotWhat(st *tools.State) string {
	miss, seen := st.ShotsMissing(), st.ShotsUnreviewed()
	if len(miss) == 0 && len(seen) == 0 {
		return "with the screenshot tool, all of each page"
	}
	var page, win []string
	for _, m := range miss {
		if m == tools.ShotWindowName {
			win = append(win, m)
		} else {
			page = append(page, m)
		}
	}
	var parts []string
	if len(page) > 0 {
		parts = append(parts, strings.Join(page, " and ")+" (all of the page: screenshot tool, or browser screenshot with full)")
	}
	if len(win) > 0 {
		parts = append(parts, "a picture of its window (start it with is_background, then screenshot with window)")
	}
	if len(seen) > 0 {
		parts = append(parts, "and for "+strings.Join(seen, "; ")+", seen:, wrong: and missing: in your reply")
	}
	return strings.Join(parts, "; ")
}

// screenFiles names the changed files that draw a screen, a few of them.
func screenFiles(st *tools.State, root string) string {
	var out []string
	for _, p := range st.SinceProof() {
		if st.DrawsScreen(p) {
			out = append(out, p)
		}
	}
	return fewFiles(root, out)
}

// fewFiles names files as the model knows them, relative to the project,
// at most four and how many more.
func fewFiles(root string, list []string) string {
	var names []string
	for _, p := range list {
		names = append(names, relPath(root, p))
	}
	if len(names) > 4 {
		names = append(names[:4], fmt.Sprintf("%d more", len(names)-4))
	}
	return strings.Join(names, ", ")
}

// autoCheck runs the project's checks after a change; when they fail, note
// is what the model is told. A check whose command is not installed here is
// said once and left out until the files change; the others still run, and
// the verdict is theirs. With no checks to run, the model is asked to prove
// the change itself.
func (a *Agent) autoCheck(ctx context.Context) (checkOutcome, string) {
	a.checksBack()
	all := tools.ProjectChecks(a.env)
	a.mu.Lock()
	cannot := a.checksCannotRun
	skip := make(map[string]bool, len(a.checksMissing))
	for c := range a.checksMissing {
		skip[c] = true
	}
	a.mu.Unlock()
	if cannot {
		return a.proofOutcome() // said once already
	}
	if len(all) == 0 {
		a.mu.Lock()
		said := a.noChecksSaid
		a.noChecksSaid = true
		a.mu.Unlock()
		if !said {
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "This folder has no build or tests Kyro can run, so the model proves each change itself: it runs it, tests it or pictures it. A \"## Checks\" list in KYRO.md tells Kyro what to run."})
		}
		return a.proofOutcome()
	}
	if a.state.ShotDue() && a.env.Tree != nil {
		// The checks passed on the files as they are: only the pictures
		// are missing, and running them again proves nothing more.
		if tree := a.env.Tree(); tree != "" && tree == a.state.VerifiedTree() {
			return checkNeedsShot, shotNote(a.state, a.cfg.Root, true)
		}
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
	if res.IsError && res.Failed == 0 && (res.Empty > 0 || res.Display == tools.NothingRan) {
		// The tests found nothing to run (pytest's exit 5), or the checks
		// that passed only look at files (a plan's, and none of the
		// project's own runs what was built): no proof, and no failure to
		// fix either. The model proves the change itself.
		a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", CallID: id, Took: time.Since(start), Summary: summary, Display: res.Display, Auto: true})
		a.cfg.Log.Event("auto_check", map[string]any{"checks": checks, "empty": res.Empty, "ms": time.Since(start).Milliseconds()})
		return a.proofOutcome()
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
		tree := ""
		if a.env.Tree != nil {
			tree = a.env.Tree()
		}
		a.mu.Lock()
		if a.checksMissing == nil {
			a.checksMissing = map[string]bool{}
		}
		if a.missingSaid == nil {
			a.missingSaid = map[string]bool{}
		}
		for _, c := range res.Missing {
			a.checksMissing[c] = true
			if !a.missingSaid[c] {
				a.missingSaid[c] = true
				fresh = append(fresh, c)
			}
		}
		a.cannotTree = tree // tried again once the files change
		none := onlyMissing && len(passed) == 0
		if none {
			a.checksCannotRun = true
		}
		a.mu.Unlock()
		if none {
			// Nothing the model can fix: the checks' commands are not here.
			a.checksKnown.Store(0)
			if len(fresh) > 0 {
				a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "Kyro cannot run this project's checks here: " + missingTools(res.Missing) + " not installed, so the model proves each change itself. Install it, or set the checks in KYRO.md's \"## Checks\"."})
			}
			return a.proofOutcome()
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
		if tools.FileChecksOnly(env, passed) {
			// The project's own checks could not run, and those that did
			// are a plan's that only look at files: nothing ran what was
			// built, so the model proves the change itself.
			return a.proofOutcome()
		}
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
		return checkFailed, a.checksFailedText(res.Content)
	case a.state.Unverified() && a.state.ShotsOwed():
		return checkNeedsShot, shotNote(a.state, a.cfg.Root, true)
	}
	return checkPassed, ""
}

// proofOutcome is what Kyro asks for when it has no checks to run: nothing
// for a trivial change, the missing pictures when the model's own checks
// passed, else proof. Pictures taken of every changed screen prove a
// change of screens alone.
func (a *Agent) proofOutcome() (checkOutcome, string) {
	st := a.state
	switch {
	case !st.Unverified() || st.Trivial():
		return checkNone, ""
	case st.PicturedOnly():
		tree := ""
		if a.env.Tree != nil {
			tree = a.env.Tree()
		}
		st.MarkVerified(tree, "")
		return checkPassed, ""
	case st.ShotDue(): // the model's own checks passed: only the pictures are missing
		return checkNeedsShot, shotNote(st, a.cfg.Root, false)
	}
	return checkProveIt, proveNote(st, a.cfg.Root, a.env.Remote.Get() != nil)
}

// checksBroken reports whether the checks failed on the files as they are,
// and not only because their commands are not installed here: those are no
// failure of the work, which is then proven as where there are no checks,
// asked for again and noted when it is not.
func (a *Agent) checksBroken() bool {
	return a.state.ChecksFailed() && !a.state.FailingMissing()
}

// failingNoteDue reports whether a reply that leaves the checks failing is
// told once more to fix them or to show they failed before: they failed
// since from (the turn's start, or that of the turn whose agent's work this
// one checks), on the files as they are, after a change since then that is
// not trivial (a question about a failure is answered, and a typo cannot
// have broken them); nothing shows the failure was there before; a check
// that failed did run (its command is installed); and Kyro has not stopped
// for them (a workflow's final checks, which fix nothing, or three tries,
// reason "checks").
func (a *Agent) failingNoteDue(from time.Time, reason string) bool {
	st := a.state
	if reason == "checks" || !st.Unverified() || !st.FailedSince(from) || st.FailedBefore(from) || st.FailingMissing() || st.TrivialSince(from) {
		return false
	}
	_, wf := st.Snapshot()
	return wf == nil || wf.Stopped != tools.FinalChecksFailed || wf.PhaseEnd["done"].Before(from)
}

// checksBack tries checks that could not run again once the files changed
// since: a fresh project's checks need its packages, which the model may
// have installed meanwhile.
func (a *Agent) checksBack() {
	a.mu.Lock()
	held := a.checksCannotRun || len(a.checksMissing) > 0
	at := a.cannotTree
	a.mu.Unlock()
	if !held || at == "" || a.env.Tree == nil {
		return
	}
	if now := a.env.Tree(); now == "" || now == at {
		return
	}
	a.mu.Lock()
	a.checksCannotRun, a.checksMissing, a.cannotTree = false, nil, ""
	a.mu.Unlock()
	a.checksKnown.Store(0)
}

// catchUntracked records the files the turn changed that no tool recorded:
// a background job's, an agent's that shares no record with this one, a
// hook's. They are checked as any other change, each from when it
// changed. What a verify's checks wrote is theirs (a build's output, a
// test's report): the files are compared with what the last verify of the
// turn left, and nothing is caught while they are as it left them or as
// the last passing one did, or as the work was last proven (the changes
// since went back). Files recorded since are left as they are.
func (a *Agent) catchUntracked(ctx context.Context, since time.Time) {
	read := tools.ChangesOf(a.env)
	if a.sub != "" || read == nil || a.env.Tree == nil {
		return
	}
	a.joinSnap()
	if a.turnSnap == "" {
		return
	}
	now := a.env.Tree()
	if now == "" || now == a.state.VerifiedTree() || a.state.BackToProof(now) {
		return
	}
	from, at := a.turnSnap, since
	if tree, t := a.state.ChecksRan(); tree != "" && !t.Before(since) {
		if tree == now {
			return
		}
		from, at = tree, t
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	patch, err := read(c, from)
	if err != nil || patch == "" {
		return
	}
	if n := tools.MarkDiffBy(a.env, patch, func(abs string) bool { return !a.state.ChangedAfter(abs, at) }, at, "a background job, a server or an agent"); n > 0 {
		a.cfg.Log.Event("untracked_changes", map[string]any{"files": n})
	}
}

// bgDuring reports whether background work (a shell job or an agent) ran
// at some time since t.
func (a *Agent) bgDuring(t time.Time) bool {
	if a.bg == nil {
		return false
	}
	for _, it := range a.bg.List() {
		if it.Running || !it.Ended.Before(t) {
			return true
		}
	}
	return false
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
	a.missingSaid = nil
	a.cannotTree = ""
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

// hostProofNote is the one note on a change made on a host and not tried
// there: Kyro's checks run on this machine.
const hostProofNote = "[Kyro] You changed files on the host and ran nothing there since, and Kyro's checks run on this machine, not there. Try the change where it runs: run it on the host (run_shell_command) and compare what it prints with what is expected. End your reply with \"Checked:\" and each command and what it printed, or \"Not verified:\" and why."
