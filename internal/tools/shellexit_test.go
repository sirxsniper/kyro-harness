package tools

import (
	"context"
	"runtime"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// run_shell_command's result carries the command's exit code, for what
// records the machines a command reached: a failed remote command still
// reached its machine. A command stopped before it ended has -1; every
// other tool leaves it 0.
func TestShellResultHasExitCode(t *testing.T) {
	env := newEnv(t)
	if r := run(t, env, RunShell{}, map[string]any{"command": "exit 3"}); r.Exit != 3 || !r.IsError || !r.Ran {
		t.Fatalf("exit 3: %d %v %v %q", r.Exit, r.IsError, r.Ran, r.Content)
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo ok"}); r.Exit != 0 || r.IsError || !r.Ran {
		t.Fatalf("exit 0: %d %v %v %q", r.Exit, r.IsError, r.Ran, r.Content)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := (RunShell{}).Run(ctx, env, map[string]any{"command": "echo never"}); r.Exit != -1 && r.Exit != 0 {
		t.Fatalf("stopped: %d %q", r.Exit, r.Content)
	}
	if r := commandResult(ctx, env, "x", 0, "", "", 0, 0, false, ""); r.Exit != -1 || !r.Ran {
		t.Fatalf("stopped: %d %v", r.Exit, r.Ran)
	}
	if r := commandResult(context.Background(), env, "x", 0, "", "", 0, 0, true, ""); r.Exit != -1 || !r.Ran {
		t.Fatalf("timed out: %d %v", r.Exit, r.Ran)
	}
	if r := leftRunning(1, 0); r.Exit != -1 || !r.Ran {
		t.Fatalf("left running: %d %v", r.Exit, r.Ran)
	}
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "none.txt"}); r.Exit != 0 || r.Ran {
		t.Fatalf("another tool: %d %v", r.Exit, r.Ran)
	}
}

// A command that never ran is never taken for one that ended well: exit -1
// and Ran false, whatever kept it from running (Kyro refused it, or it
// could not start). A command that exited 0 can still be an error (it
// changed project files it must not), so IsError cannot tell them apart.
func TestShellNotRunHasNoExit(t *testing.T) {
	env := newEnv(t)
	env.Reserved = config.Ports{{Lo: 18555, Hi: 18555}}
	for what, args := range map[string]map[string]any{
		"no command":               {"command": " "},
		"a folder not there":       {"command": "echo hi", "directory": "nope"},
		"a reserved port":          {"command": "curl -s http://127.0.0.1:18555/"},
		"the jobs tool inside":     {"command": "echo first; jobs stop 1"},
		"only calls of jobs":       {"command": "jobs stop 99"},
		"a shell that is not here": {"command": "echo hi"},
	} {
		e := env
		if what == "a shell that is not here" {
			c := *env
			c.Shell = "kyro-no-such-shell"
			e = &c
		}
		if r := run(t, e, RunShell{}, args); r.Exit != -1 || r.Ran || !r.IsError {
			t.Errorf("%s: exit %d, ran %v, error %v: %q", what, r.Exit, r.Ran, r.IsError, r.Content)
		}
	}
	if runtime.GOOS == "windows" {
		return // background jobs need a POSIX shell (see TestJobsToolShellJob)
	}
	// A background job started: its end is the jobs tool's to tell.
	env = bgEnv(t)
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo bg", "is_background": true}); r.IsError || !r.Ran || r.Exit != -1 {
		t.Fatalf("a background job: exit %d, ran %v: %q", r.Exit, r.Ran, r.Content)
	}
}
