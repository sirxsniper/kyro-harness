package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A critic's commands are watched for changes to the project, which it
// never makes: one that changed a file fails, and its report tells the
// main agent which. An explorer, which may run beside the main agent's
// edits, is not watched.
func TestCriticStrayChangesAreReported(t *testing.T) {
	a, _ := snapAgent(t, "critique")
	c := a.child("critic", &recUI{})
	if c.env.Tree == nil || a.child("explorer", &recUI{}).env.Tree != nil {
		t.Fatal("the critic's commands are watched, the explorer's not")
	}
	r := (tools.RunShell{}).Run(context.Background(), c.env, map[string]any{"command": "printf '{}' > votes.json"})
	if !r.IsError || !strings.Contains(r.Content, "This command changed project files: votes.json (made). The critic changes nothing in the project") {
		t.Fatalf("%+v", r)
	}
	if note := c.endNotes(); note != "[Kyro] The critic's own commands changed project files, which it must not: votes.json (made). Whatever its report says, check them (git status, git diff) before you go on." {
		t.Fatalf("report note: %q", note)
	}
	if a.State().Unverified() {
		t.Fatal("the critic's record is its own")
	}
}
