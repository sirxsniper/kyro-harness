package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	return "Run the project's checks (build, tests, lint, types), a running workflow's, and any you give; report pass or fail with each check's last lines. Once it passes after your last change, Kyro does not run the checks again."
}

func (Verify) Schema() map[string]any {
	return schema(nil, map[string]any{
		"checks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "More commands, each the command alone, to prove this change works: one test, or running the script and comparing its output."},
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
	if has("pyproject.toml") || has("pytest.ini") || has("setup.py") {
		if _, err := exec.LookPath("pytest"); err == nil {
			cs = append(cs, "pytest -q")
		}
	}
	if has("composer.json") && has("vendor/bin/phpunit") {
		cs = append(cs, "vendor/bin/phpunit")
	}
	if len(cs) == 0 && has("Makefile") {
		if b, err := os.ReadFile(filepath.Join(root, "Makefile")); err == nil && bytes.Contains(b, []byte("\ntest:")) {
			cs = append(cs, "make test")
		}
	}
	return cs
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
	// A workflow's own checks (the success criteria of /goal, the checks of
	// a plan) run on every verify of it, so none can be left out.
	_, wf := env.State.Snapshot()
	running := wf != nil && wf.Phase != "done"
	more := []string(nil)
	if running {
		more = wf.Checks
	} else if g := env.State.GoalSnapshot(); g != nil && g.Status == "active" && g.BuildNow {
		// The user chose to build the goal's plan now: every verify runs
		// its criteria.
		for _, c := range g.Criteria {
			more = append(more, c.Check)
		}
	}
	for _, c := range more {
		if !containsString(checks, c) {
			checks = append(checks, c)
		}
	}
	return checks
}

func (Verify) Run(ctx context.Context, env *Env, args map[string]any) Result {
	// The project's own checks always run; checks the model names come on
	// top, never instead: a narrow test of its choosing must not pass the
	// done gate while the full suite fails.
	checks := ProjectChecks(env)
	always := len(checks) // the project's and the workflow's; the given ones come after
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
	if len(checks) == 0 {
		return errResult("this project has no checks of its own. Call verify again with checks: commands that prove this change works, for example running the script and comparing its output with what is expected. If nothing can be checked, end your final message with 'Not verified' and why.")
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
				who, switches := "Only the user can change the checks", "the main agent asks the user to switch to the new check"
				if inBypass(env) {
					who, switches = "Only the main agent can change the checks, in Bypass", "the main agent decides whether to switch to the new check"
				}
				fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan, so it proves nothing: %s. %s: if it tests the wrong thing, write the corrected check as %s, say in your report which check is wrong and why, and finish the rest of your task: %s.\n\n", p, undo, who, nextCheckName(env.Root, p), switches)
				continue
			}
			approval := "the user's approval"
			if DecidesItself(env) {
				approval = "your decision, in Bypass"
			}
			fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan: put it back as it was%s, or change the checks with workflow action checks (a new script name and %s)\n\n", p, back, approval)
			failedWhat = append(failedWhat, p+" changed since it was agreed")
		}
	}
	ran := 0
	var missing []string
	failed := 0
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(env.Root)
	}
	for i, c := range checks {
		if vctx.Err() != nil {
			break
		}
		ran++
		if env.Progress != nil {
			env.Progress(fmt.Sprintf("check %d of %d · %s", i+1, len(checks), firstLine(c, 80)))
		}
		cctx, cancel := context.WithTimeout(vctx, VerifyLimit)
		cmd := shellCmd(cctx, shell, c)
		cmd.Dir = env.Root
		cmd.Env = commandEnv(ScratchDir(env), nil, c, "CI=1")
		setProcGroup(cmd)
		var buf bytes.Buffer
		cmd.Stdout = &capped{w: &buf, max: 2 << 20}
		cmd.Stderr = cmd.Stdout
		start := time.Now()
		err := cmd.Run()
		timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded) && vctx.Err() == nil
		cancel()
		took := "(" + Took(time.Since(start)) + ")"
		if err != nil && forUser.Load() {
			fmt.Fprintf(&out, "STOPPED  %s  %s\n", c, took)
			break
		}
		if err == nil || vctx.Err() == nil { // a check stopped with the call did not fail
			env.State.RecordCriterion(c, err == nil, time.Now())
		}
		if err != nil {
			allOK = false
			failed++
			if i < always && vctx.Err() == nil {
				// A failing given check proves only that check wrong; the
				// project's and the workflow's stand for the work. A check
				// stopped because the call was stopped did not fail.
				env.State.MarkChecksFailed()
			}
			if commandMissing(err, buf.String()) {
				missing = append(missing, c)
			}
			if timedOut {
				took = "(stopped after " + Took(VerifyLimit) + ": timeout)"
			}
			fmt.Fprintf(&out, "FAIL  %s  %s\n%s\n\n", checkLine(wfNow, c), took, failOutput(env, buf.String(), 6000))
			if vctx.Err() == nil { // a check stopped with the call did not fail
				failedWhat = append(failedWhat, "`"+firstLine(c, 120)+"` failed")
			}
			if vctx.Err() != nil {
				break
			}
			continue
		}
		passed = append(passed, c)
		fmt.Fprintf(&out, "PASS  %s  %s%s\n", checkLine(wfNow, c), took, passTail(env, buf.String()))
	}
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
		return Result{Content: out.String(), Display: fmt.Sprintf("%d of %s passed", len(passed), countText(len(checks), "check", "checks")), IsError: true,
			Missing: missing, Failed: failed}
	}
	ok, needShot := env.State.RecordChecks(true, tree, passedLine(passed))
	switch {
	case needShot:
		out.WriteString("\nAll checks passed, but a changed file draws a screen: take a screenshot of it to finish verifying.")
	case ok:
		out.WriteString("\nAll checks passed.")
	}
	if env.State.UIChanged() && !browserReady() {
		out.WriteString("\nA changed file draws a screen, but no browser is installed here to picture it: say in your reply that the screen was not checked by eye.")
	}
	return Result{Content: out.String(), Display: countText(len(passed), "check", "checks") + " passed"}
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
