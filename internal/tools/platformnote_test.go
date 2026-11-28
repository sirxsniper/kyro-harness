package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeExits answers each probe with the exit code given for its command
// line, -1 (not there) for any other, and counts the calls.
type fakeExits struct {
	mu    sync.Mutex
	codes map[string]int
	calls []string
}

func (f *fakeExits) exit(ctx context.Context, name string, args ...string) int {
	line := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, line)
	if c, ok := f.codes[line]; ok {
		return c
	}
	return -1
}

const (
	gitBashNote = "The shell is bash (Git Bash): write Windows paths with forward slashes (C:/Users/... or /c/Users/...), never backslashes, and quote them; discard output with /dev/null, never nul."
	ps51Note    = "The shell is Windows PowerShell 5.1: no && or ||; use ; and if ($?) { ... }; variables are $env:NAME."
	ps7Note     = "The shell is PowerShell 7; variables are $env:NAME."
	pythonNote  = "Python is `python` here; `python3` is not installed."
	pyNote      = "Python is `py -3` here."
	bsdNote     = "Command-line tools are BSD, not GNU: sed -i needs a suffix argument (sed -i '' -e ...), stat -f not -c, and there is no find -printf, date -d, grep -P or timeout (use the tool's timeout)."
)

func TestPlatformNoteByOSAndShell(t *testing.T) {
	gitBash := `C:\Program Files\Git\bin\bash.exe`
	for _, c := range []struct {
		name, goos, shell string
		codes             map[string]int
		want              string
	}{
		{"git bash with python3", "windows", gitBash, map[string]int{"python3 -c 0": 0, "python -c 0": 0}, gitBashNote},
		{"git bash, python.org install", "windows", gitBash, map[string]int{"python3 -c 0": 9009, "python -c 0": 0, "py -3 -c 0": 0}, gitBashNote + " " + pythonNote},
		{"git bash found in PATH", "windows", `C:\Tools\Git\usr\bin\BASH.EXE`, map[string]int{"python -c 0": 0}, gitBashNote + " " + pythonNote},
		{"only the launcher", "windows", "powershell", map[string]int{"python3 -c 0": 9009, "python -c 0": 9009, "py -3 -c 0": 0}, ps51Note + " " + pyNote},
		{"powershell 7", "windows", `C:\Program Files\PowerShell\7\pwsh.exe`, map[string]int{"python3 -c 0": 0}, ps7Note},
		{"no python at all", "windows", gitBash, nil, gitBashNote},
		{"bsd sed first", "darwin", "/bin/zsh", map[string]int{"sed --version": 1}, bsdNote},
		{"gnu sed first", "darwin", "/bin/bash", map[string]int{"sed --version": 0}, ""},
		{"no sed", "darwin", "/bin/bash", nil, ""},
		{"linux", "linux", "/bin/bash", map[string]int{"sed --version": 1, "python3 -c 0": 1}, ""},
	} {
		f := &fakeExits{codes: c.codes}
		if got := platformNote(context.Background(), c.goos, c.shell, f.exit); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		if c.goos == "linux" && len(f.calls) > 0 {
			t.Errorf("linux runs no probe: %v", f.calls)
		}
		if strings.ContainsAny(c.want, "\u2014\u2013") {
			t.Errorf("%s: no long dashes", c.name)
		}
	}
}

// The note is found once per shell, so the prompt stays the same all
// session, and a probe that hangs is cut off by the time bound.
func TestPlatformNoteOnceAndBounded(t *testing.T) {
	oldOS, oldExit, oldWait := hostOS, probeExit, probeWait
	shell, hung := filepath.Join(t.TempDir(), "zsh"), `D:\Git\bin\bash.exe`
	defer func() {
		hostOS, probeExit, probeWait = oldOS, oldExit, oldWait
		probesMu.Lock()
		delete(probes, shell)
		delete(probes, hung)
		probesMu.Unlock()
	}()

	hostOS = "darwin"
	f := &fakeExits{codes: map[string]int{"sed --version": 1}}
	probeExit = f.exit
	if a, b := PlatformNote(shell), PlatformNote(shell); a != bsdNote || b != bsdNote || len(f.calls) != 1 {
		t.Fatalf("once per shell: %q %q, %d probes", a, b, len(f.calls))
	}

	// Each Python try waits until the bound ends it, as a hung one would.
	hostOS = "windows"
	probeWait = 0
	probeExit = func(ctx context.Context, name string, args ...string) int {
		<-ctx.Done()
		return -1
	}
	ProbePlatform(hung)
	if got := PlatformNote(hung); got != gitBashNote {
		t.Fatalf("with every try cut off: %q", got)
	}
}

// Paths the model copies into commands use forward slashes.
func TestRelForwardSlashes(t *testing.T) {
	root := t.TempDir()
	if got := Rel(root, filepath.Join(root, "cmd", "main.go")); got != "cmd/main.go" {
		t.Fatalf("inside: %q", got)
	}
	out := filepath.Join(t.TempDir(), "x.go")
	if got := Rel(root, out); got != filepath.ToSlash(out) {
		t.Fatalf("outside: %q", got)
	}
}

// On Windows, Python writes UTF-8 to the pipe; a user's own setting stays.
func TestCommandEnvPythonEncoding(t *testing.T) {
	defer func(old string) { hostOS = old }(hostOS)
	t.Setenv("PYTHONIOENCODING", "")
	os.Unsetenv("PYTHONIOENCODING")
	count := func(e []string) (n int, last string) {
		for _, kv := range e {
			if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "PYTHONIOENCODING") {
				n, last = n+1, v
			}
		}
		return n, last
	}

	hostOS = "linux"
	if n, _ := count(commandEnv(t.TempDir(), nil, "python x.py")); n != 0 {
		t.Fatal("only on Windows")
	}
	hostOS = "windows"
	if n, v := count(commandEnv(t.TempDir(), nil, "python x.py")); n != 1 || v != "utf-8" {
		t.Fatalf("set on Windows: %d %q", n, v)
	}
	t.Setenv("PYTHONIOENCODING", "latin-1")
	if n, v := count(commandEnv(t.TempDir(), nil, "python x.py")); n != 1 || v != "latin-1" {
		t.Fatalf("the user's own value stays: %d %q", n, v)
	}
}

// ProbePlatform starts the probe and returns at once, so the rest of the
// start runs alongside it; PlatformNote then waits for that same probe
// instead of starting another.
func TestProbePlatformRunsInTheBackground(t *testing.T) {
	oldOS, oldExit := hostOS, probeExit
	shell := `E:\Git\bin\bash.exe`
	defer func() {
		hostOS, probeExit = oldOS, oldExit
		probesMu.Lock()
		delete(probes, shell)
		probesMu.Unlock()
	}()
	hostOS = "windows"
	release := make(chan struct{})
	f := &fakeExits{codes: map[string]int{"python3 -c 0": 9009, "python -c 0": 0}}
	probeExit = func(ctx context.Context, name string, args ...string) int {
		<-release
		return f.exit(ctx, name, args...)
	}
	ProbePlatform(shell) // returns while every try is held
	got := make(chan string, 1)
	go func() { got <- PlatformNote(shell) }()
	select {
	case n := <-got:
		t.Fatalf("the note came before the probe ended: %q", n)
	default:
	}
	close(release)
	if n := <-got; n != gitBashNote+" "+pythonNote {
		t.Fatalf("note: %q", n)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 3 {
		t.Fatalf("one probe, three tries: %v", f.calls)
	}
}
