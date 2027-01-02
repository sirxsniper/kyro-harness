package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type Verify struct{}

func (Verify) Name() string { return "verify" }

func (Verify) Description() string {
	return "Run the project's checks (build, tests, lint, types), a running workflow's, and any you give; report pass or fail with each check's last lines. Give a check here rather than running it in the shell first. Once it passes after your last change, Kyro does not run the checks again."
}

func (Verify) Schema() map[string]any {
	return schema(nil, map[string]any{
		"checks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "More commands, each the command alone, to prove this change works: one test, or running the script (or a request to the server) and comparing its output. Commands that only look at files (ls, cat, grep alone) prove nothing."},
	})
}

// DetectChecks finds the usual checks for a project.
func DetectChecks(root string) []string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(root, f)); return err == nil }
	var cs []string
	if has("go.mod") {
		// vet and test compile every package; "go build ./..." would leave a
		// program behind in a one-package project.
		cs = append(cs, "go vet ./...", "go test ./...")
	}
	if has("package.json") {
		pm := "npm run"
		switch {
		case has("pnpm-lock.yaml"):
			pm = "pnpm run"
		case has("yarn.lock"):
			pm = "yarn"
		case has("bun.lockb") || has("bun.lock"):
			pm = "bun run"
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if b, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
			json.Unmarshal(b, &pkg)
		}
		for _, s := range []string{"typecheck", "lint", "test", "build"} {
			if v, ok := pkg.Scripts[s]; ok && !strings.Contains(v, "no test specified") {
				cs = append(cs, pm+" "+s)
			}
		}
	}
	if has("Cargo.toml") {
		cs = append(cs, "cargo build", "cargo test")
	}
	if has("pyproject.toml") || has("pytest.ini") || has("setup.py") || has("setup.cfg") || has("tox.ini") {
		if p := venvPytest(root); p != "" {
			cs = append(cs, p+" -q")
		} else if _, err := exec.LookPath("pytest"); err == nil {
			cs = append(cs, "pytest -q")
		}
	}
	if has("composer.json") && has("vendor/bin/phpunit") {
		cs = append(cs, "vendor/bin/phpunit")
	}
	if has("deno.json") || has("deno.jsonc") {
		cs = append(cs, "deno test")
	}
	if dotnetProject(root) {
		cs = append(cs, "dotnet test")
	}
	switch {
	case has("gradlew") && (has("build.gradle") || has("build.gradle.kts")):
		cs = append(cs, "./gradlew test")
	case has("build.gradle") || has("build.gradle.kts"):
		cs = append(cs, "gradle test")
	}
	if has("CMakeLists.txt") && has("build/CTestTestfile.cmake") {
		cs = append(cs, "ctest --test-dir build")
	}
	if len(cs) == 0 && has("Makefile") {
		if b, err := os.ReadFile(filepath.Join(root, "Makefile")); err == nil && (bytes.HasPrefix(b, []byte("test:")) || bytes.Contains(b, []byte("\ntest:"))) {
			cs = append(cs, "make test")
		}
	}
	return cs
}

// venvPytest is the pytest of the project's own virtual environment, as a
// path relative to the project, or "" when it has none.
func venvPytest(root string) string {
	for _, env := range []string{".venv", "venv", "env"} {
		for _, p := range []string{env + "/Scripts/pytest.exe", env + "/bin/pytest"} {
			if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}

// dotnetProject reports whether the project's top folder holds a .NET
// solution or project.
func dotnetProject(root string) bool {
	es, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, e := range es {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".sln", ".slnx", ".csproj", ".fsproj", ".vbproj":
			return !e.IsDir()
		}
	}
	return false
}

// noTests reports whether a check that failed is a test runner that found
// no tests to run (pytest's exit code 5, deno test's "No test modules
// found"): it proves nothing, and it is no failure of the change either.
func noTests(check string, err error, output string) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	w := firstWord(check)
	w = strings.TrimSuffix(strings.ToLower(filepath.Base(filepath.ToSlash(w))), ".exe")
	if w == "deno" {
		return strings.Contains(output, "No test modules found")
	}
	return ee.ExitCode() == 5 && (w == "pytest" || w == "py.test" || strings.Contains(check, "-m pytest"))
}

// ProjectChecks are the checks every verify runs: the project's own (its
// KYRO.md list, or found from its files: go.mod, package.json...) and a
// running workflow's, or an active goal's built without one. Once the user
// has approved a new list for the workflow, that list is all of them.
func ProjectChecks(env *Env) []string {
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase != "done" && wf.Replaced {
		return append([]string(nil), wf.Checks...)
	}
	checks := append([]string(nil), env.Checks...)
	if len(checks) == 0 {
		checks = DetectChecks(env.Root)
	}
	for _, c := range agreedChecks(env) {
		if !containsString(checks, c) {
			checks = append(checks, c)
		}
	}
	return checks
}

// agreedChecks are the checks verify runs beside the project's own, which
// the model wrote and the user agreed to.
func agreedChecks(env *Env) []string {
	// A workflow's own checks (the success criteria of /goal, the checks of
	// a plan, the locked checklist's held commands) run on every verify of
	// it, so none can be left out.
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase != "done" {
		return wf.Checks
	}
	var more []string
	if g := env.State.GoalSnapshot(); g != nil && g.Status == "active" && g.BuildNow {
		// The user chose to build the goal's plan now: every verify runs
		// its criteria.
		for _, c := range g.Criteria {
			more = append(more, c.Check)
		}
	} else {
		// The user chose to build a plan now, without a workflow: every
		// verify runs its checks.
		more = env.State.NowChecks()
	}
	// The locked checklist's held commands run on every verify until it is
	// done, whatever proved the work before.
	for _, c := range env.State.ChecklistHeld() {
		if !containsString(more, c) {
			more = append(more, c)
		}
	}
	return more
}

// ownChecks are the project's own checks (KYRO.md's list, or those found
// from its files), which a verify trusts to run what was built. A plan's, a
// workflow's or a goal's are not among them: the model wrote those.
func ownChecks(env *Env) map[string]bool {
	list := env.Checks
	if len(list) == 0 {
		list = DetectChecks(env.Root)
	}
	own := make(map[string]bool, len(list))
	for _, c := range list {
		own[strings.TrimSpace(c)] = true
	}
	for _, c := range agreedChecks(env) {
		delete(own, strings.TrimSpace(c)) // handed on in env.Checks with the project's own (autoCheck)
	}
	return own
}

// outsideFiles is what a check reads outside the project, as a key that
// changes with it: each file it names there (under $KYRO_TMP, or by a
// path out of the project) by its content, or its size and time when
// large. ok is false when it names a folder there (cd "$KYRO_TMP"), or a
// file that cannot be read: what it reads is not known, so it runs each
// time.
func outsideFiles(env *Env, check string) (key string, ok bool) {
	tmp := ScratchPath(env.TmpDir)
	text := strings.NewReplacer("${KYRO_TMP}", tmp, "$KYRO_TMP", tmp).Replace(check)
	h := sha256.New()
	for _, w := range strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ", "<", " ", ">", " ", "=", " ").Replace(text)) {
		if !strings.ContainsAny(w, `/\`) || strings.Contains(w, "://") {
			continue
		}
		p := Resolve(env.Root, w)
		if rel, err := filepath.Rel(env.Root, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue // in the project: its files are compared as a whole
		}
		fi, err := os.Stat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // made as it runs, if at all
		case err != nil || fi.IsDir():
			return "", false
		case fi.Size() > 1<<20 || !fi.Mode().IsRegular():
			fmt.Fprintf(h, "%s %d %d\n", p, fi.Size(), fi.ModTime().UnixNano())
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return "", false
		}
		fmt.Fprintf(h, "%s %d\n", p, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// NothingRan is verify's display when every check passed but none ran what
// was built: they only look at files or at the code's syntax.
const NothingRan = "nothing ran what was built"

// PicturesProve is verify's display when the given checks only look at
// files and passed, and the change is of pages pictured whole after it and
// reviewed: the pictures prove it.
const PicturesProve = "the pictures prove these pages"

// picturedPagesNote is verify's word then, after the checks' lines: no
// refusal, no ask for the pictures it has.
const picturedPagesNote = "These pages are proven already: their pictures, taken whole after your last change and reviewed, prove them, and nothing more is needed. The checks above only look at files or at the code's syntax, so they add nothing to that proof. Write your reply now. A change to a page makes its pictures due again; a change to code that runs needs a check that runs it."

// FileChecksOnly reports whether checks that passed, the project's and a
// plan's, a workflow's or a goal's, prove nothing of the change, as verify
// would say if no other check had failed: each only looks at files or at
// the code's syntax, none is the project's own, and the change is more
// than trivial (looking at them is all there is to check of the docs).
// Kyro asks it of a run whose other checks could not run here.
func FileChecksOnly(env *Env, passed []string) bool {
	if len(passed) == 0 || !allInspect(env, passed) || env.State.Trivial() {
		return false
	}
	own := ownChecks(env)
	for _, c := range passed {
		if own[strings.TrimSpace(c)] {
			return false
		}
	}
	return true
}

func (Verify) Run(ctx context.Context, env *Env, args map[string]any) Result {
	// The project's own checks always run; checks the model names come on
	// top, never instead: a narrow test of its choosing must not pass the
	// done gate while the full suite fails.
	checks := ProjectChecks(env)
	always := len(checks) // the project's and the workflow's; the given ones come after
	own := ownChecks(env)
	if !checksList(args) {
		return errResult("checks must be a list of commands, each a string; nothing was run")
	}
	if msg := ChecksWithWords("verify", args); msg != "" {
		return errResult("%s", msg)
	}
	if raw, ok := args["checks"].([]any); ok {
		for _, c := range raw {
			s, ok := c.(string)
			if !ok || strings.TrimSpace(s) == "" {
				continue
			}
			dup := false
			for _, have := range checks {
				if strings.TrimSpace(have) == strings.TrimSpace(s) {
					dup = true
				}
			}
			if !dup {
				checks = append(checks, s)
			}
		}
	}
	if msg, _ := portRefusal(env, strings.Join(checks[always:], "\n")); msg != "" {
		return errResult("%s", msg)
	}
	if msg := reservedRefusal(env, strings.Join(checks[:always], "\n")); msg != "" {
		return errResult("%s", msg)
	}
	if len(checks) == 0 {
		return errResult("this project has no checks of its own. Call verify again with checks: commands that prove this change works, for example running the script and comparing its output with what is expected. If nothing can be checked, end your final message with 'Not verified:' and why.")
	}
	pictured := false // only given checks that look at files, of pictured pages
	if always == 0 && noneRuns(env, checks) {
		// The given checks are the whole verdict: one that only looks at
		// files proves nothing. Pages already pictured whole after the last
		// change, and reviewed, are proven by those pictures: the checks run
		// (what the model says of them is then true) and the model is told
		// the pictures prove the pages, not sent to take them again.
		if !env.State.PicturedOnly() {
			return errResult("%s", onlyLooksNote(env, checks, "and nothing was run"))
		}
		pictured = true
	}
	for _, c := range checks[always:] {
		if serverStart(c) {
			return errResult(serverCheckNote, strings.TrimSpace(c))
		}
		if msg := wrongSyntaxCheck(c); msg != "" {
			return errResult("%s", msg)
		}
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	var out strings.Builder
	allOK := true
	var passed []string
	// A message from the user ends a long verify: the checks get a little
	// longer to finish, then stop, and the model answers before it runs
	// them again.
	vctx, stopChecks := context.WithCancel(ctx)
	defer stopChecks()
	var forUser atomic.Bool
	if env.UserSignal != nil {
		signal := env.UserSignal()
		go func() {
			select {
			case <-signal:
				select {
				case <-time.After(VerifyGrace):
					forUser.Store(true)
					stopChecks()
				case <-vctx.Done():
				}
			case <-vctx.Done():
			}
		}()
	}
	_, wfNow := env.State.Snapshot()
	var failedWhat []string // what failed, for a workflow's final checks
	if wfNow != nil && wfNow.Phase != "done" {
		// A check script changed since the checks were agreed proves nothing.
		for _, p := range changedCheckFiles(env.Root, wfNow) {
			allOK = false
			back := ""
			if committedAsAgreed(ctx, env.Root, p, wfNow.CheckFiles[p]) {
				back = fmt.Sprintf(" (git checkout -- %s)", p)
			}
			switch {
			case readOnlyRole(env): // changes nothing in the project: it reports
				fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan, so it proves nothing: say in your report that it changed and how; the main agent puts it back or asks the user to switch to a corrected check.\n\n", p)
				continue
			case env.Sub != "": // a step agent: the checks are not its to change, nor to write back
				undo := "say in your report that it changed and how"
				if back != "" { // git holds it as agreed
					undo = fmt.Sprintf("if you changed it, put it back with git checkout -- %s, else %s", p, undo)
				}
				fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan, so it proves nothing: %s. Only the user can change the checks: if it tests the wrong thing, write the corrected check as %s, say in your report which check is wrong and why, and finish the rest of your task: %s.\n\n", p, undo, nextCheckName(env.Root, p), correctedThen(env, "this one"))
				continue
			}
			fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan: put it back as it was%s, or change the checks with workflow action checks (a new script name and the user's approval)\n\n", p, back)
			failedWhat = append(failedWhat, p+" changed since it was agreed")
		}
	}
	// What the checks of the final checks write is theirs, not a change
	// made in them: it is told apart by the files before they ran.
	inFinal := ""
	if env.Sub == "" && env.Tree != nil && wfNow != nil && wfNow.Phase == "final_checks" {
		inFinal = env.Tree()
	}
	ran := 0
	ranOwn := 0    // the project's own checks that passed
	ranAgreed := 0 // a workflow's, a plan's or a goal's that passed
	var missing []string
	var failing []string // the project's checks that failed
	failed, empty := 0, 0
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(env.Root)
	}
	// A given check that passed at the last passing verify, which wrote no
	// file, is not run again while the files are as it left them. They are
	// read again once a check has run here: it may have written.
	startTree, treeNow, treeOld := "", "", false
	if len(checks) > always && env.Tree != nil {
		startTree = env.Tree()
		treeNow = startTree
	}
	readTree := func() string {
		if treeOld {
			treeNow, treeOld = env.Tree(), false
		}
		return treeNow
	}
	var given []string // the given checks that passed, those not run again included
	// The project's data as the first check the model wrote finds it: what
	// those checks write there is put back after them. The project's own
	// (its build, its tests) come first, and what they write stays.
	var kept *dataKept
	keptFrom := 0 // the first check run on the data kept
	for i, c := range checks {
		if vctx.Err() != nil {
			break
		}
		if kept == nil && !own[strings.TrimSpace(c)] {
			kept, keptFrom = keepData(env.Root), i
		}
		if i >= always && startTree != "" {
			if outside, ok := outsideFiles(env, c); ok && env.State.PassedBefore(c, outside, readTree) {
				passed, given = append(passed, c), append(given, c)
				fmt.Fprintf(&out, "PASS  %s · passed at the last verify, and no file changed since: not run again\n", checkLine(wfNow, c))
				continue
			}
		}
		ran++
		treeOld = true
		if env.Progress != nil {
			env.Progress(fmt.Sprintf("check %d of %d · %s", i+1, len(checks), firstLine(c, 80)))
		}
		cctx, cancel := context.WithTimeout(vctx, VerifyLimit)
		cmd := shellCmd(cctx, shell, c)
		cmd.Dir = env.Root
		cmd.Env = commandEnv(ScratchDir(env), nil, c, append(env.portVar(), "CI=1")...)
		setProcGroup(cmd)
		env.Sandbox.Wrap(cmd)
		var buf bytes.Buffer
		cmd.Stdout = &capped{w: &buf, max: 2 << 20}
		cmd.Stderr = cmd.Stdout
		start := time.Now()
		err := runCheck(cmd, &buf)
		timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded) && vctx.Err() == nil
		cancel()
		took := "(" + Took(time.Since(start)) + ")"
		if err != nil && forUser.Load() {
			fmt.Fprintf(&out, "STOPPED  %s  %s\n", c, took)
			break
		}
		if err != nil && vctx.Err() == nil && noTests(c, err, buf.String()) {
			// No tests to run: not a failure, and no proof either.
			empty++
			fmt.Fprintf(&out, "EMPTY  %s  %s · no tests were collected: this proves nothing\n", checkLine(wfNow, c), took)
			continue
		}
		if err == nil || vctx.Err() == nil { // a check stopped with the call did not fail
			at := time.Now()
			env.State.RecordCriterion(c, err == nil, at)
			errLine := ""
			if err != nil {
				errLine = FirstErrorLine(buf.String())
			}
			env.State.RecordItemCheck(env.Root, c, err == nil, at, errLine)
		}
		if err != nil {
			allOK = false
			failed++
			if i < always && vctx.Err() == nil {
				// A failing given check proves only that check wrong; the
				// project's and the workflow's stand for the work. A check
				// stopped because the call was stopped did not fail.
				env.State.MarkChecksFailed()
				failing = append(failing, c)
			}
			if commandMissing(err, buf.String()) {
				missing = append(missing, c)
			}
			if timedOut {
				took = "(stopped after " + Took(VerifyLimit) + ": timeout)"
			}
			word := "FAIL"
			if vctx.Err() != nil {
				word = "STOPPED"
			}
			fmt.Fprintf(&out, "%s  %s  %s\n%s\n%s\n", word, checkLine(wfNow, c), took, failOutput(env, buf.String(), 6000), sandboxNote(env, buf.String(), env.Root, false))
			if vctx.Err() == nil { // a check stopped with the call did not fail
				failedWhat = append(failedWhat, "`"+firstLine(c, 120)+"` failed")
			}
			if vctx.Err() != nil {
				break
			}
			continue
		}
		if i >= always && writeOnly(c) {
			// Test data set up or reset: run where it was given, never
			// counted as a check.
			fmt.Fprintf(&out, "RAN  %s  %s · only writes files (test data set up or reset): not counted as a check\n", checkLine(wfNow, c), took)
			continue
		}
		passed = append(passed, c)
		switch {
		case i < always && own[strings.TrimSpace(c)]:
			ranOwn++
		case i < always:
			ranAgreed++
		default:
			given = append(given, c)
		}
		mark := ""
		switch {
		case own[strings.TrimSpace(c)]:
		case inspectOnly(c, false, nil):
			mark = " · only looks at files or syntax: no proof that it works"
		case env.looksOnly(c):
			mark = " · only fetches files as they are served: no proof that it works"
		}
		fmt.Fprintf(&out, "PASS  %s  %s%s%s\n", checkLine(wfNow, c), took, passTail(env, buf.String()), mark)
	}
	if kept != nil {
		out.WriteString(putBackNote(kept.putBack(env, checks[keptFrom:])))
	}
	out.WriteString(fixedPortNote(env, checks[always:]))
	if nulBefore != nil {
		out.WriteString(nulNote(removeNewNulFiles(env.Root, nulBefore, env.Root)))
	}
	if forUser.Load() {
		out.WriteString(fmt.Sprintf("\nVerify stopped to read the user's message: %d of %s ran (above); nothing counts as verified. Answer them first, in a short reply, then run verify again.", ran, countText(len(checks), "check", "checks")))
		return Result{Content: out.String(), Display: "verify paused for your message", IsError: true}
	}
	tree := ""
	if env.Tree != nil {
		tree = env.Tree()
	}
	if tree != "" {
		env.State.NoteChecksRan(tree) // what the checks wrote is theirs, not a change of the work
	}
	if inFinal != "" && tree != "" && tree != inFinal {
		noteCheckWrites(ctx, env, inFinal)
	}
	if len(failing) > 0 {
		env.State.NoteFailing(failing, missing)
	}
	if allOK && pictured && len(passed) > 0 && allInspect(env, passed) {
		out.WriteString("\n" + picturedPagesNote)
		return Result{Content: out.String(), Display: PicturesProve, Empty: empty}
	}
	if allOK && ranOwn == 0 && len(passed) > 0 && allInspect(env, passed) && (ranAgreed == 0 || !env.State.Trivial()) {
		// The project's checks found no tests, or it has none: what is left
		// only looks at files, which proves nothing. A plan's, a workflow's
		// or a goal's checks were written by the model: checks that look at
		// files prove a change of the docs, never one of code.
		why := "and the project's checks ran no test"
		if len(own) == 0 {
			why = "and this project has no checks of its own that run it"
		}
		out.WriteString("\n" + onlyLooksNote(env, passed, why))
		return Result{Content: out.String(), Display: NothingRan, IsError: true, Empty: empty}
	}
	if allOK && len(passed) == 0 && empty > 0 {
		out.WriteString("\nNo check ran a test, so nothing is verified. Call verify again with checks that run the change: a test you add, the script with sample input and its output compared, the server with a request.")
		return Result{Content: out.String(), Display: "no tests collected", IsError: true, Empty: empty}
	}
	if !allOK {
		if len(missing) > 0 {
			fmt.Fprintf(&out, "\n%s could not run: the command is not installed here. Do not try to install it; fix only the other failures, if any.", countText(len(missing), "check", "checks"))
		}
		if env.Sub == "" && wfNow != nil && wfNow.Phase == "final_checks" && vctx.Err() != nil && len(failedWhat) == 0 {
			// Stopped (Esc, a stopped turn) before a check failed: nothing
			// failed, so the workflow stays in its final checks.
			out.WriteString("\nVerify was stopped before its checks finished: nothing failed and nothing counts as verified. The workflow stays in its final checks; run verify again to finish them.")
			return Result{Content: out.String(), Display: "verify stopped · final checks", IsError: true}
		}
		if env.Sub == "" && wfNow != nil && wfNow.Phase == "final_checks" {
			// The final checks only verify: a failure stops the workflow,
			// with nothing fixed after it.
			what := strings.Join(failedWhat, "; ")
			if what == "" {
				what = "a check failed"
			}
			stop := finalChecksFailed(env, what)
			out.WriteString("\nVerify failed. " + stop.Content)
			return Result{Content: out.String(), Display: stop.Display, IsError: true, Missing: missing, Failed: failed}
		}
		out.WriteString("\nVerify failed. Fix the failures above, then run verify again.")
		out.WriteString(checklistTail(env))
		return Result{Content: out.String(), Display: fmt.Sprintf("%d of %s passed", len(passed), countText(len(checks), "check", "checks")), IsError: true,
			Missing: missing, Failed: failed}
	}
	if startTree != "" && tree == startTree { // the checks wrote no file
		passedGiven := map[string]string{}
		for _, c := range given {
			if outside, ok := outsideFiles(env, c); ok {
				passedGiven[c] = outside
			}
		}
		env.State.NotePassedGiven(tree, passedGiven)
	}
	screen := env.State.UIChanged() // before the proof forgets the screens it proved
	ok, needShot := env.State.RecordChecks(true, tree, passedLine(passed))
	switch {
	case needShot && len(env.State.ShotsMissing()) > 0:
		out.WriteString("\nAll checks passed, but a changed file draws a screen: take a screenshot of it to finish verifying. " + env.State.PicturesOwed() + ".")
	case needShot:
		out.WriteString("\nAll checks passed, and the changed screen is pictured. " + env.State.PicturesOwed() + ": that finishes verifying.")
	case ok:
		out.WriteString("\nAll checks passed.")
	}
	if screen && !browserReady() {
		out.WriteString("\nA changed file draws a screen, but no browser is installed here to picture it: say in your reply that the screen was not checked by eye.")
	}
	if empty > 0 {
		out.WriteString("\n" + countText(empty, "check", "checks") + " collected no tests: add a test of the change, or check it by running it.")
	}
	out.WriteString(checklistTail(env))
	return Result{Content: out.String(), Display: countText(len(passed), "check", "checks") + " passed", Empty: empty}
}

// VerifyLimit is how long one check of verify may run before it is stopped
// and counted as failed.
var VerifyLimit = 10 * time.Minute

// failOutput is what a failing check printed, cut to about max characters
// with its start and end kept. A cut output is kept whole, with the user's
// secrets hidden, in a file the text names, so nothing is lost.
func failOutput(env *Env, output string, max int) string {
	tail, cut := Cap(output, max)
	text := strings.TrimSpace(tail)
	if cut {
		f := SaveOutput(env, env.Secrets.Scrub(TerminalText(output)))
		text += "\n[output cut; the whole output is in " + f + "]"
	}
	return text
}

// VerifyGrace is how long running checks may go on after the user writes,
// before verify stops them to let the model answer.
var VerifyGrace = 10 * time.Second

// checksList reports whether the checks argument, when there is one, is a
// list. Anything else (one string, several run together) would be dropped
// without a word, and verify would pass on the project's checks alone.
func checksList(args map[string]any) bool {
	v, ok := args["checks"]
	if !ok || v == nil {
		return true
	}
	_, ok = v.([]any)
	return ok
}

// passTail is what a passing check printed last: its last two lines that
// are not blank, each cut to 120 characters, with the user's secrets
// hidden. The model sees the result ("Ran 111 tests ... OK") and has no
// need to run the check again in the shell.
func passTail(env *Env, output string) string {
	lines := strings.Split(env.Secrets.Scrub(TerminalText(output)), "\n")
	var tail []string
	for i := len(lines) - 1; i >= 0 && len(tail) < 2; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > 120 {
			l = string(r[:120]) + "…"
		}
		tail = append([]string{l}, tail...)
	}
	if len(tail) == 0 {
		return ""
	}
	return " · " + strings.Join(tail, " · ")
}

// committedAsAgreed reports whether git can put a check script back as it
// was agreed: it is tracked, and the last commit holds it with the content
// agreed. A script made with the plan is often not committed yet, and git
// checkout cannot restore that. The content compared is what checkout
// would write, with the line ends the project's git settings give it
// (core.autocrlf, as Git for Windows sets it, or the eol attributes), not
// the bytes git keeps.
func committedAsAgreed(ctx context.Context, root, rel, sum string) bool {
	if sum == "" || sum == "missing" {
		return false
	}
	gctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if exec.CommandContext(gctx, "git", "-C", root, "ls-files", "--error-unmatch", "--", rel).Run() != nil {
		return false
	}
	b, err := exec.CommandContext(gctx, "git", "-C", root, "cat-file", "--filters", "HEAD:./"+filepath.ToSlash(rel)).Output()
	if err != nil {
		return false
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]) == sum
}

// passedLine is the short proof a passing verify leaves: the check itself
// when there is one, else how many passed and the first of them.
func passedLine(passed []string) string {
	// Name the plainest one, a command a person reads at a glance; a long
	// script is counted, not quoted.
	example := ""
	for _, p := range passed {
		p = strings.TrimSpace(p)
		if len(p) <= 48 && !strings.ContainsAny(p, "\n;|$`'\"") {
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

// commandMissing tells a check that could not start because its command is
// not installed (exit 127 from sh, 9009 from cmd.exe, or the shell's words
// for it) from a check that ran and failed.
func commandMissing(err error, out string) bool {
	var ee *exec.ExitError
	if errors.As(err, &ee) && (ee.ExitCode() == 127 || ee.ExitCode() == 9009) {
		return true
	}
	low := strings.ToLower(out)
	for _, w := range []string{"command not found", "is not recognized as an internal or external command", "is not recognized as the name of a cmdlet", "no such file or directory: '", "executable file not found"} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}
