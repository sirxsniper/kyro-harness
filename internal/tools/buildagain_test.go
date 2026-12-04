package tools

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A plan whose workflow is done can be built again: once it has changed
// (its Result added, or an edit), approve_plan with then workflow asks the
// user and records the approval, and the workflow starts from it. Without
// then, what is written into a finished plan is its record and nothing is
// asked.
func TestFinishedPlanCanBeBuiltAgain(t *testing.T) {
	env, asked := planEnv(t, "Build it with a workflow")
	plan := writePlan(t, env, "tags.md", tagsPlan)
	env.State.Workflow = &Workflow{Goal: "Tags", Phase: "done", PlanFile: ".kyro/plans/tags.md", Results: map[string]string{"final_checks": "passed"},
		PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
	os.WriteFile(plan, []byte(tagsPlan+"## Result\nBuilt.\n"), 0o644)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"}); r.IsError || r.Display != "built; no approval needed" || len(*asked) != 0 {
		t.Fatalf("its record: %+v", r)
	}
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"}); r.IsError || r.Display != "built; no approval needed" || len(*asked) != 0 {
		t.Fatalf("kept: %+v", r)
	}
	os.WriteFile(plan, []byte(tagsPlan+"## Result\nBuilt; the tags now sort by name too.\n"), 0o644)
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.IsError || r.Display != "approved · workflow next" || len(*asked) != 1 || !env.Approvals.Approved(plan) {
		t.Fatalf("built again: %+v, asked %d", r, len(*asked))
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	if _, wf := env.State.Snapshot(); r.IsError || wf.Phase != "build" || wf.PlanFile != ".kyro/plans/tags.md" {
		t.Fatalf("started: %+v / %+v", r, wf)
	}
}

// A plan whose workflow was stopped is not built: a change to it is asked
// about as any plan, with then or without, and the workflow starts again
// once the user approves.
func TestStoppedPlanIsAskedAboutAgain(t *testing.T) {
	for _, then := range []string{"workflow", ""} {
		env, asked := planEnv(t, "Build it with a workflow")
		env.UserWords = func() []string { return []string{"stop the workflow"} }
		startFrom(t, env, "tags.md", tagsPlan, nil)
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the user asked"}); r.IsError {
			t.Fatalf("stop: %+v", r)
		}
		plan := writePlan(t, env, "tags.md", tagsPlan+"## Risks\nNone.\n")
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": then})
		if r.IsError || r.Display != "approved · workflow next" || len(*asked) != 1 || !env.Approvals.Approved(plan) {
			t.Fatalf("then %q: %+v, asked %d", then, r, len(*asked))
		}
		r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
		if _, wf := env.State.Snapshot(); r.IsError || wf.Phase != "build" || wf.Stopped != "" {
			t.Fatalf("then %q: started: %+v / %+v", then, r, wf)
		}
	}
}

// A workflow started again from the plan it is building goes on as it is:
// its phase, its start and what it has built so far stay.
func TestStartAgainOnTheRunningPlanGoesOn(t *testing.T) {
	env, _ := planEnv(t)
	startFrom(t, env, "tags.md", tagsPlan, nil)
	_, before := env.State.Snapshot()
	time.Sleep(2 * time.Millisecond)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	_, wf := env.State.Snapshot()
	if r.IsError || r.Display != "running already · Build" || r.Content != "The workflow on .kyro/plans/tags.md is running already, in its build phase: go on with it, or stop it first to start it over." ||
		!wf.Started.Equal(before.Started) || !wf.PhaseStart["build"].Equal(before.PhaseStart["build"]) {
		t.Fatalf("started again: %+v / %+v", r, wf)
	}
	// The phase is named as people read it.
	env.State.mu.Lock()
	env.State.Workflow.Phase = "final_checks"
	env.State.mu.Unlock()
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	if r.IsError || r.Display != "running already · Final checks" || !strings.Contains(r.Content, "in its final checks phase:") {
		t.Fatalf("in final checks: %+v", r)
	}
	// Another plan does not replace it: one workflow runs at a time, and
	// the running one is stopped only with the user's say.
	p := writePlan(t, env, "colours.md", "# Colours\n")
	env.Approvals.Record(p)
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/colours.md"})
	if _, wf := env.State.Snapshot(); !r.IsError || wf.PlanFile != ".kyro/plans/tags.md" || wf.Phase != "final_checks" || r.Display != "another is running · Final checks" ||
		r.Content != "A workflow is running (Tags, in Final checks): let it finish, or stop it first with workflow action stop (the user is asked unless their latest message asks for it), before you start another." {
		t.Fatalf("another plan: %+v / %+v", r, wf)
	}
}
