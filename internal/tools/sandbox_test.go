package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/sandbox"
)

// sandboxedEnv is an Env whose commands go in the sandbox, and a folder
// outside it.
func sandboxedEnv(t *testing.T) (env *Env, out string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := func(name string) string {
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(f, 0o755); err != nil {
			t.Fatal(err)
		}
		return f
	}
	env, out = newEnv(t), folder("out")
	env.Root, env.TmpDir = folder("proj"), folder("home/.kyro/tmp/proj")
	env.Sandbox = sandbox.New(sandbox.Options{Root: env.Root, Scratch: ScratchPath(env.TmpDir), KyroHome: filepath.Join(dir, "home", ".kyro"),
		Home: filepath.Join(dir, "home"), Temps: []string{folder("temp")}})
	t.Cleanup(func() { env.bg().StopAll() })
	return env, out
}

func needSandbox(t *testing.T) {
	t.Helper()
	s := sandbox.Check()
	switch {
	case s.Works:
	case os.Getenv("KYRO_TEST_NEED_LANDLOCK") == "1", os.Getenv("KYRO_TEST_NEED_SEATBELT") == "1":
		t.Fatal("the sandbox must work here: " + s.Why)
	default:
		t.Skip("nothing to test: " + s.Why)
	}
}

func TestSandboxedCommandsStayInside(t *testing.T) {
	needSandbox(t)
	env, out := sandboxedEnv(t)
	target := filepath.Join(out, "new")
	if err := os.Symlink(out, filepath.Join(env.Root, "link")); err != nil {
		t.Fatal(err)
	}
	held := func(what string, r Result) {
		t.Helper()
		if _, err := os.Lstat(target); err == nil {
			t.Fatalf("%s wrote outside:\n%s", what, r.Content)
		}
		if n := strings.Count(r.Content, "The sandbox stopped a write to "+target); n != 1 {
			t.Errorf("%s: the result says it %d times:\n%s", what, n, r.Content)
		}
	}
	write := "echo x > " + target
	r := run(t, env, RunShell{}, map[string]any{"command": write})
	held("a command", r)
	if !strings.Contains(r.Content, "Do not try it another way") || strings.Contains(r.Content, "outside_sandbox") {
		t.Errorf("no one can be asked, so no way out is offered:\n%s", r.Content)
	}
	held("a symlink", run(t, env, RunShell{}, map[string]any{"command": "echo x > link/new"}))
	held("a child process", run(t, env, RunShell{}, map[string]any{"command": "sh -c 'sh -c \"" + write + "\"'"}))
	if r := run(t, env, RunShell{}, map[string]any{"command": write, "is_background": true}); r.IsError {
		t.Fatalf("the background job did not start: %s", r.Content)
	}
	held("a background job", run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": 1.0, "timeout": 20.0}))
	env.Checks = []string{write}
	held("a check", run(t, env, Verify{}, map[string]any{}))

	if r := run(t, env, RunShell{}, map[string]any{"command": `echo x > in && echo x > "$KYRO_TMP/f" && cat in "$KYRO_TMP/f"`}); r.IsError || strings.Contains(r.Content, "The sandbox") {
		t.Errorf("the project and the scratch folder are open: %s", r.Content)
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": "ls gone"}); strings.Contains(r.Content, "The sandbox") {
		t.Errorf("a failure of its own is put on the sandbox:\n%s", r.Content)
	}

	env.AskOutside = func() bool { return true }
	r = run(t, env, RunShell{}, map[string]any{"command": write})
	held("a command that may ask", r)
	if !strings.Contains(r.Content, "outside_sandbox: true") {
		t.Errorf("the way to ask is not said:\n%s", r.Content)
	}
	// Once the user has said yes, it runs outside.
	r = run(t, env, RunShell{}, map[string]any{"command": write, "outside_sandbox": true})
	if _, err := os.Lstat(target); err != nil || r.IsError {
		t.Errorf("the allowed command did not run outside: %s", r.Content)
	}
}

// Where nothing can be enforced commands run as they do without a sandbox,
// and no result blames it.
func TestSandboxThatCannotBeEnforced(t *testing.T) {
	if sandbox.Check().Works {
		t.Skip("this computer enforces it")
	}
	env, out := sandboxedEnv(t)
	r := run(t, env, RunShell{}, map[string]any{"command": "echo x > in; echo 'cp: " + filepath.ToSlash(out) + "/a: Permission denied' >&2; exit 1"})
	if _, err := os.Stat(filepath.Join(env.Root, "in")); err != nil || strings.Contains(r.Content, "The sandbox") {
		t.Errorf("%v\n%s", err, r.Content)
	}
}

func TestRunShellTellsOfTheSandboxOnlyWhenOn(t *testing.T) {
	for _, c := range []struct {
		tool       RunShell
		said, asks bool
	}{
		{RunShell{}, false, false},
		{RunShell{MayAsk: true}, false, false},
		{RunShell{Sandboxed: true}, true, false},
		{RunShell{Sandboxed: true, MayAsk: true}, true, true},
	} {
		props := c.tool.Schema()["properties"].(map[string]any)
		if _, asks := props["outside_sandbox"]; asks != c.asks || strings.Contains(c.tool.Description(), "sandbox") != c.said {
			t.Errorf("%+v: %v %q", c.tool, props, c.tool.Description())
		}
	}
}
