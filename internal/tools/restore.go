package tools

import "time"

// A session's log keeps the workflow, the task list and the goal each time
// they change, so a session reopened after Kyro closed (kyro -c, /resume)
// goes on with them instead of starting the workflow over.

// StateRecord is the state a session log keeps.
type StateRecord struct {
	Workflow *WorkflowRecord `json:"workflow,omitempty"`
	Todos    []Todo          `json:"todos,omitempty"`
	Goal     string          `json:"goal,omitempty"`
}

// WorkflowRecord is a workflow as a session log keeps it.
type WorkflowRecord struct {
	Goal         string               `json:"goal"`
	Phase        string               `json:"phase"`
	Checks       []string             `json:"checks,omitempty"`
	StartChecks  []string             `json:"start_checks,omitempty"`
	CheckFiles   map[string]string    `json:"check_files,omitempty"`
	CheckLabels  map[string]string    `json:"check_labels,omitempty"`
	CheckChanges []string             `json:"check_changes,omitempty"`
	PlanFile     string               `json:"plan_file,omitempty"`
	Results      map[string]string    `json:"results,omitempty"`
	Round        int                  `json:"round,omitempty"`
	Started      time.Time            `json:"started"`
	PhaseStart   map[string]time.Time `json:"phase_start,omitempty"`
	PhaseEnd     map[string]time.Time `json:"phase_end,omitempty"`
	Stopped      string               `json:"stopped,omitempty"`
	StoppedIn    string               `json:"stopped_in,omitempty"`
	Base         string               `json:"base,omitempty"`
	Dirty        []string             `json:"dirty,omitempty"`
}

// recordResultMax is how much of each phase's result a record keeps.
const recordResultMax = 20000

// Record is the state as a session log keeps it.
func (s *State) Record() StateRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := StateRecord{Todos: append([]Todo(nil), s.Todos...), Goal: s.Goal}
	if w := s.Workflow; w != nil {
		r := &WorkflowRecord{
			Goal: w.Goal, Phase: w.Phase, Checks: append([]string(nil), w.Checks...), StartChecks: append([]string(nil), w.StartChecks...),
			CheckFiles: copyMap(w.CheckFiles), CheckLabels: copyMap(w.CheckLabels), CheckChanges: append([]string(nil), w.CheckChanges...),
			PlanFile: w.PlanFile, Results: map[string]string{}, Round: w.Round, Started: w.Started,
			PhaseStart: copyMap(w.PhaseStart), PhaseEnd: copyMap(w.PhaseEnd), Stopped: w.Stopped, StoppedIn: w.StoppedIn,
			Base: w.Base, Dirty: append([]string(nil), w.Dirty...),
		}
		for k, v := range w.Results {
			r.Results[k], _ = Cap(v, recordResultMax)
		}
		rec.Workflow = r
	}
	return rec
}

// Restore takes back the state a session log kept. A workflow that was
// still running goes on in the phase it was in, which starts afresh: what
// was checked before Kyro closed is not known to hold, so its gates need a
// verify run after the restore. A finished workflow comes back as done.
func (s *State) Restore(rec StateRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Todos = append([]Todo(nil), rec.Todos...)
	s.Goal = rec.Goal
	s.Workflow = nil
	r := rec.Workflow
	if r == nil {
		return
	}
	w := &Workflow{
		Goal: r.Goal, Phase: r.Phase, Checks: append([]string(nil), r.Checks...), StartChecks: append([]string(nil), r.StartChecks...),
		CheckLabels: copyMap(r.CheckLabels), CheckChanges: append([]string(nil), r.CheckChanges...),
		PlanFile: r.PlanFile, Results: copyMap(r.Results), Round: r.Round, Started: r.Started,
		PhaseStart: copyMap(r.PhaseStart), PhaseEnd: copyMap(r.PhaseEnd), Stopped: r.Stopped, StoppedIn: r.StoppedIn,
		Base: r.Base, Dirty: append([]string(nil), r.Dirty...),
	}
	if r.CheckFiles != nil {
		w.CheckFiles = copyMap(r.CheckFiles)
	}
	s.Workflow = w
	if w.Phase == "done" {
		return
	}
	s.unverified = true
	s.testsOK = time.Time{}
	s.failedAt = time.Time{}
	s.Evidence, s.checkProof, s.shotProof = nil, "", ""
	w.PhaseStart[w.Phase] = time.Now()
}
