package agent

import (
	"slices"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// Reviewers, critics and explorers have write_file and edit for their own
// throwaway scripts (the tools keep them out of the project); a custom
// agent keeps exactly the tools its file lists.
func TestCheckingRolesWriteScratchFiles(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	for _, role := range []string{"reviewer", "critic", "explorer"} {
		c := a.child(role, &recUI{})
		if !c.mayUse("write_file") || !c.mayUse("edit") {
			t.Errorf("a %s writes its own scratch scripts", role)
		}
		if c.mayUse("workflow") || c.mayUse("agent") {
			t.Errorf("a %s does not move the work on", role)
		}
		if !c.mayUse("todo_write") {
			t.Errorf("a %s keeps a task list of its own", role)
		}
		if own := c.ownTools(); !slices.Contains(own, "write_file") || !slices.Contains(own, "edit") {
			t.Errorf("a %s is told it has them: %v", role, own)
		}
	}
	c := a.child("reviewer", &recUI{})
	c.subTools = map[string]bool{"read_file": true}
	if c.mayUse("write_file") || c.mayUse("edit") || !c.mayUse("read_file") {
		t.Fatal("a custom agent's own list holds")
	}
}
