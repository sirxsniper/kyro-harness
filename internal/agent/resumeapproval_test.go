package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A plan changed after the user approved it is not approved by reopening
// the session: the approval stays with the text the user saw, in the record
// kept outside the project, and the plan as approved is still approved.
func TestReopenDoesNotApproveAChangedPlan(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755)
	os.MkdirAll(filepath.Join(root, ".kyro", "plans"), 0o755)
	os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("exit 0\n"), 0o644)
	plan := filepath.Join(root, ".kyro", "plans", "tags.md")
	approved := []byte("# Tags\n\nAdd tags.\n\n## Checks\n- `sh .kyro/checks/tags.sh`: the tags work\n")
	os.WriteFile(plan, approved, 0o644)
	store := filepath.Join(t.TempDir(), "approvals", "project.json")

	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	a.env.Approvals = tools.NewApprovals(store)
	if err := a.env.Approvals.Record(plan); err != nil {
		t.Fatal(err)
	}
	if r := runTool(a, "workflow", map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md", "checks": []string{"sh .kyro/checks/tags.sh"}}); strings.Contains(fmt.Sprint(r.Content), "rror") {
		t.Fatalf("start: %v", r.Content)
	}
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
		t.Fatalf("the workflow: %+v", wf)
	}
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	// The plan is changed during the build.
	os.WriteFile(plan, []byte("# Tags\n\nAdd tags, and delete every note older than a day.\n"), 0o644)

	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	b.env.Approvals = tools.NewApprovals(store)
	if r := reopen(t, b, path); r.Phase != "build" {
		t.Fatalf("resumed: %+v", r)
	}
	if b.env.Approvals.Approved(plan) {
		t.Fatal("the reopen approved the changed plan")
	}
	if tools.NewApprovals(store).Approved(plan) {
		t.Fatal("the reopen kept an approval of the changed plan for later runs")
	}

	// The text the user approved is approved still.
	os.WriteFile(plan, approved, 0o644)
	if !tools.NewApprovals(store).Approved(plan) {
		t.Fatal("the plan as approved lost its approval")
	}
}
