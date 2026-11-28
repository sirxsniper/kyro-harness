package tools

import (
	"context"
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
// gets it to deal with; round 2 (the reviewer again, given the earlier
// findings, confirming the fixes) finds it ready; then the user is asked,
// told how it was reviewed.
func TestPlanReviewRounds(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking, Tests: nothing covers an empty store.", "Verdict: Ready\nNo findings: the empty store test is in."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
	r := approve(env)
	if !r.IsError || len(*asked) != 0 || !strings.Contains(r.Content, "round 1 of 3: a fresh reviewer)") ||
		!strings.Contains(r.Content, "Reviewer (agent 1):\nVerdict: Not ready") || strings.Contains(r.Content, "Critic") ||
		!strings.Contains(r.Content, "call approve_plan again") {
		t.Fatalf("round 1: %s", r.Content)
	}
	if len(*tasks) != 1 || !strings.HasPrefix((*tasks)[0], "reviewer: ") || !strings.Contains((*tasks)[0], "the plan file .kyro/plans/x.md") {
		t.Fatalf("a plan gets a reviewer, no critic: %q", *tasks)
	}
	// The model deals with it and puts it up again: one final reviewer.
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n## Tests\nEmpty store; delete 0 refused.\n"), 0o644)
	r = approve(env)
	if r.IsError || len(*asked) != 1 || len(*tasks) != 2 || !strings.HasPrefix((*tasks)[1], "reviewer: ") || !strings.Contains((*tasks)[1], "nothing covers an empty store") {
		t.Fatalf("round 2: %+v tasks %q", r, *tasks)
	}
	if q := (*asked)[0]; !strings.Contains(q.Text, "Reviewed before you see it: 2 rounds; the final review found it ready.") {
		t.Fatalf("the user is told: %q", q.Text)
	}
	if !env.Approvals.Approved(plan) {
		t.Fatal("approved")
	}
}

// A round that finds nothing blocking costs no second round: the model deals
// with the points and the user is asked next, told the fixes were not
// reviewed again. A second round is told to confirm fixes, not to look for
// new points, and reviewers judge a plan by reading it.
func TestPlanReviewMinorFindingsNeedNoSecondRound(t *testing.T) {
	env, asked, tasks := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Ready after fixes\n- Should fix, Tests: nothing covers an empty store.\n- Minor, Goal: say what list prints."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes.\n"), 0o644)
	r := approve(env)
	if !r.IsError || !strings.Contains(r.Content, "Nothing in it was blocking, so the user is asked next") {
		t.Fatalf("round 1: %s", r.Content)
	}
	if !strings.Contains((*tasks)[0], "never write the change or a copy of it to try it out") {
		t.Fatalf("the reviewer judges by reading: %q", (*tasks)[0])
	}
	os.WriteFile(plan, []byte("# X\n## Goal\nDelete notes; list prints the rest.\n## Tests\nEmpty store.\n"), 0o644)
	r = approve(env)
	if r.IsError || len(*tasks) != 1 || len(*asked) != 1 {
		t.Fatalf("no second round, the user is asked: %+v tasks %d", r, len(*tasks))
	}
	if q := (*asked)[0].Text; !strings.Contains(q, "Reviewed once. The last review (Ready after fixes") {
		t.Fatalf("the user is told: %q", q)
	}
	if !blockingFindings("**Verdict: Not ready** — x") || !blockingFindings("Verdict: Ready after fixes\n1. **Blocking** — Checks: y") || blockingFindings("Verdict: Ready after fixes\n- Should fix: z\n- Minor: w") {
		t.Fatal("blocking findings")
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

// After three rounds the user is asked whatever the review says, and told
// what it still notes.
func TestPlanReviewStopsAfterThreeRounds(t *testing.T) {
	env, asked, _ := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking: a.", "Verdict: Not ready\n- Blocking: b.", "Verdict: Not ready\n- Blocking: c."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	for i := 1; i <= 3; i++ {
		os.WriteFile(plan, []byte("# X\nversion "+string(rune('0'+i))+"\n"), 0o644)
		if r := approve(env); !r.IsError || len(*asked) != 0 {
			t.Fatalf("round %d: %+v", i, r)
		}
	}
	// The model dealt with round 3's findings: the user is told so, and that
	// no review has checked those changes.
	os.WriteFile(plan, []byte("# X\nversion 4\n"), 0o644)
	if r := approve(env); r.IsError || len(*asked) != 1 || (*asked)[0].Text != "Approve this plan (.kyro/plans/x.md)?\nReviewed 3 times. The last review (Not ready, 1 finding) was dealt with in the plan after it; no review has checked those changes." {
		t.Fatalf("%+v %q", r, (*asked)[0].Text)
	}
}

// Put up again unchanged after the last round, its findings are still open
// and are listed, plainly.
func TestPlanReviewUnchangedAfterThreeRoundsListsWhatIsOpen(t *testing.T) {
	env, asked, _ := reviewEnv(t, map[string][]string{
		"reviewer": {"Verdict: Not ready\n- Blocking: a.", "Verdict: Not ready\n- Blocking: b.", "**Verdict:** Ready after fixes — mostly fine\n1. **Should fix**, Tests: `c` is untested.\n2. Minor, Risks: d."},
	})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	for i := 1; i <= 3; i++ {
		os.WriteFile(plan, []byte("# X\nversion "+string(rune('0'+i))+"\n"), 0o644)
		approve(env)
	}
	if r := approve(env); r.IsError || len(*asked) != 1 {
		t.Fatalf("%+v", r)
	}
	want := "Reviewed 3 times. The plan has not changed since the last review (Ready after fixes, 2 findings), which still notes:\n- Should fix, Tests: `c` is untested.\n- Minor, Risks: d."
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
	if !r.IsError || r.Display != "plan review round 1 still running · the user wrote" || !strings.Contains(r.Content, ": reviewer (agent 1).") || !strings.Contains(r.Content, "answer them first") {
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
