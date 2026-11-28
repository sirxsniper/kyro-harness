package tools

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Times read the same everywhere: one decimal under ten seconds, then
// seconds, minutes and seconds, hours and minutes.
func TestTookFormats(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond:   "0.4s",
		3100 * time.Millisecond:  "3.1s",
		9960 * time.Millisecond:  "10s",
		41 * time.Second:         "41s",
		59600 * time.Millisecond: "1m",
		178 * time.Second:        "2m 58s",
		2 * time.Minute:          "2m",
		3840 * time.Second:       "1h 4m",
		time.Hour:                "1h",
		-time.Second:             "0.0s",
	} {
		if got := Took(d); got != want {
			t.Errorf("Took(%s) = %q, want %q", d, got, want)
		}
	}
}

// A command's result line names how it ended and how long it took.
func TestShellDisplayTimes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := newEnv(t)
	r := run(t, env, RunShell{}, map[string]any{"command": "exit 1"})
	if !strings.HasPrefix(r.Display, "exit 1 · ") || !strings.HasSuffix(r.Display, "s") || strings.Contains(r.Display, "ms") {
		t.Fatalf("a failed command: %q", r.Display)
	}
	r = run(t, env, RunShell{}, map[string]any{"command": "sleep 30", "timeout": float64(1)})
	if r.Display != "timed out · 1.0s" || !r.IsError {
		t.Fatalf("a command that ran out of time is named so, not exit -1: %q", r.Display)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	r = RunShell{}.Run(ctx, env, map[string]any{"command": "sleep 30"})
	if !strings.HasPrefix(r.Display, "stopped · ") || strings.Contains(r.Display, "exit") {
		t.Fatalf("an interrupted command: %q", r.Display)
	}
}

// The shell tool says that a bare mktemp leaves the scratch folder; how to
// name a scratch folder Kyro can follow is the main prompt's.
func TestShellDescriptionTeachesScratchFolders(t *testing.T) {
	d := RunShell{}.Description()
	if !strings.Contains(d, `never set it yourself (a bare mktemp writes to /tmp).`) || strings.Contains(d, "For a scratch folder") {
		t.Fatalf("description: %s", d)
	}
}
