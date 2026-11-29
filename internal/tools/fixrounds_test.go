package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// inFinalChecks puts env's workflow in the final checks with its fix
// rounds used.
func inFinalChecks(env *Env, rounds int) {
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "Add tags", Phase: "final_checks", Round: rounds, Started: now.Add(-time.Minute), Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": now.Add(-time.Minute), "final_checks": now}, PhaseEnd: map[string]time.Time{}}
}

// When three fix rounds are used up and the checks still fail, advancing to
// fix ends the workflow as stopped in final_checks, with what it started:
// the model is told to report what still fails, and nothing is left
// waiting on a workflow that cannot move.
func TestFixRoundsUsedUpEndTheWorkflow(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.BG = NewBackground()
	inFinalChecks(env, 3)
	job := env.BG.StartAgentWith(AgentStart{Role: "explorer", Task: "look"}, func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "the tag test still fails"})
	if r.IsError || r.Display != "stopped · final_checks · 3 fix rounds used" ||
		!strings.HasPrefix(r.Content, "Three fix rounds are used up, so Kyro has ended the workflow in final_checks. Stopped with it: agent 1") ||
		!strings.HasSuffix(r.Content, "Tell the user what still fails and why (each failing check and the cause you found), what you tried, and what you would try next. Do not carry on with its work unless they ask.") {
		t.Fatalf("%+v", r)
	}
	_, wf := env.State.Snapshot()
	if wf.Phase != "done" || wf.StoppedIn != "final_checks" || wf.Stopped != "the checks still fail after 3 fix rounds" || wf.PhaseEnd["done"].IsZero() || wf.PhaseEnd["final_checks"].IsZero() || wf.Round != 3 {
		t.Fatalf("%+v", wf)
	}
	if it, _, _ := env.BG.Wait(context.Background(), job.ID, time.Minute); it.Running || it.StoppedBy != "Kyro" {
		t.Fatalf("the agent it started is stopped: %+v", it)
	}
	if env.State.WorkflowActive() {
		t.Fatal("the workflow is over")
	}
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "say what fails", "status": "in_progress"}}}); r.IsError {
		t.Fatalf("a task list works again: %s", r.Content)
	}
}

// With rounds left, advancing to fix is a fix round as before.
func TestFixRoundsLeftAdvanceToFix(t *testing.T) {
	env := newEnv(t)
	inFinalChecks(env, 2)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "1 check fails"}); r.IsError || r.Display != "final_checks → fix" {
		t.Fatalf("%+v", r)
	}
	if _, wf := env.State.Snapshot(); wf.Round != 3 || wf.Phase != "fix" {
		t.Fatalf("%+v", wf)
	}
}

// Phases are named as people read them, so the stop question says "Final
// checks", not "Final_checks".
func TestStopQuestionNamesThePhase(t *testing.T) {
	env := newEnv(t)
	inFinalChecks(env, 1)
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
