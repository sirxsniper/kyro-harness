package tools

import (
	"strings"
	"testing"
)

// A plan's checks that only look at files (test -f, grep) do not prove a
// change of code: the model wrote them, as it writes the checks it gives
// verify. One that runs what was built must pass with them. They still
// prove a change of the docs, and the project's own checks are trusted as
// they are.
func TestPlanChecksThatOnlyLookProveNoCode(t *testing.T) {
	env := newEnv(t)
	startFrom(t, env, "x.md", "# X\n## Checks\n- `test -f calc.py`: the file is there\n- `grep -q def calc.py`: it defines the sum\n", map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n\nprint(add(2, 3))\n"})
	r := run(t, env, Verify{}, nil)
	if !r.IsError || r.Display != "nothing ran what was built" || !strings.Contains(r.Content, "These checks only look at files or at the code's syntax (test -f calc.py; grep -q def calc.py), and this project has no checks of its own that run it") || !env.State.Unverified() {
		t.Fatalf("a plan's file checks prove no code: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"}); !r.IsError {
		t.Fatal("the build is not proven")
	}
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"sh -c 'exit 0'"}})
	if r.IsError || env.State.Unverified() {
		t.Fatalf("with a check that runs it: %+v", r)
	}

	// The docs: looking at the file is all there is to check.
	env = newEnv(t)
	startFrom(t, env, "y.md", "# Y\n## Checks\n- `grep -q Install README.md`: the section is there\n", map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "README.md", "content": "# Calc\n\n## Install\n\nCopy calc.py.\n"})
	if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() {
		t.Fatalf("a change of the docs: %+v", r)
	}

	// The project's own checks, as KYRO.md lists them, are its own.
	env = newEnv(t)
	env.Checks = []string{"test -f calc.py"}
	startFrom(t, env, "z.md", "# Z\n## Checks\n- `grep -q def calc.py`: it defines the sum\n", map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n\nprint(add(2, 3))\n"})
	if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() {
		t.Fatalf("the project's own check: %+v", r)
	}
}

// A goal's criteria and a plan built now are the model's words as well.
func TestNowChecksThatOnlyLookProveNoCode(t *testing.T) {
	env := newEnv(t)
	env.State.SetNowChecks([]string{"test -f calc.py"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n\nprint(add(2, 3))\n"})
	if r := run(t, env, Verify{}, nil); !r.IsError || r.Display != "nothing ran what was built" {
		t.Fatalf("a plan built now: %+v", r)
	}
}
