package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A failing check of the project or of the running workflow marks the
// checks failing on the files as they are now. A failing check the model
// gave on top, or a failing try_checks, proves only that command wrong.
func TestVerifyMarksTheChecksFailing(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"false"}
	if r := run(t, env, Verify{}, nil); !r.IsError {
		t.Fatalf("a failing project check: %+v", r)
	}
	if !env.State.ChecksFailed() || env.State.ChecksState() != "failing" {
		t.Fatalf("a failing project check marks them: %q", env.State.ChecksState())
	}
	// A pass clears it.
	env.Checks = []string{"true"}
	if r := run(t, env, Verify{}, nil); r.IsError || env.State.ChecksFailed() {
		t.Fatalf("a pass: %+v", r)
	}

	env = newEnv(t)
	env.Checks = []string{"true"}
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"exit 4"}}); !r.IsError || env.State.ChecksFailed() {
		t.Fatalf("only a given check failed: %+v, failing %v", r, env.State.ChecksFailed())
	}
	// A given check that is also a project check counts as the project's.
	env.Checks = []string{"exit 4"}
	if run(t, env, Verify{}, map[string]any{"checks": []any{"exit 4"}}); !env.State.ChecksFailed() {
		t.Fatal("the project's check failed")
	}

	env = newEnv(t)
	env.Checks = []string{"true"}
	env.State.Workflow = &Workflow{Phase: "build", Checks: []string{"exit 3"}}
	if r := run(t, env, Verify{}, nil); !r.IsError || !env.State.ChecksFailed() {
		t.Fatalf("a failing workflow check marks them: %+v", r)
	}

	env = newEnv(t)
	if r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"false"}}); r.IsError || env.State.ChecksFailed() {
		t.Fatalf("try_checks never marks them: %+v", r)
	}
}

// A project check stopped because the call was stopped (Esc) did not fail:
// the checks are not marked failing. One stopped at its own time limit did.
func TestVerifyStoppedIsNotFailing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checks are shell commands")
	}
	env := newEnv(t)
	marker := filepath.Join(ScratchDir(env), "started")
	env.Checks = []string{`touch "` + marker + `"; sleep 30`}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Result, 1)
	go func() { done <- Verify{}.Run(ctx, env, nil) }()
	deadline := time.Now().Add(time.Minute)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case r := <-done:
		if !r.IsError {
			t.Fatalf("a stopped verify passed: %+v", r)
		}
	case <-time.After(time.Minute):
		t.Fatal("verify did not stop")
	}
	if env.State.ChecksFailed() || env.State.ChecksState() == "failing" {
		t.Fatalf("a stopped check marks the checks failing: %q", env.State.ChecksState())
	}

	old := VerifyLimit
	VerifyLimit = 300 * time.Millisecond
	t.Cleanup(func() { VerifyLimit = old })
	env = newEnv(t)
	env.Checks = []string{"sleep 30"}
	if r := run(t, env, Verify{}, nil); !r.IsError || !strings.Contains(r.Content, "timeout") || !env.State.ChecksFailed() {
		t.Fatalf("a check at its time limit failed: %+v, failing %v", r, env.State.ChecksFailed())
	}
}

// verify says which checks always run and that a pass after the last
// change is not run again; that the last run is verify, not the shell, is
// the main prompt's.
func TestVerifyTextsSteerTheLastRun(t *testing.T) {
	d := Verify{}.Description()
	for _, want := range []string{
		"Run the project's checks (build, tests, lint, types), a running workflow's, and any you give; report pass or fail with each check's last lines.",
		"Give a check here rather than running it in the shell first.",
		"Once it passes after your last change, Kyro does not run the checks again.",
	} {
		if !strings.Contains(d, want) {
			t.Fatalf("%q is not in %q", want, d)
		}
	}
	props := Verify{}.Schema()["properties"].(map[string]any)
	got := props["checks"].(map[string]any)["description"]
	if got != "More commands, each the command alone, to prove this change works: one test, or running the script (or a request to the server) and comparing its output. Commands that only look at files (ls, cat, grep alone) prove nothing." {
		t.Fatalf("checks: %q", got)
	}
}

// Before each check verify says which it is on, for the screen.
func TestVerifySaysWhichCheckRuns(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true", "echo two"}
	var lines []string
	env.Progress = func(l string) { lines = append(lines, l) }
	long := "echo " + strings.Repeat("x", 100) + "\necho second line"
	run(t, env, Verify{}, map[string]any{"checks": []any{long}})
	if len(lines) != 3 || lines[0] != "check 1 of 3 · true" || lines[1] != "check 2 of 3 · echo two" {
		t.Fatalf("progress: %q", lines)
	}
	if !strings.HasPrefix(lines[2], "check 3 of 3 · echo xxx") || len([]rune(lines[2])) > len("check 3 of 3 · ")+82 {
		t.Fatalf("a long check is cut to its first line: %q", lines[2])
	}
	env.Progress = nil
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatalf("no one shows the progress: %+v", r)
	}
}
