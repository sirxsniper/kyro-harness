package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type RunShell struct{}

func (RunShell) Name() string { return "run_shell_command" }
func (RunShell) Description() string {
	return "Run a shell command in the project; returns exit code, stdout and stderr. 2-minute limit: use is_background (not &) for servers and other long runs."
}
func (RunShell) Schema() map[string]any {
	return schema([]string{"command"}, map[string]any{
		"command":       prop("string", "The command to run."),
		"description":   prop("string", "A few words on what it does."),
		"directory":     prop("string", "Folder relative to the project (default: its root)."),
		"is_background": prop("boolean", "Return at once and leave it running."),
	})
}

// DefaultShell picks the shell to run commands with.
func DefaultShell() string {
	if runtime.GOOS == "windows" {
		// Git Bash, never System32's bash.exe: that one starts WSL, with
		// other paths, or fails when WSL is not installed.
		for _, p := range []string{os.Getenv("ProgramFiles") + `\Git\bin\bash.exe`, os.Getenv("ProgramW6432") + `\Git\bin\bash.exe`} {
			if _, err := os.Stat(p); err == nil && !strings.HasPrefix(p, `\`) {
				return p
			}
		}
		if p, err := exec.LookPath("bash"); err == nil && !strings.Contains(strings.ToLower(p), `\system32\`) {
			return p
		}
		return "powershell"
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}
	return "/bin/sh"
}

func shellCmd(ctx context.Context, shell, command string) *exec.Cmd {
	if strings.Contains(strings.ToLower(filepath.Base(shell)), "powershell") || strings.Contains(strings.ToLower(filepath.Base(shell)), "pwsh") {
		return exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", command)
	}
	return exec.CommandContext(ctx, shell, "-c", command)
}

func (RunShell) Run(ctx context.Context, env *Env, args map[string]any) Result {
	command := strings.TrimSpace(str(args, "command"))
	if command == "" {
		return errResult("command is required")
	}
	dir := env.Root
	if d := str(args, "directory"); d != "" {
		dir = Resolve(env.Root, d)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return errResult("directory %s does not exist", d)
		}
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	if boolean(args, "is_background") {
		if strings.HasSuffix(command, "&") {
			command = strings.TrimSpace(strings.TrimSuffix(command, "&"))
		}
		return startJob(env, shell, dir, command)
	}

	var before string
	if env.Tree != nil {
		before = env.Tree()
	}
	timeout := 2 * time.Minute
	if t := num(args, "timeout", 0); t > 0 {
		timeout = min(time.Duration(t)*time.Second, 10*time.Minute)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := shellCmd(cctx, shell, command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "KYRO=1", "GIT_PAGER=cat", "PAGER=cat", "NO_COLOR=1", "TERM=dumb", "CI=1")
	cmd.Stdin = nil
	setProcGroup(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &capped{w: &stdout, max: 4 << 20}
	cmd.Stderr = &capped{w: &stderr, max: 4 << 20}
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start)

	code := 0
	timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if !timedOut && ctx.Err() == nil {
			return errResult("cannot run the command: %v", err)
		} else {
			code = -1
		}
	}
	if env.Tree != nil && before != "" {
		if after := env.Tree(); after != before {
			env.State.MarkChanged("")
		}
	}

	so, sCut := Cap(stdout.String(), 20000)
	se, eCut := Cap(stderr.String(), 10000)
	var out strings.Builder
	fmt.Fprintf(&out, "exit_code: %d\n", code)
	if strings.TrimSpace(so) != "" {
		fmt.Fprintf(&out, "stdout:\n%s\n", strings.TrimRight(so, "\n"))
	}
	if strings.TrimSpace(se) != "" {
		fmt.Fprintf(&out, "stderr:\n%s\n", strings.TrimRight(se, "\n"))
	}
	if sCut || eCut {
		f := saveOutput(env, stdout.String()+"\n--- stderr ---\n"+stderr.String())
		fmt.Fprintf(&out, "[output was long; the full text is in %s]\n", f)
	}
	switch {
	case ctx.Err() != nil:
		out.WriteString("The command was stopped because you were interrupted.\n")
	case timedOut:
		fmt.Fprintf(&out, "The command timed out after %s. If it is meant to keep running, use is_background.\n", timeout)
	case code != 0:
		out.WriteString("The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n")
	}
	// The screen already shows the command; the result line adds only the outcome.
	disp := fmt.Sprintf("exit %d · %s", code, took.Round(100*time.Millisecond))
	return Result{Content: out.String(), Display: disp, IsError: code != 0}
}

// capped stops buffering past max bytes but keeps draining.
type capped struct {
	w   *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.w.Len(); room > 0 {
		if len(p) > room {
			c.w.Write(p[:room])
		} else {
			c.w.Write(p)
		}
	}
	return len(p), nil
}

func saveOutput(env *Env, s string) string {
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	f := filepath.Join(dir, fmt.Sprintf("output-%d.txt", time.Now().UnixNano()))
	os.WriteFile(f, []byte(s), 0o600)
	return f
}

func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

// ---- background jobs ----------------------------------------------------------

// Job is a background command.
type Job struct {
	ID      int
	Command string
	Log     string
	Started time.Time
	cmd     *exec.Cmd
	done    chan struct{}
	Exit    int
}

var (
	jobsMu sync.Mutex
	jobs   = map[int]*Job{}
	nextID = 1
)

func startJob(env *Env, shell, dir, command string) Result {
	tmp := env.TmpDir
	if tmp == "" {
		tmp = os.TempDir()
	}
	os.MkdirAll(tmp, 0o700)
	jobsMu.Lock()
	id := nextID
	nextID++
	jobsMu.Unlock()
	logPath := filepath.Join(tmp, fmt.Sprintf("job-%d-%d.log", id, time.Now().Unix()))
	lf, err := os.Create(logPath)
	if err != nil {
		return errResult("cannot create the job log: %v", err)
	}
	cmd := shellCmd(context.Background(), shell, command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "KYRO=1", "NO_COLOR=1", "TERM=dumb")
	cmd.Stdout, cmd.Stderr = lf, lf
	setProcGroup(cmd)
	if err := cmd.Start(); err != nil {
		lf.Close()
		return errResult("cannot start the job: %v", err)
	}
	j := &Job{ID: id, Command: command, Log: logPath, Started: time.Now(), cmd: cmd, done: make(chan struct{})}
	jobsMu.Lock()
	jobs[id] = j
	jobsMu.Unlock()
	go func() {
		cmd.Wait()
		lf.Close()
		if cmd.ProcessState != nil {
			j.Exit = cmd.ProcessState.ExitCode()
		}
		close(j.done)
	}()
	// Give servers a moment to print their first lines.
	select {
	case <-j.done:
	case <-time.After(1500 * time.Millisecond):
	}
	b, _ := os.ReadFile(logPath)
	head, _ := Cap(string(b), 3000)
	state := "running"
	select {
	case <-j.done:
		state = fmt.Sprintf("already exited with code %d", j.Exit)
	default:
	}
	content := fmt.Sprintf("Started background job %d (%s), pid %d.\nOutput goes to %s; read it with read_file.\nFirst output:\n%s", id, state, cmd.Process.Pid, logPath, strings.TrimSpace(head))
	return Result{Content: content, Display: fmt.Sprintf("background job %d · %s", id, state)}
}

// Jobs lists background jobs.
func Jobs() []*Job {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	var out []*Job
	for i := 1; i < nextID; i++ {
		if j, ok := jobs[i]; ok {
			out = append(out, j)
		}
	}
	return out
}

// Running reports whether a job is still running.
func (j *Job) Running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

// StopAllJobs stops every background job (called when Kyro exits).
func StopAllJobs() {
	for _, j := range Jobs() {
		if j.Running() {
			killGroup(j.cmd)
		}
	}
}
