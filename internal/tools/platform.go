package tools

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// hostOS is the system Kyro runs on: this one, or another in tests.
var hostOS = runtime.GOOS

// probeWait bounds how long finding out about this computer may take.
var probeWait = 2 * time.Second

// probeExit runs a short command and gives its exit code, or -1 when it
// could not start or did not end in time.
var probeExit = func(ctx context.Context, name string, args ...string) int {
	err := exec.CommandContext(ctx, name, args...).Run()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		return ee.ExitCode()
	}
	return -1
}

type platformProbe struct {
	done chan struct{}
	note string
}

var (
	probesMu sync.Mutex
	probes   = map[string]*platformProbe{}
)

// ProbePlatform starts finding out what PlatformNote says for shell, in the
// background, so the answer is ready when the prompt is built. Calling it
// again does nothing.
func ProbePlatform(shell string) { startProbe(shell) }

func startProbe(shell string) *platformProbe {
	probesMu.Lock()
	defer probesMu.Unlock()
	if p, ok := probes[shell]; ok {
		return p
	}
	p := &platformProbe{done: make(chan struct{})}
	probes[shell] = p
	go func() {
		defer close(p.done)
		ctx, cancel := context.WithTimeout(context.Background(), probeWait)
		defer cancel()
		p.note = platformNote(ctx, hostOS, shell, probeExit)
	}()
	return p
}

// PlatformNote is what the system prompt says about this computer's own
// ways with the given shell: which shell it is and how it takes paths, how
// Python is started, and whether the command-line tools are BSD ones. It is
// found once per shell, so the prompt stays the same all session, and is ""
// when there is nothing to say (Linux).
func PlatformNote(shell string) string {
	p := startProbe(shell)
	<-p.done
	return p.note
}

func platformNote(ctx context.Context, goos, shell string, exit func(context.Context, string, ...string) int) string {
	var notes []string
	switch goos {
	case "windows":
		base := strings.ToLower(shell[strings.LastIndexAny(shell, `\/`)+1:])
		switch {
		case base == "bash.exe" || base == "bash":
			notes = append(notes, "The shell is bash (Git Bash): write Windows paths with forward slashes (C:/Users/... or /c/Users/...), never backslashes, and quote them; discard output with /dev/null, never nul.")
		case strings.HasPrefix(base, "pwsh"):
			notes = append(notes, "The shell is PowerShell 7; variables are $env:NAME.")
		case strings.HasPrefix(base, "powershell"):
			notes = append(notes, "The shell is Windows PowerShell 5.1: no && or ||; use ; and if ($?) { ... }; variables are $env:NAME.")
		}
		if n := windowsPython(ctx, exit); n != "" {
			notes = append(notes, n)
		}
	case "darwin":
		// GNU sed answers --version; the BSD one macOS puts first in PATH
		// refuses it.
		if exit(ctx, "sed", "--version") > 0 {
			notes = append(notes, "Command-line tools are BSD, not GNU: sed -i needs a suffix argument (sed -i '' -e ...), stat -f not -c, and there is no find -printf, date -d, grep -P or timeout (use the tool's timeout).")
		}
	}
	return strings.Join(notes, " ")
}

// windowsPython says how Python starts when python3 does not: a python.org
// install has no python3, and the Store's stand-in for it only fails. The
// three tries run side by side, within the one time bound.
func windowsPython(ctx context.Context, exit func(context.Context, string, ...string) int) string {
	var py3, py, launcher int
	var wg sync.WaitGroup
	for _, c := range []struct {
		code *int
		cmd  []string
	}{
		{&py3, []string{"python3", "-c", "0"}},
		{&py, []string{"python", "-c", "0"}},
		{&launcher, []string{"py", "-3", "-c", "0"}},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			*c.code = exit(ctx, c.cmd[0], c.cmd[1:]...)
		}()
	}
	wg.Wait()
	switch {
	case py3 == 0:
		return ""
	case py == 0:
		return "Python is `python` here; `python3` is not installed."
	case launcher == 0:
		return "Python is `py -3` here."
	}
	return ""
}
