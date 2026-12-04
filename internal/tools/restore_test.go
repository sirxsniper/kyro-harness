package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A workflow kept in a record comes back as it was, in a phase that starts
// afresh and needs a verify run again.
func TestStateRecordRoundTrip(t *testing.T) {
	s := NewState()
	start := time.Now().Add(-time.Hour)
	s.Workflow = &Workflow{Goal: "add tags", Phase: "review", Checks: []string{"go test ./...", "sh .kyro/checks/tags.sh"},
		StartChecks: []string{"go test ./..."}, CheckFiles: map[string]string{".kyro/checks/tags.sh": "abc"},
		CheckLabels: map[string]string{"go test ./...": "the tests pass"}, PlanFile: ".kyro/plans/tags.md",
		Results: map[string]string{"build": "built", "critique": strings.Repeat("x", 30000)}, Started: start, Confirmed: []string{"name the file"},
		PhaseStart: map[string]time.Time{"build": start, "review": start}, PhaseEnd: map[string]time.Time{"build": start},
		Base: "tree1", Dirty: []string{"search.go"}}
	s.Todos = []Todo{{Content: "write tests", Status: "pending"}}
	s.StartGoal("tags")
	b, err := json.Marshal(s.Record())
	if err != nil {
		t.Fatal(err)
	}
	var rec StateRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	r := NewState()
	r.Restore(rec)
	_, wf := r.Snapshot()
	if wf == nil || wf.Phase != "review" || wf.Goal != "add tags" || strings.Join(wf.Checks, "|") != "go test ./...|sh .kyro/checks/tags.sh" ||
		wf.CheckFiles[".kyro/checks/tags.sh"] != "abc" || wf.PlanFile != ".kyro/plans/tags.md" || strings.Join(wf.Confirmed, "|") != "name the file" ||
		wf.Base != "tree1" || len(wf.Dirty) != 1 || wf.CheckLabels["go test ./..."] != "the tests pass" || len(wf.StartChecks) != 1 {
		t.Fatalf("restored: %+v", wf)
	}
	if !wf.Started.Equal(start) || !wf.PhaseStart["build"].Equal(start) || !wf.PhaseEnd["build"].Equal(start) {
		t.Fatalf("times: %+v", wf)
	}
	if !wf.PhaseStart["review"].After(start) {
		t.Fatal("the phase it was in starts afresh")
	}
	if n := len(wf.Results["critique"]); n > recordResultMax+100 || wf.Results["build"] != "built" {
		t.Fatalf("results are kept, each capped: %d", n)
	}
	if todos, _ := r.Snapshot(); len(todos) != 1 || todos[0].Content != "write tests" || r.Goal == nil || r.Goal.Text != "tags" {
		t.Fatalf("todos: %+v", todos)
	}
	if !r.Unverified() || r.PassedSince(time.Time{}) {
		t.Fatal("what passed before is not known to hold: a fresh verify is needed")
	}
}

// A finished workflow comes back as done, with nothing to check.
func TestStateRecordDone(t *testing.T) {
	s := NewState()
	s.Workflow = &Workflow{Goal: "g", Phase: "done", Results: map[string]string{}, PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
	r := NewState()
	r.Restore(s.Record())
	if _, wf := r.Snapshot(); wf == nil || wf.Phase != "done" || r.WorkflowActive() || r.Unverified() {
		t.Fatalf("done: %+v", wf)
	}
	r.Restore(StateRecord{})
	if _, wf := r.Snapshot(); wf != nil {
		t.Fatal("an empty record has no workflow")
	}
}

// A workflow an older Kyro kept in its plan phase, or stopped in it, is
// not taken back: a workflow builds an approved plan now. The task list
// and the goal are; a goal an older Kyro kept as words alone is not.
func TestStateRecordInThePlanPhaseIsDropped(t *testing.T) {
	for name, wf := range map[string]string{
		"planning": `{"goal":"add tags","phase":"plan","plan_file":".kyro/plans/tags.md","started":"2026-11-27T10:00:00Z"}`,
		"stopped":  `{"goal":"add tags","phase":"done","stopped":"the user asked","stopped_in":"plan","plan_file":".kyro/plans/tags.md","started":"2026-11-27T10:00:00Z","phase_start":{"plan":"2026-11-27T10:00:00Z"},"phase_end":{"plan":"2026-11-27T10:05:00Z","done":"2026-11-27T10:05:00Z"}}`,
	} {
		var rec StateRecord
		if err := json.Unmarshal([]byte(`{"workflow":`+wf+`,"todos":[{"content":"a","status":"pending"}],"goal":"tags","goal_state":{"text":"tags","status":"paused","why":"you stopped it","set":"2026-11-27T10:00:00Z"}}`), &rec); err != nil {
			t.Fatal(err)
		}
		r := NewState()
		r.Restore(rec)
		if todos, wf := r.Snapshot(); wf != nil || r.WorkflowActive() || len(todos) != 1 || r.Goal == nil || r.Goal.Text != "tags" || r.Goal.Status != "paused" || r.Unverified() {
			t.Fatalf("%s: dropped: %+v %+v", name, wf, todos)
		}
	}
	// Stopped in a later phase, it comes back as done.
	var rec StateRecord
	json.Unmarshal([]byte(`{"workflow":{"goal":"add tags","phase":"done","stopped":"the user asked","stopped_in":"review","plan_file":".kyro/plans/tags.md","started":"2026-11-27T10:00:00Z"}}`), &rec)
	r := NewState()
	r.Restore(rec)
	if _, wf := r.Snapshot(); wf == nil || wf.Phase != "done" || wf.StoppedIn != "review" {
		t.Fatalf("stopped in review: %+v", wf)
	}
}
