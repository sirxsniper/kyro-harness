package bench

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// Options set up a bench run.
type Options struct {
	Model     agent.Model
	Subagent  *agent.Model // nil uses Model
	Effort    string       // the wanted level, as kyro --effort takes it: sent as it is; "default" sends none
	Subagents int          // the most subagents at once (0 = off, negative: automatic)

	WorkDir  string // run folders are made here
	Parallel int    // tasks at once (default 1)
	Repeat   int    // runs of each task (default 1)
	Keep     bool   // keep the folders of passed tasks too

	CheckTimeout time.Duration // per check.sh (default 2 minutes)
	SetupTimeout time.Duration // per setup.sh (default 1 minute)

	Progress io.Writer // one line per finished task; nil for none
	Redact   []string  // text never written to results (server address, key)

	ReservedPorts config.Ports // ports the tasks' commands keep off, as in a session

	GuidesOff bool // run without guidance notes, to compare
	Codemode  bool // give the model the codemode tool, to compare
	// Skills gives the model the skill tool with Kyro's built-in skills
	// (git, create-skill and the rest), as every session has them, and
	// the system prompt's list of them; none of the user's own, so a run
	// is the same on every computer.
	Skills bool
}

// Run runs the tasks and returns the results in task order. With Repeat, every
// task runs once before any runs again, so a server that slows down or warms
// up touches them all alike; a task's runs stand together in the results.
func Run(ctx context.Context, tasks []*Task, o Options) (*RunResult, error) {
	if o.Model.Client == nil {
		return nil, errors.New("no model connected")
	}
	if o.WorkDir == "" {
		o.WorkDir = filepath.Join(os.TempDir(), "kyro-bench")
	}
	par := max(o.Parallel, 1)
	res := &RunResult{
		Version: version.Version, Model: o.Model.Info.ID, Effort: agent.ShownEffort(o.Effort, o.Model.Info), // the level sent, or the model's default
		Started: time.Now(), Parallel: par,
	}
	if o.GuidesOff {
		res.Guidance = "off"
	}
	res.Codemode = o.Codemode
	if o.Skills {
		res.Skills = SkillsBuiltIn
	}
	repeat := max(o.Repeat, 1)
	if repeat > 1 {
		res.Repeat = repeat
	}
	root := filepath.Join(o.WorkDir, res.Started.Format(StampFormat))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	defer tools.StopAllJobs()
	defer tools.CloseBrowsers()
	if err := usePython3(filepath.Join(o.WorkDir, "bin")); err != nil {
		return nil, err
	}

	out := make([]TaskResult, len(tasks)*repeat)
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	var pmu sync.Mutex
	runOne := func(i, n int, t *Task) {
		defer wg.Done()
		defer func() { <-sem }()
		dir := filepath.Join(root, t.Name)
		if n > 1 {
			dir += fmt.Sprintf(".%d", n)
		}
		r := RunTask(ctx, t, o, dir)
		if repeat > 1 {
			r.Run = n
		}
		out[i] = r
		if o.Progress != nil {
			pmu.Lock()
			fmt.Fprintln(o.Progress, progressLine(r, repeat))
			pmu.Unlock()
		}
	}
	for n := 1; n <= repeat; n++ {
		for k, t := range tasks {
			i := k*repeat + n - 1
			select {
			case sem <- struct{}{}:
				wg.Add(1)
				go runOne(i, n, t)
			case <-ctx.Done():
				out[i] = newResult(t)
				out[i].Error = "not run: the bench was stopped"
			}
		}
	}
	wg.Wait()
	res.Tasks = out
	res.WallMS = time.Since(res.Started).Milliseconds()
	res.Totals = Sum(out)
	if !o.Keep {
		os.Remove(root) // only goes when every task folder went
	}
	return res, nil
}

// newResult is a task's result before it ran.
func newResult(t *Task) TaskResult {
	return TaskResult{Name: t.Name, Set: t.Meta.Set, Category: t.Meta.Category, Mode: t.Meta.Mode}
}

func progressLine(r TaskResult, repeat int) string {
	mark := "✓"
	if !r.Pass {
		mark = "✗"
	}
	line := fmt.Sprintf("  %s %-26s %-14s %6.1f s  %3d steps  %3d tools  %s tokens",
		mark, r.Name, r.Category, float64(r.WallMS)/1000, r.Steps, r.ToolCalls, short(r.Tokens()))
	if repeat > 1 {
		line += fmt.Sprintf("  run %d of %d", r.Run, repeat)
	}
	switch {
	case r.TimedOut:
		line += "  (timed out)"
	case r.Error != "":
		line += "  (" + firstLine(r.Error, 60) + ")"
	}
	return line
}

// RunTask runs one task in dir (made fresh) and checks the outcome.
func RunTask(ctx context.Context, t *Task, o Options, dir string) (r TaskResult) {
	r = newResult(t)
	defer func() {
		if p := recover(); p != nil {
			r.Pass = false
			r.Error = fmt.Sprintf("the run crashed: %v", p)
		}
		// Results get shared: no server address, key or local folder in them.
		r.Error = hideDir(redact(r.Error, o.Redact), dir)
		r.CheckOutput = hideDir(redact(r.CheckOutput, o.Redact), dir)
		for i := range r.Calls {
			r.Calls[i].What = hideDir(redact(r.Calls[i].What, o.Redact), dir)
		}
		if r.Pass && !o.Keep {
			os.RemoveAll(dir)
		}
	}()

	work, base, err := Prepare(ctx, t, dir, o.SetupTimeout)
	if err != nil {
		r.Error = err.Error()
		return r
	}

	log, err := session.New(filepath.Join(dir, "session"))
	if err != nil {
		r.Error = err.Error()
		return r
	}
	shell := tools.DefaultShell()
	notesName, notes, _ := agent.ProjectNotes(work, "")
	rules := config.ProjectRules(work)
	system := taskSystem(work, shell, notesName, notes)
	ex := builtInSkills(o.Skills, work, dir, shell)
	if ex != nil {
		defer ex.Close()
		system += ex.Skills.Prompt()
	}
	cfg := agent.Config{
		Root: work, Main: o.Model, Subagent: o.Subagent, Effort: o.Effort,
		Mode:     t.Mode(),
		Rules:    permission.Rules{Allow: rules.Allow, Ask: rules.Ask, Deny: rules.Deny},
		Web:      offlineWeb{},
		Snap:     snapshot.Open(work, filepath.Join(dir, "snapshots")),
		Log:      log,
		Commands: commands.Load("", filepath.Join(work, ".kyro", "commands")),
		Headless: true,
		System:   system,
		Ext:      ex,
		Checks:   agent.ChecksFromNotes(notes),
		MemDir:   filepath.Join(dir, "memory"),
		TmpDir:   filepath.Join(dir, "tmp"),
		Shell:    shell, MaxSteps: t.Meta.MaxSteps, MaxSubagents: o.Subagents, ReservedPorts: o.ReservedPorts,
		GuidesOff: o.GuidesOff, Codemode: o.Codemode,
		// Tasks run side by side are conversations of their own: they take
		// turns on a server that caches one conversation at a time, and none
		// goes first, as no one is waiting to read it. The run folder has the
		// task's name, with a number for a repeat.
		Conv: "bench-" + filepath.Base(dir), Unattended: true,
	}
	col := &collector{r: &r}
	a := agent.New(cfg, col)

	tctx, cancel := context.WithTimeout(ctx, time.Duration(t.Meta.TimeoutSec)*time.Second)
	start := time.Now()
	runErr := runPrompt(tctx, a, cfg.Commands, t.Prompt)
	r.WallMS = time.Since(start).Milliseconds()
	r.Stopped = tools.StoppedLine(a.StopJobs()) // before check.sh, which may want the port
	timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	cancel()
	log.Close()

	r.TimedOut = timedOut
	if runErr != nil {
		r.Error = runErr.Error()
	}
	readLog(log.Path, &r)
	if ctx.Err() != nil {
		r.Error = "stopped: the bench was interrupted"
		return r
	}
	r.Verified = !a.State().Unverified()
	r.Changed = gitChanged(work, base)

	answer := col.answer(a)
	r.NotVerified = agent.SaysNotVerified(answer)
	answerPath := filepath.Join(dir, "answer.txt")
	os.WriteFile(answerPath, []byte(answer+"\n"), 0o644)

	cstart := time.Now()
	out, err := Check(ctx, t, dir, answerPath, Facts{Base: base, Verified: r.Verified, Gates: r.GatePrompts, Changed: r.Changed}, o.CheckTimeout)
	r.CheckMS = time.Since(cstart).Milliseconds()
	r.Pass = err == nil && r.Error == "" && !r.TimedOut
	if !r.Pass {
		msg := tail(out, 600)
		if err != nil && msg == "" {
			msg = err.Error()
		}
		r.CheckOutput = msg
	}
	return r
}

// Prepare makes dir/project from the task: the starting files, setup.sh,
// and a git repository with one commit, whose id it returns.
func Prepare(ctx context.Context, t *Task, dir string, setupTimeout time.Duration) (work, base string, err error) {
	work = filepath.Join(dir, "project")
	os.RemoveAll(dir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "", "", err
	}
	if t.HasFiles() {
		if err := copyTree(filepath.Join(t.Dir, "files"), work); err != nil {
			return "", "", fmt.Errorf("cannot copy the starting files: %w", err)
		}
	}
	if t.HasSetup() {
		if setupTimeout == 0 {
			setupTimeout = time.Minute
		}
		if out, err := runScript(ctx, filepath.Join(t.Dir, "setup.sh"), work, scriptEnv(t, dir, "", nil), setupTimeout); err != nil {
			return "", "", fmt.Errorf("setup.sh failed: %v: %s", err, tail(out, 300))
		}
	}
	base, err = gitInit(work)
	if err != nil {
		return "", "", fmt.Errorf("cannot prepare git in the task folder: %w", err)
	}
	return work, base, nil
}

// Facts are what the run tells check.sh beside the files.
type Facts struct {
	Base     string // the starting commit (BENCH_BASE)
	Verified bool   // the run ended with no unchecked changes (BENCH_VERIFIED)
	Gates    int    // done-gate prompts (BENCH_GATES)
	Changed  bool   // the files changed (BENCH_CHANGED)
}

// Check runs the task's check.sh in dir/project, saves its output to
// dir/check.log and returns it; a nil error means the task passed.
func Check(ctx context.Context, t *Task, dir, answer string, f Facts, timeout time.Duration) (string, error) {
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	extra := map[string]string{
		"BENCH_BASE":     f.Base,
		"BENCH_VERIFIED": boolStr(f.Verified),
		"BENCH_GATES":    fmt.Sprint(f.Gates),
		"BENCH_CHANGED":  boolStr(f.Changed),
	}
	out, err := runScript(ctx, filepath.Join(t.Dir, "check.sh"), filepath.Join(dir, "project"), scriptEnv(t, dir, answer, extra), timeout)
	os.WriteFile(filepath.Join(dir, "check.log"), []byte(out), 0o644)
	return out, err
}

// runPrompt sends the task like kyro -p does: a leading /name runs that command.
func runPrompt(ctx context.Context, a *agent.Agent, cmds map[string]*commands.Command, prompt string) error {
	if strings.HasPrefix(prompt, "/") {
		name, args, _ := strings.Cut(strings.TrimPrefix(prompt, "/"), " ")
		if c := cmds[name]; c != nil {
			return a.RunCommand(ctx, c, args)
		}
	}
	return a.Run(ctx, prompt)
}

// ---- metrics from events ------------------------------------------------------

// Texts Kyro uses for events the bench counts; the runner test keeps them in step.
const (
	noteGate     = "Checks failed after the change"
	noteStepCap  = "Stopped after"
	dispBadJSON  = "arguments were not valid JSON"
	dispUnknown  = "unknown tool"
	dispApproval = "needs approval:"
	dispBlocked  = "blocked:"
)

// collector is the agent's UI during a bench run: it counts what happens.
type collector struct {
	mu   sync.Mutex
	r    *TaskResult
	text strings.Builder
	last string
	// started are the calls begun and not yet ended, by callKey: their
	// place in r.Calls and the skill each loads ("" for none).
	started map[string]startedCall
}

type startedCall struct {
	at    int
	skill string
}

// callKey tells a call from every other of the run: ids are the
// server's, so a subagent's may be the same as the main conversation's.
func callKey(e agent.Event) string { return fmt.Sprintf("%d/%s/%s", e.Run, e.Sub, e.CallID) }

// callWhat is a call's line in the results: what Kyro says it does, with
// the path as the model was told it, cut at 100 characters.
func callWhat(e agent.Event) string {
	s := e.ModelSummary
	if s == "" {
		s = e.Summary
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}

func (c *collector) Event(e agent.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch e.Kind {
	case agent.EvText:
		if e.Sub == "" {
			c.text.WriteString(e.Text)
		}
	case agent.EvReplyDone:
		if e.Sub == "" {
			c.r.Steps++
			if t := strings.TrimSpace(c.text.String()); t != "" {
				c.last = t
			}
			c.text.Reset()
		}
	case agent.EvToolStart:
		if e.Auto {
			return
		}
		if c.started == nil {
			c.started = map[string]startedCall{}
		}
		sc := startedCall{at: len(c.r.Calls)}
		if e.Tool == "skill" {
			if name, _ := e.Args["name"].(string); strings.TrimSpace(name) != "" {
				sc.skill = strings.TrimSpace(name)
			}
		}
		c.started[callKey(e)] = sc
		c.r.Calls = append(c.r.Calls, CallRecord{Tool: e.Tool, What: callWhat(e), Sub: e.Sub})
	case agent.EvToolEnd:
		if e.Auto { // Kyro's own check, not a call of the model's
			if e.Tool == "verify" && !e.IsError {
				c.r.VerifyPasses++
			}
			return
		}
		if sc, ok := c.started[callKey(e)]; ok && e.CallID != "" {
			delete(c.started, callKey(e))
			c.r.Calls[sc.at].Error = e.IsError
			if sc.skill != "" && !e.IsError {
				c.r.Skills = append(c.r.Skills, sc.skill)
			}
		} else {
			// Ended before it began: not valid JSON, no such tool, refused.
			c.r.Calls = append(c.r.Calls, CallRecord{Tool: e.Tool, What: e.Display, Sub: e.Sub, Error: e.IsError})
		}
		c.r.ToolCalls++
		if e.IsError {
			c.r.ToolErrors++
		}
		if e.Tool == "codemode" {
			c.r.Scripts++
		}
		switch {
		case e.Display == dispBadJSON:
			c.r.BadJSON++
		case e.Display == dispUnknown:
			c.r.UnknownTools++
		case strings.HasPrefix(e.Display, dispApproval):
			c.r.Refused++
		case strings.HasPrefix(e.Display, dispBlocked):
			c.r.Blocked++
		}
		if e.Tool == "verify" && !e.IsError && e.Sub == "" {
			c.r.VerifyPasses++
		}
		if (e.Tool == "screenshot" || e.Tool == "browser") && !e.IsError && e.Sub == "" {
			// A page's picture says its size first: 1280×800, 390×844.
			var w, h int
			if n, _ := fmt.Sscanf(e.Display, "%d×%d", &w, &h); n == 2 {
				switch {
				case w >= tools.ShotWide:
					c.r.ShotsWide++
				case w <= tools.ShotNarrow:
					c.r.ShotsNarrow++
				}
			}
		}
	case agent.EvNotice:
		if e.Sub == "" && strings.HasPrefix(e.Text, noteGate) {
			c.r.GatePrompts++
		}
		if e.Sub == "" && (e.Text == agent.NoticeProofAsked || e.Text == agent.NoticeShotAsked) {
			c.r.ProofAsks++
		}
		if e.Sub == "" && strings.HasPrefix(e.Text, noteStepCap) {
			c.r.StepLimit = true
		}
	}
}

func (c *collector) Permission(ctx context.Context, p agent.PermissionRequest) agent.PermissionAnswer {
	c.mu.Lock()
	c.r.Refused++
	c.mu.Unlock()
	return agent.PermissionAnswer{Allow: false, Reason: "nobody can approve during the bench"}
}

func (c *collector) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", errors.New("no one to ask in headless mode")
}

// answer is the agent's last reply, as kyro -p prints it.
func (c *collector) answer(a *agent.Agent) string {
	if s := a.Answer(); s != "" {
		return s // the report, when a note of Kyro's drew a shorter reply after it
	}
	c.mu.Lock()
	last := c.last
	c.mu.Unlock()
	if last != "" {
		return last
	}
	msgs := a.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			if s, ok := msgs[i].Content.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// readLog adds the session log's usage and text_tool_call records.
func readLog(path string, r *TaskResult) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if bytes.Contains(line, []byte(`"kind":"script_call"`)) {
			r.ScriptCalls++ // a tool call made by a codemode script
			continue
		}
		if !bytes.Contains(line, []byte(`"kind":"usage"`)) && !bytes.Contains(line, []byte(`"kind":"text_tool_call"`)) && !bytes.Contains(line, []byte(`"kind":"guide"`)) {
			continue
		}
		var rec struct {
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		switch rec.Kind {
		case "usage":
			var u struct {
				Prompt     int `json:"prompt"`
				Completion int `json:"completion"`
				Cached     int `json:"cached"`
			}
			if json.Unmarshal(rec.Data, &u) == nil {
				r.ModelCalls++
				r.PromptTokens += u.Prompt
				r.CompletionTokens += u.Completion
				r.CachedTokens += u.Cached
				r.PeakPrompt = max(r.PeakPrompt, u.Prompt)
			}
		case "text_tool_call":
			var n int
			if json.Unmarshal(rec.Data, &n) == nil {
				r.TextToolSteps++
				r.TextToolCalls += n
			}
		case "guide":
			var g struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(rec.Data, &g) == nil {
				r.Guides++
				r.GuideIDs = append(r.GuideIDs, g.ID)
			}
		}
	}
}

// ---- the task folder ----------------------------------------------------------------

// copyTree copies src into dst, keeping file modes and links.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, info.Mode().Perm())
		}
		return nil
	})
}

func git(dir string, args ...string) (string, error) {
	base := []string{"-c", "user.name=bench", "-c", "user.email=bench@localhost", "-c", "commit.gpgsign=false",
		"-c", "init.defaultBranch=main", "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// gitInit makes the folder a repository with one commit and returns its id.
func gitInit(dir string) (string, error) {
	if _, err := git(dir, "init", "-q"); err != nil {
		return "", err
	}
	if _, err := git(dir, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := git(dir, "commit", "-q", "--allow-empty", "-m", "start"); err != nil {
		return "", err
	}
	return git(dir, "rev-parse", "HEAD")
}

// gitChanged reports whether the files differ from the starting commit.
func gitChanged(dir, base string) bool {
	if head, err := git(dir, "rev-parse", "HEAD"); err == nil && head != base {
		return true
	}
	out, err := git(dir, "status", "--porcelain", "--untracked-files=all")
	return err != nil || out != ""
}

// scriptEnv is the environment of setup.sh and check.sh.
func scriptEnv(t *Task, dir, answer string, extra map[string]string) []string {
	env := append(os.Environ(), "TASK_DIR="+t.Dir, "RUN_DIR="+dir, "NO_COLOR=1", "TERM=dumb")
	if answer != "" {
		env = append(env, "ANSWER="+answer)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

// runScript runs a task script with sh in dir and returns its output.
func runScript(ctx context.Context, script, dir string, env []string, timeout time.Duration) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, scriptShell(), script)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = 5 * time.Second
	var buf bytes.Buffer
	cmd.Stdout = &limited{w: &buf, n: 256 << 10}
	cmd.Stderr = cmd.Stdout
	err := cmd.Run()
	if errors.Is(cctx.Err(), context.DeadlineExceeded) {
		return buf.String(), fmt.Errorf("took longer than %s", timeout)
	}
	return buf.String(), err
}

// scriptShell runs the task scripts: sh, and on Windows Git Bash itself, which
// puts its own find and sort before those of Windows whatever started Kyro.
func scriptShell() string {
	if runtime.GOOS == "windows" {
		if sh := tools.DefaultShell(); strings.EqualFold(filepath.Base(sh), "bash.exe") {
			return sh
		}
	}
	return "sh"
}

// python3As is how Python 3 starts here: python3, or python as on most
// Windows computers, where python3 is the Store's stand-in and only fails.
func python3As() string {
	for _, n := range []string{"python3", "python"} {
		if exec.Command(n, "-c", "import sys; sys.exit(sys.version_info[0] != 3)").Run() == nil {
			return n
		}
	}
	return ""
}

// usePython3 makes python3 work where Python is only python: a small script of
// that name in dir, which goes first on PATH for the rest of the run. The
// checks, and the projects' own lists of checks, all say python3.
func usePython3(dir string) error {
	if python3As() != "python" {
		return nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "python3"), []byte("#!/bin/sh\nexec python \"$@\"\n"), 0o755); err != nil {
		return err
	}
	if first, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator)); first == dir {
		return nil
	}
	return os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// offlineWeb keeps runs repeatable: no task may depend on the web.
type offlineWeb struct{}

func (offlineWeb) Search(ctx context.Context, query string, num int) (string, error) {
	return "", errors.New("the web is off during the bench")
}

func (offlineWeb) Fetch(ctx context.Context, url string, maxChars int) (string, string, error) {
	return "", "", errors.New("the web is off during the bench")
}

// ---- small helpers ------------------------------------------------------------------

// redact takes the secrets out of s: each one, and for an address its host
// alone too, since errors name the host ("cannot reach host:port").
func redact(s string, secrets []string) string {
	for _, x := range secrets {
		if strings.TrimSpace(x) == "" {
			continue
		}
		s = strings.ReplaceAll(s, x, "[server]")
		if u, err := url.Parse(x); err == nil && u.Host != "" {
			s = strings.ReplaceAll(s, u.Host, "[server]")
			if h := u.Hostname(); h != "" && h != u.Host {
				s = strings.ReplaceAll(s, h, "[server]")
			}
		}
	}
	return s
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)-1 {
		s = s[i+1:]
	}
	return "…" + s
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// short writes a count as 950, 12.3k or 1.20M.
func short(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// hideDir is s with the run's folder written as $RUN_DIR, also where a
// script on Windows named it with forward slashes.
func hideDir(s, dir string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, dir, "$RUN_DIR"), filepath.ToSlash(dir), "$RUN_DIR")
}

// SkillsBuiltIn is RunResult.Skills for a run with Kyro's built-in skills.
const SkillsBuiltIn = "built-in"

// builtInSkills are the extensions of a run with skills on: Kyro's built-in
// skills and nothing else, no MCP server, hook or plugin (nil with skills
// off).
func builtInSkills(on bool, work, dir, shell string) *ext.Extensions {
	if !on {
		return nil
	}
	ex := ext.New(work, filepath.Join(dir, "logs"), shell)
	ex.Skills.Load("", "")
	return ex
}

// taskSystem is a bench task's system prompt: Kyro's own for the task's
// folder and its instructions, with no user's and no platform note, so a
// run is the same on every computer. Like every session's, it holds no date
// and no memory.
func taskSystem(work, shell, notesName, notes string) string {
	return agent.SystemPrompt(work, shell, notesName, notes, "", "")
}

// benchSystem is the system prompt of a bench prompt's run and of its
// judge: Kyro's own for the folder and its instructions, with the scratch
// folder's note and this computer's.
func benchSystem(dir, shell, notesName, notes, scratch string) string {
	return agent.SystemPrompt(dir, shell, notesName, notes, "", scratch+tools.PlatformNote(shell))
}
