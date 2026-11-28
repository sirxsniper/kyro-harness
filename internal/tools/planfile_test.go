package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tagsPlan = "# Tags\n## Goal\nTag notes.\n## Checks\n- `true`: it runs\n"

// startPlanning starts a workflow at the plan phase and writes its plan file.
func startPlanning(t *testing.T, env *Env, body string) string {
	t.Helper()
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"}); r.IsError {
		t.Fatal(r.Content)
	}
	plan := filepath.Join(env.Root, PlansDir, "tags.md")
	if err := os.WriteFile(plan, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return plan
}

func advanceToBuild(t *testing.T, env *Env, args map[string]any) Result {
	t.Helper()
	a := map[string]any{"action": "advance", "phase": "build"}
	for k, v := range args {
		a[k] = v
	}
	return run(t, env, WorkflowTool{}, a)
}

// An advance from plan that names the plan file has the file reviewed and
// shows the user the file itself, not the model's summary of it; the
// approval is recorded and the workflow builds that file.
func TestAdvanceWithPlanFileShowsAndRecordsTheFile(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil)
	plan := startPlanning(t, env, tagsPlan)
	r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	if len(*tasks) != 1 || !strings.Contains((*tasks)[0], "Review the plan file .kyro/plans/tags.md before it is built") {
		t.Fatalf("the reviewer is given the file: %q", *tasks)
	}
	if len(*asked) != 1 || (*asked)[0].Show != tagsPlan || !strings.HasPrefix((*asked)[0].Text, "Approve this plan (.kyro/plans/tags.md)?") {
		t.Fatalf("the user sees the file: %+v", *asked)
	}
	_, wf := env.State.Snapshot()
	if wf.Phase != "build" || wf.PlanFile != ".kyro/plans/tags.md" || wf.Results["plan"] != tagsPlan || !env.Approvals.Approved(plan) {
		t.Fatalf("recorded: %+v approved %v", wf, env.Approvals.Approved(plan))
	}
}

// A result that names one plan file is taken as naming it; a result that
// names two is the plan itself, as before.
func TestAdvanceFindsThePlanFileInTheResult(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil)
	plan := startPlanning(t, env, tagsPlan)
	r := advanceToBuild(t, env, map[string]any{"result": "Plan written to .kyro/plans/tags.md (reviewed .kyro/plans/missing.md too)."})
	if r.IsError {
		t.Fatal(r.Content)
	}
	_, wf := env.State.Snapshot()
	if len(*tasks) != 1 || !strings.Contains((*tasks)[0], "the plan file .kyro/plans/tags.md") || (*asked)[0].Show != tagsPlan ||
		wf.PlanFile != ".kyro/plans/tags.md" || !env.Approvals.Approved(plan) {
		t.Fatalf("the one existing file is the plan: tasks %q, asked %+v, wf %+v", *tasks, *asked, wf)
	}

	env, asked, _ = reviewEnv(t, nil)
	startPlanning(t, env, tagsPlan)
	os.WriteFile(filepath.Join(env.Root, PlansDir, "other.md"), []byte("# Other\n"), 0o644)
	result := "Two plans: .kyro/plans/tags.md and .kyro/plans/other.md."
	if r := advanceToBuild(t, env, map[string]any{"result": result}); r.IsError {
		t.Fatal(r.Content)
	}
	if _, wf := env.State.Snapshot(); (*asked)[0].Show != result || wf.PlanFile != "" {
		t.Fatalf("two files: the result is the plan: %+v / %+v", (*asked)[0], wf)
	}
}

// A plan_file that is not a plan, or is not there, is refused.
func TestAdvanceRefusesAWrongPlanFile(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	startPlanning(t, env, tagsPlan)
	if r := advanceToBuild(t, env, map[string]any{"plan_file": "notes/cli.py", "result": "x"}); !r.IsError || !strings.Contains(r.Content, "a plan file lives under .kyro/plans/") {
		t.Fatalf("not a plan: %s", r.Content)
	}
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/none.md", "result": "x"}); !r.IsError || !strings.Contains(r.Content, "cannot read the plan") {
		t.Fatalf("missing: %s", r.Content)
	}
}

// The question follows the file, not the summary: a file left as it was
// under a summary that says the findings are dealt with goes to the user
// told it has not changed since the review, with what the review noted.
func TestPlanFileUnchangedUnderANewSummaryIsSaidToBeUnchanged(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	startPlanning(t, env, tagsPlan)
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"}); !r.IsError || !strings.Contains(r.Content, "advance to build again with plan_file") {
		t.Fatalf("round 1 finds something: %s", r.Content)
	}
	r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Revised plan in .kyro/plans/tags.md, addressing all review findings."})
	if r.IsError || len(*tasks) != 1 || len(*asked) != 1 {
		t.Fatalf("no second round: %s / %q", r.Content, *tasks)
	}
	if q := (*asked)[0].Text; !strings.Contains(q, "Reviewed once. The plan has not changed since the review (Not ready, 1 finding), which still notes:\n- Blocking, Tests: nothing covers an empty store.") || strings.Contains(q, "dealt with") {
		t.Fatalf("the user is told: %q", q)
	}
}

// A plan reviewed once, then edited under the same summary, goes to the
// user without a second review, said to have been changed after it.
func TestPlanFileEditedAfterItsReviewIsSaidToHaveChanged(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Ready after fixes\n- Should fix, Tests: nothing covers an empty store."},
	})
	plan := startPlanning(t, env, tagsPlan)
	summary := map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"}
	advanceToBuild(t, env, summary)
	os.WriteFile(plan, []byte(tagsPlan+"## Tests\n- an empty store\n"), 0o644)
	if r := advanceToBuild(t, env, summary); r.IsError || len(*tasks) != 1 {
		t.Fatalf("no second round: %s / %q", r.Content, *tasks)
	}
	if q := (*asked)[0].Text; strings.Contains(q, "has not changed") || !strings.Contains(q, "was dealt with in the plan after it") {
		t.Fatalf("%q", q)
	}
}

// A change the user asked for comes straight back to them: no reviewer
// between, and the question says so.
func TestChangeTheUserAskedForComesStraightBack(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil, "Change it", "Approve")
	plan := startPlanning(t, env, tagsPlan)
	args := map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"}
	r := advanceToBuild(t, env, args)
	if !r.IsError || r.Display != "plan sent back" || !strings.Contains(r.Content, "Their answer: Change it\nChange the plan file as they say, then advance to build again with plan_file.") {
		t.Fatalf("sent back: %+v", r)
	}
	os.WriteFile(plan, []byte(tagsPlan+"## Risks\n- none\n"), 0o644)
	if r := advanceToBuild(t, env, args); r.IsError {
		t.Fatal(r.Content)
	}
	if len(*tasks) != 1 || len(*asked) != 2 || !strings.Contains((*asked)[1].Text, "Changed since you last saw it, as you asked; not reviewed again.") {
		t.Fatalf("asked at once: tasks %d, %+v", len(*tasks), *asked)
	}
	if !env.Approvals.Approved(plan) {
		t.Fatal("approved")
	}
}

// Before the user has seen the plan, the model's fix of a review's findings
// goes to them with no round to confirm it; once they approved it, a change
// the model makes in build is reviewed again: approve_plan and the advance
// share the file's review.
func TestFixesBeforeTheUserSawThePlanGoStraightToThem(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking: a.", "Verdict: Not ready\n- Blocking: b."},
	})
	plan := startPlanning(t, env, tagsPlan)
	args := map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"}
	if r := advanceToBuild(t, env, args); !r.IsError || len(*tasks) != 1 || !strings.Contains(r.Content, "(round 1: a fresh reviewer)") {
		t.Fatalf("round 1: %s", r.Content)
	}
	os.WriteFile(plan, []byte(tagsPlan+"v2\n"), 0o644)
	r := advanceToBuild(t, env, args)
	if _, wf := env.State.Snapshot(); r.IsError || len(*tasks) != 1 || len(*asked) != 1 || wf.Phase != "build" || !env.Approvals.Approved(plan) {
		t.Fatalf("the fixes go to the user: %s / tasks %d", r.Content, len(*tasks))
	}
	os.WriteFile(plan, []byte(tagsPlan+"v3\n"), 0o644)
	r = (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": ".kyro/plans/tags.md"})
	if !r.IsError || len(*tasks) != 2 || len(*asked) != 1 || !strings.Contains(r.Content, "(round 2: a fresh reviewer)") || !strings.Contains(r.Content, "Blocking: b.") {
		t.Fatalf("a change after approval is reviewed again: %s", r.Content)
	}
	if task := (*tasks)[1]; strings.Contains(task, "an earlier review") || strings.Contains(task, "Blocking: a.") {
		t.Fatalf("reviewed afresh: %q", task)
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

// An inline plan reaches the step agents whole, and the checks are listed
// one per line.
func TestInlinePlanReachesTheBriefWhole(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Agents = func() int { return 1 }
	var task string
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	env.SpawnBackground = func(role, t, title string) (BackgroundItem, error) { task = t; return BackgroundItem{ID: 1}, nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags", "checks": []any{"python3 -m unittest -q", "test -f README.md"}})
	plan := "# Tags\n## Goal\nTag notes.\n## Changes\n- notes/cli.py: the tag command\n- README.md: the tag line\n## Risks\n- the last line of the plan"
	toBuildWith(t, env, plan)
	if r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"}); r.IsError {
		t.Fatal(r.Content)
	}
	if !strings.Contains(task, "- The plan, as approved:\n"+plan+"\n") {
		t.Fatalf("the whole plan:\n%s", task)
	}
	if !strings.Contains(task, "- The checks every verify runs:\n  - `python3 -m unittest -q`\n  - `test -f README.md`\n") {
		t.Fatalf("one check per line:\n%s", task)
	}
}

// The texts say how a plan file goes up for approval.
func TestPlanPhaseTextsNameThePlanFile(t *testing.T) {
	h := phaseHint["plan"]
	for _, want := range []string{
		"write the plan to .kyro/plans/<short-kebab-name>.md",
		"## Checks (one per line as - `command`: what it proves:",
		"each failing now and passing once the work is done",
		"the fewest that cover each behaviour and each error once",
		"Do not build or run prototypes, probes or measurements in this phase: decide from reading, and put what only the build can settle under Risks.",
		"an expected output of code that already exists comes from running it on throwaway data under $KYRO_TMP, never from guessing",
		"which the builder writes first in build); ## Risks. Keep it short, a screen or two: decisions and what changes in each file, not the code itself. In this phase write only the plan file.",
		"is not open: follow it and list it under Decisions as a default",
		"advance to build with plan_file set to that file and a one-line result",
		"The user approves the file itself.",
	} {
		if !strings.Contains(h, want) {
			t.Fatalf("%q is not in the plan hint: %s", want, h)
		}
	}
	if strings.ContainsAny(h, "—–") {
		t.Fatalf("no long dashes: %s", h)
	}
	schema := WorkflowTool{}.Schema()["properties"].(map[string]any)["plan_file"].(map[string]any)["description"]
	if schema != "start: an approved plan under .kyro/plans/; advance from plan: the plan file you wrote." {
		t.Fatalf("plan_file: %v", schema)
	}
	// A reviewer the model starts for its own plan is refused, and told how
	// the plan goes up instead.
	env := newEnv(t)
	env.AutoApprove = true
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	if r := run(t, env, AgentTool{}, map[string]any{"role": "reviewer", "task": "review the plan"}); !r.IsError || !strings.Contains(r.Content, "advance to build with plan_file set to the plan you wrote:") {
		t.Fatalf("refused: %s", r.Content)
	}
}

// A result longer than a line, after a review that found something, says
// what changed since the review: its first line goes with the question.
func TestLongResultSaysWhatChangedSinceTheReview(t *testing.T) {
	env, asked, _ := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	plan := startPlanning(t, env, tagsPlan)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	os.WriteFile(plan, []byte(tagsPlan+"## Tests\n- an empty store\n"), 0o644)
	result := "Revised plan in .kyro/plans/tags.md: the empty store is covered.\n- Tests: an empty store\n- Risks: none"
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": result}); r.IsError {
		t.Fatal(r.Content)
	}
	if q := (*asked)[0].Text; !strings.Contains(q, "\nWhat changed since the review: Revised plan in .kyro/plans/tags.md: the empty store is covered. …") {
		t.Fatalf("%q", q)
	}
	env, asked, _ = reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	plan = startPlanning(t, env, tagsPlan)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	os.WriteFile(plan, []byte(tagsPlan+"## Tests\n- an empty store\n"), 0o644)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	if q := (*asked)[0].Text; strings.Contains(q, "What changed") {
		t.Fatalf("a one-line result adds nothing: %q", q)
	}
}

// A plan the user approved while planning stays the workflow's plan: an
// advance whose result names another plan file, or that one and another,
// is neither reviewed nor put to the user again.
func TestPlanApprovedWhilePlanningStaysThePlan(t *testing.T) {
	for _, result := range []string{
		"The approved plan replaces .kyro/plans/old.md.",
		"Built from .kyro/plans/x.md, which replaces .kyro/plans/old.md.",
	} {
		env, asked, tasks := reviewEnv(t, nil)
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"}); r.IsError {
			t.Fatal(r.Content)
		}
		x := "# X\n## Checks\n- `true`: it runs\n"
		os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte(x), 0o644)
		os.WriteFile(filepath.Join(env.Root, PlansDir, "old.md"), []byte("# Old\n## Checks\n- `false`: never\n"), 0o644)
		if r := approve(env); r.IsError || len(*asked) != 1 || len(*tasks) != 1 {
			t.Fatalf("approved: %s", r.Content)
		}
		if r := advanceToBuild(t, env, map[string]any{"result": result}); r.IsError {
			t.Fatalf("%q: %s", result, r.Content)
		}
		_, wf := env.State.Snapshot()
		if len(*tasks) != 1 || len(*asked) != 1 {
			t.Fatalf("%q: reviewed or asked again: tasks %q, asked %+v", result, *tasks, *asked)
		}
		if wf.Phase != "build" || wf.PlanFile != ".kyro/plans/x.md" || wf.Results["plan"] != x || strings.Join(wf.Checks, "|") != "true" {
			t.Fatalf("%q: the approved plan is built: %+v", result, wf)
		}
	}
}

// The first time the user sees a plan, nothing has changed since a review:
// a longer result adds no such line.
func TestFirstQuestionSaysNothingChangedSinceTheReview(t *testing.T) {
	env, asked, _ := reviewEnv(t, nil)
	startPlanning(t, env, tagsPlan)
	result := "Plan in .kyro/plans/tags.md.\n- Tests: an empty store\n- Risks: none"
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": result}); r.IsError {
		t.Fatal(r.Content)
	}
	if q := (*asked)[0].Text; strings.Contains(q, "What changed") {
		t.Fatalf("nothing was reviewed with findings or shown before: %q", q)
	}
}

// A plan that goes back to the user after their 'Change it' says what the
// model changed, from the first line of its result.
func TestChangedPlanSaysWhatChangedSinceTheUserSawIt(t *testing.T) {
	env, asked, _ := reviewEnv(t, nil, "Change it", "Approve")
	plan := startPlanning(t, env, tagsPlan)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	os.WriteFile(plan, []byte(tagsPlan+"## Risks\n- none\n"), 0o644)
	result := "Risks added to .kyro/plans/tags.md, as asked.\n- Risks: none"
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": result}); r.IsError {
		t.Fatal(r.Content)
	}
	if q := (*asked)[1].Text; !strings.Contains(q, "\nWhat changed since the review: Risks added to .kyro/plans/tags.md, as asked. …") {
		t.Fatalf("%q", q)
	}
}

// An empty answer to an inline plan's question is not an approval.
func TestEmptyAnswerDoesNotApproveAnInlinePlan(t *testing.T) {
	env, asked, _ := reviewEnv(t, nil, "", "")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"}); r.IsError {
		t.Fatal(r.Content)
	}
	r := advanceToBuild(t, env, map[string]any{"result": "# Tags\n## Changes\n- notes/cli.py: the tag command"})
	if !r.IsError || r.Display != "plan sent back" || !strings.Contains(r.Content, "Their answer: (no answer)\n") || len(*asked) != 1 {
		t.Fatalf("sent back: %+v", r)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "plan" {
		t.Fatalf("still planning: %s", wf.Phase)
	}
}

// An empty answer to a plan file's question is not an approval either, and
// records nothing.
func TestEmptyAnswerDoesNotApproveAPlanFile(t *testing.T) {
	env, _, _ := reviewEnv(t, nil, "")
	plan := startPlanning(t, env, tagsPlan)
	r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	if !r.IsError || !strings.Contains(r.Content, "Their answer: (no answer)\n") || env.Approvals.Approved(plan) {
		t.Fatalf("sent back: %+v, approved %v", r, env.Approvals.Approved(plan))
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "plan" {
		t.Fatalf("still planning: %s", wf.Phase)
	}
}

// Once an advance has named the plan file, a later advance whose result
// also mentions another plan file goes on with the same file, not with the
// result as an inline plan.
func TestPlanFileNamedEarlierStaysThePlan(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	plan := startPlanning(t, env, tagsPlan)
	os.WriteFile(filepath.Join(env.Root, PlansDir, "old.md"), []byte("# Old\n## Checks\n- `false`: never\n"), 0o644)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	os.WriteFile(plan, []byte(tagsPlan+"## Tests\n- an empty store\n"), 0o644)
	if r := advanceToBuild(t, env, map[string]any{"result": "Fixed .kyro/plans/tags.md; .kyro/plans/old.md is not used."}); r.IsError {
		t.Fatal(r.Content)
	}
	_, wf := env.State.Snapshot()
	if len(*tasks) != 1 || len(*asked) != 1 || !strings.HasPrefix((*asked)[0].Text, "Approve this plan (.kyro/plans/tags.md)?") || (*asked)[0].Show != tagsPlan+"## Tests\n- an empty store\n" {
		t.Fatalf("the same file: tasks %q, asked %+v", *tasks, *asked)
	}
	if wf.PlanFile != ".kyro/plans/tags.md" || strings.Join(wf.Checks, "|") != "true" || !env.Approvals.Approved(plan) {
		t.Fatalf("%+v", wf)
	}
}

// The findings come with the round they are from, and end with what to do
// as a sentence of its own, then what comes next.
func TestReviewFindingsSayWhatToDoInSentences(t *testing.T) {
	env, _, _ := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	startPlanning(t, env, tagsPlan)
	r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"})
	if !r.IsError || !strings.HasPrefix(r.Content, "Before the user sees the plan, Kyro had it reviewed (round 1: a fresh reviewer).\n\n") ||
		!strings.HasSuffix(r.Content, "Deal with every finding in the plan: fix it, or write in the plan why it is rejected. Ask the user (ask_user) about anything only they can decide. Then advance to build again with plan_file. The user sees the plan next, without another review round.") {
		t.Fatalf("%q", r.Content)
	}
}
