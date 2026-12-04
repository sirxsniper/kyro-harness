package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tagsPlan = "# Tags\n## Goal\nTag notes.\n## Checks\n- `true`: it runs\n"

// writePlan writes the plan file .kyro/plans/<name> and returns its path.
func writePlan(t *testing.T, env *Env, name, body string) string {
	t.Helper()
	p := filepath.Join(env.Root, PlansDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A workflow builds an approved plan: started without one it is refused
// with how to plan the work first, the /plan steps where they are given.
func TestStartWithoutAnApprovedPlanIsRefusedWithTheSteps(t *testing.T) {
	env, asked := planEnv(t)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "A website for a hosting company"})
	if !r.IsError || r.Display != "plan it first" || !strings.HasPrefix(r.Content, "Not started: a workflow builds an approved plan, so plan the work first, with these steps (those of /plan), then do what approve_plan's result says (to build it with a workflow, start it with plan_file).\n\n1. Find out what the work is for and who uses it") ||
		!strings.Contains(r.Content, "web_search and web_fetch") || !strings.Contains(r.Content, "one question at a time, with 2 to 4 options") ||
		!strings.Contains(r.Content, "## Facts and decisions (each answer, each default, each fact looked up with its source)") || !strings.HasSuffix(r.Content, "4. Call approve_plan with plan_file and `then` set to workflow.") {
		t.Fatalf("no plan: %+v", r)
	}
	if _, wf := env.State.Snapshot(); wf != nil || len(*asked) != 0 {
		t.Fatalf("nothing started or asked: %+v", wf)
	}
	var what string
	env.PlanSteps = func(w string) string { what = w; return "Plan this work: " + w + "\n\n1. Find out." }
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"}); !r.IsError || what != "Add tags" || !strings.HasSuffix(r.Content, "\n\nPlan this work: Add tags\n\n1. Find out.") {
		t.Fatalf("the /plan steps: %s", r.Content)
	}
	// A plan that is not approved as it is now is not built either.
	writePlan(t, env, "tags.md", tagsPlan)
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	if !r.IsError || r.Content != ".kyro/plans/tags.md is not approved as it is now, and a workflow builds only an approved plan: call approve_plan with plan_file .kyro/plans/tags.md and `then` set to workflow, and do what its result says." || len(*asked) != 0 {
		t.Fatalf("not approved: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": "notes/cli.py"}); !r.IsError || !strings.Contains(r.Content, "a plan file lives under .kyro/plans/") {
		t.Fatalf("not a plan: %s", r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/none.md"}); !r.IsError || !strings.Contains(r.Content, "cannot read the plan") {
		t.Fatalf("missing: %s", r.Content)
	}
	// Approved with then workflow, it starts at build, named for its title.
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.IsError || !strings.Contains(r.Content, "They chose: build it with a workflow. Start it now: workflow action start with plan_file .kyro/plans/tags.md.") {
		t.Fatalf("approved: %+v", r)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"})
	if _, wf := env.State.Snapshot(); r.IsError || wf.Phase != "build" || wf.Goal != "Tags" || wf.PlanFile != ".kyro/plans/tags.md" || len(wf.Results) != 0 || strings.Join(wf.Checks, "|") != "true" {
		t.Fatalf("started: %+v / %+v", r, wf)
	}
}

// approve_plan shows the plan and asks what comes next: build it with a
// workflow, build it now, keep it for later, or the user's own words to
// change it; the one the model recommends is marked.
func TestApprovePlanAsksWhatComesNext(t *testing.T) {
	for answer, want := range map[string]struct{ display, next string }{
		"Build it with a workflow": {"approved · workflow next", "They chose: build it with a workflow. Start it now: workflow action start with plan_file .kyro/plans/tags.md."},
		"Build it now":             {"approved · build now", "They chose: build it now, without a workflow. Make the changes it lists and nothing more, with its tests; then run verify with its checks and fix what fails until it passes."},
		"Keep it for later":        {"approved · kept for later", "They chose: keep it for later. Build nothing now, and end your reply with its path and that /build builds it."},
	} {
		env, asked := planEnv(t, answer)
		plan := writePlan(t, env, "tags.md", tagsPlan)
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "now"})
		if r.IsError || r.Display != want.display || !strings.HasPrefix(r.Content, "The user approved .kyro/plans/tags.md (") || !strings.HasSuffix(r.Content, "). "+want.next) || !env.Approvals.Approved(plan) {
			t.Fatalf("%s: %+v", answer, r)
		}
		q := (*asked)[0]
		if q.Header != "Plan" || q.Show != tagsPlan || q.Text != "Approve this plan (.kyro/plans/tags.md)?" ||
			strings.Join(q.Options, "|") != "Build it with a workflow|Build it now|Keep it for later" ||
			strings.Join(q.Details, "|") != "build, critique, review, fix, final checks; recommended for bigger work|no workflow; recommended for small work|approved as it is; /build builds it" ||
			q.Recommended != 1 || q.Other != "Change it" || q.OtherDetail != "say what to change" {
			t.Fatalf("%s: the question: %+v", answer, q)
		}
	}
	// No recommendation: nothing marked. The user's own words change it.
	env, asked := planEnv(t, "Add a status page", "")
	plan := writePlan(t, env, "tags.md", tagsPlan)
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"})
	if !r.IsError || r.Display != "changes asked" || r.Content != "The user did not approve the plan. Their answer: Add a status page\nChange the plan file as they say, then call approve_plan again." || env.Approvals.Approved(plan) || (*asked)[0].Recommended != -1 {
		t.Fatalf("changes asked: %+v", r)
	}
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"}); !r.IsError || r.Display != "closed without a choice" || env.Approvals.Approved(plan) {
		t.Fatalf("an empty answer approves nothing: %+v", r)
	}
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "later"}); !r.IsError || r.Content != "then is workflow, now or keep; nothing was asked" || len(*asked) != 2 {
		t.Fatalf("a wrong then: %+v", r)
	}
}

// Built now, without a workflow, a plan whose Checks name a script not
// written yet says once which to write first and how each is written; a
// workflow is told in its own start, and a script already there is not
// asked for.
func TestBuildNowWritesTheCheckScriptsFirst(t *testing.T) {
	const scriptPlan = "# Tags\n## Goal\nTag notes.\n## Checks\n- `go test ./...`: the tests pass\n- `sh .kyro/checks/x.sh`: tags are listed\n"
	scripts := " Write these check scripts first, as the plan's Checks say: .kyro/checks/x.sh. Each exits 0 only when what it checks holds, makes its temporary files with d=$(TMPDIR=\"${KYRO_TMP:-/tmp}\" mktemp -d) and removes them with trap 'rm -rf \"$d\"' EXIT, so a failing run leaves nothing behind."
	for answer, want := range map[string]bool{"Build it now": true, "Build it with a workflow": false, "Keep it for later": false} {
		env, _ := planEnv(t, answer)
		writePlan(t, env, "tags.md", scriptPlan)
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "now"})
		if r.IsError || strings.HasSuffix(r.Content, scripts) != want || strings.Contains(r.Content, "check script") != want || strings.Count(r.Content, "check script") > 1 || strings.Contains(r.Content, "locked") {
			t.Fatalf("%s: %+v", answer, r)
		}
	}
	// Where no one can answer, with the limits of /plan: the scripts come
	// before the limits end.
	env, asked := planEnv(t)
	env.Ask, env.Command, env.LiftLimits = nil, "plan", func() {}
	writePlan(t, env, "tags.md", scriptPlan)
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "now"})
	if r.IsError || len(*asked) != 0 || !strings.HasSuffix(r.Content, "Next: "+nextStep(".kyro/plans/tags.md", "now")+scripts+" The limits of /plan end here: every tool is yours again.") {
		t.Fatalf("headless: %+v", r)
	}
	// Approved before, where no limits hold: the step given comes with them.
	env.LiftLimits = nil
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "now"})
	if r.Display != "already approved" || r.Content != "The user already approved this plan as it is. Next: "+nextStep(".kyro/plans/tags.md", "now")+scripts {
		t.Fatalf("approved before: %+v", r)
	}
	// Written already, the script is not asked for.
	os.MkdirAll(filepath.Join(env.Root, ".kyro", "checks"), 0o755)
	os.WriteFile(filepath.Join(env.Root, ".kyro", "checks", "x.sh"), []byte("exit 0\n"), 0o644)
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "now"})
	if r.Content != "The user already approved this plan as it is. Next: "+nextStep(".kyro/plans/tags.md", "now") || strings.Contains(r.Content, "script") {
		t.Fatalf("written already: %+v", r)
	}
}

// Where no one can answer nothing is asked: the approval is recorded and
// the next step is the one the model gave, else keep for /plan and a
// workflow when the user asked for one.
func TestApprovePlanWithoutAsking(t *testing.T) {
	for _, c := range []struct{ name, then, command, words, next string }{
		{"given", "now", "plan", "", "now"},
		{"plan", "", "plan", "/plan use a workflow panel", "keep"},
		{"build", "", "build", "", "workflow"},
		{"goal", "", "goal", "", "workflow"},
		{"asked", "", "", "Use a workflow: build a site", "workflow"},
		{"plain", "", "", "plan a site", "keep"},
	} {
		env, asked := planEnv(t)
		ask := env.Ask
		env.Ask = nil
		env.Command = c.command
		env.UserWords = func() []string { return []string{c.words} }
		plan := writePlan(t, env, "tags.md", tagsPlan)
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": c.then})
		if r.IsError || !strings.HasSuffix(r.Content, "). Next: "+nextStep(".kyro/plans/tags.md", c.next)) || !env.Approvals.Approved(plan) || len(*asked) != 0 {
			t.Fatalf("%s: %+v", c.name, r)
		}
		// With someone to answer, the same plan changed is put to them.
		env.Ask = ask
		writePlan(t, env, "tags.md", tagsPlan+"\n")
		if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": c.then}); r.IsError || len(*asked) != 1 || !strings.Contains(r.Content, " They chose: ") {
			t.Fatalf("%s, asked: %+v", c.name, r)
		}
	}
}

// Approved in /plan to be built, the command's limits end; kept for later,
// they stay.
func TestApprovalToBuildLiftsTheCommandsLimits(t *testing.T) {
	for answer, lifts := range map[string]bool{"Build it with a workflow": true, "Build it now": true, "Keep it for later": false} {
		env, _ := planEnv(t, answer)
		env.Command = "plan"
		lifted := false
		env.LiftLimits = func() { lifted = true }
		writePlan(t, env, "tags.md", tagsPlan)
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"})
		if r.IsError || lifted != lifts || strings.HasSuffix(r.Content, " The limits of /plan end here: every tool is yours again.") != lifts {
			t.Fatalf("%s: lifted %v: %s", answer, lifted, r.Content)
		}
	}
}

// A plan approved before (kept for later, in this session or an earlier one)
// is still asked about in /plan: the user chooses what comes next, unreviewed
// since it is approved, and the limits end once they choose to build. Where
// no command limits hold, it is not asked again and goes on to the step the
// model gives; with no step given, the user is asked what comes next.
func TestAnApprovedPlanInPlanModeIsAskedWhatComesNext(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil, "Build it with a workflow", "Keep it for later", "Build it now")
	env.Command = "plan"
	lifted := 0
	env.LiftLimits = func() { lifted++ }
	plan := writePlan(t, env, "tags.md", tagsPlan)
	if err := env.Approvals.Record(plan); err != nil {
		t.Fatal(err)
	}
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.IsError || lifted != 1 || len(*asked) != 1 || len(*tasks) != 0 || r.Display != "approved · workflow next" ||
		!strings.HasSuffix(r.Content, "They chose: build it with a workflow. Start it now: workflow action start with plan_file .kyro/plans/tags.md. The limits of /plan end here: every tool is yours again.") {
		t.Fatalf("asked: %+v, lifted %d, reviews %d", r, lifted, len(*tasks))
	}
	q := (*asked)[0]
	if q.Show != tagsPlan || q.Text != "Approve this plan (.kyro/plans/tags.md)?\nApproved already: choose what comes next." ||
		strings.Join(q.Options, "|") != "Build it with a workflow|Build it now|Keep it for later" || q.Recommended != 0 {
		t.Fatalf("the question: %+v", q)
	}
	// Kept for later again, the limits stay and it stays approved.
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.IsError || lifted != 1 || len(*asked) != 2 || !env.Approvals.Approved(plan) || !strings.HasSuffix(r.Content, "They chose: keep it for later. Build nothing now, and end your reply with its path and that /build builds it.") {
		t.Fatalf("kept: %+v, lifted %d", r, lifted)
	}
	// The user's answer holds until their next message: the step the model
	// gives does not replace it, and no workflow starts for the plan.
	env.LiftLimits = nil
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.IsError || r.Display != "already chosen · kept for later" || len(*asked) != 2 ||
		r.Content != "The user already approved this plan as it is and chose: keep it for later. Build nothing now, and end your reply with its path and that /build builds it. Their choice holds until their next message." {
		t.Fatalf("kept, then workflow: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md"}); !r.IsError || r.Display != "kept for later by the user" {
		t.Fatalf("kept, then a start: %+v", r)
	}
	// Once the user writes again and the limits have ended, nothing is
	// asked: the step the model gives comes next.
	env.State.UserWrote()
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
	if r.Content != "The user already approved this plan as it is. Next: build it with a workflow. Start it now: workflow action start with plan_file .kyro/plans/tags.md." || r.Display != "already approved" || len(*asked) != 2 {
		t.Fatalf("approved before, no limits: %+v", r)
	}
	// No step given: the user is asked once what comes next, unreviewed.
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"})
	if r.IsError || len(*asked) != 3 || len(*tasks) != 0 || r.Display != "approved · build now" ||
		!strings.HasSuffix(r.Content, "They chose: "+nextStep(".kyro/plans/tags.md", "now")) {
		t.Fatalf("no step given: %+v", r)
	}
	q = (*asked)[2]
	if q.Text != "Approve this plan (.kyro/plans/tags.md)?\nApproved already: choose what comes next." ||
		strings.Join(q.Options, "|") != "Build it with a workflow|Build it now|Keep it for later" || q.Recommended != -1 {
		t.Fatalf("no step given, the question: %+v", q)
	}
	// Where no one can answer nothing is asked: the default comes next.
	env.State.UserWrote()
	env.Ask = nil
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"}); r.IsError || len(*asked) != 3 ||
		!strings.HasSuffix(r.Content, "Next: "+nextStep(".kyro/plans/tags.md", "keep")) {
		t.Fatalf("no step given, headless: %+v", r)
	}
}

// plan_review decides whether a fresh reviewer reads the plan before the
// user is asked: off, the user sees it at once; on, it is reviewed first,
// and the review is named in the question.
func TestPlanReviewSetting(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil)
	env.PlanReview = false
	plan := writePlan(t, env, "tags.md", tagsPlan)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"}); r.IsError || len(*tasks) != 0 || len(*asked) != 1 || (*asked)[0].Text != "Approve this plan (.kyro/plans/tags.md)?" || !env.Approvals.Approved(plan) {
		t.Fatalf("off: %+v, tasks %d", r, len(*tasks))
	}
	env, asked, tasks = reviewEnv(t, nil)
	plan = writePlan(t, env, "tags.md", tagsPlan)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md"}); r.IsError || len(*tasks) != 1 || len(*asked) != 1 || !env.Approvals.Approved(plan) ||
		!strings.Contains((*tasks)[0], "Review the plan file .kyro/plans/tags.md before it is built") || (*asked)[0].Show != tagsPlan ||
		(*asked)[0].Text != "Approve this plan (.kyro/plans/tags.md)?\nReviewed before you see it: a fresh reviewer found nothing to fix." {
		t.Fatalf("on: %+v, tasks %q", r, *tasks)
	}
}

// In /plan a critic is never started for the plan; a reviewer is when the
// user asks for one, unless Kyro reviews the plan itself (plan_review on).
func TestPlanModeReviewersAndCritics(t *testing.T) {
	env := newEnv(t)
	env.Command = "plan"
	started := 0
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { started++; return "Verdict: Ready", nil }
	if r := run(t, env, AgentTool{}, map[string]any{"role": "critic", "task": "break the plan"}); !r.IsError || r.Display != "a plan is not critiqued" || started != 0 {
		t.Fatalf("critic: %+v", r)
	}
	if r := run(t, env, AgentTool{}, map[string]any{"role": "reviewer", "task": "review the plan"}); r.IsError || started != 1 {
		t.Fatalf("a reviewer the user asked for: %+v", r)
	}
	env.PlanReview = true
	if r := run(t, env, AgentTool{}, map[string]any{"role": "reviewer", "task": "review the plan"}); !r.IsError || !strings.Contains(r.Content, "Kyro reviews the plan itself. When the plan is written, call approve_plan:") || started != 1 {
		t.Fatalf("plan_review on: %+v", r)
	}
}

// Once the user approved a plan, a later change by the model is reviewed
// again, by a fresh reviewer who is not given the findings the user has
// already seen dealt with; when it finds nothing, the user is told the plan
// changed since they approved it and was reviewed again.
func TestChangeAfterApprovalIsReviewedByAFreshReviewer(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking: the delete step skips list.", "Verdict: Ready\nNo findings."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n"), 0o644)
	if r := approve(env); !r.IsError || len(*tasks) != 1 {
		t.Fatalf("reviewed: %s", r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Changes\n- delete, then list\n"), 0o644)
	if r := approve(env); r.IsError || len(*asked) != 1 {
		t.Fatalf("approved: %s", r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Changes\n- delete, then list\n- a new step\n"), 0o644)
	r := approve(env)
	if r.IsError || len(*tasks) != 2 || len(*asked) != 2 || !env.Approvals.Approved(plan) {
		t.Fatalf("reviewed afresh, then asked: %s / tasks %d", r.Content, len(*tasks))
	}
	if task := (*tasks)[1]; strings.Contains(task, "an earlier review") || strings.Contains(task, "skips list") {
		t.Fatalf("a fresh reviewer: %q", task)
	}
	if q := (*asked)[1].Text; q != "Approve this plan (.kyro/plans/x.md)?\nChanged since you approved it and reviewed again: a fresh reviewer found nothing to fix." {
		t.Fatalf("the user is told: %q", q)
	}
}

// A change the user asked for comes straight back to them: no reviewer
// between, and the question says so.
func TestChangeTheUserAskedForComesStraightBack(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil, "Change it", "Approve")
	plan := writePlan(t, env, "tags.md", tagsPlan)
	args := map[string]any{"plan_file": ".kyro/plans/tags.md"}
	r := run(t, env, ApprovePlan{}, args)
	if !r.IsError || r.Display != "changes asked" || !strings.Contains(r.Content, "Their answer: Change it\nChange the plan file as they say, then call approve_plan again.") {
		t.Fatalf("sent back: %+v", r)
	}
	os.WriteFile(plan, []byte(tagsPlan+"## Risks\n- none\n"), 0o644)
	if r := run(t, env, ApprovePlan{}, args); r.IsError {
		t.Fatal(r.Content)
	}
	if len(*tasks) != 1 || len(*asked) != 2 || !strings.Contains((*asked)[1].Text, "Changed since you last saw it, as you asked; not reviewed again.") {
		t.Fatalf("asked at once: tasks %d, %+v", len(*tasks), *asked)
	}
	if !env.Approvals.Approved(plan) {
		t.Fatal("approved")
	}
}

// Put up again unchanged after a review that found something, the plan
// goes to the user told it has not changed since, with what the review
// noted.
func TestPlanUnchangedSinceItsReviewIsSaidToBeUnchanged(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	writePlan(t, env, "tags.md", tagsPlan)
	args := map[string]any{"plan_file": ".kyro/plans/tags.md"}
	if r := run(t, env, ApprovePlan{}, args); !r.IsError || !strings.Contains(r.Content, "Then call approve_plan again.") {
		t.Fatalf("round 1 finds something: %s", r.Content)
	}
	if r := run(t, env, ApprovePlan{}, args); r.IsError || len(*tasks) != 1 || len(*asked) != 1 {
		t.Fatalf("no second round: %s / %q", r.Content, *tasks)
	}
	if q := (*asked)[0].Text; !strings.Contains(q, "Reviewed once. The plan has not changed since the review (Not ready, 1 finding), which still notes:\n- Blocking, Tests: nothing covers an empty store.") || strings.Contains(q, "dealt with") {
		t.Fatalf("the user is told: %q", q)
	}
}

// The step agents are told where the approved plan is, and the checks one
// per line.
func TestBriefNamesThePlanAndItsChecks(t *testing.T) {
	env := newEnv(t)
	env.Agents = func() int { return 1 }
	var task string
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	env.SpawnBackground = func(role, t, title string) (BackgroundItem, error) { task = t; return BackgroundItem{ID: 1}, nil }
	r := startFrom(t, env, "tags.md", "# Tags\n## Goal\nTag notes.\n## Checks\n- `test -f README.md`\n- `sh .kyro/checks/tags.sh`: tag works\n", map[string]any{"goal": "Add tags", "checks": []any{"python3 -m unittest -q"}})
	if strings.Contains(r.Content, "Write these check scripts first") {
		t.Fatalf("a builder is told in its brief, not the main agent: %s", r.Content)
	}
	if r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"}); r.IsError {
		t.Fatal(r.Content)
	}
	if !strings.Contains(task, "- Goal: Add tags\n- The approved plan: .kyro/plans/tags.md (read it)\n") || strings.Contains(task, "as approved:") {
		t.Fatalf("the plan file:\n%s", task)
	}
	if !strings.Contains(task, "- The checks every verify runs:\n  - `python3 -m unittest -q`\n  - `test -f README.md`\n  - `sh .kyro/checks/tags.sh`\n") ||
		!strings.Contains(task, "- Write these check scripts first, as the plan's Checks say: .kyro/checks/tags.sh.") {
		t.Fatalf("one check per line, and the scripts to write:\n%s", task)
	}
}

// The texts say a workflow builds an approved plan, and how it is planned.
func TestWorkflowTextsSayItBuildsAnApprovedPlan(t *testing.T) {
	if d := (WorkflowTool{}).Description(); !strings.HasPrefix(d, "Build an approved plan through its phases: build, critique, review, fix, final_checks. start with plan_file begins at build;") || strings.Contains(d, "begins at plan") {
		t.Fatal(d)
	}
	props := WorkflowTool{}.Schema()["properties"].(map[string]any)
	if d := props["plan_file"].(map[string]any)["description"]; d != "start: the approved plan file." {
		t.Fatalf("plan_file: %v", d)
	}
	if p := props["phase"].(map[string]any)["enum"].([]string); strings.Join(p, "|") != "build|critique|review|fix|final_checks|done" {
		t.Fatalf("phases: %q", p)
	}
	then := ApprovePlan{}.Schema()["properties"].(map[string]any)["then"].(map[string]any)
	if strings.Join(then["enum"].([]string), "|") != "workflow|now|keep" || then["description"] != "The step you recommend: keep when the user asked only for a plan, even for big work, whatever else fits; otherwise workflow for bigger work, now for small." {
		t.Fatalf("then: %+v", then)
	}
	if _, ok := phaseHint["plan"]; ok {
		t.Fatal("no plan phase")
	}
	for _, text := range []string{planSteps, nextStep("x", "workflow"), nextStep("x", "now"), nextStep("x", "keep"), (ApprovePlan{}).Description()} {
		if strings.ContainsAny(text, "—–") {
			t.Fatalf("no long dashes: %s", text)
		}
	}
}
