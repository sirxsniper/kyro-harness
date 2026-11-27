package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PlansDir is where plans are written, relative to the project.
const PlansDir = ".kyro/plans"

// IsPlanFile reports whether path (absolute) is a plan in the project.
func IsPlanFile(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	return strings.HasPrefix(rel, PlansDir+"/") && strings.HasSuffix(strings.ToLower(rel), ".md")
}

// Approvals records the plans the user approved, by the content of the file
// when they did: a plan changed since is not approved any more. Kyro keeps
// the record outside the project, so the model cannot approve a plan itself.
type Approvals struct {
	mu   sync.Mutex
	path string // "" keeps them in memory only
	seen map[string]string
}

// NewApprovals opens the record at path ("" for memory only).
func NewApprovals(path string) *Approvals {
	a := &Approvals{path: path, seen: map[string]string{}}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &a.seen)
		}
	}
	return a
}

func fileSum(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// Approved reports whether the plan file is approved as it is now.
func (a *Approvals) Approved(path string) bool {
	if a == nil {
		return false
	}
	sum, err := fileSum(path)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seen[path] == sum
}

// Record notes that the user approved the plan file as it is now.
func (a *Approvals) Record(path string) error {
	if a == nil {
		return nil
	}
	sum, err := fileSum(path)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen[path] = sum
	if a.path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(a.seen, "", "  ")
	os.MkdirAll(filepath.Dir(a.path), 0o700)
	return os.WriteFile(a.path, b, 0o600)
}

// askApproval shows the plan file and asks the user to approve it. It
// reports whether they approved it, which is then recorded, and else their
// answer.
func askApproval(ctx context.Context, env *Env, path, note string) (bool, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, "", err
	}
	if env.AutoApprove || env.Ask == nil {
		env.Approvals.Record(path) // Bypass and headless: no questions
		return true, "", nil
	}
	text := "Approve this plan (" + Rel(env.Root, path) + ")?"
	if note != "" {
		text += "\n" + note
	}
	ans, err := env.Ask(ctx, Question{
		Header: "Plan", Show: string(b), Recommended: -1,
		Text:    text,
		Options: []string{"Approve"}, Details: []string{"build from it as it is"},
		Other: "Change it", OtherDetail: "say what to change",
	})
	if err != nil {
		return false, "", err
	}
	if isApprove(ans) {
		if err := env.Approvals.Record(path); err != nil {
			return false, "", err
		}
		return true, "", nil
	}
	return false, ans, nil
}

// ---- approve_plan -------------------------------------------------------------

type ApprovePlan struct{}

func (ApprovePlan) Name() string { return "approve_plan" }
func (ApprovePlan) Description() string {
	return "Show the user a plan file (under .kyro/plans/) and ask them to approve it. Kyro records the approval; a plan changed after it needs approving again."
}
func (ApprovePlan) Schema() map[string]any {
	return schema([]string{"plan_file"}, map[string]any{"plan_file": prop("string", "The plan file, e.g. .kyro/plans/units-flag.md.")})
}

func (ApprovePlan) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "plan_file"))
	if !IsPlanFile(env.Root, p) {
		return errResult("a plan file lives under %s/ and ends in .md", PlansDir)
	}
	if env.Approvals.Approved(p) {
		return Result{Content: "The user already approved this plan as it is.", Display: "already approved"}
	}
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase == "done" && wf.PlanFile == Rel(env.Root, p) {
		// What is written into a built plan (its Result, corrections) is its
		// record, not a new plan to approve.
		return Result{Content: "This plan is built: the workflow is done. What you add to it now is its record and needs no approval.", Display: "built; no approval needed"}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return errResult("cannot read the plan: %v", err)
	}
	if unreadableChecks(string(b)) {
		return errResult(noCheckLine)
	}
	rel := Rel(env.Root, p)
	ready, note, res := reviewPlan(ctx, env, rel, "the plan file "+rel, string(b), "call approve_plan again")
	if !ready {
		return res
	}
	// The workflow this plan is for runs the checks given at its start too.
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase != "done" && (wf.PlanFile == rel || wf.Phase == "plan" && wf.PlanFile == "") {
		note = startChecksNote(note, wf.StartChecks, planChecks(string(b)))
	}
	approved, ans, err := askShown(env, rel, string(b), func() (bool, string, error) { return askApproval(ctx, env, p, note) })
	if err != nil {
		return errResult("could not ask for approval: %v", err)
	}
	if !approved {
		return Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nChange the plan file as they say, then ask for approval again.", Display: "changes asked", IsError: true}
	}
	msg := fmt.Sprintf("The user approved %s (%s).", rel, time.Now().Format("2 Jan 15:04"))
	// A workflow still planning takes this approved plan file as its plan.
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase == "plan" && wf.PlanFile == "" {
		env.State.mu.Lock()
		env.State.Workflow.PlanFile = rel
		env.State.mu.Unlock()
		msg += " It is the workflow's plan: advance to build with plan_file set to it; it is not reviewed or asked again."
	}
	// A running workflow built from this plan now follows the checks the
	// user approved with it, beside those given at its start.
	if _, wf := env.State.Snapshot(); wf != nil && wf.Phase != "done" && wf.PlanFile == rel && len(planCheckItems(string(b))) > 0 {
		old := append([]string(nil), wf.Checks...)
		env.State.mu.Lock()
		changed := env.State.adoptPlanChecksLocked(env.Root, string(b))
		if changed && env.AutoApprove { // approved without asking: for the closing summary
			env.State.Workflow.CheckChanges = append(env.State.Workflow.CheckChanges, "plan "+rel+" re-approved: "+strings.Join(old, " | ")+" → "+strings.Join(env.State.Workflow.Checks, " | "))
		}
		n := len(env.State.Workflow.Checks)
		env.State.mu.Unlock()
		if changed {
			env.State.ResetProof()
			msg += fmt.Sprintf(" The workflow's checks now follow the plan: every verify runs its %s. Verify again.", countText(n, "check", "checks"))
		}
	}
	return Result{Content: msg, Display: "approved"}
}
