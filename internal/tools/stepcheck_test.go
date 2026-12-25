package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lockedGreeting is a workflow in build whose agreed check runs a script.
func lockedGreeting(t *testing.T) (*Env, string) {
	t.Helper()
	env := newEnv(t)
	script := ".kyro/checks/greeting.sh"
	check := "sh " + script
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "grep -q hello greeting.txt\n"}); r.IsError {
		t.Fatalf("written before the workflow: %s", r.Content)
	}
	startFrom(t, env, "greeting.md", "# Greeting\n## Checks\n- `"+check+"`: the greeting says hello\n", nil)
	return env, script
}

const stepCheckText = ".kyro/checks/greeting.sh is a check script the approved plan's checks run, and only the user can change it. If it tests the wrong thing, write the corrected check as .kyro/checks/greeting-2.sh, say in your report which check is wrong and why, and finish the rest of your task: no one can be asked here, so the main agent adds it beside this one, which still runs as agreed."

// stepCheckAsked is the refusal where the user can be asked.
const stepCheckAsked = ".kyro/checks/greeting.sh is a check script the approved plan's checks run, and only the user can change it. If it tests the wrong thing, write the corrected check as .kyro/checks/greeting-2.sh, say in your report which check is wrong and why, and finish the rest of your task: the main agent asks the user to switch to the new check."

// A step agent has no workflow tool: told it may not change a locked check
// script, it is told to write the corrected one, report it and finish its
// task, and what becomes of it: where no one can be asked (kyro -p) the
// main agent adds it, else the user is asked to switch to it. The main
// agent is still told to change the checks itself.
func TestLockedCheckRefusalForAStepAgent(t *testing.T) {
	env, script := lockedGreeting(t)
	main := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"})
	if !main.IsError || !strings.Contains(main.Content, "then workflow action checks with the list naming it") {
		t.Fatalf("the main agent: %s", main.Content)
	}
	step := *env
	step.Sub = "builder"
	if r := run(t, &step, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"}); !r.IsError || r.Content != stepCheckText {
		t.Fatalf("a builder writing the script: %s", r.Content)
	}
	if r := run(t, &step, Edit{}, map[string]any{"file_path": script, "old_string": "hello", "new_string": "hi"}); !r.IsError || r.Content != stepCheckText {
		t.Fatalf("a builder editing the script: %s", r.Content)
	}
	if strings.Contains(stepCheckText, "workflow action") {
		t.Fatal("a step agent is never told to use the workflow tool")
	}
	asked := step
	asked.Ask = func(context.Context, Question) (string, error) { return "", nil }
	if r := run(t, &asked, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"}); !r.IsError || r.Content != stepCheckAsked {
		t.Fatalf("a builder with the user there: %s", r.Content)
	}
	// The corrected check it is told to write is its to write.
	if r := run(t, &step, WriteFile{}, map[string]any{"file_path": ".kyro/checks/greeting-2.sh", "content": "grep -qi hello greeting.txt\n"}); r.IsError {
		t.Fatalf("the corrected check: %s", r.Content)
	}
}

// A check script changed behind the plan's back fails verify, and a step
// agent is told what it can do about it, not to change the checks.
func TestChangedCheckInAStepAgentsVerify(t *testing.T) {
	env, script := lockedGreeting(t)
	os.WriteFile(filepath.Join(env.Root, "greeting.txt"), []byte("hello\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, script), []byte("true\n"), 0o644)
	step := *env
	step.Sub = "builder"
	r := run(t, &step, Verify{}, nil)
	want := "FAIL  .kyro/checks/greeting.sh changed since the checks were agreed with the plan, so it proves nothing: say in your report that it changed and how. Only the user can change the checks: if it tests the wrong thing, write the corrected check as .kyro/checks/greeting-2.sh, say in your report which check is wrong and why, and finish the rest of your task: no one can be asked here, so the main agent adds it beside this one, which still runs as agreed."
	if !r.IsError || !strings.Contains(r.Content, want) || strings.Contains(r.Content, "workflow action") || strings.Contains(r.Content, "put it back") {
		t.Fatalf("a builder's verify: %s", r.Content)
	}
	if r := run(t, env, Verify{}, nil); !r.IsError || !strings.Contains(r.Content, "put it back as it was, or change the checks with workflow action checks") {
		t.Fatalf("the main agent's verify: %s", r.Content)
	}
	// A reviewer, a critic or an explorer changes nothing in the project:
	// it reports the change, and is never told to write or put back a file.
	for _, role := range []string{"reviewer", "critic", "explorer"} {
		ro := *env
		ro.Sub = role
		r := run(t, &ro, Verify{}, nil)
		want := "FAIL  .kyro/checks/greeting.sh changed since the checks were agreed with the plan, so it proves nothing: say in your report that it changed and how; the main agent puts it back or asks the user to switch to a corrected check."
		if !r.IsError || !strings.Contains(r.Content, want) || strings.Contains(r.Content, "greeting-2.sh") || strings.Contains(r.Content, "put it back as it was") {
			t.Fatalf("a %s's verify: %s", role, r.Content)
		}
	}
}

// The files under .kyro/checks/ a step agent wrote while it ran that no
// check runs are the corrected checks it was told to write.
func TestUnusedCheckFiles(t *testing.T) {
	env, script := lockedGreeting(t)
	_, wf := env.State.Snapshot()
	start := time.Now().Add(-time.Minute)
	end := time.Now().Add(time.Minute)
	dir := filepath.Join(env.Root, ".kyro", "checks")
	os.WriteFile(filepath.Join(dir, "greeting-2.sh"), []byte("grep -qi hello greeting.txt\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "more"), 0o755)
	os.WriteFile(filepath.Join(dir, "more", "old.sh"), []byte("true\n"), 0o644)
	os.Chtimes(filepath.Join(dir, "more", "old.sh"), start.Add(-time.Hour), start.Add(-time.Hour))
	os.Chtimes(filepath.Join(env.Root, script), start.Add(time.Second), start.Add(time.Second))
	// What the checks write as they run, a helper beside them and a copy of
	// a script no check runs are no corrected check, written when they are.
	os.MkdirAll(filepath.Join(dir, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(dir, "__pycache__", "greeting-2.cpython-313.pyc"), []byte("\x00"), 0o644)
	os.WriteFile(filepath.Join(dir, "__pycache__", "helper.cpython-313.pyc"), []byte("\x00"), 0o644)
	os.WriteFile(filepath.Join(dir, "helper.py"), []byte("X = 1\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "expected.json"), []byte("{}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "other-2.sh"), []byte("true\n"), 0o644)
	got := UnusedCheckFiles(env.Root, wf, start, end)
	if len(got) != 1 || got[0] != ".kyro/checks/greeting-2.sh" {
		t.Fatalf("got %q", got)
	}
	// Once the checks run the corrected one, a further correction of it
	// counts, and it does not.
	wf.Checks = []string{"sh .kyro/checks/greeting-2.sh"}
	os.WriteFile(filepath.Join(dir, "greeting-3.sh"), []byte("grep -qiw hello greeting.txt\n"), 0o644)
	if got := UnusedCheckFiles(env.Root, wf, start, end); len(got) != 1 || got[0] != ".kyro/checks/greeting-3.sh" {
		t.Fatalf("after the switch: %q", got)
	}
}
