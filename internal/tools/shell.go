package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
)

type RunShell struct {
	// Sandboxed says the commands run in the sandbox (Env.Sandbox), and
	// MayAsk that the user can be asked to let one run outside it.
	Sandboxed, MayAsk bool
}

func (RunShell) Name() string { return "run_shell_command" }
func (t RunShell) Description() string {
	d := "Run a shell command in the project (exit code, stdout, stderr). $KYRO_TMP is Kyro's scratch folder, already set for every command and the programs it starts: put throwaway files there and never set it yourself (a bare mktemp writes to /tmp). is_background (not &) for servers and long runs. No keyboard: a command that waits for a password or a yes fails at once (a new ssh host needs -o StrictHostKeyChecking=accept-new)."
	if t.Sandboxed {
		d += " A sandbox lets commands write only to the project, $KYRO_TMP, the system's temp folder and the build caches."
	}
	return d
}
func (t RunShell) Schema() map[string]any {
	props := map[string]any{
		"command":       map[string]any{"type": "string"},
		"directory":     prop("string", "Relative to the project root."),
		"is_background": map[string]any{"type": "boolean"},
		"timeout":       prop("integer", "Seconds (default 120, at most 600)."),
	}
	if t.Sandboxed && t.MayAsk {
		props["outside_sandbox"] = prop("boolean", "Run it without the sandbox. Asks the user every time: only for a command the sandbox stopped that has to write there.")
	}
	return schema([]string{"command"}, props)
}

// sandboxNote is a line for a failed command the sandbox stopped, "" for
// one it did not: what it stopped and what to do instead. offer says the
// command can ask to run outside.
func sandboxNote(env *Env, output, dir string, offer bool) string {
	said := env.Sandbox.Denied(TerminalText(output), dir)
	if said == "" {
		return ""
	}
	if offer && env.AskOutside != nil && env.AskOutside() {
		said += " Write inside the project or $KYRO_TMP. If it has to write there, run it again with outside_sandbox: true, which asks the user."
	} else {
		said += " Do not try it another way: write inside the project or $KYRO_TMP, or say what has to be written there. The user can add a folder in /settings, Sandbox."
	}
	return env.Secrets.Scrub(said) + "\n"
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
		// PowerShell 7 takes && and || as bash does; Windows PowerShell 5.1
		// does not.
		if p, err := exec.LookPath("pwsh"); err == nil {
			return p
		}
		return "powershell"
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}
	return "/bin/sh"
}

// IsPowerShell reports whether shell is PowerShell (Windows PowerShell or
// 7), which reads a command as PowerShell's.
func IsPowerShell(shell string) bool { return powerShell(shell) }

// powerShell reports whether shell is PowerShell (Windows PowerShell or 7).
func powerShell(shell string) bool {
	base := strings.ToLower(filepath.Base(shell))
	return strings.Contains(base, "powershell") || strings.Contains(base, "pwsh")
}

func shellCmd(ctx context.Context, shell, command string) *exec.Cmd {
	if powerShell(shell) {
		return exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", command)
	}
	if windowsBash(shell) {
		command = nulRedirects(command)
	}
	return exec.CommandContext(ctx, shell, "-c", command)
}

func (t RunShell) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostShell(ctx, env, h, args)
	}
	command := strings.TrimSpace(str(args, "command"))
	if command == "" {
		return notRun("command is required")
	}
	if calls, rest, refuse := shellJobs(command); refuse != "" {
		return notRun("%s", refuse)
	} else if len(calls) > 0 {
		return runShellJobs(ctx, env, t, args, calls, rest)
	}
	dir := env.Root
	if d := str(args, "directory"); d != "" {
		dir = Resolve(env.Root, d)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return notRun("directory %s does not exist", d)
		}
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	box := env.Sandbox
	if boolean(args, "outside_sandbox") { // the user said yes to it: see permission.Checker.Tool
		box = nil
	}
	if !boolean(args, "is_background") {
		if msg := sleepWait(env, command); msg != "" {
			return notRun("%s", msg)
		}
	}
	refuse, held := portRefusal(env, command)
	if refuse != "" {
		return notRun("%s", refuse)
	}
	if boolean(args, "is_background") {
		if strings.HasSuffix(command, "&") {
			command = strings.TrimSpace(strings.TrimSuffix(command, "&"))
		}
		r := startJob(env, shell, dir, command, box)
		if held != "" && (r.IsError || strings.Contains(r.Content, "(already ") && !strings.Contains(r.Content, "(already exited 0)")) {
			r.Content += "\n" + strings.TrimSpace(held)
		}
		if note := servedFromProject(env, dir, command); note != "" && !r.IsError {
			r.Content += "\n" + note
		}
		return r
	}

	var before string
	if env.Tree != nil {
		before = env.Tree()
	}
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(dir, env.Root)
	}
	timeout := 2 * time.Minute
	if t := num(args, "timeout", 0); t > 0 {
		timeout = min(time.Duration(t)*time.Second, 10*time.Minute)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// The command has a context of its own that follows cctx (a timeout,
	// Esc), except when this process is stopping at another Kyro Code's
	// request: then the command is let go of and runs on (LeaveRunning).
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	cmd := shellCmd(runCtx, shell, command)
	cmd.Dir = dir
	cmd.Env = commandEnv(ScratchDir(env), env.Secrets, command, append(env.portVar(), "CI=1")...)
	cmd.Stdin = nil
	setProcGroup(cmd)
	box.Wrap(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &capped{w: &stdout, max: 4 << 20}
	cmd.Stderr = &capped{w: &stderr, max: 4 << 20}
	var feed *lineFeed
	if env.Progress != nil {
		// The screen shows the latest lines while the command runs.
		feed = newLineFeed(env.Progress, env.Secrets.Scrub, realClock{})
		cmd.Stdout = io.MultiWriter(cmd.Stdout, feed.stream())
		cmd.Stderr = io.MultiWriter(cmd.Stderr, feed.stream())
	}
	var raw *rawFeed
	if env.Output != nil {
		// A program that shows the whole output gets all of it as it comes.
		raw = newRawFeed(env.Output, env.Secrets.Scrub)
		cmd.Stdout = io.MultiWriter(cmd.Stdout, raw.stream())
		cmd.Stderr = io.MultiWriter(cmd.Stderr, raw.stream())
	}
	start := time.Now()
	g, err := startGroup(cmd)
	if err != nil {
		return notRun("cannot run the command: %v", err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	select {
	case err = <-waited:
	case <-cctx.Done():
		if Leaving() {
			g.release()
			return leftRunning(cmd.Process.Pid, time.Since(start))
		}
		runCancel()
		err = <-waited
	}
	took := time.Since(start)
	feed.flush()
	raw.flush()

	code := 0
	timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)
	if errors.Is(err, exec.ErrWaitDelay) {
		// It ended well, but a program it left running holds its output
		// open: that program is taken in below.
		err = nil
	}
	left := ""
	if timedOut || ctx.Err() != nil {
		g.kill() // what it started goes with it
		g.release()
	} else {
		left = adoptLeft(env, g, command)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if !timedOut && ctx.Err() == nil {
			r := notRun("cannot run the command: %v", err)
			r.Ran = true // it started; how it ended is not known
			return r
		} else {
			code = -1
		}
	}
	var nulGone []string
	if nulBefore != nil {
		nulGone = removeNewNulFiles(env.Root, nulBefore, dir, env.Root)
	}
	changed := ""
	if env.Tree != nil && before != "" {
		if after := env.Tree(); after != before {
			changed = markShellChanges(env, before, after, command)
		}
	}

	note := ""
	if box != nil {
		said := stderr.String()
		if code != 0 { // else only what it reported as an error
			said = stdout.String() + "\n" + said
		}
		note = sandboxNote(env, said, dir, true)
	}
	if code != 0 {
		note += held
	}
	if left != "" {
		left += servedFromProject(env, dir, command)
	}
	note += verifyRunsNote(env, command, code)
	r := commandResult(ctx, env, command, code, stdout.String(), stderr.String(), took, timeout, timedOut, nulNote(nulGone)+note+changed+left)
	if changed != "" && readOnlyRole(env) {
		// It changes nothing in the project: a command that did failed.
		r.IsError, r.Display = true, r.Display+" · changed project files"
	}
	return r
}

// portVar gives a command the agent's free port as $KYRO_PORT.
func (env *Env) portVar() []string {
	if env.Port == 0 {
		return nil
	}
	return []string{"KYRO_PORT=" + strconv.Itoa(env.Port)}
}

// markShellChanges records the files a command changed, each by its name
// and what was done to it, from the change since the tree before it ran
// (before; after is the tree now): a page a generator wrote needs its
// pictures as one written with write_file does. Where the change cannot be
// read, it is recorded with no name. Files put back as the work was last
// proven are no change (BackToProof). What it gives is for the command's
// result: what to do about files changed where nothing should change.
func markShellChanges(env *Env, before, after, command string) string {
	if readOnlyRole(env) {
		return strayNote(env, before)
	}
	if env.State.BackToProof(after) {
		return ""
	}
	if read := ChangesOf(env); read != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		patch, err := read(ctx, before)
		cancel()
		if err == nil {
			markDiff(env, patch, nil, time.Time{}, "run_shell_command `"+firstLine(command, 80)+"`", command)
			return phaseChangeNote(env, patch, command)
		}
	}
	env.State.MarkChanged("")
	return ""
}

// strayNote is what a reviewer or a critic is told of a command of its own
// that changed project files (since the tree before): it changes nothing
// in the project. The files are noted for its report.
func strayNote(env *Env, before string) string {
	read := ChangesOf(env)
	if read == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	patch, err := read(ctx, before)
	cancel()
	if err != nil {
		return ""
	}
	files := changedNames(patch, nil) // a check script or a plan too: it changes none
	if len(files) == 0 {
		return ""
	}
	env.State.NoteStrays(files)
	return fmt.Sprintf("[Kyro] This command changed project files: %s. The %s changes nothing in the project: put them back as they were (delete what it made), and try things on a copy under $KYRO_TMP, with any server started there. Kyro tells the main agent of these files with your report.\n", strings.Join(files, ", "), env.Sub)
}

// phaseChangeNote is what the main agent is told of a command that changed
// project files (patch) while the workflow is in a phase that changes
// none: the critique and the review, where any change is out of place, and
// the final checks, where one that is not put back before done stops the
// workflow (the project's data the command changed at work aside,
// commandData). "" for none.
func phaseChangeNote(env *Env, patch, command string) string {
	_, wf := env.State.Snapshot()
	if env.Sub != "" || wf == nil {
		return ""
	}
	var skip map[string]bool
	switch wf.Phase {
	case "critique", "review":
	case "final_checks":
		var rels []string
		for _, f := range patchFiles(patch) {
			rels = append(rels, f.path)
		}
		skip = commandData(env, rels, command)
	default:
		return ""
	}
	files := changedNames(patch, func(rel string) bool {
		return !skip[rel] && !notWork(env.Root, filepath.Join(env.Root, filepath.FromSlash(rel)), rel)
	})
	if len(files) == 0 {
		return ""
	}
	if wf.Phase == "final_checks" {
		return fmt.Sprintf("[Kyro] This command changed project files: %s. The final checks only verify: put them back as they were before you advance to done (delete what it made), or the workflow stops as checks failed. Seed a state to picture in a copy under $KYRO_TMP.\n", strings.Join(files, ", "))
	}
	return fmt.Sprintf("[Kyro] This command changed project files: %s. The %s phase changes no project files: put them back as they were, and try things on a copy under $KYRO_TMP.\n", strings.Join(files, ", "), phaseTitle(wf.Phase))
}

// changedNames are the files a patch changes (those keep keeps, by path
// relative to the project; nil keeps all), each with what was done to it
// when it was made or deleted.
func changedNames(patch string, keep func(rel string) bool) []string {
	var out []string
	for _, f := range patchFiles(patch) {
		if keep != nil && !keep(f.path) {
			continue
		}
		name := f.path
		switch {
		case f.delta.Made:
			name += " (made)"
		case f.gone:
			name += " (deleted)"
		}
		out = append(out, name)
	}
	return out
}

// ChangesOf is how the change since a snapshot is read for MarkDiff:
// Changes, else Diff, else nil where there are no snapshots.
func ChangesOf(env *Env) func(ctx context.Context, from string) (string, error) {
	if env.Changes != nil {
		return env.Changes
	}
	return env.Diff
}

// leftRunning is run_shell_command's answer for a command let go of while
// it ran, as Kyro Code stopped at another Kyro Code's request.
func leftRunning(pid int, took time.Duration) Result {
	return Result{
		Content: fmt.Sprintf("exit_code: -1\n%s after %s and left this command running: PID %d. Its output from here on is not read.", appStopWords(), Took(took), pid),
		Display: fmt.Sprintf("left running · PID %d", pid),
		IsError: true,
		Exit:    -1,
		Ran:     true,
	}
}

// notRun is run_shell_command's answer for a command that did not run (it
// was refused, or could not start): an error, with exit -1 and Ran false.
func notRun(format string, a ...any) Result {
	r := errResult(format, a...)
	r.Exit = -1
	return r
}

// commandResult is run_shell_command's answer for a command that ran:
// its exit code and output, cut where long, and what to do next. extra
// goes after the output.
func commandResult(ctx context.Context, env *Env, command string, code int, stdout, stderr string, took, timeout time.Duration, timedOut bool, extra string) Result {
	outText, errText := env.Secrets.Scrub(TerminalText(stdout)), env.Secrets.Scrub(TerminalText(stderr))
	so, sCut := Cap(outText, 20000)
	se, eCut := Cap(errText, 10000)
	var out strings.Builder
	fmt.Fprintf(&out, "exit_code: %d\n", code)
	if strings.TrimSpace(so) != "" {
		fmt.Fprintf(&out, "stdout:\n%s\n", strings.TrimRight(so, "\n"))
	}
	if strings.TrimSpace(se) != "" {
		fmt.Fprintf(&out, "stderr:\n%s\n", strings.TrimRight(se, "\n"))
	}
	if sCut || eCut {
		f := SaveOutput(env, outText+"\n--- stderr ---\n"+errText)
		fmt.Fprintf(&out, "[output was long; the full text is in %s]\n", f)
	}
	out.WriteString(extra)
	keep := "use is_background"
	if h := env.host(); h != nil {
		keep = "start it on " + h.Target + " with nohup and & in the command (is_background does not work in host mode)"
	}
	switch {
	case ctx.Err() != nil:
		out.WriteString("The command was stopped because you were interrupted.\n")
	case timedOut:
		if timeout < 10*time.Minute {
			fmt.Fprintf(&out, "The command timed out after %s. If it needs longer, run it again with a longer timeout (at most 600); if it is meant to keep running, %s.\n", timeout, keep)
		} else {
			fmt.Fprintf(&out, "The command timed out after %s. If it is meant to keep running, %s.\n", timeout, keep)
		}
	case code != 0:
		out.WriteString("The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n")
	}
	if gone := env.Secrets.Missing(command); len(gone) > 0 {
		fmt.Fprintf(&out, "%s is not held any more: Kyro forgets the passwords and keys typed into the chat when a session closes. Ask the user to give it again.\n", strings.Join(gone, ", "))
	}
	// The screen already shows the command; the result line adds only the outcome.
	disp := fmt.Sprintf("exit %d · %s", code, Took(took))
	exit := code
	switch {
	case ctx.Err() != nil:
		disp, exit = "stopped · "+Took(took), -1
	case timedOut:
		disp, exit = "timed out · "+Took(timeout), -1
	}
	return Result{Content: out.String(), Display: disp, IsError: code != 0, Exit: exit, Ran: true}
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

// lineFeed passes each finished line of a command's output to show while
// it runs: as a terminal would leave it, with kept passwords hidden, and at
// most ten a second. A line that comes too soon after the last one shown
// waits until the tenth of a second is up, and only the latest waiting line
// is shown then, so a command that prints two lines and goes quiet shows
// the second. When the command ends, the line still waiting is shown, and
// nothing comes after it.
type lineFeed struct {
	mu      sync.Mutex
	show    func(string)
	scrub   func(string) string
	clock   feedClock
	last    time.Time // when a line was last shown
	pending string    // the latest line the limit held back ("" for none)
	timer   feedTimer // set to show pending; nil when none is
	done    bool      // the command ended: no line is shown after it
	streams []*lineStream
}

// feedClock tells the time and runs a function later: the real clock, or a
// test's own.
type feedClock interface {
	Now() time.Time
	AfterFunc(d time.Duration, fn func()) feedTimer
}

type feedTimer interface{ Stop() bool }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) AfterFunc(d time.Duration, fn func()) feedTimer {
	return time.AfterFunc(d, fn)
}

// feedEvery is the shortest time between two lines shown.
const feedEvery = 100 * time.Millisecond

// feedLineMax is how much of one line is kept: a screen row shows far less.
const (
	feedLineMax  = 16 << 10
	feedShownMax = 400
)

func newLineFeed(show func(string), scrub func(string) string, clock feedClock) *lineFeed {
	return &lineFeed{show: show, scrub: scrub, clock: clock}
}

// stream is a writer for one of the command's outputs: stdout and stderr
// each keep their own unfinished line.
func (f *lineFeed) stream() io.Writer {
	s := &lineStream{f: f}
	f.mu.Lock()
	f.streams = append(f.streams, s)
	f.mu.Unlock()
	return s
}

type lineStream struct {
	f   *lineFeed
	buf []byte
}

func (s *lineStream) Write(p []byte) (int, error) {
	n := len(p)
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		part := p
		if i >= 0 {
			part = p[:i]
		}
		if room := feedLineMax - len(s.buf); room > 0 {
			s.buf = append(s.buf, part[:min(len(part), room)]...)
		}
		if i < 0 {
			break
		}
		s.f.lineLocked(string(s.buf))
		s.buf = s.buf[:0]
		p = p[i+1:]
	}
	return n, nil
}

// lineLocked takes one finished line; the caller holds f.mu.
func (f *lineFeed) lineLocked(raw string) {
	if f.done {
		return
	}
	l := strings.TrimRight(TerminalText(raw), " \t\r")
	if f.scrub != nil {
		l = f.scrub(l)
	}
	if strings.TrimSpace(l) == "" {
		return
	}
	if len(l) > feedShownMax {
		l = cutBytes(l, feedShownMax) + "…"
	}
	t := f.clock.Now()
	if f.last.IsZero() || t.Sub(f.last) >= feedEvery {
		f.showLocked(l, t)
		return
	}
	f.pending = l
	if f.timer == nil {
		f.timer = f.clock.AfterFunc(feedEvery-t.Sub(f.last), f.due)
	}
}

// showLocked shows a line now; the caller holds f.mu.
func (f *lineFeed) showLocked(l string, t time.Time) {
	f.last, f.pending = t, ""
	f.show(l)
}

// due shows the line held back, once the limit lets it.
func (f *lineFeed) due() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timer = nil
	if f.done || f.pending == "" {
		return
	}
	t := f.clock.Now()
	if wait := feedEvery - t.Sub(f.last); wait > 0 {
		// A line was shown while this waited for the lock.
		f.timer = f.clock.AfterFunc(wait, f.due)
		return
	}
	f.showLocked(f.pending, t)
}

// flush takes the lines left unfinished when the command ended, and shows
// the last line if the limit held it back. No line is shown after it. A nil
// feed does nothing.
func (f *lineFeed) flush() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.streams {
		if len(s.buf) > 0 {
			f.lineLocked(string(s.buf))
			s.buf = nil
		}
	}
	f.done = true
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.pending != "" {
		f.showLocked(f.pending, f.clock.Now())
	}
}

// SaveOutput keeps a long output whole in the scratch folder and returns
// its path, so a cut result can say where the rest is.
func SaveOutput(env *Env, s string) string {
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	f := filepath.Join(dir, fmt.Sprintf("output-%d.txt", fileStamp()))
	os.WriteFile(f, []byte(s), 0o600)
	return f
}

var lastFileStamp atomic.Int64

// fileStamp is the time in nanoseconds, never the same twice in this process:
// files named by it do not clash when tools run side by side, even where
// the clock moves in coarse steps.
func fileStamp() int64 {
	for {
		last, now := lastFileStamp.Load(), time.Now().UnixNano()
		if now <= last {
			now = last + 1
		}
		if lastFileStamp.CompareAndSwap(last, now) {
			return now
		}
	}
}

func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	if len(s) > n {
		s = cutBytes(s, n) + "…"
	}
	return s
}

// ---- background jobs ----------------------------------------------------------

func startJob(env *Env, shell, dir, command string, box *sandbox.Box) Result {
	b := env.bg()
	explain := func(output string) string { return sandboxNote(env, output, dir, true) }
	if box == nil {
		explain = nil
	}
	it, err := b.StartJob(JobStart{Sandbox: box, Explain: explain, Shell: shell, Dir: dir, Root: env.Root, Command: command, Tmp: env.TmpDir, Owner: env.Sub, OwnerID: env.Owner, Secrets: env.Secrets, Env: env.portVar()})
	if err != nil {
		return notRun("%v", err)
	}
	// Give servers a moment to print their first lines.
	got, ended, _ := b.Wait(context.Background(), it.ID, 1500*time.Millisecond)
	listens := ""
	if !ended {
		b.LearnPorts()
		got, _ = b.Get(it.ID)
		if p := env.reservedOf(got.Ports); p != 0 {
			b.Stop(it.ID, "Kyro")
			b.Wait(context.Background(), it.ID, 5*time.Second)
			b.MarkSeen(it.ID)
			r := notRun("Kyro stopped background job %d: it listens on port %d, which is reserved in Kyro's settings (reserved_ports). Use another port%s.", it.ID, p, env.portHint())
			r.Ran = true
			return r
		}
		if len(got.Ports) > 0 {
			listens = " It listens on " + portWords(got.Ports) + "."
		}
	}
	b2, _ := os.ReadFile(it.Log)
	head, _ := Cap(string(b2), 3000)
	state := "running"
	if ended {
		state = "already " + got.State
		b.MarkSeen(it.ID) // the model gets its whole outcome here
	}
	how := "Check it with the jobs tool (output, wait, stop); you will be told when it ends."
	if env.Sub != "" {
		how = "Check it with the jobs tool (output, wait, stop); Kyro stops it when you end."
	}
	content := fmt.Sprintf("Started background job %d (%s), pid %d.%s\nOutput goes to %s. %s\nFirst output:\n%s", it.ID, state, it.PID, listens, it.Log, how, strings.TrimSpace(head))
	// Its end is the jobs tool's to tell: no exit code here.
	return Result{Content: content, Display: fmt.Sprintf("background job %d · %s", it.ID, state), Exit: -1, Ran: true}
}

// ScratchDir is Kyro's own temporary folder for this project, given to every
// command as $KYRO_TMP: throwaway copies and experiments go there instead of
// the system temp folder, where nothing would clear them.
func ScratchDir(env *Env) string {
	d := ScratchPath(env.TmpDir)
	os.MkdirAll(d, 0o700)
	return d
}

// ScratchPath is where ScratchDir is for Kyro's temporary folder tmpDir.
func ScratchPath(tmpDir string) string {
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	return filepath.Join(tmpDir, "scratch")
}

// TerminalText is output as a terminal would leave it: Windows line ends
// (\r\n) as plain ones, and a line rewritten in place with \r (a progress
// bar) as its last state. A stray \r would send the cursor back to the
// start of the line, and the rest of the screen line would be wiped.
func TerminalText(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if !strings.Contains(l, "\r") {
			continue
		}
		parts := strings.Split(l, "\r")
		last := ""
		for _, p := range parts {
			if p != "" {
				last = p
			}
		}
		lines[i] = last
	}
	return strings.Join(lines, "\n")
}

// reSleepFirst finds a command that starts by sleeping: "sleep 30",
// "sleep 1m && cat log", "sleep 20; curl ...".
var reSleepFirst = regexp.MustCompile(`^\s*sleep\s+(\d+(?:\.\d+)?)([smh]?)\s*($|&&|;)`)

// sleepWait refuses a fixed sleep of 5 seconds or more while background
// work runs: it waits its whole length even when the job ends at once, and
// jobs wait returns the moment the job ends or is ready.
func sleepWait(env *Env, command string) string {
	m := reSleepFirst.FindStringSubmatch(command)
	if m == nil {
		return ""
	}
	secs, _ := strconv.ParseFloat(m[1], 64)
	switch m[2] {
	case "m":
		secs *= 60
	case "h":
		secs *= 3600
	}
	if secs < 5 {
		return ""
	}
	var running []string
	for _, it := range env.bg().List() {
		if it.Running {
			running = append(running, fmt.Sprintf("%d", it.ID))
		}
	}
	if len(running) == 0 {
		return ""
	}
	return fmt.Sprintf("Not run: a fixed sleep waits its whole length even when the job ends at once. Use the jobs tool (action wait, id %s) instead: it returns the moment the job ends, or as soon as it is ready with until (text in its output) or url (a local address that answers).", strings.Join(running, " or "))
}

// appStopWords says how the app was stopped: Kyro Code by kyro stop or kyro
// --kill, Kyro Desktop by its window.
func appStopWords() string {
	if product.Terminal() {
		return "Kyro Code was asked to stop (kyro stop or kyro --kill)"
	}
	return product.Name() + " was asked to stop"
}
