package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// leaveForTest calls LeaveRunning, and puts the process back to ending
// what it started once the test is over.
func leaveForTest(t *testing.T) {
	t.Cleanup(func() {
		leaving.Store(false)
		leaveOnce = sync.Once{}
	})
	LeaveRunning()
}

func needsPosixShell(t *testing.T) {
	if runtime.GOOS == "windows" && !windowsBash(DefaultShell()) {
		t.Skip("needs a POSIX shell (Git Bash)")
	}
}

// waitFile waits up to d for path to exist.
func waitFile(path string, d time.Duration) bool {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// TestEscEndsTheCommand: the turn cancelled (Esc, Ctrl+C) ends the running
// command and what it started, as before.
func TestEscEndsTheCommand(t *testing.T) {
	needsPosixShell(t)
	env := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(500 * time.Millisecond); cancel() }()
	start := time.Now()
	r := RunShell{}.Run(ctx, env, map[string]any{"command": "sleep 2; echo done > marker"})
	if took := time.Since(start); took > 4*time.Second || strings.Contains(r.Content, "left this command running") {
		t.Fatalf("after %s: %+v", took, r)
	}
	if waitFile(filepath.Join(env.Root, "marker"), 3*time.Second) {
		t.Fatal("the command ran on after Esc")
	}
}

// TestStopRequestLeavesTheCommandRunning: a stop request from another Kyro
// Code (LeaveRunning, then the turn cancelled) lets go of the running
// command at once and never ends it: it finishes on its own.
func TestStopRequestLeavesTheCommandRunning(t *testing.T) {
	needsPosixShell(t)
	env := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(500 * time.Millisecond)
		leaveForTest(t)
		cancel()
	}()
	start := time.Now()
	r := RunShell{}.Run(ctx, env, map[string]any{"command": "sleep 2; echo done > marker"})
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Fatalf("the command was waited for: %s", took)
	}
	if !r.IsError || !strings.Contains(r.Content, "left this command running: PID ") || !strings.HasPrefix(r.Display, "left running · PID ") {
		t.Fatalf("result: %+v", r)
	}
	if !waitFile(filepath.Join(env.Root, "marker"), 6*time.Second) {
		t.Fatal("the command was ended")
	}
}

// TestStopRequestLeavesTheJobsRunning: at exit after a stop request,
// StopAllJobs stops nothing, and no job is ended by Stop either.
func TestStopRequestLeavesTheJobsRunning(t *testing.T) {
	needsPosixShell(t)
	env := newEnv(t)
	env.BG = NewBackground()
	r := run(t, env, RunShell{}, map[string]any{"command": "sleep 2; echo done > marker", "is_background": true})
	if r.IsError {
		t.Fatalf("start: %+v", r)
	}
	leaveForTest(t)
	StopAllJobs()
	if !waitFile(filepath.Join(env.Root, "marker"), 6*time.Second) {
		t.Fatal("the job was ended")
	}
}
