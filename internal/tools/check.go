package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// ---- verify -------------------------------------------------------------------

type Verify struct{}

func (Verify) Name() string { return "verify" }
func (Verify) Description() string {
	return "Run the project's checks (build, tests, lint, types) and any you give; report pass or fail. Kyro runs them itself when you finish a change: call it only to check something specific."
}
func (Verify) Schema() map[string]any {
	return schema(nil, map[string]any{
		"checks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Commands that prove this change works (run the script and compare its output, a test); the project's own checks always run too."},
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
// running workflow's.
func ProjectChecks(env *Env) []string {
	checks := append([]string(nil), env.Checks...)
	if len(checks) == 0 {
		checks = DetectChecks(env.Root)
	}
	// A workflow's own checks (the success criteria of /goal, the checks of
	// a plan) run on every verify of it, so none can be left out.
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase != "done" {
		for _, c := range wf.Checks {
			if !containsString(checks, c) {
				checks = append(checks, c)
			}
		}
	}
	return checks
}

func (Verify) Run(ctx context.Context, env *Env, args map[string]any) Result {
	// The project's own checks always run; checks the model names come on
	// top, never instead: a narrow test of its choosing must not pass the
	// done gate while the full suite fails.
	checks := ProjectChecks(env)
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
	if wfNow != nil && wfNow.Phase != "done" {
		// A check script changed since the checks were agreed proves nothing.
		for _, p := range changedCheckFiles(env.Root, wfNow) {
			allOK = false
			fmt.Fprintf(&out, "FAIL  %s changed since the checks were agreed with the plan: put it back as it was (git checkout -- %s), or change the checks with workflow action checks (a new script name and the user's approval)\n\n", p, p)
		}
	}
	ran := 0
	var missing []string
	failed := 0
	for _, c := range checks {
		if vctx.Err() != nil {
			break
		}
		ran++
		cctx, cancel := context.WithTimeout(vctx, 10*time.Minute)
		cmd := shellCmd(cctx, shell, c)
		cmd.Dir = env.Root
		cmd.Env = commandEnv(ScratchDir(env), nil, c, "CI=1")
		setProcGroup(cmd)
		var buf bytes.Buffer
		cmd.Stdout = &capped{w: &buf, max: 2 << 20}
		cmd.Stderr = cmd.Stdout
		start := time.Now()
		err := cmd.Run()
		cancel()
		took := time.Since(start).Round(100 * time.Millisecond)
		if err != nil && forUser.Load() {
			fmt.Fprintf(&out, "STOPPED  %s  (%s)\n", c, took)
			break
		}
		if err != nil {
			allOK = false
			failed++
			if commandMissing(err, buf.String()) {
				missing = append(missing, c)
			}
			tail, _ := Cap(buf.String(), 6000)
			fmt.Fprintf(&out, "FAIL  %s  (%s)\n%s\n\n", checkLine(wfNow, c), took, strings.TrimSpace(tail))
			if vctx.Err() != nil {
				break
			}
			continue
		}
		passed = append(passed, c)
		fmt.Fprintf(&out, "PASS  %s  (%s)\n", checkLine(wfNow, c), took)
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
	return Result{Content: out.String(), Display: countText(len(passed), "check", "checks") + " passed"}
}

// VerifyGrace is how long running checks may go on after the user writes,
// before verify stops them to let the model answer.
var VerifyGrace = 10 * time.Second

// ---- screenshot ---------------------------------------------------------------

type Screenshot struct{}

func (Screenshot) Name() string { return "screenshot" }
func (Screenshot) Description() string {
	return "Picture a web page in a headless browser to check how it looks. For layout changes check 1280×800 and 390×844."
}
func (Screenshot) Schema() map[string]any {
	return schema([]string{"url"}, map[string]any{
		"url":     prop("string", "http(s) URL or local file."),
		"width":   prop("integer", "Pixels (default 1280)."),
		"height":  prop("integer", "Pixels (default 800)."),
		"wait_ms": prop("integer", "Extra settle time in ms (default 1500)."),
	})
}

// FindBrowser looks for Chrome, Chromium, Edge or Brave.
func FindBrowser() string {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		cands = []string{
			filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		}
	default:
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
	}
	if p := os.Getenv("KYRO_BROWSER"); p != "" {
		return p
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func (Screenshot) Run(ctx context.Context, env *Env, args map[string]any) Result {
	target := strings.TrimSpace(str(args, "url"))
	if target == "" {
		return errResult("url is required")
	}
	target, err := pageAddress(env.Root, target)
	if err != nil {
		return errResult("%v", err)
	}
	w, h := num(args, "width", 1280), num(args, "height", 800)
	w, h = clamp(w, 320, 3840), clamp(h, 320, 4000)
	wait := clamp(num(args, "wait_ms", 1500), 0, 15000)
	browser := FindBrowser()
	if browser == "" {
		return errResult("no Chrome, Chromium, Edge or Brave found; install one to use screenshots (or set KYRO_BROWSER)")
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	out := filepath.Join(dir, fmt.Sprintf("shot-%d.png", time.Now().UnixNano()))
	profile, _ := os.MkdirTemp(dir, "browser-")
	defer os.RemoveAll(profile)
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--no-default-browser-check", "--user-data-dir="+profile,
		fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--virtual-time-budget=%d", wait),
		"--screenshot="+out, "--", target)
	if runtime.GOOS == "linux" {
		cmd.Args = append(cmd.Args[:1], append([]string{"--no-sandbox"}, cmd.Args[1:]...)...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && !fileExists(out) {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			msg = "the page took more than 45 seconds"
		}
		return errResult("screenshot failed: %v %s", err, firstLine(msg, 200))
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return errResult("screenshot failed: no picture was written")
	}
	note := fmt.Sprintf("screenshot of %s at %d×%d", str(args, "url"), w, h)
	verified := env.State.RecordShot(note)
	msg := fmt.Sprintf("Screenshot attached (%d×%d), saved at %s. Look at it and say what is right and what is wrong.", w, h, out)
	if verified {
		msg += " Verified: checks had already passed and the screen is now checked."
	}
	return Result{Content: msg, Images: []Image{{MIME: "image/png", Data: b, Note: note}}, Display: fmt.Sprintf("%d×%d", w, h)} // the line above names the page
}

// pageAddress is the address the browser is given for a screenshot: an
// http, https or file address, or a local file (as a file address). The
// browser reads an argument that starts with "-" as one of its options, so
// nothing else gets through.
func pageAddress(root, target string) (string, error) {
	if strings.HasPrefix(target, "-") {
		return "", fmt.Errorf("%s is not a web address or a file; give an http, https or file address", target)
	}
	if !strings.Contains(target, "://") {
		p := Resolve(root, target)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s is neither a URL nor an existing file", target)
		}
		return (&url.URL{Scheme: "file", Path: p}).String(), nil
	}
	u, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid address", target)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "", fmt.Errorf("%s has no host", target)
		}
	case "file":
	default:
		return "", fmt.Errorf("only http, https and file addresses can be pictured, not %s", target)
	}
	return target, nil
}

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Size() > 0 }

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

// workflowBrief is what Kyro adds to a workflow step agent's task, whatever
// the model wrote: the goal, the approved plan, the checks and where to see
// the change. A brief that leaves one out is then never a reason to stop the
// agent and start it again.
func workflowBrief(env *Env) string {
	_, wf := env.State.Snapshot()
	if wf == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Kyro] The workflow this step belongs to:\n- Goal: " + oneLine(wf.Goal) + "\n")
	if wf.PlanFile != "" {
		b.WriteString("- The approved plan: " + wf.PlanFile + " (read it)\n")
	} else if p := wf.Results["plan"]; p != "" {
		b.WriteString("- The plan, as approved: " + firstLine(p, 300) + "\n")
	}
	if len(wf.Checks) > 0 {
		b.WriteString("- The checks every verify runs: " + strings.Join(wf.Checks, " ; ") + "\n")
	}
	b.WriteString("- The change so far: git status and git diff in the project.\n")
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---- agent (subagent) -----------------------------------------------------------

type AgentTool struct{}

func (AgentTool) Name() string { return "agent" }
func (AgentTool) Description() string {
	return "Give a task to a subagent with a clean context; it returns only its report. reviewer: fresh-eyes review of the changes; critic: tries to break them (each takes minutes: for big or risky changes, not small ones); explorer: finds things in a large codebase; builder: makes a workflow's build or fix step (edits files, writes and runs the tests), only in those steps. Other subagents read and run commands, never edit. Each gets an id (agent N)."
}
func (AgentTool) Schema() map[string]any {
	return schema([]string{"role", "task"}, map[string]any{
		"role":       prop("string", "reviewer, critic, explorer, builder, or an agent listed under More agents in your instructions"),
		"task":       prop("string", "The complete task: what to look at, what to report. The subagent sees nothing else."),
		"background": prop("boolean", "Return at once; the report comes later."),
	})
}

func (AgentTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Spawn == nil {
		return errResult("subagents are not available here")
	}
	role, task := str(args, "role"), str(args, "task")
	if strings.TrimSpace(task) == "" {
		return errResult("task is required")
	}
	if role == "builder" {
		// A builder changes files: only for a workflow's build or fix step,
		// where files may change, and one at a time.
		_, wf := env.State.Snapshot()
		if wf == nil || (wf.Phase != "build" && wf.Phase != "fix") {
			return errResult("a builder makes a workflow's build or fix step and nothing else; outside them, make the change yourself")
		}
		for _, it := range env.bg().List() {
			if it.Running && it.Kind == KindAgent && it.Role == "builder" {
				return errResult("agent %d (builder) is still working on this step: wait for its report, or stop it (jobs stop) and start one with the change", it.ID)
			}
		}
	}
	if role == "reviewer" || role == "critic" {
		// Kyro has the plan reviewed itself, before the user sees it.
		planning := env.Command == "plan"
		if _, wf := env.State.Snapshot(); wf != nil && wf.Phase == "plan" {
			planning = true
		}
		if planning {
			again := "call approve_plan"
			if env.Command != "plan" {
				again = "advance to build with the plan as result"
			}
			return Result{Content: "Not started: Kyro reviews the plan itself. When the plan is written, " + again + ": a fresh reviewer goes through it then, and you get its findings to fix. A plan is not critiqued: the critic comes after the build. Do not start reviewers or critics for the plan yourself.", Display: "Kyro reviews the plan itself", IsError: true}
		}
	}
	background := boolean(args, "background")
	stepAgent := delegated(env) && env.State.WorkflowActive() && (role == "builder" || role == "reviewer" || role == "critic")
	if stepAgent {
		background = true // a workflow step's agent works beside the main agent, which stays free for the user
		task += workflowBrief(env)
	}
	if background {
		if env.SpawnBackground == nil {
			return errResult("background agents are not available here; leave background out")
		}
		it, err := env.SpawnBackground(role, task)
		if err != nil {
			return errResult("the %s subagent could not start: %v", role, err)
		}
		msg := fmt.Sprintf("Started %s as agent %d; its report comes to you when it finishes. Check it with jobs.", role, it.ID)
		if stepAgent {
			msg = fmt.Sprintf("Started %s as agent %d in the background, as a workflow step's agent always is. Tell the user in a line, then end your turn: its report wakes you.", role, it.ID)
		}
		return Result{Content: msg, Display: fmt.Sprintf("agent %d · background", it.ID)}
	}
	if env.StartAgent != nil {
		it, err := env.StartAgent(role, task)
		if err != nil {
			return errResult("the %s subagent could not start: %v", role, err)
		}
		return waitAgent(ctx, env, it)
	}
	rep, err := env.Spawn(ctx, role, task)
	if err != nil {
		return errResult("the %s subagent failed: %v", role, err)
	}
	return Result{Content: rep, Display: role + " · " + fmt.Sprintf("%d lines", strings.Count(rep, "\n")+1)}
}

// waitAgent waits for a subagent the main agent started. If the user writes
// meanwhile, the wait ends so the main agent can answer them, and the
// subagent goes on in the background. If the turn is stopped, so is the
// subagent it was waiting for.
func waitAgent(ctx context.Context, env *Env, it BackgroundItem) Result {
	b := env.bg()
	var signal <-chan struct{}
	if env.UserSignal != nil {
		signal = env.UserSignal()
	}
	got, why, err := b.WaitFor(ctx, it.ID, 0, signal)
	if err != nil {
		b.Stop(it.ID, "the user")
		b.Wait(context.Background(), it.ID, 5*time.Second)
		b.MarkSeen(it.ID)
		return errResult("agent %d (%s) was stopped with the turn", it.ID, it.Role)
	}
	if why == "signal" {
		b.Detach(it.ID)
		return Result{
			Content: fmt.Sprintf("Agent %d (%s) is still working: %s. It goes on in the background: its report comes to you when it ends, or wait for it with jobs wait %d. The task is not finished until it has reported. The user wrote while you waited: read their message and answer it, then carry on.", got.ID, got.Role, progressText(got), got.ID),
			Display: fmt.Sprintf("agent %d · still working", got.ID),
		}
	}
	b.MarkSeen(it.ID)
	switch got.State {
	case "failed":
		return errResult("agent %d (%s) failed: %s", got.ID, got.Role, got.Report)
	case "stopped":
		by := got.StoppedBy
		if by == "" {
			by = "Kyro"
		}
		msg := fmt.Sprintf("Agent %d (%s) was stopped by %s before it finished. Do not count on its work; say so if it matters to the task.", got.ID, got.Role, by)
		if strings.TrimSpace(got.Report) != "" {
			msg = got.Report + "\n\n" + msg
		}
		return Result{Content: msg, Display: fmt.Sprintf("agent %d · stopped", got.ID), IsError: true}
	}
	return Result{Content: got.Report, Display: fmt.Sprintf("%s · agent %d · %d lines", got.Role, got.ID, strings.Count(got.Report, "\n")+1)}
}

// progressText says how far an agent has got: time, tool calls, what now.
func progressText(it BackgroundItem) string {
	s := fmt.Sprintf("%s so far, %s", Took(it.Age()), countText(it.Tools, "tool call", "tool calls"))
	if it.Activity != "" {
		s += ", now " + it.Activity
	}
	return s
}

// All returns every built-in tool in the order they are shown to the model.
func All() []Tool {
	return []Tool{
		ReadFile{}, WriteFile{}, Edit{}, Glob{}, GrepSearch{}, RunShell{},
		TodoWrite{}, WorkflowTool{}, ApprovePlan{}, AskUser{}, WebSearch{}, WebFetch{},
		Screenshot{}, Verify{}, TryChecks{}, SaveMemory{}, AgentTool{}, JobsTool{}, LSP{},
		SessionSearch{},
	}
}

// countText is a count with its noun: 1 check, 3 checks.
func countText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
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

func containsString(list []string, s string) bool {
	for _, x := range list {
		if strings.TrimSpace(x) == strings.TrimSpace(s) {
			return true
		}
	}
	return false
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
