package tools

import (
	"strings"
	"testing"
)

// toFix takes a built and verified workflow through the critique and the
// review to its fix, with one confirmed item.
func toFix(t *testing.T, env *Env) {
	t.Helper()
	for _, p := range []string{"critique", "review", "fix"} {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": p, "result": p + " done", "confirmed": []any{"name the sum"}}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
}

// The fix is proven before the final checks, which only verify: a failure
// there stops the workflow with nothing fixed. Leaving the fix with its
// change unverified is refused; once verify passes it goes on.
func TestFixIsProvenBeforeTheFinalChecks(t *testing.T) {
	env := buildingEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n"})
	run(t, env, Verify{}, nil)
	toFix(t, env)
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    total = a + b\n    return total\n\n\nprint(add(2, 3))\n"})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "fixed"})
	if !r.IsError || !strings.Contains(r.Content, "the fix is not finished: the verify tool has not passed since the last change") {
		t.Fatalf("an unproven fix: %s", r.Content)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "fix" {
		t.Fatalf("still in the fix: %s", wf.Phase)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "fixed"}); r.IsError {
		t.Fatal(r.Content)
	}
	// A fix that changed nothing has nothing to prove.
	env = buildingEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n"})
	run(t, env, Verify{}, nil)
	toFix(t, env)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "nothing needed a change"}); r.IsError {
		t.Fatal(r.Content)
	}
}
