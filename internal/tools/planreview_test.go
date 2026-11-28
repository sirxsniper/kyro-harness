package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// reviewEnv starts tracked agents whose reports come from replies, keyed by
// role, in order; it keeps the tasks they were given.
func reviewEnv(t *testing.T, replies map[string][]string, answers ...string) (*Env, *[]Question, *[]string) {
	env, asked := planEnv(t, answers...)
	env.BG = NewBackground()
	var mu sync.Mutex
	var tasks []string
	next := map[string]int{}
	env.StartAgent = func(role, task, title string) (BackgroundItem, error) {
		mu.Lock()
		tasks = append(tasks, role+": "+task)
		i := next[role]
		next[role]++
		rep := "Verdict: Ready\nNo findings."
		if i < len(replies[role]) {
			rep = replies[role][i]
		}
		mu.Unlock()
		return env.BG.StartAgentWith(AgentStart{Role: role, Task: task, Inline: true}, func(ctx context.Context, p Progress) (string, error) { return rep, nil }), nil
	}
	return env, asked, &tasks
}

func approve(env *Env) Result {
	return (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": ".kyro/plans/x.md"})
}

// Round 1 (a fresh reviewer, no critic) finds something blocking: the model
// gets it to deal with, and once it has, the user is asked at once, with no
// second round to confirm the fixes, told the plan was reviewed once and
// changed after it.
func TestPlanReviewedOnceThenTheUserIsAsked(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
	r := approve(env)
	if !r.IsError || len(*asked) != 0 || r.Display != "plan review round 1 · 1 finding" ||
		!strings.HasPrefix(r.Content, "Before the user sees the plan, Kyro had it reviewed (round 1: a fresh reviewer).\n\nReviewer (agent 1):\nVerdict: Not ready") ||
		strings.Contains(r.Content, "Critic") || strings.Contains(r.Content, " of 3") ||
		!strings.HasSuffix(r.Content, "Then call approve_plan again. The user sees the plan next, without another review round.") {
		t.Fatalf("round 1: %+v", r)
	}
	if len(*tasks) != 1 || !strings.HasPrefix((*tasks)[0], "reviewer: ") || !strings.Contains((*tasks)[0], "the plan file .kyro/plans/x.md") ||
		!strings.Contains((*tasks)[0], "never write the change or a copy of it to try it out") || strings.Contains((*tasks)[0], "an earlier review") {
		t.Fatalf("a plan gets a reviewer, no critic, who judges it by reading: %q", *tasks)
	}
	// The model deals with it and puts it up again: the user is asked.
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n## Tests\nEmpty store; delete 0 refused.\n"), 0o644)
	r = approve(env)
	if r.IsError || len(*tasks) != 1 || len(*asked) != 1 {
		t.Fatalf("no second round: %+v tasks %q", r, *tasks)
	}
	if q := (*asked)[0].Text; q != "Approve this plan (.kyro/plans/x.md)?\nReviewed once. The review (Not ready, 1 finding) was dealt with in the plan after it; no review has checked those changes." {
		t.Fatalf("the user is told: %q", q)
	}
	if !env.Approvals.Approved(plan) {
		t.Fatal("approved")
	}
}

// Blocking or minor, what a round finds goes to the model once: the plan it
// fixes goes to the user next, told the fixes were not reviewed again.
func TestPlanReviewFindingsOfAnyWeightNeedNoSecondRound(t *testing.T) {
	for report, told := range map[string]string{
		"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store.":                                                 "Reviewed once. The review (Not ready, 1 finding) was dealt with",
		"Verdict: Ready after fixes\n- Should fix, Tests: nothing covers an empty store.\n- Minor, Goal: say what list prints.": "Reviewed once. The review (Ready after fixes, 2 findings) was dealt with",
	} {
		env, asked, tasks := reviewEnv(t, map[string][]string{"reviewer": {report}})
		plan := filepath.Join(env.Root, PlansDir, "x.md")
		os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
		if r := approve(env); !r.IsError || len(*asked) != 0 || !strings.HasSuffix(r.Content, "The user sees the plan next, without another review round.") {
			t.Fatalf("%q, round 1: %s", report, r.Content)
		}
		os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes; list prints the rest.\n## Tests\nEmpty store.\n"), 0o644)
		r := approve(env)
		if r.IsError || len(*tasks) != 1 || len(*asked) != 1 {
			t.Fatalf("%q: no second round, the user is asked: %+v tasks %d", report, r, len(*tasks))
		}
		if q := (*asked)[0].Text; !strings.Contains(q, told) {
			t.Fatalf("%q: the user is told: %q", report, q)
		}
	}
}

// One review for each version the user approves: a plan reviewed once and
// then edited goes to the user unreviewed; once they approved it, an edit
// is reviewed again before they see it, by a fresh reviewer who is not
// given the earlier findings, and the fixes for that review go to them
// unreviewed in turn, told the plan changed since they approved it.
func TestOneReviewForEachVersionTheUserApproves(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store.", "Verdict: Ready after fixes\n- Should fix, Changes: the new step skips list."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
	if r := approve(env); !r.IsError || len(*tasks) != 1 || len(*asked) != 0 {
		t.Fatalf("reviewed: %+v", r)
	}
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n## Tests\nEmpty store.\n"), 0o644)
	if r := approve(env); r.IsError || len(*tasks) != 1 || len(*asked) != 1 || !env.Approvals.Approved(plan) {
		t.Fatalf("edited after its review, it goes to the user unreviewed: %+v tasks %d", r, len(*tasks))
	}
	// Approved, then edited: a new round before the user sees it.
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n## Tests\nEmpty store.\n## Changes\n- a new step\n"), 0o644)
	r := approve(env)
	if !r.IsError || len(*tasks) != 2 || len(*asked) != 1 || env.Approvals.Approved(plan) ||
		!strings.HasPrefix(r.Content, "Before the user sees the plan, Kyro had it reviewed (round 2: a fresh reviewer).") || !strings.Contains(r.Content, "the new step skips list") {
		t.Fatalf("an edit after approval is reviewed again: %+v", r)
	}
	if task := (*tasks)[1]; strings.Contains(task, "an earlier review") || strings.Contains(task, "nothing covers an empty store") {
		t.Fatalf("the edit is reviewed afresh, not as a check of the earlier findings: %q", task)
	}
	// Dealt with: the user is asked, without a third round.
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n## Tests\nEmpty store.\n## Changes\n- a new step, list too\n"), 0o644)
	r = approve(env)
	if r.IsError || len(*tasks) != 2 || len(*asked) != 2 || !env.Approvals.Approved(plan) {
		t.Fatalf("the fixes go to the user: %+v tasks %d", r, len(*tasks))
	}
	if q := (*asked)[1].Text; q != "Approve this plan (.kyro/plans/x.md)?\nChanged since you approved it and reviewed again. The review (Ready after fixes, 1 finding) was dealt with in the plan after it; no review has checked those changes." {
		t.Fatalf("the user is told: %q", q)
	}
}

// Where no subagent can start, the model reviews each version itself, once:
// the plan it puts up next goes to the user, and a change after they
// approved it gets its own review by the model before they see it.
func TestSelfReviewForEachVersionTheUserApproves(t *testing.T) {
	env, asked := planEnv(t)
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n"), 0o644)
	if r := approve(env); !r.IsError || r.Display != "plan review: by the model itself" || !strings.Contains(r.Content, "review the plan file .kyro/plans/x.md yourself") || len(*asked) != 0 {
		t.Fatalf("reviewed by the model: %+v", r)
	}
	os.WriteFile(plan, []byte("# X\n## Tests\n- an empty store\n"), 0o644)
	if r := approve(env); r.IsError || len(*asked) != 1 || (*asked)[0].Text != "Approve this plan (.kyro/plans/x.md)?\nReviewed before you see it by Kyro's own checklist (no subagent could start)." {
		t.Fatalf("then the user: %+v / %+v", r, *asked)
	}
	// Approved, then changed: the model reviews the change first.
	os.WriteFile(plan, []byte("# X\n## Tests\n- an empty store\n## Changes\n- a new step\n"), 0o644)
	if r := approve(env); !r.IsError || r.Display != "plan review: by the model itself" || len(*asked) != 1 || env.Approvals.Approved(plan) {
		t.Fatalf("a change after approval is reviewed before the user sees it: %+v", r)
	}
	if r := approve(env); r.IsError || len(*asked) != 2 || (*asked)[1].Text != "Approve this plan (.kyro/plans/x.md)?\nChanged since you approved it and reviewed again by Kyro's own checklist (no subagent could start)." {
		t.Fatalf("then the user: %+v / %+v", r, *asked)
	}
}

// A first round that finds nothing goes straight to the user.
func TestPlanReviewCleanFirstRound(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"**Verdict: Ready**\nNo findings."},
	})
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n"), 0o644)
	if r := approve(env); r.IsError || len(*asked) != 1 || len(*tasks) != 1 || !strings.Contains((*asked)[0].Text, "a fresh reviewer found nothing to fix") {
		t.Fatalf("%+v asked %d", r, len(*asked))
	}
}

// Three reviews is the limit over the whole plan: the first version and
// each change after an approval get one, and after the third a change goes
// to the user unreviewed, told why.
func TestPlanReviewStopsAfterThreeRounds(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking: a.", "Verdict: Not ready\n- Blocking: b.", "Verdict: Not ready\n- Blocking: c."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	version := 0
	putUp := func() Result {
		version++
		os.WriteFile(plan, []byte(fmt.Sprintf("# X\nversion %d\n", version)), 0o644)
		return approve(env)
	}
	for i := 1; i <= 3; i++ {
		if r := putUp(); !r.IsError || len(*tasks) != i || !strings.Contains(r.Content, fmt.Sprintf("(round %d: ", i)) {
			t.Fatalf("round %d: %+v", i, r)
		}
		// The model deals with the findings: the user is asked and approves.
		if r := putUp(); r.IsError || len(*asked) != i || !env.Approvals.Approved(plan) {
			t.Fatalf("asked after round %d: %+v", i, r)
		}
		lead := map[bool]string{true: "Reviewed once.", false: "Changed since you approved it and reviewed again."}[i == 1]
		if q := (*asked)[i-1].Text; !strings.HasPrefix(q, "Approve this plan (.kyro/plans/x.md)?\n"+lead+" The review (Not ready, 1 finding) was dealt with") {
			t.Fatalf("asked after round %d: %q", i, q)
		}
	}
	r := putUp()
	if r.IsError || len(*tasks) != 3 || len(*asked) != 4 {
		t.Fatalf("no fourth round: %+v tasks %d", r, len(*tasks))
	}
	if q := (*asked)[3].Text; q != "Approve this plan (.kyro/plans/x.md)?\nChanged since you approved it; not reviewed again: a plan gets at most 3 reviews." {
		t.Fatalf("the user is told: %q", q)
	}
}

// Put up again unchanged after its review, the plan goes to the user with
// the findings still open, listed plainly.
func TestPlanPutUpUnchangedAfterItsReviewListsWhatIsOpen(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"**Verdict:** Ready after fixes — mostly fine\n1. **Should fix**, Tests: `c` is untested.\n2. Minor, Risks: d."},
	})
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n"), 0o644)
	if r := approve(env); !r.IsError {
		t.Fatalf("reviewed: %+v", r)
	}
	if r := approve(env); r.IsError || len(*asked) != 1 || len(*tasks) != 1 {
		t.Fatalf("%+v", r)
	}
	want := "Reviewed once. The plan has not changed since the review (Ready after fixes, 2 findings), which still notes:\n- Should fix, Tests: `c` is untested.\n- Minor, Risks: d."
	if !strings.Contains((*asked)[0].Text, want) {
		t.Fatalf("%q", (*asked)[0].Text)
	}
}

func TestVerdicts(t *testing.T) {
	for rep, want := range map[string]bool{
		"Verdict: Ready\nNo findings.":    true,
		"**Verdict: Ready** — matches.":   true,
		"## Verdict: ready":               true,
		"Verdict: Ready after fixes\n- x": false,
		"Verdict: Not ready\n- x":         false,
		"Looks fine to me.":               false,
		"Verdict — Ready, with one nit":   true,
	} {
		if got := reviewerReady(rep); got != want {
			t.Errorf("%q: %v", rep, got)
		}
	}
}

// A running workflow's checks change only with the user's approval, and a
// verify against the new list is needed after.
func TestChangeChecksNeedsTheUser(t *testing.T) {
	env, asked := planEnv(t, "Keep them", "Change them")
	wf := WorkflowTool{}
	run(t, env, wf, map[string]any{"action": "start", "goal": "g", "checks": []any{"test 1 = 2"}})
	env.State.Workflow.Phase = "build" // approved with the plan: from here they change only with the user's approval
	change := map[string]any{"action": "checks", "checks": []any{"test 1 = 1"}, "reason": "the check had a typo"}
	if r := run(t, env, wf, change); !r.IsError || !strings.Contains(r.Content, "kept the checks") || !strings.Contains(r.Content, "Do not try to reach the same effect another way; ask or stop.") || len(*asked) != 1 || !strings.Contains((*asked)[0].Show, "test 1 = 2") || !strings.Contains((*asked)[0].Show, "test 1 = 1") {
		t.Fatalf("kept: %+v", r)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, wf, change); r.IsError {
		t.Fatal(r.Content)
	}
	_, w := env.State.Snapshot()
	if strings.Join(w.Checks, "|") != "test 1 = 1" || !env.State.Unverified() {
		t.Fatalf("checks %q, unverified %v", w.Checks, env.State.Unverified())
	}
	// Where no one can be asked, they do not change.
	env.Ask = nil
	if r := run(t, env, wf, map[string]any{"action": "checks", "checks": []any{"true"}, "reason": "x"}); !r.IsError || !strings.Contains(r.Content, "cannot be asked here") {
		t.Fatalf("headless: %s", r.Content)
	}
	// Bypass asks nothing: a check that cannot work is put right without a
	// question, shown as a diff with the reason, and recorded for the end.
	asked0 := len(*asked)
	env.Ask, env.AutoApprove = func(context.Context, Question) (string, error) { t.Fatal("Bypass must not ask"); return "", nil }, true
	r := run(t, env, wf, map[string]any{"action": "checks", "checks": []any{"true"}, "reason": "a typo: the grep pattern can never match"})
	_, w = env.State.Snapshot()
	if r.IsError || len(*asked) != asked0 || strings.Join(w.Checks, "|") != "true" || !strings.Contains(r.Display, "without asking (Bypass)") ||
		r.Diff != "-1 test 1 = 1\n+1 true" || len(w.CheckChanges) != 1 || !strings.Contains(w.CheckChanges[0], "a typo") {
		t.Fatalf("Bypass changes them visibly: %+v / %q", r, w.CheckChanges)
	}
	if !env.State.Unverified() {
		t.Fatal("what passed before does not prove the new checks")
	}
}

// Approving the plan again while its workflow runs brings the plan's checks
// into the workflow.
func TestReapprovedPlanRefreshesChecks(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test \"$(echo a)\" = \"b\"`\n## Risks\n- none\n"), 0o644)
	start := map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md", "checks": []any{`test "$(echo a)" = "b"`}}
	if r := run(t, env, WorkflowTool{}, start); r.IsError {
		t.Fatal(r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test \"$(echo a)\" = \"a\"`\n- `true`\n## Risks\n- none\n"), 0o644)
	r := approve(env)
	_, wf := env.State.Snapshot()
	if r.IsError || !strings.Contains(r.Content, "every verify runs its 2 checks") || strings.Join(wf.Checks, "|") != `test "$(echo a)" = "a"|true` {
		t.Fatalf("%s %q", r.Content, wf.Checks)
	}
}

func TestPlanChecks(t *testing.T) {
	got := planChecks("# P\n## Tests\n- `not a check`\n## Checks\n- `go test ./...`\n- `test \"$(x)\" = \"y\"`\nNo screenshot.\n## Risks\n- `nope`\n")
	if strings.Join(got, "|") != "go test ./...|test \"$(x)\" = \"y\"" {
		t.Fatalf("%q", got)
	}
}

// A plan file approved while a workflow plans is that workflow's plan: the
// advance to build neither reviews nor asks again.
func TestPlanFileApprovedDuringThePlanPhase(t *testing.T) {
	env, asked, tasks := reviewEnv(t, nil)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n## Checks\n- `true`\n"), 0o644)
	if r := approve(env); r.IsError || !strings.Contains(r.Content, "It is the workflow's plan") {
		t.Fatalf("%s", r.Content)
	}
	before, questions := len(*tasks), len(*asked)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "build", "result": "the plan in .kyro/plans/x.md"})
	if r.IsError || len(*tasks) != before || len(*asked) != questions {
		t.Fatalf("reviewed or asked again: %s (tasks %d→%d, questions %d→%d)", r.Content, before, len(*tasks), questions, len(*asked))
	}
	_, wf := env.State.Snapshot()
	if wf.PlanFile != ".kyro/plans/x.md" || strings.Join(wf.Checks, "|") != "true" {
		t.Fatalf("%+v", wf)
	}
}

// The user writes while the plan is reviewed: the wait ends so the model can
// answer, the review goes on, and the next call waits for the same agents
// instead of starting the round again. A plan changed meanwhile voids that
// round and starts it afresh.
func TestPlanReviewWaitEndsWhenTheUserWrites(t *testing.T) {
	env, asked := planEnv(t)
	env.BG = NewBackground()
	release := make(chan struct{})
	var mu sync.Mutex
	started := 0
	env.StartAgent = func(role, task, title string) (BackgroundItem, error) {
		mu.Lock()
		started++
		mu.Unlock()
		rep := "Verdict: Ready\nNo findings."
		return env.BG.StartAgentWith(AgentStart{Role: role, Task: task, Inline: true}, func(ctx context.Context, p Progress) (string, error) {
			select {
			case <-release:
				return rep, nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}), nil
	}
	wrote := make(chan struct{})
	env.UserSignal = func() <-chan struct{} { return wrote }
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)

	close(wrote) // the user has written
	r := approve(env)
	if !r.IsError || r.Display != "plan review round 1 still running · the user wrote" || !strings.HasPrefix(r.Content, "The plan review (round 1) is still running: reviewer (agent 1).") || !strings.Contains(r.Content, "answer them first") {
		t.Fatalf("the wait ends for the user: %s / %s", r.Display, r.Content)
	}
	for _, id := range []int{1} {
		if it, _ := env.BG.Get(id); !it.Running || it.Inline {
			t.Fatalf("agent %d goes on in the background: %+v", id, it)
		}
	}
	// Answered; the plan is unchanged: the same agents are waited for.
	env.UserSignal = func() <-chan struct{} { return make(chan struct{}) }
	close(release)
	r = approve(env)
	if started != 1 || r.IsError || len(*asked) != 1 || !strings.Contains((*asked)[0].Text, "a fresh reviewer found nothing to fix") {
		t.Fatalf("waited for the same review (%d agents started): %s / %+v", started, r.Content, *asked)
	}
}

func TestPlanChangedDuringAnInterruptedReviewStartsItAgain(t *testing.T) {
	env, _ := planEnv(t)
	env.BG = NewBackground()
	var mu sync.Mutex
	var tasks []string
	env.StartAgent = func(role, task, title string) (BackgroundItem, error) {
		mu.Lock()
		tasks = append(tasks, role)
		n := len(tasks)
		mu.Unlock()
		return env.BG.StartAgentWith(AgentStart{Role: role, Task: task, Inline: true}, func(ctx context.Context, p Progress) (string, error) {
			if n <= 1 { // the first round never finishes on its own
				<-ctx.Done()
				return "", ctx.Err()
			}
			return "Verdict: Ready\nNo findings.", nil
		}), nil
	}
	wrote := make(chan struct{})
	close(wrote)
	env.UserSignal = func() <-chan struct{} { return wrote }
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
	if r := approve(env); !strings.Contains(r.Display, "still running") {
		t.Fatalf("interrupted: %s", r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes, and say so.\n"), 0o644)
	env.UserSignal = func() <-chan struct{} { return make(chan struct{}) }
	r := approve(env)
	if r.IsError || len(tasks) != 2 {
		t.Fatalf("a new round 1 for the changed plan (%v): %s", tasks, r.Content)
	}
	for _, id := range []int{1} {
		if it, _ := env.BG.Get(id); it.Running {
			t.Fatalf("the void round's agent %d was stopped", id)
		}
	}
	if rv := env.State.planReview(".kyro/plans/x.md"); rv.round != 1 {
		t.Fatalf("still round 1, not 2: %d", rv.round)
	}
}
