package tools

import (
	"strings"
	"testing"
	"time"
)

// todo_write while a workflow runs (the owner, 21 Dec 2026: Nova's
// todo_write was refused with "a workflow is running for this task" and he
// could see no workflow): the refusal names the workflow and its phase,
// says the phases are the plan, tells the model not to try again, and how
// to go on or end it. The list is left as it was.
func TestTodoWriteNamesTheRunningWorkflow(t *testing.T) {
	env := newEnv(t)
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "Ship the upload of zip files from the console page, up to 100 MB, with a progress bar.", Phase: "review",
		Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"review": now}, PhaseEnd: map[string]time.Time{}}
	r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "Build it", "status": "in_progress"}}})
	if !r.IsError || r.Display != "workflow running · Review" ||
		!strings.HasPrefix(r.Content, "A workflow is running (Ship the upload of zip files from the console page, up to…, in its review phase): its phases are the plan, so there is no separate task list; do not call todo_write again while it runs.") ||
		!strings.Contains(r.Content, "Go on with the workflow tool (the next phase is fix or final checks), or, if the user wants it ended, stop it with the workflow tool (it asks them first).") {
		t.Fatalf("%+v", r)
	}
	if todos, _ := env.State.Snapshot(); len(todos) != 0 {
		t.Fatalf("no list while it runs: %v", todos)
	}

	env.State.Workflow.Phase, env.State.Workflow.Goal = "final_checks", ""
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{}}); !r.IsError || !strings.Contains(r.Content, "(no goal given, in its final checks phase)") || !strings.Contains(r.Content, "Go on with the workflow tool (it ends when the final checks pass), or") {
		t.Fatalf("%+v", r)
	}

	env.State.Workflow.Phase = "done" // ended: the list is back
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "Tidy up", "status": "pending"}}}); r.IsError {
		t.Fatalf("after the workflow: %+v", r)
	}
	if !strings.Contains(TodoWrite{}.Description(), "Not while a workflow runs") {
		t.Fatal("the description says it is off in a workflow")
	}
}
