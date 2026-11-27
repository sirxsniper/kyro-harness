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
		Results: map[string]string{"plan": "the plan", "build": strings.Repeat("x", 30000)}, Round: 1, Started: start,
		PhaseStart: map[string]time.Time{"plan": start, "review": start}, PhaseEnd: map[string]time.Time{"plan": start},
		Base: "tree1", Dirty: []string{"search.go"}}
	s.Todos = []Todo{{Content: "write tests", Status: "pending"}}
	s.Goal = "tags"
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
		wf.CheckFiles[".kyro/checks/tags.sh"] != "abc" || wf.PlanFile != ".kyro/plans/tags.md" || wf.Round != 1 ||
		wf.Base != "tree1" || len(wf.Dirty) != 1 || wf.CheckLabels["go test ./..."] != "the tests pass" || len(wf.StartChecks) != 1 {
		t.Fatalf("restored: %+v", wf)
	}
	if !wf.Started.Equal(start) || !wf.PhaseStart["plan"].Equal(start) || !wf.PhaseEnd["plan"].Equal(start) {
		t.Fatalf("times: %+v", wf)
	}
	if !wf.PhaseStart["review"].After(start) {
		t.Fatal("the phase it was in starts afresh")
	}
	if n := len(wf.Results["build"]); n > recordResultMax+100 || wf.Results["plan"] != "the plan" {
		t.Fatalf("results are kept, each capped: %d", n)
	}
	if todos, _ := r.Snapshot(); len(todos) != 1 || todos[0].Content != "write tests" || r.Goal != "tags" {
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
