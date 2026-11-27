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
