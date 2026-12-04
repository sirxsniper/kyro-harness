package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// inFinalChecks puts env's workflow in the final checks.
func inFinalChecks(env *Env) {
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "Add tags", Phase: "final_checks", Started: now.Add(-time.Minute), Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": now.Add(-time.Minute), "final_checks": now}, PhaseEnd: map[string]time.Time{}}
}

// A failing verify in the final checks stops the workflow as checks failed,
// with what it started: the model is told to show exactly what failed and
// to fix nothing, and nothing is left waiting on a workflow that cannot
// move. There is no fix after the final checks.
func TestFinalChecksFailureStopsTheWorkflow(t *testing.T) {
	env := newEnv(t)
	env.BG = NewBackground()
	env.Checks = []string{"echo the tag test failed; exit 1"}
	inFinalChecks(env)
	job := env.BG.StartAgentWith(AgentStart{Role: "explorer", Task: "look"}, func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	r := run(t, env, Verify{}, nil)
	if !r.IsError || r.Display != FinalChecksFailedDisplay ||
		!strings.Contains(r.Content, "the tag test failed") ||
		!strings.Contains(r.Content, "Kyro has stopped the workflow as checks failed. The final checks only verify: nothing is fixed after them and nothing runs again. Stopped with it: agent 1") ||
		!strings.HasSuffix(r.Content, "Fix nothing and do not carry on with the workflow's work: the user decides what comes next.") ||
		strings.Contains(r.Content, "Fix the failures above") {
		t.Fatalf("%+v", r)
	}
	_, wf := env.State.Snapshot()
	if wf.Phase != "done" || wf.StoppedIn != "final_checks" || wf.Stopped != FinalChecksFailed || wf.PhaseEnd["done"].IsZero() || wf.PhaseEnd["final_checks"].IsZero() ||
		!strings.Contains(wf.Results["final_checks"], "`echo the tag test failed; exit 1` failed") {
		t.Fatalf("%+v", wf)
	}
	if it, _, _ := env.BG.Wait(context.Background(), job.ID, time.Minute); it.Running || it.StoppedBy != "Kyro" {
		t.Fatalf("the agent it started is stopped: %+v", it)
	}
	if env.State.WorkflowActive() {
		t.Fatal("the workflow is over")
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "the tag test fails"}); !r.IsError {
		t.Fatalf("no fix after checks failed: %+v", r)
	}
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "say what fails", "status": "in_progress"}}}); r.IsError {
		t.Fatalf("a task list works again: %s", r.Content)
	}
}

// From the final checks there is only done: advancing to fix is refused
// with why, and the workflow stays where it is.
func TestFinalChecksHaveNoFix(t *testing.T) {
	env := newEnv(t)
	inFinalChecks(env)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "1 check fails"})
	if !r.IsError || !strings.Contains(r.Content, "the final checks only verify") {
		t.Fatalf("%+v", r)
	}
	if _, wf := env.State.Snapshot(); wf.Phase != "final_checks" {
		t.Fatalf("%+v", wf)
	}
	if got := nextPhase["final_checks"]; len(got) != 1 || got[0] != "done" {
		t.Fatalf("after the final checks: %v", got)
	}
}

// A verify that fails outside the final checks stops nothing: the build and
// the fix go on fixing what failed.
func TestFailingVerifyInTheFixStopsNothing(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"exit 1"}
	inFinalChecks(env)
	env.State.Workflow.Phase = "fix"
	r := run(t, env, Verify{}, nil)
	if !r.IsError || !strings.Contains(r.Content, "Verify failed. Fix the failures above, then run verify again.") {
		t.Fatalf("%+v", r)
	}
	if !env.State.WorkflowActive() {
		t.Fatal("the fix goes on")
	}
}

// Phases are named as people read them, so the stop question says "Final
// checks", not "Final_checks".
func TestStopQuestionNamesThePhase(t *testing.T) {
	env := newEnv(t)
	inFinalChecks(env)
	var asked []Question
	env.Ask = func(ctx context.Context, q Question) (string, error) {
		asked = append(asked, q)
		return "Keep going", nil
	}
	run(t, env, WorkflowTool{}, map[string]any{"action": "stop", "reason": "the model wants to stop"})
	if len(asked) != 1 || !strings.HasPrefix(asked[0].Text, "Stop the workflow in the Final checks phase?") {
		t.Fatalf("%+v", asked)
	}
	for p, want := range map[string]string{"build": "Build", "final_checks": "Final checks", "critique": "Critique", "done": "Done", "": "", "some_phase": "Some phase"} {
		if got := phaseTitle(p); got != want {
			t.Errorf("%q: %q", p, got)
		}
	}
}
