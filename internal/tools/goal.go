package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// A goal is what /goal works towards: the user's words and the success
// criteria agreed with them, each a command that exits 0 only when it
// holds. Every verify runs the criteria. Kyro keeps the goal going turn
// after turn while it is active, and ends it itself: met when its workflow
// is done (or, built without one, when every criterion passed after the
// last change), not met when its final checks fail. Only the model's
// workflow call marks it blocked, with a reason and what was tried.

// GoalMax is how long a goal's text may be, in characters.
const GoalMax = 4000

// CriteriaMax is how many success criteria a goal may have.
const CriteriaMax = 12

// Criterion is one success criterion: the command that proves it and what
// it proves, with how it last ran ("pass", "fail" or "" for not yet).
type Criterion struct {
	Check  string    `json:"check"`
	Proves string    `json:"proves"`
	Last   string    `json:"last,omitempty"`
	At     time.Time `json:"at,omitzero"`
	// Now is Last when the check ran after the last change, else "": how
	// it stands on the files as they are (GoalSnapshot fills it in).
	Now string `json:"-"`
}

// Goal is the goal of /goal and where it stands.
type Goal struct {
	Text     string      // as agreed, at most GoalMax characters
	Criteria []Criterion // 1 to CriteriaMax once agreed
	// Status is agreeing (the criteria are not agreed yet), active,
	// paused, blocked, met, not_met or stopped.
	Status string
	Why    string // why it is paused, blocked, not met or stopped
	Tried  string // blocked: what was tried
	// BuildNow: the user chose to build the plan now, without a workflow.
	BuildNow bool
	// Flow is when the goal's own workflow started: the one started while
	// it was active (zero: none yet).
	Flow       time.Time
	Set, Ended time.Time
	// Turns counts every turn while it was set; AutoTurns the turns Kyro
	// started itself since the user last wrote or resumed it, and AutoTotal
	// all it started since it was set; Quiet the automatic turns in a row
	// that did no work; Retries the waits for the model server.
	Turns, AutoTurns, AutoTotal, Quiet, Retries int
	// QuietIdle and QuietSame say how the quiet turns went: none made a
	// tool call, or each ended with the reply before it.
	QuietIdle, QuietSame bool
	// TokensBase is the session's tokens when it was set or reopened;
	// TokensSpent what it used before that (all it used, once it ended).
	TokensBase, TokensSpent int64
	LastReply               string // the last turn's reply, to tell a reply said again
	// Seq counts its changes of status, so each is told once.
	Seq int
}

// Over reports a goal that has ended: met, not met or stopped.
func (g *Goal) Over() bool {
	return g != nil && (g.Status == "met" || g.Status == "not_met" || g.Status == "stopped")
}

// Passing counts the criteria that passed after the last change.
func (g *Goal) Passing() int {
	n := 0
	for _, c := range g.Criteria {
		if c.Now == "pass" {
			n++
		}
	}
	return n
}

// Took is how long the goal ran: until it ended, or until now.
func (g *Goal) Took() time.Duration {
	if !g.Ended.IsZero() {
		return g.Ended.Sub(g.Set)
	}
	return time.Since(g.Set)
}

// Words are the goal's words as a sentence on the screen takes them: the
// backticks gone and a closing full stop dropped, since the sentence has
// its own.
func (g *Goal) Words() string { return Clause(g.Text) }

// Clause is text put inside a sentence: one line, no backticks and no
// closing full stop. Only a stop goes: two dots (cd ..) and an ellipsis
// (go test ./...) stay whole, and one after an ellipsis goes.
func Clause(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), " ")
	if dots := len(s) - len(strings.TrimRight(s, ".")); dots == 1 || dots > 3 {
		s = s[:len(s)-1]
	}
	return s
}

// FullStop ends a sentence with s: a full stop follows, unless s ends a
// sentence already, with a full stop, a question or exclamation mark or an
// ellipsis (go test ./...).
func FullStop(s string) string {
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "…") {
		return s
	}
	return s + "."
}

// OtherWorkRefusal is what /goal says while a workflow that is not the
// goal's runs, before the user can do what ("set a goal").
func OtherWorkRefusal(wf *Workflow, what string) string {
	return fmt.Sprintf("A workflow is running (%s, in %s): let it finish, or stop it, before you %s.", Clause(wf.Goal), phaseTitle(wf.Phase), what)
}

// OtherWork reports whether wf runs and is not the goal's own: other work,
// beside which a goal is not set or resumed.
func OtherWork(g *Goal, wf *Workflow) bool {
	return wf != nil && wf.Phase != "done" && !GoalOwns(g, wf)
}

// GoalOwns reports whether wf is the goal's own workflow: the one started
// while the goal was active.
func GoalOwns(g *Goal, wf *Workflow) bool {
	return g != nil && wf != nil && !g.Flow.IsZero() && wf.Started.Equal(g.Flow)
}

// SetTokens gives the state the session's token count, so a goal knows
// what it used.
func (s *State) SetTokens(f func() int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = f
}

// tokensNow is the session's token count (0 when unknown). The caller
// holds s.mu.
func (s *State) tokensNow() int64 {
	if s.tokens == nil {
		return 0
	}
	return s.tokens()
}

// spentLocked is what the goal has used: all of it once it is over.
func (s *State) spentLocked(g *Goal) int64 {
	if g.Over() {
		return g.TokensSpent
	}
	return g.TokensSpent + max(s.tokensNow()-g.TokensBase, 0)
}

// setStatusLocked changes the goal's status and counts the change.
func (s *State) setStatusLocked(status, why string) {
	g := s.Goal
	if status == "met" || status == "not_met" || status == "stopped" {
		g.TokensSpent = s.spentLocked(g)
		g.Ended = time.Now()
	}
	g.Status, g.Why = status, why
	g.Seq++
}

// StartGoal sets a goal from the user's words: its criteria are agreed
// next. It replaces any goal set before.
func (s *State) StartGoal(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Goal = &Goal{Text: strings.TrimSpace(text), Status: "agreeing", Set: time.Now(), TokensBase: s.tokensNow(), Seq: 1}
}

// AgreeGoal records the criteria the user agreed: the goal is active. A
// goal not set up with StartGoal (/goal with nothing after it) starts now.
func (s *State) AgreeGoal(text string, crit []Criterion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil || s.Goal.Over() {
		s.Goal = &Goal{Set: time.Now(), TokensBase: s.tokensNow()}
	}
	if t := strings.TrimSpace(text); t != "" {
		s.Goal.Text = t
	}
	s.Goal.Criteria = append([]Criterion(nil), crit...)
	if s.Goal.Status != "active" {
		s.setStatusLocked("active", "")
	}
}

// GoalSnapshot is a copy of the goal, with how each criterion stands on
// the files as they are now; nil when none is set.
func (s *State) GoalSnapshot() *Goal {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil {
		return nil
	}
	g := *s.Goal
	g.Criteria = append([]Criterion(nil), s.Goal.Criteria...)
	for i := range g.Criteria {
		c := &g.Criteria[i]
		if c.Last != "" && c.At.After(s.lastChange) {
			c.Now = c.Last
		}
	}
	g.TokensSpent = s.spentLocked(s.Goal)
	return &g
}

// GoalActive reports whether a goal is active: agreed and not paused,
// blocked or over.
func (s *State) GoalActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Goal != nil && s.Goal.Status == "active"
}

// GoalPassing reports whether every criterion of the goal passed after the
// last change, with nothing changed since the last passing verify and no
// check failing on the files as they are.
func (s *State) GoalPassing() bool {
	g := s.GoalSnapshot()
	if g == nil || len(g.Criteria) == 0 || s.Unverified() || s.ChecksFailed() {
		return false
	}
	return g.Passing() == len(g.Criteria)
}

// RecordCriterion notes how a check ran, when it is one of the goal's
// criteria.
func (s *State) RecordCriterion(check string, ok bool, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil {
		return
	}
	check = strings.TrimSpace(check)
	for i := range s.Goal.Criteria {
		c := &s.Goal.Criteria[i]
		if c.Check != check {
			continue
		}
		c.Last, c.At = "fail", at
		if ok {
			c.Last = "pass"
		}
	}
}

// PauseGoal holds an active goal: Kyro starts no turn for it until it is
// resumed. It reports whether the goal was active.
func (s *State) PauseGoal(why string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil || s.Goal.Status != "active" {
		return false
	}
	s.setStatusLocked("paused", why)
	return true
}

// ResumeGoal makes a paused or blocked goal active again, its automatic
// turns counted afresh. It reports whether it did.
func (s *State) ResumeGoal() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.Goal
	if g == nil || g.Status != "paused" && g.Status != "blocked" {
		return false
	}
	g.AutoTurns, g.Quiet, g.Retries, g.Tried = 0, 0, 0, ""
	s.setStatusLocked("active", "")
	return true
}

// EndGoal ends a goal that is active, paused or blocked: met, not_met or
// stopped, with why; or marks it blocked.
func (s *State) EndGoal(status, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.Goal
	if g == nil || g.Status != "active" && g.Status != "paused" && g.Status != "blocked" {
		return
	}
	s.setStatusLocked(status, why)
}

// BlockGoal marks the active goal blocked: why it is, and what was tried.
func (s *State) BlockGoal(why, tried string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil || s.Goal.Status != "active" {
		return
	}
	s.setStatusLocked("blocked", why)
	s.Goal.Tried = tried
}

// ClearGoal forgets the goal.
func (s *State) ClearGoal() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Goal = nil
}

// UpdateGoal changes the goal's counters with f, when one is set; it
// reports whether one is.
func (s *State) UpdateGoal(f func(g *Goal)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Goal == nil {
		return false
	}
	f(s.Goal)
	return true
}

// goalChecksLocked are the commands of an active goal's criteria. The
// caller holds s.mu.
func (s *State) goalChecksLocked() []string {
	if s.Goal == nil || s.Goal.Status != "active" {
		return nil
	}
	var out []string
	for _, c := range s.Goal.Criteria {
		out = append(out, c.Check)
	}
	return out
}

// joinGoalFlow follows an agreement while a workflow runs: the goal's own,
// or one started while the goal was being agreed, which becomes the goal's.
// Each criterion missing from its checks is added, so every verify of it
// runs them all and none can be left out.
func (s *State) joinGoalFlow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, g := s.Workflow, s.Goal
	if w == nil || w.Phase == "done" || g == nil || g.Status != "active" {
		return
	}
	g.Flow, g.BuildNow = w.Started, false
	for _, c := range g.Criteria {
		if !containsString(w.Checks, c.Check) {
			w.Checks = append(w.Checks, c.Check)
			w.StartChecks = append(w.StartChecks, c.Check)
		}
	}
}

// goalChecksChangedLocked follows an approved change of the checks of the
// goal's own workflow: the criteria still listed stay, and each command new
// to the list becomes a criterion, proving what the plan says it does, or
// else the reason for the change. The caller holds s.mu.
func (s *State) goalChecksChangedLocked(old, next []string, labels map[string]string, reason string) {
	g := s.Goal
	if g.Over() || !GoalOwns(g, s.Workflow) { // the checks of other work
		return
	}
	var kept []Criterion
	for _, c := range g.Criteria {
		if containsString(next, c.Check) {
			kept = append(kept, c)
		}
	}
	for _, c := range next {
		if containsString(old, c) {
			continue
		}
		proves := labels[c]
		if proves == "" {
			proves = reason
		}
		kept = append(kept, Criterion{Check: c, Proves: proves})
	}
	g.Criteria = kept
}

// criteriaArg reads agree's criteria: each with a check and what it
// proves. ok is false when one lacks either.
func criteriaArg(args map[string]any) (out []Criterion, ok bool) {
	raw, _ := args["criteria"].([]any)
	for _, x := range raw {
		m, isMap := x.(map[string]any)
		if !isMap {
			return nil, false
		}
		c := Criterion{Check: strings.TrimSpace(str(m, "check")), Proves: strings.TrimSpace(str(m, "proves"))}
		if c.Check == "" || c.Proves == "" {
			return nil, false
		}
		out = append(out, c)
	}
	return out, len(out) > 0
}

// goalTooLong is the refusal of a goal over GoalMax characters ("" when it
// fits).
func goalTooLong(text string) string {
	if n := utf8.RuneCountInString(text); n > GoalMax {
		return fmt.Sprintf("a goal can be up to 4,000 characters; this one is %s: put the detail in a file and name it in the goal", Thousands(n))
	}
	return ""
}

// GoalTooLongRefusal is what /goal tells the user of a goal over GoalMax
// characters, on the screen and with -p ("" when it fits).
func GoalTooLongRefusal(text string) string {
	if n := utf8.RuneCountInString(strings.TrimSpace(text)); n > GoalMax {
		return fmt.Sprintf("A goal can be up to 4,000 characters; this one is %s. Put the detail in a file and name the file in the goal.", Thousands(n))
	}
	return ""
}

// Thousands writes n with commas: 4,001.
func Thousands(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + Thousands(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// agreeGoal is workflow action agree: the user is shown the success
// criteria of the goal being set up, and Kyro records their answer. In
// Bypass the model agrees them in the user's place; where no one can
// answer, the criteria are recorded as they are, as a plan is approved
// there.
func agreeGoal(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	g := s.GoalSnapshot()
	if env.Sub != "" || (g == nil || g.Status != "agreeing") && env.Command != "goal" {
		return errResult("no goal is being set up: the user starts one with /goal")
	}
	text := strings.TrimSpace(str(args, "goal"))
	if text == "" && g != nil {
		text = g.Text
	}
	crit, ok := criteriaArg(args)
	if text == "" || !ok {
		return errResult("give the goal and at least one criterion, each with check and proves")
	}
	if long := goalTooLong(text); long != "" {
		return errResult("%s", long)
	}
	if len(crit) > CriteriaMax {
		return errResult("at most 12 criteria: merge the ones that prove the same thing")
	}
	seen := map[string]bool{}
	for _, c := range crit {
		if seen[c.Check] {
			return errResult("%s is in the list twice", c.Check)
		}
		seen[c.Check] = true
	}
	// A workflow that runs is the goal's, or was started while the goal was
	// being set up; one of other work stays apart from it.
	if _, wf := s.Snapshot(); wf != nil && wf.Phase != "done" && !GoalOwns(g, wf) && (g == nil || g.Over() || wf.Started.Before(g.Set)) {
		return errResult("a workflow of other work is running (%s, in its %s phase): the goal can be agreed once it is done or the user stops it", Clause(wf.Goal), strings.ReplaceAll(wf.Phase, "_", " "))
	}
	shown := fmt.Sprintf("agreed · %s", countText(len(crit), "criterion", "criteria"))
	if DecidesItself(env) {
		// Bypass: the model agrees the criteria in the user's place.
		s.AgreeGoal(text, crit)
		s.joinGoalFlow()
		decided(env, fmt.Sprintf("agreed the goal's %s", countText(len(crit), "criterion", "criteria")), bypassWhy(args, "reason", "they are the model's checks that the goal holds; Kyro runs each on every verify"))
		return Result{Content: "Bypass: you agreed the criteria in the user's place, and Kyro recorded them: the goal is active. Say them in your reply. Plan the work now (step 4 of /goal).", Display: shown + " · Bypass"}
	}
	if env.Ask == nil {
		s.AgreeGoal(text, crit)
		s.joinGoalFlow()
		return Result{Content: "No one was asked (no one can answer here), so Kyro recorded the criteria as they are: the goal is active. Say them in your reply. Plan the work now (step 4 of /goal).", Display: shown + " without asking"}
	}
	// The goal and its criteria are printed above the question, as a plan
	// is, so the box keeps its question in view however many there are.
	var show strings.Builder
	show.WriteString("Goal: " + text + "\n\n")
	for i, c := range crit {
		fmt.Fprintf(&show, "%d. `%s`: %s\n", i+1, c.Check, c.Proves)
	}
	const yes = "Yes, these are right"
	ans, err := env.Ask(ctx, Question{Header: "Goal", Show: show.String(), Recommended: 0,
		Text:    "Are these the success criteria for this goal? Kyro runs each one on every verify. The goal is met only when all of them pass after the last change.",
		Options: []string{yes}, Details: []string{"Kyro records them and the work starts"},
		Other: "Change them", OtherDetail: "say what to change"})
	if err != nil {
		return errResult("could not ask: %v", err)
	}
	switch ans = strings.TrimSpace(ans); {
	case ans == "" || ans == NoAnswer:
		// Closed unanswered: the goal waits, still being agreed, for the
		// user's next message.
		return Result{Content: "The user did not answer, so the criteria are not agreed yet: end your turn and say they wait for the user's answer; their next message carries on agreeing them.", Display: "not answered", IsError: true}
	case !strings.EqualFold(ans, yes):
		return Result{Content: "The user wants the criteria changed: " + FullStop(ans) + " Change them as they say and call agree again.", Display: "changes asked", IsError: true}
	}
	s.AgreeGoal(text, crit)
	s.joinGoalFlow()
	return Result{Content: "The user agreed the criteria, and Kyro recorded them: the goal is active. Kyro runs them on every verify and keeps the goal going until they all pass in the final checks. Plan the work now (step 4 of /goal).", Display: shown}
}

// blockGoal is workflow action blocked: something outside the model's
// reach blocks the active goal. It needs the reason and what was tried, and
// waits for the agents at work, whose reports may unblock it. The workflow
// stays in its phase.
func blockGoal(env *Env, args map[string]any) Result {
	s := env.State
	if env.Sub != "" || !s.GoalActive() {
		return errResult("no goal is active: blocked marks the goal of /goal")
	}
	reason, tried := strings.TrimSpace(str(args, "reason")), strings.TrimSpace(str(args, "result"))
	if reason == "" || tried == "" {
		return errResult("give the reason (what blocks the goal) and the result (what you tried)")
	}
	if busy := agentsAtWork(env); busy != "" {
		return errResult("%s (jobs wait) before you mark the goal blocked", busy)
	}
	s.BlockGoal(reason, tried)
	return Result{Content: "Kyro marked the goal blocked. End your turn now with a short reply: what blocks it, what you tried, and what the user can do to unblock it. Kyro starts no more turns for it until the user resumes it.", Display: "goal blocked · " + firstLine(reason, 80)}
}

// agentsAtWork names the agents the main agent started that still work, and
// whose reports to wait for: "agent 3 (builder) is still working: wait for
// its report", "agents 3 (builder), 4 (critic) are still working: wait for
// their reports" ("" when none).
func agentsAtWork(env *Env) string {
	var names []string
	for _, it := range env.bg().List() {
		if it.Kind == KindAgent && it.Running && it.Owner == "" {
			names = append(names, fmt.Sprintf("%d (%s)", it.ID, it.Role))
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "agent " + names[0] + " is still working: wait for its report"
	}
	return "agents " + strings.Join(names, ", ") + " are still working: wait for their reports"
}
