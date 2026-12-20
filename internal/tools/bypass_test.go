package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The tools leave every decision to the user in every mode: nothing in
// what the model is told of them offers to decide in the user's place,
// and the phases and a plan review ask the user what only they decide.
func TestToolsLeaveDecisionsToTheUser(t *testing.T) {
	env := newEnv(t)
	var texts []string
	for _, tl := range []Tool{AskUser{}, ApprovePlan{}, WorkflowTool{}, Verify{}} {
		b, _ := json.Marshal(tl.Schema())
		texts = append(texts, tl.Description(), string(b))
	}
	for _, phase := range Phases {
		texts = append(texts, hintFor(env, phase))
	}
	for _, s := range texts {
		for _, bad := range []string{"Bypass", "in the user's place", "in their place", `"decision"`} {
			if strings.Contains(s, bad) {
				t.Errorf("%q in %q", bad, s)
			}
		}
	}
	if s := (AskUser{}).Schema()["properties"].(map[string]any); s["why"] != nil || s["decision"] != nil {
		t.Fatalf("ask_user takes no decision: %v", s)
	}
}

// A plan an earlier version approved in Bypass, kept under a key of its
// own, is never an approval: approve_plan asks the user, a workflow does
// not start from it, and once the user approves, their approval is kept
// under the plan's own name.
func TestKyrosOldApprovalsNeverCount(t *testing.T) {
	env := newEnv(t)
	p := writePlan(t, env, "x.md", "# X\n## Checks\n- `true`: it runs\n")
	b, _ := os.ReadFile(p)
	sum := sha256.Sum256(b)
	file := filepath.Join(t.TempDir(), "approvals.json")
	j, _ := json.Marshal(map[string]string{"bypass:" + p: hex.EncodeToString(sum[:])})
	os.WriteFile(file, j, 0o600)
	env.Approvals = NewApprovals(file)
	if env.Approvals.Approved(p) {
		t.Fatal("Kyro's old approval counts")
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); !r.IsError || !strings.Contains(r.Content, "is not approved as it is now") {
		t.Fatalf("start: %+v", r)
	}
	var asked []Question
	env.Ask = func(ctx context.Context, q Question) (string, error) {
		asked = append(asked, q)
		return "Build it with a workflow", nil
	}
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md", "then": "workflow"}); r.IsError || !strings.HasPrefix(r.Content, "The user approved .kyro/plans/x.md") {
		t.Fatalf("approve: %+v", r)
	}
	if len(asked) != 1 || asked[0].Header != "Plan" || !env.Approvals.Approved(p) {
		t.Fatalf("asked %+v", asked)
	}
	var kept map[string]string
	b, _ = os.ReadFile(file)
	json.Unmarshal(b, &kept)
	if kept[p] == "" {
		t.Fatalf("the user's approval is kept under the plan's name: %s", b)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatalf("start once approved: %s", r.Content)
	}
}

// legacyOnly writes the plan x.md with only the approval an earlier version
// kept for Kyro in Bypass, under its own key, and opens that record.
func legacyOnly(t *testing.T, env *Env) string {
	t.Helper()
	p := writePlan(t, env, "x.md", "# X\n## Checks\n- `true`: it runs\n")
	b, _ := os.ReadFile(p)
	sum := sha256.Sum256(b)
	file := filepath.Join(t.TempDir(), "approvals.json")
	j, _ := json.Marshal(map[string]string{"bypass:" + p: hex.EncodeToString(sum[:])})
	os.WriteFile(file, j, 0o600)
	env.Approvals = NewApprovals(file)
	if env.Approvals.Approved(p) || !env.Approvals.KyroOnly(p) {
		t.Fatal("the legacy entry is not told apart")
	}
	return p
}

// restoreAtBuild puts back a workflow an earlier session started from the
// plan x.md, at its build phase, as the session log does.
func restoreAtBuild(env *Env) {
	env.State.Restore(StateRecord{Workflow: &WorkflowRecord{Goal: "x", Phase: "build", Checks: []string{"true"}, PlanFile: ".kyro/plans/x.md", Started: time.Now(), Order: OrderCritiqueFirst,
		PhaseStart: map[string]time.Time{"build": time.Now()}}})
}

const kyroOnlyRefusal = ".kyro/plans/x.md was approved only by Kyro in an earlier version, which is not an approval: call approve_plan with plan_file .kyro/plans/x.md and do what its result says."

// A workflow restored from an earlier session, whose plan only Kyro
// approved in Bypass, goes no further: neither its builder nor the advance
// starts, and neither asks anything. approve_plan asks the user once; once
// they approve, the builder starts and the workflow reaches the critique.
func TestRestoredKyroOnlyWorkflowWaitsForTheUser(t *testing.T) {
	h := newHelperEnv(t, map[string]string{"critic": "No proposals.", "builder": "Built."})
	p := legacyOnly(t, h.Env)
	var asked []Question
	h.Ask = func(ctx context.Context, q Question) (string, error) { asked = append(asked, q); return "Approve", nil }
	restoreAtBuild(h.Env)

	r := run(t, h.Env, AgentTool{}, map[string]any{"role": "builder", "task": "build x"})
	if !r.IsError || r.Content != "Not started: "+kyroOnlyRefusal {
		t.Fatalf("builder start: %+v", r)
	}
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "x.txt", "content": "x\n"})
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, nil); !r.IsError || r.Content != kyroOnlyRefusal {
		t.Fatalf("advance: %+v", r)
	}
	if _, wf := h.State.Snapshot(); wf.Phase != "build" {
		t.Fatalf("phase %q", wf.Phase)
	}
	if len(asked) != 0 || len(h.tasks["builder"]) != 0 {
		t.Fatalf("asked %d, builders %d", len(asked), len(h.tasks["builder"]))
	}

	if r := run(t, h.Env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md"}); r.IsError || !strings.HasPrefix(r.Content, "The user approved .kyro/plans/x.md") {
		t.Fatalf("approve: %+v", r)
	}
	if len(asked) != 1 || asked[0].Header != "Plan" || !h.Approvals.Approved(p) || h.Approvals.KyroOnly(p) {
		t.Fatalf("asked %+v", asked)
	}
	h.step(t, "builder")
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, nil); r.IsError {
		t.Fatalf("advance once approved: %s", r.Content)
	}
	if _, wf := h.State.Snapshot(); wf.Phase != "critique" || len(asked) != 1 {
		t.Fatalf("phase %q, asked %d", wf.Phase, len(asked))
	}
}

// Headless, where no one can answer, the same workflow is refused until
// approve_plan runs; it records the approval and the workflow goes on.
func TestRestoredKyroOnlyWorkflowHeadless(t *testing.T) {
	h := newHelperEnv(t, map[string]string{"critic": "No proposals.", "builder": "Built."})
	p := legacyOnly(t, h.Env)
	restoreAtBuild(h.Env)
	if r := run(t, h.Env, AgentTool{}, map[string]any{"role": "builder", "task": "build x"}); !r.IsError || r.Content != "Not started: "+kyroOnlyRefusal {
		t.Fatalf("builder start: %+v", r)
	}
	if r := h.advance(t, nil); !r.IsError || r.Content != kyroOnlyRefusal {
		t.Fatalf("advance: %+v", r)
	}
	if r := run(t, h.Env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatalf("approve: %+v", r)
	}
	if !h.Approvals.Approved(p) {
		t.Fatal("the approval is not recorded")
	}
	h.step(t, "builder")
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, nil); r.IsError {
		t.Fatalf("advance once approved: %s", r.Content)
	}
	if _, wf := h.State.Snapshot(); wf.Phase != "critique" {
		t.Fatalf("phase %q", wf.Phase)
	}
}

// try_checks names a folder outside the scratch folder in the same words
// the permission checker refuses it with.
func TestTryChecksOutsideScratchAnswer(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"true"}, "where": t.TempDir()})
	if !r.IsError || !strings.HasPrefix(r.Content, "where must be project, head, or a folder under $KYRO_TMP;") {
		t.Fatalf("%+v", r)
	}
	if want := permission.TryWhereRefusal("/x"); !strings.HasPrefix(want, "where must be project, head, or a folder under $KYRO_TMP;") {
		t.Fatal(want)
	}
}
