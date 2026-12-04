package tools

import (
	"context"
	"strings"
	"testing"
)

// The user's answer in a plan's box holds until their next message: kept
// for later, no workflow starts for the plan, and approve_plan gives their
// choice back however the model recommends now, without asking again.
func TestKeptPlanIsNotBuiltInTheSameTurn(t *testing.T) {
	env, asked := planEnv(t, "Keep it for later")
	plan := writePlan(t, env, "tags.md", tagsPlan)
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"})
	if r.IsError || r.Display != "approved · kept for later" || !env.Approvals.Approved(plan) {
		t.Fatalf("kept: %+v", r)
	}
	start := map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"}
	r = run(t, env, WorkflowTool{}, start)
	if _, wf := env.State.Snapshot(); !r.IsError || wf != nil || r.Display != "kept for later by the user" ||
		r.Content != "The user chose to keep .kyro/plans/tags.md for later, so no workflow starts for it until their next message: build nothing now, and end your reply with its path and that /build builds it." {
		t.Fatalf("a start after keep: %+v / %+v", r, wf)
	}
	for _, then := range []string{"workflow", "now", ""} {
		r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": then})
		if r.IsError || r.Display != "already chosen · kept for later" || len(*asked) != 1 || !strings.Contains(r.Content, "chose: keep it for later.") {
			t.Fatalf("then %q after keep: %+v, asked %d", then, r, len(*asked))
		}
	}
	// The user's next message lets it go: what they ask now is done.
	env.State.UserWrote()
	if r := run(t, env, WorkflowTool{}, start); r.IsError {
		t.Fatalf("after the user's next message: %+v", r)
	}
}

// Built now, without a workflow, by the user's choice: no workflow starts
// for that plan until their next message, and the refusal says why. Another
// plan is not held by it.
func TestBuildNowStartsNoWorkflowForThePlan(t *testing.T) {
	env, _ := planEnv(t, "Build it now")
	writePlan(t, env, "tags.md", tagsPlan)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"}); r.IsError || r.Display != "approved · build now" {
		t.Fatalf("built now: %+v", r)
	}
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	if !r.IsError || r.Display != "build now, by the user's choice" ||
		r.Content != "The user chose to build .kyro/plans/tags.md now, without a workflow, so no workflow starts for it until their next message: make the changes it lists yourself, with its tests, then run verify with its checks." {
		t.Fatalf("a start after build now: %+v", r)
	}
	startFrom(t, env, "colours.md", "# Colours\n", nil)
}

// A plan changed after the user kept it is asked about afresh, and a
// workflow chosen then is started in the same turn.
func TestAWorkflowChosenLaterLetsTheKeepGo(t *testing.T) {
	env, asked := planEnv(t, "Keep it for later", "Build it with a workflow")
	writePlan(t, env, "tags.md", tagsPlan)
	run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"})
	writePlan(t, env, "tags.md", tagsPlan+"- `true`: still runs\n")
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"}); r.IsError || len(*asked) != 2 || r.Display != "approved · workflow next" {
		t.Fatalf("asked again: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"}); r.IsError {
		t.Fatalf("the workflow they chose: %+v", r)
	}
}

// Where no one can answer nothing is chosen in a box, so nothing holds: a
// plan approved with then keep can be started as before.
func TestNoOneToAnswerHoldsNoChoice(t *testing.T) {
	env, _ := planEnv(t)
	env.Ask = nil
	writePlan(t, env, "tags.md", tagsPlan)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"}); r.IsError || !strings.Contains(r.Content, "Next: keep it for later.") {
		t.Fatalf("approved without asking: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"}); r.IsError {
		t.Fatalf("started: %+v", r)
	}
}

// Closing the plan box (Esc) is not a choice: the plan is not approved,
// the model builds nothing and may ask again later or end its turn, and
// nothing says the user asked for changes.
func TestClosingThePlanBoxIsNoChoice(t *testing.T) {
	for _, running := range []bool{false, true} {
		env, asked := planEnv(t, NoAnswer)
		plan := writePlan(t, env, "tags.md", tagsPlan)
		if running {
			env.Approvals.Record(plan)
			if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"}); r.IsError {
				t.Fatal(r.Content)
			}
			writePlan(t, env, "tags.md", tagsPlan+"- `true`: again\n")
		}
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
		if !r.IsError || len(*asked) != 1 || r.Display != "closed without a choice" || env.Approvals.Approved(plan) ||
			r.Content != "The user closed the plan box without choosing, so the plan is not approved: build nothing from it. You may ask again later with approve_plan, or end your turn." {
			t.Fatalf("running %v: %+v", running, r)
		}
		if strings.Contains(r.Content+r.Display, "change") || env.State.choice(".kyro/plans/tags.md") != "" {
			t.Fatalf("running %v: closed reads as changes asked, or holds a choice: %+v", running, r)
		}
	}
}

// Esc on the plan box asks for no change: a later version of the plan is
// not shown as a change the user asked for, and has its usual note.
func TestClosedPlanBoxThenChangedPlanIsNotAsAsked(t *testing.T) {
	env, asked := planEnv(t, NoAnswer, "Keep it for later")
	env.PlanReview = true
	writePlan(t, env, "tags.md", tagsPlan)
	// No subagent can start here: the first call has the model review it.
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"}); len(*asked) != 0 || r.Display != "plan review: by the model itself" {
		t.Fatalf("review: %+v", r)
	}
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"}); len(*asked) != 1 || r.Display != "closed without a choice" {
		t.Fatalf("esc: %+v", r)
	}
	writePlan(t, env, "tags.md", tagsPlan+"- `true`: again\n")
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"}); len(*asked) != 2 || r.IsError {
		t.Fatalf("not asked again: %+v", r)
	}
	if q := (*asked)[1].Text; q != "Approve this plan (.kyro/plans/tags.md)?\nReviewed before you see it by Kyro's own checklist (no subagent could start)." {
		t.Fatalf("the box after Esc: %q", q)
	}
}

// One workflow runs at a time: starting the workflow of another plan is
// refused, the running one goes on untouched, nobody is asked, and the
// refusal points to stopping it first. Once stopped, the other starts.
func TestOneWorkflowRunsAtATime(t *testing.T) {
	for _, headless := range []bool{false, true} {
		env, asked := planEnv(t, "Stop it")
		if headless {
			env.Ask = nil
		}
		startFrom(t, env, "a.md", "# A\n", nil)
		env.State.mu.Lock()
		env.State.Workflow.Phase = "review"
		env.State.mu.Unlock()
		b := writePlan(t, env, "b.md", "# B\n")
		env.Approvals.Record(b)
		r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/b.md"})
		if _, wf := env.State.Snapshot(); !r.IsError || wf.PlanFile != ".kyro/plans/a.md" || wf.Phase != "review" || wf.Stopped != "" || len(*asked) != 0 ||
			r.Content != "A workflow is running (A, in Review): let it finish, or stop it first with workflow action stop (the user is asked unless their latest message asks for it), before you start another." {
			t.Fatalf("headless %v: %+v / %+v", headless, r, wf)
		}
		env.UserWords = func() []string { return []string{"stop that workflow and start b"} }
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "stop that workflow"}); r.IsError {
			t.Fatalf("headless %v: stop: %+v", headless, r)
		}
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/b.md"}); r.IsError {
			t.Fatalf("headless %v: b after the stop: %+v", headless, r)
		}
	}
}

// A stop the user negates is no request to stop: "don't stop", "do not
// cancel it", "never stop until". A stop word left standing still is.
func TestNegatedStopIsNoRequest(t *testing.T) {
	for _, s := range []string{
		"don't stop it", "do not stop", "Carry on with the build, don't stop until the tests pass", "never cancel it",
		"don’t stop", "dont stop now", "keep going without stopping", "you must not abort", "please don't ever stop the workflow",
		"don't forget it", "do not leave it", "it shouldn't halt",
		"I don't want the workflow to stop", "I do not want the build to stop now", "Never, ever stop",
		"Whatever you do, do not, under any circumstances, stop the workflow", "Don't, whatever happens, stop it",
		"Please don't let the workflow ever stop",
	} {
		if askedToStop(s) {
			t.Errorf("%q asks for no stop", s)
		}
	}
	for _, s := range []string{
		"stop", "please stop the workflow", "don't continue", "No, stop it", "Stop, don't continue", "don't build that",
		"I want to stop", "cancel it, I don't need it", "don't stop the tests, stop the workflow",
	} {
		if !askedToStop(s) {
			t.Errorf("%q asks to stop", s)
		}
	}
}

// Stopping is asked unless the user's latest message asks for it: an
// earlier one does not count, nor does a negated stop.
func TestStopAsksUnlessTheLatestMessageAsks(t *testing.T) {
	for _, c := range []struct {
		words []string
		asked bool
	}{
		{[]string{"stop the workflow", "actually, let it run"}, true},
		{[]string{"Carry on, don't stop until the tests pass"}, true},
		{[]string{"I don't want the workflow to stop"}, true},
		{[]string{"Whatever you do, do not, under any circumstances, stop the workflow"}, true},
		{[]string{"build it", "stop it now"}, false},
	} {
		env := newEnv(t)
		env.Checks = []string{"true"}
		env.BG = NewBackground()
		var asked []Question
		env.Ask = func(ctx context.Context, q Question) (string, error) {
			asked = append(asked, q)
			return "Stop it", nil
		}
		env.UserWords = func() []string { return c.words }
		startBuild(t, env, nil)
		r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the build is slow"})
		if r.IsError || (len(asked) == 1) != c.asked {
			t.Fatalf("%q: asked %d, %+v", c.words, len(asked), r)
		}
	}
	// Where no one can be asked, a negated stop is refused.
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	env.UserWords = func() []string { return []string{"don't stop it"} }
	startBuild(t, env, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the build is slow"}); !r.IsError || !strings.Contains(r.Content, "a workflow stops only when the user asks for it") {
		t.Fatalf("headless: %+v", r)
	}
}

// approve_plan's description says before what the questions are asked, and
// `then` says that a request for only a plan keeps it, even for big work.
func TestApprovePlanTextsSayWhatComesFirst(t *testing.T) {
	d := (ApprovePlan{}).Description()
	if !strings.HasSuffix(d, " Ask every question (ask_user) before you call it: none stays open in the plan.") || strings.Contains(d, "before:") {
		t.Fatalf("description: %s", d)
	}
	then := ApprovePlan{}.Schema()["properties"].(map[string]any)["then"].(map[string]any)["description"].(string)
	if !strings.HasPrefix(then, "The step you recommend: keep when the user asked only for a plan, even for big work, whatever else fits; otherwise") {
		t.Fatalf("then: %s", then)
	}
}
