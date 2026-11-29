package agent

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The plan_review setting reaches approve_plan, and /settings changes it
// at once; the /plan steps come from the /plan command.
func TestPlanReviewSettingReachesTheTools(t *testing.T) {
	a := New(Config{Root: t.TempDir(), PlanReview: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Main: Model{Client: provider.New("http://127.0.0.1:1", ""), Info: provider.ModelInfo{ID: "m", Context: 262144}}}, &recUI{})
	if !a.env.PlanReview {
		t.Fatal("on from the settings")
	}
	a.SetPlanReview(false)
	if a.env.PlanReview || a.cfg.PlanReview {
		t.Fatal("turned off")
	}
	if a.env.PlanSteps == nil || a.env.PlanSteps("x") != "" {
		t.Fatal("no /plan command, no steps")
	}
	a.cfg.Commands = commands.Load("", "")
	if s := a.env.PlanSteps("A website for a hosting company"); !strings.HasPrefix(s, "Plan this work: A website for a hosting company\n") || !strings.Contains(s, "## Facts and decisions") {
		t.Fatalf("the /plan steps: %q", s)
	}
}
