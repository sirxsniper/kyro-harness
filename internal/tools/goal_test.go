package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// crit is agree's criteria argument: check, proves, check, proves...
func crit(pairs ...string) []any {
	var out []any
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, map[string]any{"check": pairs[i], "proves": pairs[i+1]})
	}
	return out
}

// goalEnv is an env with a goal being set up from /goal, the user's
// answers given in turn.
func goalEnv(t *testing.T, answers ...string) (*Env, *[]Question) {
	env, asked := planEnv(t, answers...)
	env.State.StartGoal("go test ./... passes")
	return env, asked
}

// agree shows the criteria to the user and, when they say yes, records
// them: the goal is active.
func TestAgreeAsksAndRecords(t *testing.T) {
	env, asked := goalEnv(t, "Yes, these are right")
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "goal": "The tests pass", "criteria": crit("go test ./...", "the tests pass", "go vet ./...", "vet is clean")})
	if r.IsError || r.Display != "agreed · 2 criteria" || r.Content != "The user agreed the criteria, and Kyro recorded them: the goal is active. Kyro runs them on every verify and keeps the goal going until they all pass in the final checks. Plan the work now (step 4 of /goal)." {
		t.Fatalf("%+v", r)
	}
	q := (*asked)[0]
	// The goal and its criteria are shown above the box; the box keeps
	// the question.
	if q.Show != "Goal: The tests pass\n\n1. `go test ./...`: the tests pass\n2. `go vet ./...`: vet is clean\n" {
		t.Fatalf("shown: %q", q.Show)
	}
	want := "Are these the success criteria for this goal? Kyro runs each one on every verify. The goal is met only when all of them pass after the last change."
	if q.Text != want || q.Header != "Goal" || strings.Join(q.Options, "|") != "Yes, these are right" || q.Details[0] != "Kyro records them and the work starts" || q.Recommended != 0 || q.Other != "Change them" {
		t.Fatalf("the question: %+v", q)
	}
	g := env.State.GoalSnapshot()
	if g.Status != "active" || g.Text != "The tests pass" || len(g.Criteria) != 2 || g.Criteria[1].Check != "go vet ./..." || g.Criteria[1].Proves != "vet is clean" {
		t.Fatalf("%+v", g)
	}
}

// An answer other than yes keeps the goal being agreed and says what the
// user wants changed.
func TestAgreeChangeThemKeepsAgreeing(t *testing.T) {
	env, _ := goalEnv(t, "add a check for go vet")
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("go test ./...", "the tests pass")})
	if !r.IsError || r.Content != "The user wants the criteria changed: add a check for go vet. Change them as they say and call agree again." {
		t.Fatalf("%+v", r)
	}
	if g := env.State.GoalSnapshot(); g.Status != "agreeing" || len(g.Criteria) != 0 || g.Text != "go test ./... passes" {
		t.Fatalf("%+v", g)
	}
	// An answer that ends its own sentence is not given a second full stop.
	for ans, want := range map[string]string{
		"Add a check for go vet.":  "The user wants the criteria changed: Add a check for go vet. Change them as they say and call agree again.",
		"Run go test ./...":        "The user wants the criteria changed: Run go test ./... Change them as they say and call agree again.",
		"  Drop the second one.  ": "The user wants the criteria changed: Drop the second one. Change them as they say and call agree again.",
		"Why three checks?":        "The user wants the criteria changed: Why three checks? Change them as they say and call agree again.",
		"Add go vet!":              "The user wants the criteria changed: Add go vet! Change them as they say and call agree again.",
	} {
		env, _ := goalEnv(t, ans)
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("go test ./...", "the tests pass")}); r.Content != want {
			t.Errorf("%q: %q", ans, r.Content)
		}
	}
	// Esc, Ctrl+C or an empty answer is no answer: no change was asked for,
	// so agree is not called again, and the goal waits for the user.
	for _, ans := range []string{NoAnswer, "", "   "} {
		env, asked := goalEnv(t, ans)
		r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("go test ./...", "the tests pass")})
		if !r.IsError || r.Display != "not answered" || r.Content != "The user did not answer, so the criteria are not agreed yet: end your turn and say they wait for the user's answer; their next message carries on agreeing them." || len(*asked) != 1 {
			t.Fatalf("%q: %+v", ans, r)
		}
		if g := env.State.GoalSnapshot(); g.Status != "agreeing" || len(g.Criteria) != 0 {
			t.Fatalf("%q: %+v", ans, g)
		}
	}
}

// Where no one can answer, the criteria are recorded as they are, and the
// model is told why.
func TestAgreeHeadlessRecordsWithoutAsking(t *testing.T) {
	env, _ := goalEnv(t)
	env.Ask = nil
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("go test ./...", "the tests pass")})
	if r.IsError || r.Content != "No one was asked (no one can answer here), so Kyro recorded the criteria as they are: the goal is active. Say them in your reply. Plan the work now (step 4 of /goal)." || r.Display != "agreed · 1 criterion without asking" {
		t.Fatalf("%+v", r)
	}
	if !env.State.GoalActive() {
		t.Fatal("not active")
	}
}

// agree refuses what cannot be a goal's criteria, and a goal no one set.
func TestAgreeRefusesBadCriteria(t *testing.T) {
	var thirteen []string
	for i := 0; i < 13; i++ {
		thirteen = append(thirteen, fmt.Sprintf("test -f %d", i), "a file")
	}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"empty":     {map[string]any{"criteria": []any{}}, "give the goal and at least one criterion, each with check and proves"},
		"no proves": {map[string]any{"criteria": crit("go test ./...", "")}, "give the goal and at least one criterion, each with check and proves"},
		"13":        {map[string]any{"criteria": crit(thirteen...)}, "at most 12 criteria: merge the ones that prove the same thing"},
		"twice":     {map[string]any{"criteria": crit("go test ./...", "a", "go test ./...", "b")}, "go test ./... is in the list twice"},
		"long":      {map[string]any{"goal": strings.Repeat("x", 4001), "criteria": crit("true", "t")}, "a goal can be up to 4,000 characters; this one is 4,001: put the detail in a file and name it in the goal"},
	} {
		env, asked := goalEnv(t)
		c.args["action"] = "agree"
		if r := run(t, env, WorkflowTool{}, c.args); !r.IsError || r.Content != c.want || len(*asked) != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	env, _ := planEnv(t, "Yes, these are right")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "goal": "g", "criteria": crit("true", "t")}); !r.IsError || r.Content != "no goal is being set up: the user starts one with /goal" {
		t.Fatalf("no goal: %+v", r)
	}
	// /goal with nothing after it: the goal starts with its agreement.
	env.Command = "goal"
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "goal": "g", "criteria": crit("true", "t")}); r.IsError || !env.State.GoalActive() {
		t.Fatalf("/goal: %+v", r)
	}
}

// activeGoal is an env whose goal is agreed with the criteria given.
func activeGoal(t *testing.T, pairs ...string) *Env {
	env, _ := goalEnv(t, "Yes, these are right")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit(pairs...)}); r.IsError {
		t.Fatal(r.Content)
	}
	return env
}

// A workflow started under an active goal runs every criterion, whether
// its plan lists it or not.
func TestStartAddsGoalCriteria(t *testing.T) {
	env := activeGoal(t, "test -d .", "the folder is there", "true", "it runs")
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `true`: it runs\n", map[string]any{"goal": "Add tags"})
	_, wf := env.State.Snapshot()
	if strings.Join(wf.Checks, "|") != "test -d .|true" || strings.Join(wf.StartChecks, "|") != "test -d ." {
		t.Fatalf("checks %q, start checks %q", wf.Checks, wf.StartChecks)
	}
	if !GoalOwns(env.State.GoalSnapshot(), wf) {
		t.Fatal("the workflow is the goal's")
	}
}

// goalInFinalChecks is an active goal whose workflow is in its final
// checks.
func goalInFinalChecks(t *testing.T) *Env {
	env := activeGoal(t, "true", "it runs")
	env.BG = NewBackground()
	inFinalChecks(env)
	env.State.Workflow.Checks = []string{"true"}
	env.State.Goal.Flow = env.State.Workflow.Started // started for the goal
	return env
}

// The goal's workflow reaching done meets the goal.
func TestAdvanceDoneMarksGoalMet(t *testing.T) {
	env := goalInFinalChecks(t)
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
	if g := env.State.GoalSnapshot(); g.Status != "met" || g.Ended.IsZero() || g.Passing() != 1 {
		t.Fatalf("%+v", g)
	}
}

// Final checks that fail end the goal as not met, with what failed.
func TestFinalChecksFailedMarksGoalNotMet(t *testing.T) {
	env := goalInFinalChecks(t)
	env.State.Workflow.Checks = []string{"exit 3"}
	if r := run(t, env, Verify{}, nil); !r.IsError || r.Display != FinalChecksFailedDisplay {
		t.Fatalf("%+v", r)
	}
	if g := env.State.GoalSnapshot(); g.Status != "not_met" || !strings.HasPrefix(g.Why, "the final checks failed: ") || !strings.Contains(g.Why, "`exit 3` failed") {
		t.Fatalf("%+v", g)
	}
}

// Final checks stopped before a check failed (Esc, a stopped turn, Kyro
// closing) are not a failure: the workflow stays in its final checks and
// its goal goes on. A check that failed before the stop still stops it.
func TestStoppedFinalChecksKeepTheWorkflow(t *testing.T) {
	env := goalInFinalChecks(t)
	env.State.Workflow.Checks = []string{"sleep 3"}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	r := Verify{}.Run(ctx, env, map[string]any{})
	if !r.IsError || r.Display == FinalChecksFailedDisplay || strings.Contains(r.Content, "FAIL") || !strings.Contains(r.Content, "nothing failed and nothing counts as verified. The workflow stays in its final checks") {
		t.Fatalf("%+v", r)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "final_checks" || wf.Stopped != "" || !wf.PhaseEnd["final_checks"].IsZero() {
		t.Fatalf("the workflow stays in its final checks: %+v", wf)
	}
	if g := env.State.GoalSnapshot(); g.Status != "active" || !g.Ended.IsZero() {
		t.Fatalf("the goal goes on: %+v", g)
	}
	env.State.Workflow.Checks = []string{"exit 3", "sleep 3"}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	env.Progress = func(s string) {
		if strings.Contains(s, "sleep 3") { // the stop comes as the second one starts
			cancel()
		}
	}
	if r := (Verify{}).Run(ctx, env, map[string]any{}); r.Display != FinalChecksFailedDisplay {
		t.Fatalf("a check failed before the stop: %+v", r)
	}
	if g := env.State.GoalSnapshot(); g.Status != "not_met" || !strings.Contains(g.Why, "`exit 3` failed") || strings.Contains(g.Why, "sleep") {
		t.Fatalf("%+v", g)
	}
}

// A workflow the user stops ends its goal as stopped, with their reason.
func TestStopMarksGoalStopped(t *testing.T) {
	env := goalInFinalChecks(t)
	env.UserWords = func() []string { return []string{"stop it, I will do it myself"} }
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the user will do it"}); r.IsError {
		t.Fatal(r.Content)
	}
	if g := env.State.GoalSnapshot(); g.Status != "stopped" || g.Why != "the user will do it" {
		t.Fatalf("%+v", g)
	}
}

// blocked needs an active goal, the reason and what was tried, and waits
// for the agents at work; the workflow stays where it is.
func TestBlockedNeedsReasonTriedAndNoAgents(t *testing.T) {
	env, _ := planEnv(t)
	env.BG = NewBackground()
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "blocked", "reason": "r", "result": "t"}); !r.IsError || r.Content != "no goal is active: blocked marks the goal of /goal" {
		t.Fatalf("no goal: %+v", r)
	}
	env = goalInFinalChecks(t)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "blocked", "reason": "the database is down"}); !r.IsError || r.Content != "give the reason (what blocks the goal) and the result (what you tried)" {
		t.Fatalf("no result: %+v", r)
	}
	release := make(chan struct{})
	it := env.BG.StartAgentWith(AgentStart{Role: "builder", Task: "fix"}, func(ctx context.Context, p Progress) (string, error) {
		<-release
		return "done", nil
	})
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "blocked", "reason": "the database is down", "result": "pinged it"}); !r.IsError || r.Content != fmt.Sprintf("agent %d (builder) is still working: wait for its report (jobs wait) before you mark the goal blocked", it.ID) {
		t.Fatalf("an agent works: %+v", r)
	}
	other := env.BG.StartAgentWith(AgentStart{Role: "critic", Task: "judge"}, func(ctx context.Context, p Progress) (string, error) {
		<-release
		return "done", nil
	})
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "blocked", "reason": "the database is down", "result": "pinged it"}); !r.IsError || r.Content != fmt.Sprintf("agents %d (builder), %d (critic) are still working: wait for their reports (jobs wait) before you mark the goal blocked", it.ID, other.ID) {
		t.Fatalf("two agents work: %+v", r)
	}
	close(release)
	env.BG.Wait(context.Background(), it.ID, time.Minute)
	env.BG.Wait(context.Background(), other.ID, time.Minute)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "blocked", "reason": "the database is down", "result": "pinged it; restarted the client"})
	if r.IsError || r.Content != "Kyro marked the goal blocked. End your turn now with a short reply: what blocks it, what you tried, and what the user can do to unblock it. Kyro starts no more turns for it until the user resumes it." {
		t.Fatalf("%+v", r)
	}
	g := env.State.GoalSnapshot()
	if g.Status != "blocked" || g.Why != "the database is down" || g.Tried != "pinged it; restarted the client" {
		t.Fatalf("%+v", g)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "final_checks" {
		t.Fatalf("the workflow stays in its phase: %s", wf.Phase)
	}
}

// An approved change of the checks keeps the criteria still listed and
// makes each new command a criterion.
func TestChangeChecksCarriesCriteria(t *testing.T) {
	env := activeGoal(t, "test -d .", "the folder is there", "go test ./...", "the tests pass")
	env.Ask = func(ctx context.Context, q Question) (string, error) { return "Change them", nil }
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `go test ./...`: the tests pass\n", nil)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"go test ./...", "go test -run Tags ./..."}, "reason": "test -d . proves nothing"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	g := env.State.GoalSnapshot()
	if len(g.Criteria) != 2 || g.Criteria[0].Check != "go test ./..." || g.Criteria[0].Proves != "the tests pass" ||
		g.Criteria[1].Check != "go test -run Tags ./..." || g.Criteria[1].Proves != "test -d . proves nothing" {
		t.Fatalf("%+v", g.Criteria)
	}
}

// Every verify records each criterion it ran; a pass counts only until a
// file changes.
func TestVerifyRecordsEachCriterion(t *testing.T) {
	env := activeGoal(t, "true", "it runs", "false", "it fails")
	env.State.UpdateGoal(func(g *Goal) { g.BuildNow = true }) // built now: verify runs the criteria
	run(t, env, Verify{}, nil)
	g := env.State.GoalSnapshot()
	if g.Criteria[0].Now != "pass" || g.Criteria[1].Now != "fail" || g.Passing() != 1 || env.State.GoalPassing() {
		t.Fatalf("%+v", g.Criteria)
	}
	time.Sleep(2 * time.Millisecond)
	env.State.MarkChanged("a.go")
	if g := env.State.GoalSnapshot(); g.Criteria[0].Now != "" || g.Criteria[0].Last != "pass" || g.Criteria[1].Now != "" || g.Passing() != 0 {
		t.Fatalf("stale after a change: %+v", g.Criteria)
	}
	// A check that is not a criterion records nothing.
	env.State.RecordCriterion("go vet ./...", true, time.Now())
	if g := env.State.GoalSnapshot(); len(g.Criteria) != 2 {
		t.Fatalf("%+v", g.Criteria)
	}
	// Not built now: the criteria wait for the workflow.
	env.State.UpdateGoal(func(g *Goal) { g.BuildNow = false })
	if checks := ProjectChecks(env); strings.Join(checks, "|") != "true" {
		t.Fatalf("checks before the build: %q", checks)
	}
}

// Keeping the plan for later pauses the goal; building it now marks it
// built without a workflow.
func TestKeepPausesGoal(t *testing.T) {
	for answer, want := range map[string]string{"Keep it for later": "paused", "Build it now": "active"} {
		env := activeGoal(t, "true", "it runs")
		env.Ask = func(ctx context.Context, q Question) (string, error) { return answer, nil }
		writePlan(t, env, "tags.md", tagsPlan)
		r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "workflow"})
		g := env.State.GoalSnapshot()
		if r.IsError || g.Status != want || g.BuildNow != (answer == "Build it now") {
			t.Fatalf("%s: %+v %+v", answer, r, g)
		}
		if want == "paused" && (g.Why != "you kept the plan for later" || !strings.HasSuffix(r.Content, " The goal is paused with it: /goal resume carries it on.")) {
			t.Fatalf("%s: %+v", answer, r)
		}
	}
}

// Where no one can answer, the model's own then=keep does not keep the plan
// for later under an active goal: it is built with a workflow, and the goal
// stays active. A goal that is paused already stays as it was.
func TestKeepWithoutAskingBuildsUnderGoal(t *testing.T) {
	env := activeGoal(t, "true", "it runs")
	env.Ask = nil
	writePlan(t, env, "tags.md", tagsPlan)
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"})
	g := env.State.GoalSnapshot()
	if r.IsError || g.Status != "active" || g.Why != "" || r.Display != "approved · workflow next" ||
		!strings.Contains(r.Content, " Next: build it with a workflow. Start it now: workflow action start with plan_file .kyro/plans/tags.md.") || strings.Contains(r.Content, "paused") {
		t.Fatalf("%+v %+v", r, g)
	}

	env = activeGoal(t, "true", "it runs")
	env.Ask = nil
	env.State.PauseGoal("you paused it")
	writePlan(t, env, "tags.md", tagsPlan)
	r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/tags.md", "then": "keep"})
	if g := env.State.GoalSnapshot(); r.IsError || g.Status != "paused" || g.Why != "you paused it" || r.Display != "approved · kept for later" || strings.Contains(r.Content, "The goal is paused with it") {
		t.Fatalf("paused: %+v %+v", r, g)
	}
}

// Under an active goal a plan approved without asking is built with a
// workflow, whatever the command.
func TestDefaultNextWorkflowUnderGoal(t *testing.T) {
	env := activeGoal(t, "true", "it runs")
	env.Ask = nil
	if got := defaultNext(env); got != "workflow" {
		t.Fatalf("got %s", got)
	}
	env.State.PauseGoal("you paused it")
	if got := defaultNext(env); got != "keep" {
		t.Fatalf("paused: got %s", got)
	}
}

// A goal kept in a record comes back as it was; an active one counts its
// automatic turns afresh, one that is over stays over, and a record an
// older Kyro kept with the goal as words alone loads without one.
func TestGoalRecordRoundTrip(t *testing.T) {
	s := NewState()
	tokens := int64(1000)
	s.SetTokens(func() int64 { return tokens })
	s.StartGoal("The tests pass")
	s.AgreeGoal("", []Criterion{{Check: "go test ./...", Proves: "the tests pass"}})
	s.RecordCriterion("go test ./...", true, time.Now())
	s.UpdateGoal(func(g *Goal) { g.AutoTurns, g.AutoTotal, g.Quiet, g.Retries, g.Turns = 4, 5, 1, 2, 6 })
	tokens = 5000
	b, _ := json.Marshal(s.Record())
	var rec StateRecord
	json.Unmarshal(b, &rec)
	r := NewState()
	r.SetTokens(func() int64 { return 10 })
	r.Restore(rec)
	g := r.GoalSnapshot()
	if g.Status != "active" || g.Text != "The tests pass" || g.AutoTurns != 0 || g.AutoTotal != 5 || g.Quiet != 0 || g.Retries != 0 || g.Turns != 6 ||
		g.TokensSpent != 4000 || g.TokensBase != 10 || g.Criteria[0].Last != "pass" || g.Passing() != 1 {
		t.Fatalf("active: %+v", g)
	}

	// A pass before the last change is kept as not run since: reopened,
	// the goal does not count it, though nothing changes after.
	time.Sleep(2 * time.Millisecond)
	s.MarkChanged("a.go")
	b, _ = json.Marshal(s.Record())
	rec = StateRecord{}
	json.Unmarshal(b, &rec)
	r = NewState()
	r.Restore(rec)
	if g := r.GoalSnapshot(); g.Criteria[0].Last != "" || g.Passing() != 0 || r.GoalPassing() {
		t.Fatalf("stale: %+v", g.Criteria)
	}

	// A criterion that passed while the work stayed unverified (here a
	// project check that is not a criterion failed) is not kept either:
	// reopened, the goal needs a verify that passes whole.
	u := NewState()
	u.StartGoal("a.txt exists")
	u.AgreeGoal("", []Criterion{{Check: "test -f a.txt", Proves: "a.txt is there"}})
	u.UpdateGoal(func(g *Goal) { g.BuildNow = true })
	u.MarkChanged("a.txt")
	time.Sleep(2 * time.Millisecond)
	u.RecordCriterion("test -f a.txt", true, time.Now())
	u.RecordChecks(false, "", "")
	u.MarkChecksFailed()
	if u.GoalPassing() || !u.Unverified() {
		t.Fatal("passing before Kyro closed")
	}
	b, _ = json.Marshal(u.Record())
	rec = StateRecord{}
	json.Unmarshal(b, &rec)
	r = NewState()
	r.Restore(rec)
	if g := r.GoalSnapshot(); g.Status != "active" || g.Criteria[0].Last != "" || g.Passing() != 0 || r.GoalPassing() {
		t.Fatalf("unverified: %+v", g.Criteria)
	}
	// On the reopened state nothing has changed, yet a check that fails
	// keeps the goal from passing until a verify passes whole.
	r.RecordCriterion("test -f a.txt", true, time.Now())
	r.MarkChecksFailed()
	if r.GoalPassing() {
		t.Fatal("passing with a check failing")
	}
	r.RecordChecks(true, "", "")
	if !r.GoalPassing() {
		t.Fatal("not passing after a verify that passed")
	}

	s.EndGoal("met", "")
	b, _ = json.Marshal(s.Record())
	rec = StateRecord{}
	json.Unmarshal(b, &rec)
	r = NewState()
	r.Restore(rec)
	if g := r.GoalSnapshot(); g.Status != "met" || r.GoalActive() || g.Ended.IsZero() {
		t.Fatalf("met: %+v", g)
	}

	rec = StateRecord{}
	if err := json.Unmarshal([]byte(`{"todos":[{"content":"a","status":"pending"}],"goal":"tags"}`), &rec); err != nil {
		t.Fatal(err)
	}
	r = NewState()
	r.Restore(rec)
	if r.GoalSnapshot() != nil {
		t.Fatal("an old record has no goal")
	}
}

// A workflow started while the goal was being agreed becomes the goal's
// once it is agreed, and a criterion agreed again in the /goal turn joins
// its checks: none is left out of the final checks, and the goal is met
// only when every one of them passed.
func TestAgreeJoinsRunningWorkflow(t *testing.T) {
	env, _ := goalEnv(t, "Yes, these are right", "Yes, these are right")
	env.BG = NewBackground()
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `true`: it runs\n", nil)
	run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("test -d .", "the folder is there")})
	_, wf := env.State.Snapshot()
	if !GoalOwns(env.State.GoalSnapshot(), wf) || strings.Join(wf.Checks, "|") != "true|test -d ." || strings.Join(wf.StartChecks, "|") != "test -d ." {
		t.Fatalf("checks %q, start checks %q", wf.Checks, wf.StartChecks)
	}
	env.Command = "goal"
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("test -d .", "the folder is there", "false", "it never holds")}); r.IsError {
		t.Fatal(r.Content)
	}
	if _, wf = env.State.Snapshot(); strings.Join(wf.Checks, "|") != "true|test -d .|false" {
		t.Fatalf("agreed again: %q", wf.Checks)
	}
	// The workflow at its final checks: verify runs the new criterion too,
	// so the final checks fail, which stops the workflow as checks failed
	// with the goal not met.
	env.State.mu.Lock()
	env.State.Workflow.Phase = "final_checks"
	env.State.Workflow.PhaseStart["final_checks"] = time.Now()
	env.State.mu.Unlock()
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); !r.IsError {
		t.Fatalf("done after failing final checks: %s", r.Content)
	}
	g := env.State.GoalSnapshot()
	if g.Status != "not_met" || g.Criteria[1].Now != "fail" || env.State.Workflow.Stopped != FinalChecksFailed {
		t.Fatalf("%+v", g)
	}
}

// A workflow of other work that runs when the goal is agreed stays apart
// from it: agree is refused until it is done or stopped.
func TestAgreeRefusesBesideOtherWork(t *testing.T) {
	env, asked := planEnv(t, "Yes, these are right")
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `true`: it runs\n", nil)
	time.Sleep(time.Millisecond)
	env.State.StartGoal("the notes sync")
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("true", "it runs")})
	if !r.IsError || r.Content != "a workflow of other work is running (Tags, in its build phase): the goal can be agreed once it is done or the user stops it" || len(*asked) != 0 {
		t.Fatalf("%+v", r)
	}
	env.State.mu.Lock()
	env.State.Workflow.Goal = "Add a --tag filter to notes list."
	env.State.mu.Unlock()
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit("true", "it runs")})
	if r.Content != "a workflow of other work is running (Add a --tag filter to notes list, in its build phase): the goal can be agreed once it is done or the user stops it" {
		t.Fatalf("%+v", r)
	}
	if g := env.State.GoalSnapshot(); g.Status != "agreeing" {
		t.Fatalf("%+v", g)
	}
}

// The goal's workflow reaching done meets the goal only when every
// criterion passed after the last change.
func TestAdvanceDoneNeedsEveryCriterion(t *testing.T) {
	env := goalInFinalChecks(t)
	env.State.mu.Lock()
	env.State.Goal.Criteria = append(env.State.Goal.Criteria, Criterion{Check: "test -f never.txt", Proves: "never there"})
	env.State.mu.Unlock()
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
	if g := env.State.GoalSnapshot(); g.Status != "active" || g.Passing() != 1 {
		t.Fatalf("%+v", g)
	}
}

// A workflow started while the goal is paused is other work: it neither
// meets the goal when done nor stops it when stopped.
func TestWorkflowUnderPausedGoalIsNotItsOwn(t *testing.T) {
	for _, end := range []string{"done", "stop"} {
		env := activeGoal(t, "false", "never passes")
		env.BG = NewBackground()
		env.State.PauseGoal("you stopped it")
		startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `true`: it runs\n", nil)
		_, wf := env.State.Snapshot()
		if GoalOwns(env.State.GoalSnapshot(), wf) || strings.Join(wf.Checks, "|") != "true" {
			t.Fatalf("%s: owned, checks %q", end, wf.Checks)
		}
		if end == "stop" {
			env.UserWords = func() []string { return []string{"stop the workflow"} }
			if r := run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the user asked"}); r.IsError {
				t.Fatal(r.Content)
			}
		} else {
			env.State.mu.Lock()
			env.State.Workflow.Phase = "final_checks"
			env.State.Workflow.PhaseStart["final_checks"] = time.Now()
			env.State.mu.Unlock()
			run(t, env, Verify{}, nil)
			if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
				t.Fatal(r.Content)
			}
		}
		if g := env.State.GoalSnapshot(); g.Status != "paused" || g.Why != "you stopped it" {
			t.Fatalf("%s: %+v", end, g)
		}
	}
}

// The goal's words in a sentence lose their closing full stop and their
// backticks, so the sentence ends once; an ellipsis, as in a Go path
// pattern, stays whole and ends the sentence itself.
func TestGoalWords(t *testing.T) {
	g := &Goal{Text: "Make `go test ./...` pass.\n"}
	if got := g.Words(); got != "Make go test ./... pass" {
		t.Fatalf("%q", got)
	}
	for in, want := range map[string]string{
		"the API key is missing.  ": "the API key is missing",
		"go test ./...":             "go test ./...",
		"`go test ./...`.":          "go test ./...",
		"cd ..":                     "cd ..",
	} {
		if got := Clause(in); got != want {
			t.Errorf("Clause(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"it runs": "it runs.", "it runs.": "it runs.", "go test ./...": "go test ./...", "the notes…": "the notes…",
		"can notes list run under 50ms?": "can notes list run under 50ms?", "make the tests pass!": "make the tests pass!"} {
		if got := FullStop(in); got != want {
			t.Errorf("FullStop(%q) = %q, want %q", in, got, want)
		}
	}
}

// A plan of the goal's workflow approved again keeps every criterion in
// the workflow's checks, though the plan no longer lists it: only an
// approved change of the checks drops one.
func TestReapprovalKeepsGoalCriteria(t *testing.T) {
	env := activeGoal(t, "test -f a.txt", "a.txt is there")
	env.Ask = nil // approved again where no one can answer
	startFrom(t, env, "x.md", "# X\n## Checks\n- `test -f a.txt`: a.txt is there\n", nil)
	_, wf := env.State.Snapshot()
	if strings.Join(wf.Checks, "|") != "test -f a.txt" || len(wf.StartChecks) != 0 {
		t.Fatalf("start: %q %q", wf.Checks, wf.StartChecks)
	}
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n## Checks\n- `true`: it runs\n"), 0o644)
	if r := approve(env); r.IsError {
		t.Fatal(r.Content)
	}
	if _, wf = env.State.Snapshot(); strings.Join(wf.Checks, "|") != "true|test -f a.txt" {
		t.Fatalf("approved again: %q", wf.Checks)
	}
	if checks := ProjectChecks(env); !containsString(checks, "test -f a.txt") {
		t.Fatalf("verify runs %q", checks)
	}
	// Asked, the user is told the criterion still runs.
	var asked []Question
	env.Ask = func(ctx context.Context, q Question) (string, error) { asked = append(asked, q); return "Approve", nil }
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n## Checks\n- `true`: it still runs\n"), 0o644)
	if r := approve(env); r.IsError || len(asked) != 1 || !strings.Contains(asked[0].Text, "Also run on every verify (given at start): `test -f a.txt`.") {
		t.Fatalf("%+v %+v", r, asked)
	}
}

// The checks of a workflow that is not the goal's leave the goal's
// criteria as they were agreed, though the goal is active again.
func TestOtherWorkChecksLeaveCriteria(t *testing.T) {
	env := activeGoal(t, "go test ./...", "the tests pass")
	env.BG = NewBackground()
	env.State.PauseGoal("you paused it")
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `true`: it runs\n", nil)
	env.State.ResumeGoal()
	env.Ask = func(ctx context.Context, q Question) (string, error) { return "Change them", nil }
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test -d ."}, "reason": "true proves nothing"}); r.IsError {
		t.Fatal(r.Content)
	}
	if g := env.State.GoalSnapshot(); len(g.Criteria) != 1 || g.Criteria[0].Check != "go test ./..." || g.Criteria[0].Proves != "the tests pass" {
		t.Fatalf("%+v", g.Criteria)
	}
}
