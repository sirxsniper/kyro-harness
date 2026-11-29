package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A check script the plan only names is not locked at approval, so the
// builder can write it in build; once the build ends it is locked as written.
func TestCheckScriptNamedInThePlanIsWrittenInBuildThenLocked(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &State{Workflow: &Workflow{Phase: "build", Checks: []string{"python3 -m unittest -q", "sh .kyro/checks/tags.sh"}}}
	s.LockCheckFiles(root)
	if _, ok := s.Workflow.CheckFiles[".kyro/checks/tags.sh"]; ok {
		t.Fatal("a script that is not there yet is not locked")
	}
	if err := os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("exit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := changedCheckFiles(root, s.Workflow); len(got) != 0 {
		t.Fatalf("writing it in build is no change to an agreed script: %v", got)
	}
	s.mu.Lock()
	s.lockNewCheckFilesLocked(root)
	s.mu.Unlock()
	if _, ok := s.Workflow.CheckFiles[".kyro/checks/tags.sh"]; !ok {
		t.Fatal("locked once the build ends")
	}
	os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("true\n"), 0o644)
	if got := changedCheckFiles(root, s.Workflow); len(got) != 1 {
		t.Fatalf("a later change to it shows: %v", got)
	}
}

// The builder's brief names the check scripts the plan only names, with how
// to write them.
func TestBuildBriefAsksForMissingCheckScripts(t *testing.T) {
	root := t.TempDir()
	env := &Env{Root: root, State: &State{Workflow: &Workflow{Goal: "tags", Phase: "build", Checks: []string{"sh .kyro/checks/tags.sh"}}}}
	b := workflowBrief(context.Background(), env)
	if !strings.Contains(b, "Write these check scripts first, as the plan's Checks say: .kyro/checks/tags.sh.") || !strings.Contains(b, `trap 'rm -rf "$d"' EXIT`) {
		t.Fatalf("brief: %s", b)
	}
	os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755)
	os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("exit 0\n"), 0o644)
	if b := workflowBrief(context.Background(), env); strings.Contains(b, "Write these check scripts first") {
		t.Fatalf("not once it exists: %s", b)
	}
}

// A script the approved plan's checks name but that is not written yet is
// the builder's to write in build, with write_file; once the build ends it
// is locked as written, and write_file and edit are refused.
func TestNamedCheckScriptIsWrittenInBuildThenRefused(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	script := ".kyro/checks/tests.sh"
	check := "sh " + script
	r := startFrom(t, env, "city.md", "# City\n## Checks\n- `"+check+"`: the tests pass\n", nil)
	if !strings.Contains(r.Content, "Write these check scripts first, as the plan's Checks say: .kyro/checks/tests.sh.") {
		t.Fatalf("working alone, the main agent is told to write it first: %s", r.Content)
	}
	if lockedCheckFile(env, filepath.Join(env.Root, script)) {
		t.Fatal("not locked before it is written")
	}
	builder := *env
	builder.Sub = "builder"
	if r := run(t, &builder, WriteFile{}, map[string]any{"file_path": script, "content": "grep -q city city.txt\n"}); r.IsError {
		t.Fatalf("the builder writes the script the plan named: %s", r.Content)
	}
	if r := run(t, &builder, Edit{}, map[string]any{"file_path": script, "old_string": "city city.txt", "new_string": "-i city city.txt"}); r.IsError {
		t.Fatalf("and changes it while the build runs: %s", r.Content)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "city.txt", "content": "city\n"})
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"}); r.IsError {
		t.Fatal(r.Content)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "review" || wf.CheckFiles[script] == "" {
		t.Fatalf("locked once the build ends: %+v", wf)
	}
	env.State.mu.Lock()
	env.State.Workflow.Phase = "fix"
	env.State.mu.Unlock()
	if r := run(t, &builder, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"}); !r.IsError || r.Content != strings.Replace(stepCheckText, "greeting", "tests", 2) {
		t.Fatalf("write_file once it is locked: %s", r.Content)
	}
	run(t, &builder, ReadFile{}, map[string]any{"file_path": script})
	if r := run(t, &builder, Edit{}, map[string]any{"file_path": script, "old_string": "-i", "new_string": "-v"}); !r.IsError || !strings.Contains(r.Content, "is a check script the approved plan's checks run") {
		t.Fatalf("edit once it is locked: %s", r.Content)
	}
	if b, _ := os.ReadFile(filepath.Join(env.Root, script)); string(b) != "grep -q -i city city.txt\n" {
		t.Fatalf("the script stays as written: %q", b)
	}
}
