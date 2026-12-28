package tools

import (
	"context"
	"testing"
)

// run_shell_command's result carries the command's exit code, for what
// records the machines a command reached: a failed remote command still
// reached its machine. A command stopped before it ended has -1; every
// other tool leaves it 0.
func TestShellResultHasExitCode(t *testing.T) {
	env := newEnv(t)
	if r := run(t, env, RunShell{}, map[string]any{"command": "exit 3"}); r.Exit != 3 || !r.IsError {
		t.Fatalf("exit 3: %d %v %q", r.Exit, r.IsError, r.Content)
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo ok"}); r.Exit != 0 || r.IsError {
		t.Fatalf("exit 0: %d %v %q", r.Exit, r.IsError, r.Content)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := (RunShell{}).Run(ctx, env, map[string]any{"command": "echo never"}); r.Exit != -1 && r.Exit != 0 {
		t.Fatalf("stopped: %d %q", r.Exit, r.Content)
	}
	if r := commandResult(ctx, env, "x", 0, "", "", 0, 0, false, ""); r.Exit != -1 {
		t.Fatalf("stopped: %d", r.Exit)
	}
	if r := commandResult(context.Background(), env, "x", 0, "", "", 0, 0, true, ""); r.Exit != -1 {
		t.Fatalf("timed out: %d", r.Exit)
	}
	if r := leftRunning(1, 0); r.Exit != -1 {
		t.Fatalf("left running: %d", r.Exit)
	}
}
