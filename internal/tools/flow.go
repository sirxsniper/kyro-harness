package tools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ---- todo_write ---------------------------------------------------------------

// workflowPhase is the running workflow's phase, by its title.
func workflowPhase(s *State) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Workflow == nil {
		return ""
	}
	return phaseTitle(s.Workflow.Phase)
}

// workflowNoList is why todo_write is refused while a workflow runs ("" when
// none runs): it names the workflow and its phase, and says what to do
// instead, so the model goes on with the workflow and does not try the
// list again.
func workflowNoList(s *State) string {
	s.mu.Lock()
	wf := s.Workflow
	if wf == nil || wf.Phase == "done" {
		s.mu.Unlock()
		return ""
	}
	goal, phase, next := wf.Goal, wf.Phase, nextPhase[wf.Phase]
	s.mu.Unlock()
	if goal = shortLabel(Clause(goal), 60); goal == "" {
		goal = "no goal given"
	}
	var names []string
	for _, n := range next {
		if n != "done" {
			names = append(names, strings.ToLower(phaseTitle(n)))
		}
	}
	then := ""
	switch {
	case len(names) > 0:
		then = " (the next phase is " + strings.Join(names, " or ") + ")"
	case phase == "final_checks":
		then = " (it ends when the final checks pass)"
	}
	return fmt.Sprintf("A workflow is running (%s, in its %s phase): its phases are the plan, so there is no separate task list; do not call todo_write again while it runs. Go on with the workflow tool%s, or, if the user wants it ended, stop it with the workflow tool (it asks them first).",
		goal, strings.ToLower(phaseTitle(phase)), then)
}

type TodoWrite struct{}

func (TodoWrite) Name() string { return "todo_write" }
func (TodoWrite) Description() string {
	return "The task list: send the whole list each time. Not while a workflow runs: its phases are the plan."
}
func (TodoWrite) Schema() map[string]any {
	return schema([]string{"todos"}, map[string]any{
		"todos": map[string]any{
			"type": "array",
			"items": schema([]string{"content", "status"}, map[string]any{
				"content": map[string]any{"type": "string"},
				"status":  map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}},
			}),
		},
	})
}

func (TodoWrite) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if msg := workflowNoList(env.State); msg != "" {
		return Result{Content: msg, Display: "workflow running · " + workflowPhase(env.State), IsError: true}
	}
	raw, _ := args["todos"].([]any)
	var list []Todo
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		st := str(m, "status")
		if st != "in_progress" && st != "completed" {
			st = "pending"
		}
		if c := strings.TrimSpace(str(m, "content")); c != "" {
			list = append(list, Todo{Content: c, Status: st})
		}
	}
	if len(list) > 12 {
		if env.Sub != "" { // a subagent's own list: it cannot start a workflow
			return errResult("%d steps is too many for a task list; keep it to 12 or fewer, each a larger part of the task", len(list))
		}
		return errResult("%d steps is too many for a task list; start a workflow instead (workflow action start)", len(list))
	}
	// A change of pages alone, in a project with no checks of its own, is
	// proven by its pictures (PicturedOnly).
	noChecks := env.Sub == "" && slices.ContainsFunc(list, func(t Todo) bool { return t.Status == "completed" }) && len(ProjectChecks(env)) == 0
	s := env.State
	s.mu.Lock()
	now := time.Now()
	prev := map[string]Todo{}
	for _, t := range s.Todos {
		prev[t.Content] = t
	}
	var held []string
	for i := range list {
		t := &list[i]
		p, had := prev[t.Content]
		if had {
			t.Started, t.Ended, t.listedAt = p.Started, p.Ended, p.listedAt
			t.Held = p.Held && t.Status == "in_progress"
		}
		if t.Status == "completed" && (!had || p.Status != "completed") && env.Sub == "" {
			// Ticked now: the work it changed must be proven first.
			since := s.tickSinceLocked(*t)
			if s.unprovenSinceLocked(since) && !(noChecks && s.picturedOnly()) {
				t.Status, t.Held = "in_progress", true
				if t.Started.IsZero() {
					// Held to the same work however often it is ticked
					// again, until it is proven.
					t.Started = s.workFromLocked(since)
				}
				held = append(held, t.Content)
			}
		}
		if t.Status != "pending" && t.Started.IsZero() {
			t.Started, t.listedAt = now, s.listedLocked()
		}
		if t.Status == "completed" && t.Ended.IsZero() {
			t.Ended = now
		}
		if t.Status != "completed" {
			t.Ended = time.Time{}
		}
	}
	s.Todos = list
	s.todosAt = now
	passed, shots, review, pages := s.testsOK.After(s.lastChange) && !s.checksFailed(), s.shotsMissing(), "", noChecks && s.pagesOnly()
	if _, rv := s.open(true); len(rv) > 0 && !s.trivial() {
		review = pictureNumbers(rv)
	}
	s.mu.Unlock()
	done := 0
	var b strings.Builder
	for _, t := range list {
		mark := "[ ]"
		switch t.Status {
		case "completed":
			mark = "[x]"
			done++
		case "in_progress":
			mark = "[>]"
		}
		fmt.Fprintf(&b, "%s %s", mark, t.Content)
		if t.Held {
			b.WriteString(" (held: not proven)")
		}
		b.WriteString("\n")
	}
	content := fmt.Sprintf("Task list saved (%d of %d done).\n%s", done, len(list), b.String())
	display := fmt.Sprintf("%d of %d done", done, len(list))
	if len(held) > 0 {
		content += "\n" + heldNote(held, passed, shots, review, s.ReviewOwed(env.Owner), pages)
		display += fmt.Sprintf(" · %d held for proof", len(held))
	}
	return Result{Content: content, Display: display}
}

// tickSinceLocked is where the work a tick of t must prove begins: when it
// started; for an item never started, when the list was last written; for
// one that changed nothing since it started, when the list was last
// written before it started (done before it was marked in progress). The
// caller holds s.mu.
func (s *State) tickSinceLocked(t Todo) time.Time {
	since := t.Started
	switch {
	case since.IsZero():
		since = s.todosAt
	case s.lastChange.Before(since) && !t.listedAt.IsZero():
		since = t.listedAt
	}
	return since
}

// WaitsForProof reports whether a tick of t would be held now: it is held
// already, or files changed for it and nothing proved them.
func (s *State) WaitsForProof(t Todo) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return t.Held || s.unprovenSinceLocked(s.tickSinceLocked(t))
}

// TickProven marks completed the items Kyro held for proof whose work is
// proven now, as the model asked, and returns them.
func (s *State) TickProven() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var done []string
	for i := range s.Todos {
		t := &s.Todos[i]
		if t.Held && t.Status == "in_progress" && !s.unprovenSinceLocked(s.tickSinceLocked(*t)) {
			t.Status, t.Held, t.Ended = "completed", false, time.Now()
			done = append(done, t.Content)
		}
	}
	return done
}

// unprovenSinceLocked reports whether files changed at or after since and
// nothing proved them: the work is unverified, and its changes since then
// are more than trivial (the docs, comments, a line or two in one file).
// The caller holds s.mu.
func (s *State) unprovenSinceLocked(since time.Time) bool {
	if !s.unverified {
		return false
	}
	set := map[string]*Delta{}
	for p, d := range s.sinceProof {
		if !s.changedAt[p].Before(since) {
			set[p] = d
		}
	}
	return !trivialSet(set)
}

// workFromLocked is where the work an item is held to began: since, or,
// with since zero (no list before), the first change not proven yet. The
// caller holds s.mu.
func (s *State) workFromLocked(since time.Time) time.Time {
	if !since.IsZero() {
		return since
	}
	for p := range s.sinceProof {
		if at := s.changedAt[p]; since.IsZero() || at.Before(since) {
			since = at
		}
	}
	return since
}

// listedLocked is where the work of an item that starts now may have
// begun: when the list was last written, or when the turn began, if that
// was later or the list was never written. The caller holds s.mu.
func (s *State) listedLocked() time.Time {
	if s.todosAt.After(s.turnAt) {
		return s.todosAt
	}
	return s.turnAt
}

// heldNote tells the model which items Kyro kept in progress, and what
// their proof still lacks: verify, unless it passed after the last change
// (passed) or the change is of pages alone with no checks to run, which
// their pictures prove (pages), the pictures still to take (shots), and the
// review of those taken (review names them, "" none). Kyro ticks them
// itself once proven. When the model went on twice from its pictures
// without that review (owed names them), the review comes first, as the
// pictures and verify wait for it, and the note says only what follows it.
func heldNote(items []string, passed bool, shots []string, review, owed string, pages bool) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = fmt.Sprintf("%q", it)
	}
	if owed != "" {
		var then []string
		if !passed && !pages {
			then = append(then, "run verify with checks that run what you built")
		}
		if len(shots) > 0 {
			then = append(then, "take "+strings.Join(shots, " and ")+" (screenshot tool)")
		}
		next := ""
		if len(then) > 0 {
			next = ", then " + strings.Join(then, ", ")
		}
		return "Not ticked: " + strings.Join(quoted, ", ") + ". You went on twice without writing what you saw in " + owed + ": write seen:, wrong: and missing: (none where none) for each in your next message" + next + ", and Kyro marks it completed."
	}
	var what []string
	if len(shots) > 0 {
		what = append(what, "take "+strings.Join(shots, " and ")+" (screenshot tool)")
	}
	if review != "" {
		what = append(what, "write seen:, wrong: and missing: for the pictures "+review)
	}
	why := "verify passed after the last change; still to do: "
	switch {
	case pages && len(what) > 0:
		why = "Its pictures prove a change of pages; still to do: "
	case !passed || len(what) == 0:
		what = append([]string{"run verify with checks that run what you built"}, what...)
		why = "Files changed since it started, and nothing has proved them since: "
	}
	return "Not ticked: " + strings.Join(quoted, ", ") + ". " + why + strings.Join(what, ", ") + ", and Kyro marks it completed. If it cannot be proven here, leave it in progress and end your reply with \"Not verified:\" and why."
}

// ---- workflow -----------------------------------------------------------------

type WorkflowTool struct{}

func (WorkflowTool) Name() string { return "workflow" }
func (WorkflowTool) Description() string {
	return "Build an approved plan through its phases: build, critique, review, fix, final_checks. start with plan_file begins at build; advance with phase and result when a phase is finished (from review also confirmed, unless a reviewer's report gives it); status shows the phase; checks with checks and reason changes the checks, with the user's approval; stop with reason when the user asks (its agents and jobs stop too)."
}
func (WorkflowTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action":    map[string]any{"type": "string", "enum": []string{"start", "advance", "status", "checks", "stop", "agree", "blocked", "prove", "propose", "flag"}},
		"goal":      prop("string", "What the work must achieve."),
		"plan_file": prop("string", "start: the approved plan file."),
		"checks":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For start: only short checks the user gave (for /goal, the agreed criteria), else none: the plan's ## Checks are the workflow's. For checks: the whole new list. Each the command alone."},
		"criteria": map[string]any{"type": "array", "items": schema(nil, map[string]any{"check": map[string]any{"type": "string"}, "proves": map[string]any{"type": "string"}}),
			"description": "agree, for /goal: each criterion's check (exits 0 only when it holds) and what it proves."},
		"reason": prop("string", "checks: why a check cannot work as written, never to make failing work pass; stop: what the user asked, in their words, or \"Blocked: <why>\" when you stop it yourself; never a name."),
		"phase":  map[string]any{"type": "string", "enum": Phases},
		"result": prop("string", "What the phase produced (changes, proposals, findings); blocked: what you tried."),
		"confirmed": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "advance from review when no reviewer's report holds a Confirmed list: each confirmed item with its evidence; [] when nothing is confirmed."},
	})
}

// nextPhase is the order: the build ends when its checks pass; the
// critique proposes changes and the review decides which hold; the one fix
// applies the confirmed list (none, and no fix, when nothing holds); the
// final checks only verify: they pass and the workflow is done, or they
// fail and it stops as checks failed.
var nextPhase = map[string][]string{
	"build":        {"critique"},
	"critique":     {"review"},
	"review":       {"fix", "final_checks"},
	"fix":          {"final_checks"},
	"final_checks": {"done"},
}

func (WorkflowTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	if msg := ChecksWithWords("workflow", args); msg != "" {
		return errResult("%s", msg)
	}
	switch str(args, "action") {
	case "start":
		if s.TodosOpen() {
			return errResult("a task list is open for this task; finish it, or clear it with todo_write and an empty list, before starting a workflow")
		}
		goal := strings.TrimSpace(str(args, "goal"))
		if !checksList(args) {
			return errResult("checks must be a list of commands, each a string; nothing was run")
		}
		var checks []string
		if raw, ok := args["checks"].([]any); ok {
			for _, c := range raw {
				if c, ok := c.(string); ok && strings.TrimSpace(c) != "" {
					checks = append(checks, strings.TrimSpace(c))
				}
			}
		}
		planFile := strings.TrimSpace(str(args, "plan_file"))
		if planFile == "" {
			return planFirst(env, goal)
		}
		// A workflow started under an active goal is the goal's: it runs
		// every agreed criterion, whether the plan lists it or not.
		s.mu.Lock()
		for _, c := range s.goalChecksLocked() {
			if !containsString(checks, c) {
				checks = append(checks, c)
			}
		}
		s.mu.Unlock()
		p := Resolve(env.Root, planFile)
		if !IsPlanFile(env.Root, p) {
			return errResult("a plan file lives under %s/ and ends in .md", PlansDir)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return errResult("cannot read the plan: %v", err)
		}
		plan, planFile := string(b), Rel(env.Root, p)
		if unreadableChecks(plan) {
			return errResult(noCheckLine)
		}
		if _, wf := s.Snapshot(); wf != nil && wf.Phase != "done" {
			if wf.PlanFile == planFile {
				// Started again from its own plan: it goes on, with what it built.
				return Result{Content: "The workflow on " + planFile + " is running already, in its " + strings.ReplaceAll(wf.Phase, "_", " ") + " phase: go on with it, or stop it first to start it over.", Display: "running already · " + phaseTitle(wf.Phase)}
			}
			// One workflow at a time: another is never dropped for a new
			// one without the user's say.
			return Result{Content: fmt.Sprintf("A workflow is running (%s, in %s): let it finish, or stop it first with workflow action stop (the user is asked unless their latest message asks for it), before you start another.", Clause(wf.Goal), phaseTitle(wf.Phase)),
				Display: "another is running · " + phaseTitle(wf.Phase), IsError: true}
		}
		// The user's answer in the plan's box holds until their next message.
		switch s.choice(planFile) {
		case "keep":
			return Result{Content: "The user chose to keep " + planFile + " for later, so no workflow starts for it until their next message: build nothing now, and end your reply with its path and that /build builds it.", Display: "kept for later by the user", IsError: true}
		case "now":
			return Result{Content: "The user chose to build " + planFile + " now, without a workflow, so no workflow starts for it until their next message: make the changes it lists yourself, with its tests, then run verify with its checks.", Display: "build now, by the user's choice", IsError: true}
		}
		if !env.Approvals.Approved(p) {
			return errResult("%s is not approved as it is now, and a workflow builds only an approved plan: call approve_plan with plan_file %s and `then` set to workflow, and do what its result says.", planFile, planFile)
		}
		s.ActivateChecklist(env, planFile) // a kept plan's list starts with its build
		if goal == "" {
			goal = planTitle(plan, planFile)
		}
		dirty := dirtyFiles(ctx, env.Root)
		base := ""
		if env.Tree != nil {
			base = env.Tree()
		}
		s.mu.Lock()
		now := time.Now()
		// A check given at the start that the plan lists is the plan's: it
		// goes when an approved change of the plan drops it.
		s.Workflow = &Workflow{Goal: goal, Checks: checks, StartChecks: notInPlan(checks, planChecks(plan)), PlanFile: planFile, Phase: "build", Results: map[string]string{}, Started: now,
			PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}, Base: base, Dirty: dirty}
		if g := s.Goal; g != nil && g.Status == "active" {
			g.Flow, g.BuildNow = now, false // the goal's own
		}
		s.adoptPlanChecksLocked(env.Root, plan)
		all := append([]string(nil), s.Workflow.Checks...)
		s.Todos = nil
		s.mu.Unlock()
		note := ""
		if len(all) > 0 {
			s.ResetProof() // a verify that passed before the workflow ran none of the approved checks
			note = fmt.Sprintf(" Every verify runs its %s.", countText(len(all), "check", "checks"))
		}
		if missing := missingCheckScripts(env.Root, all); len(missing) > 0 && !delegated(env) {
			note += " " + writeScripts(missing) // a builder is told in its brief
		}
		return Result{Content: "Workflow started at build from the approved plan " + planFile + "." + note + " " + phasesLine + " While it runs its phases are the plan: there is no task list, so todo_write is off until it ends. " + hintFor(env, "build"), Display: "build · " + planFile}
	case "stop":
		return stopWorkflow(ctx, env, args)
	case "checks":
		return changeChecks(ctx, env, args)
	case "prove":
		return proveItems(env, args)
	case "propose":
		return proposeItem(ctx, env, args)
	case "flag":
		return flagItem(ctx, env, args)
	case "status":
		_, wf := s.Snapshot()
		list := checklistStatus(env)
		if wf == nil && list != "" {
			return Result{Content: "No workflow is running.\n\n" + list, Display: "checklist"}
		}
		if wf == nil {
			return Result{Content: "No workflow is running.", Display: "no workflow"}
		}
		content := fmt.Sprintf("Goal: %s\nPhase: %s", wf.Goal, wf.Phase)
		if wf.Stopped != "" {
			content += fmt.Sprintf("\nStopped in %s: %s", phaseTitle(wf.StoppedIn), wf.Stopped)
		}
		if _, ended := wf.PhaseEnd["review"]; ended {
			content += "\nConfirmed by the review: " + countText(len(wf.Confirmed), "item", "items")
		}
		if tl := FlowTimeline(env); tl != "" {
			content += "\n\n" + tl
		}
		if list != "" {
			content += "\n\n" + list
		}
		return Result{Content: content, Display: wf.Phase}
	case "agree":
		return agreeGoal(ctx, env, args)
	case "blocked":
		return blockGoal(env, args)
	case "advance":
	default:
		return errResult("action must be start, advance, status, checks, stop, agree, blocked, prove, propose or flag")
	}

	_, wf := s.Snapshot()
	if wf == nil {
		return errResult("no workflow is running; use action start first")
	}
	to := str(args, "phase")
	result := strings.TrimSpace(str(args, "result"))
	if wf.Phase == "done" {
		return errResult("the workflow is already done; nothing comes after done")
	}
	if msg := kyroOnlyApproval(env, wf); msg != "" {
		return errResult("%s", msg)
	}
	if wf.Phase == "final_checks" && to == "fix" {
		return errResult("the final checks only verify: there is no fix after them. Run verify; when it passes, advance to done; when it fails, Kyro stops the workflow as checks failed and the user decides what comes next")
	}
	// The review ends with one confirmed list: what the fix applies. It
	// decides the phase after the review when none is named.
	var confirmed []string
	if wf.Phase == "review" {
		// The reviewer's report is read once it has ended.
		if busy := workingAgents(env, wf, to); busy != "" {
			return errResult("%s still working: wait for its report (jobs wait) before you leave the %s phase; the user can be answered meanwhile", busy, wf.Phase)
		}
		list, ok := reviewConfirmed(env, wf, args)
		if !ok {
			return errResult("the review ends with one confirmed list, and Kyro found none: no reviewer's report since the review began has a ## Confirmed list. Give confirmed: each item with its evidence (a critique proposal that holds, a defect found, a failing check), or [] when nothing holds")
		}
		confirmed = list
		if to == "" || to == wf.Phase {
			to = "final_checks"
			if len(confirmed) > 0 {
				to = "fix"
			}
		}
	}
	allowed := nextPhase[wf.Phase]
	if (to == "" || to == wf.Phase) && len(allowed) == 1 {
		// No phase, or "advance, build" in build: the phase it finished.
		// Only one phase comes next, so that is the one meant.
		to = allowed[0]
	}
	ok := false
	for _, p := range allowed {
		if p == to {
			ok = true
		}
	}
	if !ok {
		if to == wf.Phase {
			return errResult("you are in %s already: name the phase to go to next, %s", wf.Phase, strings.Join(allowed, " or "))
		}
		return errResult("from %s you can go to %s, not %q", wf.Phase, strings.Join(allowed, " or "), to)
	}
	switch {
	case wf.Phase == "review" && to == "fix" && len(confirmed) == 0:
		return errResult("nothing is confirmed, so there is no fix: advance to final_checks")
	case wf.Phase == "review" && to == "final_checks" && len(confirmed) > 0:
		return errResult("the review confirmed %s, so the fix comes next: advance to fix, the one fix of the workflow, which applies only these", countText(len(confirmed), "item", "items"))
	}
	if result == "" && to == "done" {
		result = "The final checks passed." // what done needs is checked below
	}
	if result == "" && wf.Phase == "review" {
		result = confirmedText(confirmed)
	}
	if result == "" {
		return errResult("give the result of the %s phase", wf.Phase)
	}

	if busy := workingAgents(env, wf, to); busy != "" {
		return errResult("%s still working: wait for its report (jobs wait) before you leave the %s phase; the user can be answered meanwhile", busy, wf.Phase)
	}
	changed := ""
	if to == "done" {
		changed = finalChange(ctx, env, wf)
	}
	switch {
	case to == "critique" && s.Unverified():
		if s.ShotDue() {
			return errResult("%s", shotGate(s))
		}
		return errResult("the build is not finished: the verify tool has not passed since the last change. Run it (the plan's checks, the project's and the tests you added; a screenshot for a screen change), fix what fails, then advance")
	case to == "final_checks" && wf.Phase == "fix" && s.Unverified():
		// The final checks fix nothing: the fix is proven before them, or a
		// failure there stops the workflow with nothing fixed.
		if s.ShotDue() {
			return errResult("%s", shotGate(s))
		}
		return errResult("the fix is not finished: the verify tool has not passed since the last change. Run it (the checks, and the tests that prove each confirmed item; a screenshot for a screen change), fix what fails, then advance. The final checks only verify: what fails there stops the workflow")
	case changed != "":
		return finalChecksChanged(env, changed)
	case to == "done" && (s.Unverified() || !s.PassedSince(wf.PhaseStart["final_checks"])):
		if s.ShotDue() && s.PassedSince(wf.PhaseStart["final_checks"]) {
			return errResult("%s", shotGate(s))
		}
		return errResult("the final checks have not passed: run verify in final_checks, after the last change. When it passes, advance to done; when it fails, Kyro stops the workflow as checks failed")
	}
	base := ""
	if to == "final_checks" && env.Tree != nil {
		base = env.Tree() // what the final checks, which only verify, must leave as it is
	}
	s.mu.Lock()
	s.Workflow.Results[wf.Phase] = result
	if wf.Phase == "review" {
		s.Workflow.Confirmed = append([]string(nil), confirmed...)
	}
	now := time.Now()
	s.Workflow.PhaseEnd[wf.Phase] = now
	s.Workflow.PhaseStart[to] = now
	delete(s.Workflow.PhaseEnd, to) // a phase run again (after a fix) starts afresh
	if to == "final_checks" {
		s.Workflow.FinalBase = base
	}
	if to == "done" {
		s.Workflow.PhaseEnd["done"] = now
	}
	s.Workflow.Phase = to
	if wf.Phase == "build" || wf.Phase == "fix" {
		s.lockNewCheckFilesLocked(env.Root) // the scripts the builder wrote for the plan's checks
	}
	s.mu.Unlock()
	if to == "done" && GoalOwns(s.GoalSnapshot(), wf) && s.GoalPassing() {
		s.EndGoal("met", "") // every criterion passed in the final checks, after the last change
	}
	content := fmt.Sprintf("Now in %s. %s", to, hintFor(env, to))
	if to == "fix" {
		content += "\n\n" + confirmedText(confirmed)
	}
	if wf.Phase == "review" && to == "final_checks" {
		content = "Nothing is confirmed, so there is no fix: " + content
	}
	if to == "done" && len(wf.CheckChanges) > 0 {
		content += " The checks were changed during the workflow without asking the user: " + strings.Join(wf.CheckChanges, "; ") + ". Say so, with why, in the summary."
	}
	if items := untestedConfirmed(env, wf); to == "done" && len(items) > 0 {
		content += " The fix wrote no test and no check script, so nothing Kyro runs proves these confirmed items: " + numbered(items, 120) + ". Say so of each in the summary."
	}
	display := wf.Phase + " → " + to
	if to == "done" {
		display += " · " + Took(time.Since(wf.Started))
	}
	return Result{Content: content, Display: display}
}

// phasesLine is what a workflow's start says of its phases.
const phasesLine = "Its phases: build; critique, which proposes changes; review, which decides which hold and ends with one confirmed list; fix, the only fix, of that list alone (none when nothing is confirmed); final checks, which only verify."

// planSteps is how to plan the work where no /plan command says it.
const planSteps = `1. Find out what the work is for and who uses it, what it must do (pages, features, flows), how it must look and read (brand, style, content, language), its constraints (stack, where it runs or is hosted, integrations, performance, accessibility, time) and what done looks like. Look up what can be looked up instead of asking: the project's files and code, and facts about the subject with web_search and web_fetch.
2. Ask the user only what they decide (ask_user), one question at a time, with 2 to 4 options, a short description each and the recommended one first: what and for whom before colours. Ask each as soon as you have it, before you write the plan: never keep one for the end or leave it open in the plan. Use each answer before the next question, and stop when the rest has sensible defaults. Never ask what the code, the request or an earlier answer settles.
3. Write only the plan, .kyro/plans/<short-kebab-name>.md, a screen or two with no code: # Title; ## Goal; ## Facts and decisions (each answer, each default, each fact looked up with its source); ## Scope (in and out); ## Changes (each file, or a new project's layout, and what goes in each); ## Tests; ## Checks (one per line as - ` + "`command`" + `: what it proves); ## Risks.
4. Call approve_plan with plan_file and ` + "`then`" + ` set to workflow.`

// planFirst refuses a workflow started before its plan, with how to plan
// the work: the /plan command's steps where there are some.
func planFirst(env *Env, goal string) Result {
	steps := ""
	if env.PlanSteps != nil {
		steps = strings.TrimSpace(env.PlanSteps(goal))
	}
	if steps == "" {
		steps = planSteps
	}
	return Result{Content: "Not started: a workflow builds an approved plan, so plan the work first, with these steps (those of /plan), then do what approve_plan's result says (to build it with a workflow, start it with plan_file).\n\n" + steps, Display: "plan it first", IsError: true}
}

// planTitle is a plan's # title, the goal of a workflow started from it
// without one ("Build" and the file when it has none).
func planTitle(plan, file string) string {
	for _, l := range strings.Split(plan, "\n") {
		if t, ok := strings.CutPrefix(strings.TrimSpace(l), "# "); ok && strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
	}
	return "Build " + file
}

// shotNeeded is the gate's answer when the checks passed after the last
// change and only the screenshot of a changed screen is missing.
const shotNeeded = "the checks passed, but a changed file draws a screen: take its screenshots (screenshot tool), then advance"

// shotGate is shotNeeded with the pictures still to take, or, with every
// one taken, the list still to write of them.
func shotGate(s *State) string {
	if len(s.ShotsMissing()) == 0 {
		return "the checks passed and the changed screen is pictured. " + s.PicturesOwed() + ", then advance"
	}
	return shotNeeded + ". " + s.PicturesOwed()
}

// workingAgents names the agents the workflow must wait for before it moves
// on: those started in the phase it leaves, or any started during it on the
// way to done ("" when none).
func workingAgents(env *Env, wf *Workflow, to string) string {
	var names []string
	for _, it := range env.bg().List() {
		if it.Kind != KindAgent || !it.Running || it.Owner != "" {
			continue
		}
		if it.Phase == wf.Phase || to == "done" && !it.Started.Before(wf.Started) {
			names = append(names, fmt.Sprintf("agent %d (%s)", it.ID, it.Role))
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " is"
	}
	return strings.Join(names, ", ") + " are"
}

// changeChecks replaces a running workflow's checks, only with the user's
// approval: a check can be wrong (a typo, a command that cannot work), and
// changing one is also how a test is weakened, so the user decides. Where
// no one can be asked, checks are only added (addChecks).
func changeChecks(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	_, wf := s.Snapshot()
	if wf == nil || wf.Phase == "done" {
		return errResult("no workflow is running")
	}
	if !checksList(args) {
		return errResult("checks must be a list of commands, each a string; nothing was run")
	}
	var next []string
	if list, ok := args["checks"].([]any); ok {
		for _, c := range list {
			if t := strings.TrimSpace(fmt.Sprint(c)); t != "" {
				next = append(next, t)
			}
		}
	}
	reason := strings.TrimSpace(str(args, "reason"))
	if len(next) == 0 || reason == "" {
		return errResult("give the whole new list of checks and the reason a check is wrong")
	}
	// now is what verify runs: the workflow's checks with the project's own
	// (its KYRO.md list, or those found from its files) before them, so the
	// user sees every check that would stop running.
	now := ProjectChecks(env)
	if slices.Equal(next, now) {
		return errResult("that is the list the workflow already runs: nothing to approve. A check script stays as agreed; to correct one, write it under a new name and give the list naming that file")
	}
	var added []string
	for _, c := range next {
		if !slices.Contains(now, c) {
			added = append(added, c)
		}
	}
	if msg := fixedPortRefusal(env, added, "give the list again"); msg != "" {
		return errResult("%s", msg)
	}
	if env.Ask == nil {
		return addChecks(env, now, next, reason)
	}
	var show strings.Builder
	show.WriteString("## Now\n")
	for _, c := range now {
		show.WriteString("- `" + c + "`\n")
	}
	show.WriteString("\n## Proposed\n")
	for _, c := range next {
		show.WriteString("- `" + c + "`\n")
	}
	ans, err := env.Ask(ctx, Question{Header: "Checks", Show: show.String(), Recommended: -1,
		Text:    "Change the workflow's checks? Reason given: " + FullStop(reason),
		Options: []string{"Change them"}, Details: []string{"checks run the proposed list from now on"},
		Other: "Keep them", OtherDetail: "say why"})
	if err != nil {
		return errResult("could not ask: %v", err)
	}
	if !strings.EqualFold(strings.TrimSpace(ans), "Change them") {
		return Result{Content: "The user kept the checks. Their answer: " + ans + "\n" + NoWayAround, Display: "checks kept", IsError: true}
	}
	plan := planChecksIn(env.Root, wf.PlanFile)
	s.mu.Lock()
	s.replaceChecksLocked(env.Root, next, plan) // the user approved these: their scripts are what is agreed now
	s.goalChecksChangedLocked(wf.Checks, next, s.Workflow.CheckLabels, reason)
	s.mu.Unlock()
	s.ResetProof() // what passed before does not prove the new list
	return Result{Content: fmt.Sprintf("The user approved the new checks; every verify runs these %s from now on. Verify again.", countText(len(next), "check", "checks")), Display: "checks changed"}
}

// addChecks changes the checks where no one can be asked: only to a list
// that keeps every check verify runs now (now) and adds to them, which
// makes them stricter, never weaker. A corrected copy of a check script
// joins the one it corrects. The change is said in the closing summary.
func addChecks(env *Env, now, next []string, reason string) Result {
	var added []string
	for _, c := range next {
		if !slices.Contains(now, c) {
			added = append(added, c)
		}
	}
	for _, c := range now {
		if !slices.Contains(next, c) {
			added = nil
			break
		}
	}
	if len(added) == 0 {
		return errResult("the checks were agreed at the start and change only with the user's approval, which cannot be asked here. Without it, checks are only added, which makes them stricter: give the whole list with every check verify runs now kept (`%s`) and the new ones after them. A check that must go or be replaced waits for the user: stop, and tell the user which check is wrong and why", strings.Join(now, "`, `"))
	}
	s := env.State
	_, wf := s.Snapshot()
	plan := planChecksIn(env.Root, wf.PlanFile)
	// What the closing summary is told is Kyro's own: a corrected copy of a
	// script is said to be one, and proves what the script it corrects
	// does; the reason given goes only with the other checks.
	labels, other := copyMap(wf.CheckLabels), []string(nil)
	if labels == nil {
		labels = map[string]string{}
	}
	var told []string
	for _, c := range added {
		script, of := correctedOf(c, now)
		if script == "" {
			other = append(other, c)
			continue
		}
		told = append(told, fmt.Sprintf("added %s, a corrected copy of %s, which still runs as agreed", c, script))
		labels[c] = "a corrected copy of " + script
		if l := labels[of]; l != "" {
			labels[c] = l + " (" + labels[c] + ")"
		}
	}
	if len(other) > 0 {
		told = append(told, reason+": added "+strings.Join(other, " | "))
	}
	s.mu.Lock()
	s.replaceChecksLocked(env.Root, next, plan)
	s.Workflow.CheckLabels = labels
	s.goalChecksChangedLocked(wf.Checks, next, labels, reason)
	s.Workflow.CheckChanges = append(s.Workflow.CheckChanges, told...)
	s.mu.Unlock()
	s.ResetProof() // what passed before did not run the new checks
	return Result{Content: fmt.Sprintf("No one can be asked here, and the new list only adds to the checks verify ran, so it is taken: every verify runs these %s from now on. Verify again.", countText(len(next), "check", "checks")), Display: "checks added"}
}

// checksDiff shows a change of checks the way an edit shows: the old ones
// taken out, the new ones put in.
func checksDiff(old, next []string) string {
	var b strings.Builder
	for i, c := range old {
		fmt.Fprintf(&b, "-%d %s\n", i+1, c)
	}
	for i, c := range next {
		fmt.Fprintf(&b, "+%d %s\n", i+1, c)
	}
	return strings.TrimRight(b.String(), "\n")
}

// replaceChecksLocked makes next the workflow's whole list of checks, in
// place of the plan's, those given at the start and the project's own,
// and locks the scripts it runs as they are now (s.mu held). plan is the
// plan's list as it is now.
func (s *State) replaceChecksLocked(root string, next, plan []string) {
	s.Workflow.Checks = append([]string(nil), next...)
	s.Workflow.StartChecks = keptChecks(s.Workflow.StartChecks, next)
	s.Workflow.Replaced, s.Workflow.ReplacedPlan = true, append([]string(nil), plan...)
	s.lockCheckFilesLocked(root)
}

// planChecksIn is the checks the plan file lists now (none when it cannot
// be read).
func planChecksIn(root, planFile string) []string {
	if planFile == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(root, planFile))
	if err != nil {
		return nil
	}
	return planChecks(string(b))
}

// keptChecks are the checks given at the start that a new list keeps: one
// the user took out does not come back when the plan is approved again.
func keptChecks(start, next []string) []string {
	var out []string
	for _, c := range start {
		if slices.Contains(next, c) {
			out = append(out, c)
		}
	}
	return out
}

// stopWords is a request to stop, in the user's own words.
var stopWords = regexp.MustCompile(`(?i)\b(stop|cancel|abort|halt|quit|kill|scrap|abandon)\b|\b(end|drop|forget) (it|this|that|the)\b|\benough\b|\bleave it\b|\bno longer\b|\bdon'?t (do|build|continue|carry on|go on|bother)\b`)

// notStop is a stop word the user negates anywhere earlier in the same
// sentence: "don't stop", "do not cancel it", "never stop until the tests
// pass", "without stopping", "I don't want the workflow to stop", "do not,
// whatever happens, stop". It asks for no stop; a doubtful one is asked.
var notStop = regexp.MustCompile(`(?i)\b(\w+n['’]t|dont|cannot|not|never|no need to|without)\b[^.!?;\n]*?\b(stop|cancel|abort|halt|quit|kill|scrap|abandon|end|drop|forget|leave|enough)\w*`)

// askedToStop reports whether the user's message asks to stop: a stop word
// that is not negated.
func askedToStop(msg string) bool {
	return stopWords.MatchString(notStop.ReplaceAllString(msg, " "))
}

// stopWorkflow ends a running workflow at the user's request: the agents and
// jobs it started are stopped, the files stay as they are, and the workflow
// is kept as stopped in its phase. Unless the user's latest message asks for
// it, the user is asked first; where no one can be asked, it is refused.
func stopWorkflow(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	_, wf := s.Snapshot()
	if wf == nil || wf.Phase == "done" {
		return errResult("no workflow is running")
	}
	reason := strings.TrimSpace(str(args, "reason"))
	if reason == "" {
		return errResult("give the reason: what the user asked")
	}
	running := workflowWork(env, wf)
	latest := ""
	if env.UserWords != nil {
		if words := env.UserWords(); len(words) > 0 {
			latest = words[len(words)-1]
		}
	}
	if !askedToStop(latest) {
		if env.Ask == nil {
			return errResult("a workflow stops only when the user asks for it, and they have not: carry on with the %s phase", wf.Phase)
		}
		detail := "files stay as they are"
		if len(running) > 0 {
			detail = workWord(running) + " it started stop too; " + detail
		}
		ans, err := env.Ask(ctx, Question{Header: "Workflow", Recommended: -1,
			Text:    fmt.Sprintf("Stop the workflow in the %s phase? Reason given: %s", phaseTitle(wf.Phase), FullStop(reason)),
			Options: []string{"Stop it"}, Details: []string{detail},
			Other: "Keep going", OtherDetail: "say why"})
		if err != nil {
			return errResult("could not ask: %v", err)
		}
		if !strings.EqualFold(strings.TrimSpace(ans), "Stop it") {
			return Result{Content: "The user kept the workflow going. Their answer: " + ans + "\n" + NoWayAround, Display: "workflow kept", IsError: true}
		}
	}
	if GoalOwns(s.GoalSnapshot(), wf) {
		s.EndGoal("stopped", reason)
	}
	names, in := EndWorkflow(env, reason)
	msg := fmt.Sprintf("The workflow is stopped in the %s phase (%s).", in, reason)
	display := "stopped · " + in
	if len(names) > 0 {
		msg += " Stopped with it: " + strings.Join(names, ", ") + "."
		display += " · " + workWord(running) + " stopped"
	}
	msg += " Files stay as they are: nothing was undone. Tell the user in a few lines what was done before it stopped and what was not, and do not carry on with its work unless they ask."
	return Result{Content: msg, Display: display}
}

// EndWorkflow stops the running workflow for the user, with why: the agents
// and jobs it started are stopped, the files stay as they are, and it is
// kept as stopped in its phase. It names what it stopped and the phase.
func EndWorkflow(env *Env, reason string) (names []string, in string) {
	s := env.State
	_, wf := s.Snapshot()
	if wf == nil || wf.Phase == "done" {
		return nil, ""
	}
	running := workflowWork(env, wf)
	names = stopWork(env, running, "the user")
	now := time.Now()
	s.mu.Lock()
	in = s.Workflow.Phase
	s.Workflow.Stopped, s.Workflow.StoppedIn = reason, in
	if s.Workflow.PhaseEnd == nil {
		s.Workflow.PhaseEnd = map[string]time.Time{}
	}
	s.Workflow.PhaseEnd[in] = now
	s.Workflow.PhaseEnd["done"] = now
	s.Workflow.Phase = "done"
	s.mu.Unlock()
	settleWork(env, running)
	return names, in
}

// dirtyFiles lists the files of the project that have uncommitted changes
// in its git repository (none outside one), relative to the project and
// leaving out Kyro's own .kyro/ folder.
func dirtyFiles(ctx context.Context, root string) []string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	git := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
		return cmd.Output()
	}
	prefix, err := git("rev-parse", "--show-prefix")
	if err != nil {
		return nil
	}
	// Untracked files as git lists them by default, whatever the user's
	// status.showUntrackedFiles says: they are work that is not the
	// workflow's too.
	out, err := git("status", "--porcelain=v1", "-z", "--untracked-files=normal", "--", ".")
	if err != nil {
		return nil
	}
	// Each entry is "XY path"; a rename or copy is followed by the name it
	// had before. Paths are from the top of the repository.
	pre := strings.TrimSpace(string(prefix))
	var files []string
	entries := strings.Split(string(out), "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		if e[0] == 'R' || e[0] == 'C' {
			i++
		}
		p, ok := strings.CutPrefix(e[3:], pre)
		if !ok || p == ".kyro" || strings.HasPrefix(p, ".kyro/") {
			continue
		}
		files = append(files, p)
	}
	return files
}

// workflowWork is the agents and jobs started since the workflow began that
// still run.
func workflowWork(env *Env, wf *Workflow) []BackgroundItem {
	var running []BackgroundItem
	for _, it := range env.bg().List() {
		if it.Running && !it.Started.Before(wf.Started) {
			running = append(running, it)
		}
	}
	return running
}

// stopWork stops each of items, by who, and names them.
func stopWork(env *Env, items []BackgroundItem, by string) []string {
	var names []string
	for _, it := range items {
		env.bg().Stop(it.ID, by)
		names = append(names, it.Name())
	}
	return names
}

// settleWork waits a little for stopped items to end; those that did were
// told of in the result, so they bring no wake and no second note.
func settleWork(env *Env, items []BackgroundItem) {
	for _, it := range items {
		if got, _, _ := env.bg().Wait(context.Background(), it.ID, 5*time.Second); !got.Running {
			env.bg().MarkSeen(it.ID)
		}
	}
}

// workWord counts agents and jobs: "2 agents", "1 agent and 1 job".
func workWord(items []BackgroundItem) string {
	agents, jobs := 0, 0
	for _, it := range items {
		if it.Kind == KindAgent {
			agents++
		} else {
			jobs++
		}
	}
	var parts []string
	if agents > 0 {
		parts = append(parts, countText(agents, "agent", "agents"))
	}
	if jobs > 0 {
		parts = append(parts, countText(jobs, "job", "jobs"))
	}
	return strings.Join(parts, " and ")
}

// phaseNames are the phases as people read them.
var phaseNames = map[string]string{"build": "Build", "review": "Review", "critique": "Critique", "fix": "Fix", "final_checks": "Final checks", "done": "Done"}

func phaseTitle(p string) string {
	if n := phaseNames[p]; n != "" {
		return n
	}
	if p == "" {
		return p
	}
	p = strings.ReplaceAll(p, "_", " ")
	return strings.ToUpper(p[:1]) + p[1:]
}

// nextCheckName is a free name for a corrected check script: x.sh is x-2.sh,
// x-2.sh is x-3.sh.
func nextCheckName(root, rel string) string {
	base, ext, _ := checkStem(rel)
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s-%d%s", base, n, ext)
		if _, err := os.Stat(filepath.Join(root, cand)); err != nil {
			return filepath.ToSlash(cand)
		}
	}
}

// correctedThen is what becomes of a corrected check script a step agent
// writes: the main agent asks the user to switch to it, or, where no one
// can be asked, adds it beside the one it corrects (of), as checks are
// only added then.
func correctedThen(env *Env, of string) string {
	if env.Ask == nil {
		return "no one can be asked here, so the main agent adds it beside " + of + ", which still runs as agreed"
	}
	return "the main agent asks the user to switch to the new check"
}

// changePhases are the phases of a running workflow in which files change.
var changePhases = map[string]bool{"build": true, "fix": true, "done": true}

// heldByPhase refuses a change to a file while the workflow is in a phase
// that changes nothing (review, critique, final_checks), and says what to
// do instead. Plan files are the plan's own record and are not held, nor
// are throwaway files: scratch says that real (path with its
// links followed) is in the scratch folder, $KYRO_TMP. linked says it is
// there but has other names, which a write would change too: it is held,
// and the model is told why. A locked check script is refused by real as
// well as by path, so a link does not get round the lock.
func heldByPhase(env *Env, path, real string, scratch, linked bool) (Result, bool) {
	_, wf := env.State.Snapshot()
	for _, p := range []string{path, inRoot(env, real)} {
		if lockedCheckFile(env, p) {
			rel := Rel(env.Root, p)
			if lockedByChecklist(env, p) {
				return errResult("%s is the check script of an item of the locked checklist, and it stays as it was locked: a changed script proves nothing. If it tests the wrong thing, write the corrected check as %s and propose the item with it (workflow action propose, result: the item's line with the new command, and reason): only the user can approve it.", rel, nextCheckName(env.Root, rel)), true
			}
			if env.Sub != "" { // a step agent: the checks are not its to change
				return errResult("%s is a check script the approved plan's checks run, and only the user can change it. If it tests the wrong thing, write the corrected check as %s, say in your report which check is wrong and why, and finish the rest of your task: %s.", rel, nextCheckName(env.Root, rel), correctedThen(env, "this one")), true
			}
			return errResult("%s is a check script the approved plan's checks run, and it stays as agreed. Change a check only when it tests the wrong thing, never for a comment or its wording. If it does: write the corrected check as %s, then workflow action checks with the list naming it in place of this one, and the reason (the user approves it).", rel, nextCheckName(env.Root, rel)), true
		}
	}
	if wf == nil || scratch || changePhases[wf.Phase] || IsPlanFile(env.Root, path) {
		return Result{}, false
	}
	if linked {
		return errResult("%s is under $KYRO_TMP but has other names (a hard link, as ln, cp -l or uv make), so a write would change those files too; copy it with cp and change the copy.", Rel(env.Root, path)), true
	}
	return errResult("The workflow is in the %s phase, which changes no project files (plan files and throwaway files under $KYRO_TMP are fine). Note what to change, advance to fix, then change it.", wf.Phase), true
}

// delegated reports whether a workflow's steps go to subagents: the main
// agent hands each step to an agent in the background, checks its report
// and stays free for the user meanwhile.
// Without subagents the main agent does every step itself.
func delegated(env *Env) bool {
	return env.Sub == "" && env.SpawnBackground != nil && env.Agents != nil && env.Agents() > 0
}

// StepToBuilder reports whether the running workflow's step is one the
// main agent hands to a builder (its build or fix, with subagents on): what
// fails in it is the builder's to fix, not the main agent's.
func StepToBuilder(env *Env) bool {
	_, wf := env.State.Snapshot()
	return wf != nil && (wf.Phase == "build" || wf.Phase == "fix") && delegated(env)
}

// hintFor is what the model is told as a phase begins, for who does it.
// The decisions a phase puts to the user are asked in every mode.
func hintFor(env *Env, phase string) string {
	if delegated(env) {
		if h, ok := delegatedHint[phase]; ok {
			return h
		}
	} else if h, ok := soloHint[phase]; ok {
		return h
	}
	return phaseHint[phase]
}

// handOff is how a delegated step is handed over and taken back.
const handOff = " Tell the user in one short line who is on it, then end your turn: you stay free to answer them, and Kyro wakes you with the report. While an agent works on a step, change no files yourself; a change the user asks for goes to it (jobs tell with its number and the change: it reads it at its next step; stop and restart it only when its work so far is of no use) or to the fix step. Asked for an update or an ETA, read jobs output for the agent and answer from it (done, doing, next, the ETA and its basis); never guess."

// fromPlan is what build and fix are told about questions: the approved
// plan has already settled what it says.
const fromPlan = " Decide from the approved plan; ask only if the work cannot go on."

// delegatedHint replaces phaseHint where the steps go to subagents.
var delegatedHint = map[string]string{
	"build":    "Hand the build to a builder: the agent tool with role builder and background true, giving it the plan (or its file), the checks and what must be true when it is done." + handOff + " When it reports, read the report. If Kyro says its verify passed after its last change, advance to critique; otherwise run the verify tool yourself (the plan's checks, the project's and the new tests; a screenshot for a screen change): when it passes, advance to critique; when it fails, start the builder again with what failed." + fromPlan + " If a project check fails on the last commit too (try_checks where head), ask the user (ask_user) whether to fix it in this work: a project check cannot be left out of verify.",
	"critique": "Start the critic in the background: the agent tool with role critic and background true, giving it what to look at; Kyro adds the workflow's goal, plan, checks and change itself. The critic compares the result with the plan and proposes changes, each with its reason and evidence; it changes nothing." + handOff + " When its report comes, advance to review with its proposals.",
	"review":   "Start the reviewer in the background: the agent tool with role reviewer and background true; Kyro adds the goal, the plan, the checks, the change and the critique's proposals, and asks it for one confirmed list. It judges every proposal, adds the real defects it finds and runs the checks and the tests; it changes nothing." + handOff + " When its report comes, advance with no phase: Kyro reads its confirmed list, and the fix comes next when anything is on it, the final checks when nothing is.",
	"fix":      "Hand the fix to a builder: the agent tool with role builder and background true. Kyro gives it the confirmed list, the only things this fix changes, each with a test that proves it; never weakening, skipping or deleting a test or a check. This is the workflow's one fix." + handOff + " When it reports: if Kyro says its verify passed after its last change, advance to final_checks with what was fixed; otherwise run the verify tool yourself first, and if it fails start the builder again with what failed." + fromPlan,
}

// soloHint replaces phaseHint where no subagent can run: the main agent
// does the critique and the review itself.
var soloHint = map[string]string{
	"critique": "Critique the change yourself (no subagent runs here): compare the result with the plan and propose changes (approach, design, gaps, quality, and what breaks it: bad and huge input, edge cases, failure paths), each with its reason and, where you can, its evidence (run it with throwaway files under $KYRO_TMP). Change nothing in this phase. Then advance to review with the proposals.",
	"review":   "Review it yourself (no subagent runs here), as a fresh reviewer would: judge every critique proposal (confirmed only with evidence: a failing test, an exact trace, a plan item not met; else rejected with its reason), add the real defects you find in the diff (correctness, regressions), and run the workflow's checks and the tests with try_checks: every failing check is confirmed. Change nothing in this phase. Then advance with confirmed set to the list (each item with its evidence), [] when nothing holds: the fix comes next when anything is on it, the final checks when nothing is.",
}

// phaseHint is what the model is told as each phase begins.
var phaseHint = map[string]string{
	"build":        "Make the changes in the plan, nothing more: the smallest change that does the job, in the project's style. Read each file before changing it. Write or update the tests that prove the change and run them as you go. The build is finished when the verify tool passes after your last change (the plan's checks, the project's own and the tests you added), with a screenshot when a changed file draws a screen; then advance to critique. A check that cannot work as written (a typo in the command) changes only with the user's approval: fix it in the plan file and call approve_plan, or use action checks with the reason; never to make failing work pass." + fromPlan + " If a project check fails on the last commit too (try_checks where head), ask the user (ask_user) whether to fix it in this work: a project check cannot be left out of verify.",
	"critique":     "Get the critique: use the agent tool with role critic; Kyro adds the workflow's goal, plan, checks and change. The critic compares the result with the plan and proposes changes (approach, design, gaps, quality), each with its reason and evidence. Without subagents, do it yourself. Change nothing in this phase. Then advance to review with the proposals.",
	"review":       "Get the review: use the agent tool with role reviewer; Kyro adds the goal, the plan, the checks, the change and the critique's proposals. It judges every proposal (confirmed with evidence, or rejected with a reason), adds the real defects it finds, and runs the checks and the tests: one confirmed list. Without subagents, do it yourself. Change nothing in this phase. Then advance: to fix when anything is confirmed, to final_checks when nothing is.",
	"fix":          "Apply the confirmed list below, and only it: each item fixed at its cause, with a test that proves it. This is the workflow's one fix: what the review rejected or did not confirm stays as it is. Never weaken, skip or delete a test or a check to make it pass, and never special-case what a check looks for. Then run verify (with the screenshots a changed screen needs): when it passes after your last change, advance to final_checks." + fromPlan,
	"final_checks": "Run verify once. It always runs the project's checks and the workflow's (the approved plan's and any given at start: do not list them again). Add only what none of them runs: the whole test suite if no check runs it (that covers the tests added for this change; do not run those again on their own), and a screenshot for a screen change. Picture a seeded state (data a page shows) from a copy of the project under $KYRO_TMP, never by writing the project's own data. This phase only verifies: change nothing and fix nothing. When everything passes, advance to done. When anything fails, Kyro stops the workflow as checks failed: show the user exactly what failed, and the user decides what comes next.",
	"done":         "The workflow is finished: no more workflow calls. Write the closing summary as your reply, in about ten short lines at most (fewer when the user's instructions ask for short replies): what now works, the files changed, the checks that passed in one line, each confirmed item fixed and the proposals the review rejected, in a few words each (why, for a rejection), and anything not done. Leave out how the agents worked (mutants, fuzzing, counts of commands).",
}
