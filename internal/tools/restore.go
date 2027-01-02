package tools

import (
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// A session's log keeps the workflow, the task list and the goal each time
// they change, so a session reopened after Kyro closed (kyro -c, /resume)
// goes on with them instead of starting the workflow over.

// StateRecord is the state a session log keeps.
type StateRecord struct {
	Workflow  *WorkflowRecord `json:"workflow,omitempty"`
	Todos     []Todo          `json:"todos,omitempty"`
	GoalState *GoalRecord     `json:"goal_state,omitempty"`
	// Checklist is the locked checklist, definitions and statuses; a
	// restore takes its definitions from the approvals (RestoreChecklist).
	Checklist *checklist.List `json:"checklist,omitempty"`
}

// GoalRecord is a goal as a session log keeps it.
type GoalRecord struct {
	Text        string      `json:"text"`
	Criteria    []Criterion `json:"criteria,omitempty"`
	Status      string      `json:"status"`
	Why         string      `json:"why,omitempty"`
	Tried       string      `json:"tried,omitempty"`
	BuildNow    bool        `json:"build_now,omitempty"`
	Flow        time.Time   `json:"flow,omitzero"`
	Set         time.Time   `json:"set"`
	Ended       time.Time   `json:"ended,omitzero"`
	Turns       int         `json:"turns,omitempty"`
	AutoTurns   int         `json:"automatic_turns,omitempty"`
	AutoTotal   int         `json:"automatic_total,omitempty"`
	Quiet       int         `json:"quiet,omitempty"`
	Retries     int         `json:"retries,omitempty"`
	TokensSpent int64       `json:"tokens,omitempty"`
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
	Started      time.Time            `json:"started"`
	PhaseStart   map[string]time.Time `json:"phase_start,omitempty"`
	PhaseEnd     map[string]time.Time `json:"phase_end,omitempty"`
	Stopped      string               `json:"stopped,omitempty"`
	StoppedIn    string               `json:"stopped_in,omitempty"`
	Base         string               `json:"base,omitempty"`
	Dirty        []string             `json:"dirty,omitempty"`
	FinalBase    string               `json:"final_base,omitempty"`
	Replaced     bool                 `json:"checks_replaced,omitempty"`
	ReplacedPlan []string             `json:"replaced_plan,omitempty"`
	Confirmed    []string             `json:"confirmed,omitempty"`
	ReviewFails  []string             `json:"review_fails,omitempty"`
	// Order is the order of phases it was kept in: OrderCritiqueFirst, or
	// 0 for an earlier Kyro's (build, review, critique, fix, final checks,
	// with up to three fix rounds).
	Order int `json:"order,omitempty"`
}

// OrderCritiqueFirst is the order of phases since the critique proposes
// and the review decides: build, critique, review, fix, final checks.
const OrderCritiqueFirst = 2

// recordResultMax is how much of each phase's result a record keeps.
const recordResultMax = 20000

// Record is the state as a session log keeps it.
func (s *State) Record() StateRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := StateRecord{Todos: append([]Todo(nil), s.Todos...), Checklist: s.cl.list.Clone()}
	if g := s.Goal; g != nil {
		// Each criterion as it stands on the files now: one that ran before
		// the last change is kept as not run since, so a reopened goal does
		// not count it as passing. While the work is unverified (another
		// check failed, or a screenshot is due), a goal still set keeps
		// none: reopened, it needs a verify that passes whole.
		crit := append([]Criterion(nil), g.Criteria...)
		stale := s.unverified && !g.Over()
		for i := range crit {
			if stale || !crit[i].At.After(s.lastChange) {
				crit[i].Last, crit[i].At = "", time.Time{}
			}
		}
		rec.GoalState = &GoalRecord{Text: g.Text, Criteria: crit, Status: g.Status, Why: g.Why, Tried: g.Tried,
			BuildNow: g.BuildNow, Flow: g.Flow, Set: g.Set, Ended: g.Ended, Turns: g.Turns, AutoTurns: g.AutoTurns, AutoTotal: g.AutoTotal,
			Quiet: g.Quiet, Retries: g.Retries, TokensSpent: s.spentLocked(g)}
	}
	if w := s.Workflow; w != nil {
		r := &WorkflowRecord{
			Goal: w.Goal, Phase: w.Phase, Checks: append([]string(nil), w.Checks...), StartChecks: append([]string(nil), w.StartChecks...),
			CheckFiles: copyMap(w.CheckFiles), CheckLabels: copyMap(w.CheckLabels), CheckChanges: append([]string(nil), w.CheckChanges...),
			PlanFile: w.PlanFile, Results: map[string]string{}, Started: w.Started,
			PhaseStart: copyMap(w.PhaseStart), PhaseEnd: copyMap(w.PhaseEnd), Stopped: w.Stopped, StoppedIn: w.StoppedIn,
			Base: w.Base, Dirty: append([]string(nil), w.Dirty...), FinalBase: w.FinalBase,
			Replaced: w.Replaced, ReplacedPlan: append([]string(nil), w.ReplacedPlan...),
			Confirmed: append([]string(nil), w.Confirmed...), ReviewFails: append([]string(nil), w.ReviewFails...),
			Order: OrderCritiqueFirst,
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
// verify run after the restore. A finished workflow comes back as done. A
// workflow an older Kyro kept in its plan phase, or stopped in it, is not
// taken back: nothing was built, and a workflow builds an approved plan
// now (the plan file stays as it is).
//
// A workflow an earlier Kyro kept in its own order (review before the
// critique, up to three fix rounds) and still running goes on in the new
// one: one kept in its review or its critique goes on at the critique,
// which the review now follows; one kept in its fix takes the findings of
// its review and critique as its confirmed list; its fix rounds are let
// go.
//
// A goal comes back as it was kept: an active one stays active, its
// automatic turns, quiet turns and retries counted afresh; one that is
// over comes back for /goal status only.
func (s *State) Restore(rec StateRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Todos = append([]Todo(nil), rec.Todos...)
	s.Goal = nil
	if r := rec.GoalState; r != nil {
		g := &Goal{Text: r.Text, Criteria: append([]Criterion(nil), r.Criteria...), Status: r.Status, Why: r.Why, Tried: r.Tried,
			BuildNow: r.BuildNow, Flow: r.Flow, Set: r.Set, Ended: r.Ended, Turns: r.Turns, AutoTurns: r.AutoTurns, AutoTotal: r.AutoTotal,
			Quiet: r.Quiet, Retries: r.Retries, TokensSpent: r.TokensSpent, TokensBase: s.tokensNow()}
		if g.Status == "active" {
			g.AutoTurns, g.Quiet, g.Retries = 0, 0, 0
		}
		s.Goal = g
	}
	s.Workflow = nil
	r := rec.Workflow
	if r == nil || r.Phase == "plan" || r.StoppedIn == "plan" {
		return
	}
	w := &Workflow{
		Goal: r.Goal, Phase: r.Phase, Checks: append([]string(nil), r.Checks...), StartChecks: append([]string(nil), r.StartChecks...),
		CheckLabels: copyMap(r.CheckLabels), CheckChanges: append([]string(nil), r.CheckChanges...),
		PlanFile: r.PlanFile, Results: copyMap(r.Results), Started: r.Started,
		PhaseStart: copyMap(r.PhaseStart), PhaseEnd: copyMap(r.PhaseEnd), Stopped: r.Stopped, StoppedIn: r.StoppedIn,
		Base: r.Base, Dirty: append([]string(nil), r.Dirty...), FinalBase: r.FinalBase,
		Replaced: r.Replaced, ReplacedPlan: append([]string(nil), r.ReplacedPlan...),
		Confirmed: append([]string(nil), r.Confirmed...), ReviewFails: append([]string(nil), r.ReviewFails...),
	}
	if r.CheckFiles != nil {
		w.CheckFiles = copyMap(r.CheckFiles)
	}
	if r.Order < OrderCritiqueFirst && w.Phase != "done" {
		fromEarlierOrder(w) // a finished one keeps its record as it was
	}
	s.Workflow = w
	if w.Phase == "done" {
		return
	}
	s.unverified = true
	s.testsOK = time.Time{}
	s.failedAt = time.Time{}
	s.Evidence, s.checkProof, s.shotProofs = nil, "", nil
	w.PhaseStart[w.Phase] = time.Now()
}

// fromEarlierOrder moves a workflow kept by an earlier Kyro, whose review
// came before the critique, to the phase it goes on from now: a review or
// a critique under way starts again at the critique, which the review
// follows; a fix under way takes what that review and critique found as
// its confirmed list. The build, the final checks and done stay as they
// are.
func fromEarlierOrder(w *Workflow) {
	if w.Results == nil {
		w.Results = map[string]string{}
	}
	if w.PhaseStart == nil {
		w.PhaseStart = map[string]time.Time{}
	}
	if w.PhaseEnd == nil {
		w.PhaseEnd = map[string]time.Time{}
	}
	move := func(p string) string {
		if p == "review" {
			return "critique"
		}
		return p
	}
	w.Phase, w.StoppedIn = move(w.Phase), move(w.StoppedIn)
	if w.Phase == "critique" {
		// The review it ran comes after the critique now: it runs again.
		delete(w.PhaseStart, "review")
		delete(w.PhaseEnd, "review")
		delete(w.PhaseEnd, "critique")
	}
	if w.Phase == "fix" && len(w.Confirmed) == 0 {
		for _, p := range []string{"review", "critique"} {
			if f := strings.TrimSpace(w.Results[p]); f != "" {
				w.Confirmed = append(w.Confirmed, "What the "+p+" found: "+f)
			}
		}
	}
}
