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

type TodoWrite struct{}

func (TodoWrite) Name() string { return "todo_write" }
func (TodoWrite) Description() string {
	return "The task list: send the whole list each time."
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
	if env.State.WorkflowActive() {
		return errResult("a workflow is running for this task, so there is no task list; use the workflow tool to move between phases")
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
	env.State.mu.Lock()
	now := time.Now()
	prev := map[string]Todo{}
	for _, t := range env.State.Todos {
		prev[t.Content] = t
	}
	for i := range list {
		t := &list[i]
		if p, ok := prev[t.Content]; ok {
			t.Started, t.Ended = p.Started, p.Ended
		}
		if t.Status != "pending" && t.Started.IsZero() {
			t.Started = now
		}
		if t.Status == "completed" && t.Ended.IsZero() {
			t.Ended = now
		}
		if t.Status != "completed" {
			t.Ended = time.Time{}
		}
	}
	env.State.Todos = list
	env.State.mu.Unlock()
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
		fmt.Fprintf(&b, "%s %s\n", mark, t.Content)
	}
	return Result{Content: fmt.Sprintf("Task list saved (%d of %d done).\n%s", done, len(list), b.String()), Display: fmt.Sprintf("%d of %d done", done, len(list))}
}

// ---- workflow -----------------------------------------------------------------

type WorkflowTool struct{}

func (WorkflowTool) Name() string { return "workflow" }
func (WorkflowTool) Description() string {
	return "Run a big task through its phases. start with goal begins at plan, or with plan_file at build from an approved plan; advance with phase and result when a phase is finished; status shows the phase; checks with checks and reason changes the checks, with the user's approval; stop with reason when the user asks, which also stops its agents and jobs."
}
func (WorkflowTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action":    map[string]any{"type": "string", "enum": []string{"start", "advance", "status", "checks", "stop"}},
		"goal":      prop("string", "What the work must achieve."),
		"plan_file": prop("string", "start: an approved plan under .kyro/plans/; advance from plan: the plan file you wrote."),
		"checks":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For start: only short checks the user gave (a test command or a one-line comparison; for /goal, the agreed criteria), else none: the plan's ## Checks become the workflow's checks when the user approves the plan. For checks: the whole new list."},
		"reason":    prop("string", "checks: why a check cannot work as written, never to make failing work pass; stop: what the user asked."),
		"phase":     map[string]any{"type": "string", "enum": Phases},
		"result":    prop("string", "What the phase produced (plan, changes, findings)."),
	})
}

// nextPhase is the order: the build ends when its checks pass; a review and
// a critique, the fixes (none when they found nothing), and the final checks
// before done (back to fix when they fail, at most 3 fix rounds).
var nextPhase = map[string][]string{
	"plan":         {"build"},
	"build":        {"review"},
	"review":       {"critique"},
	"critique":     {"fix", "final_checks"},
	"fix":          {"final_checks"},
	"final_checks": {"done", "fix"},
}

func (WorkflowTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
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
		var plan string
		startChecks := checks
		if planFile != "" {
			p := Resolve(env.Root, planFile)
			if !IsPlanFile(env.Root, p) {
				return errResult("a plan file lives under %s/ and ends in .md", PlansDir)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return errResult("cannot read the plan: %v", err)
			}
			if unreadableChecks(string(b)) {
				return errResult(noCheckLine)
			}
			// A check given at the start that the plan lists is the plan's:
			// it goes when an approved change of the plan drops it.
			startChecks = notInPlan(checks, planChecks(string(b)))
			if !env.Approvals.Approved(p) {
				rel := Rel(env.Root, p)
				ready, note, res := reviewPlan(ctx, env, rel, "the plan file "+rel, string(b), "start the workflow again")
				if !ready {
					return res
				}
				note = startChecksNote(note, startChecks, planChecks(string(b)))
				approved, ans, err := askShown(env, rel, string(b), func() (bool, string, error) { return askApproval(ctx, env, p, note) })
				if err != nil {
					return errResult("could not ask for approval: %v", err)
				}
				if !approved {
					return Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nChange the plan file as they say, then start the workflow again.", Display: "plan sent back", IsError: true}
				}
			}
			plan, planFile = string(b), Rel(env.Root, p)
			if goal == "" {
				goal = "Build " + planFile
			}
		}
		if goal == "" {
			return errResult("goal is required to start a workflow")
		}
		dirty := dirtyFiles(ctx, env.Root)
		base := ""
		if env.Tree != nil {
			base = env.Tree()
		}
		s.mu.Lock()
		now := time.Now()
		wf := &Workflow{Goal: goal, Checks: checks, StartChecks: startChecks, PlanFile: planFile, Phase: "plan", Results: map[string]string{}, Started: now,
			PhaseStart: map[string]time.Time{"plan": now}, PhaseEnd: map[string]time.Time{}, Base: base, Dirty: dirty}
		s.Workflow = wf
		if plan != "" { // the plan is approved: it is the plan phase's result
			wf.Results["plan"], _ = Cap(plan, 20000)
			wf.PhaseEnd["plan"], wf.Phase = now, "build"
			wf.PhaseStart["build"] = now
			s.adoptPlanChecksLocked(env.Root, plan)
		}
		n := len(wf.Checks)
		s.Todos = nil
		s.mu.Unlock()
		note := ""
		if plan != "" && n > 0 {
			s.ResetProof() // a verify that passed before the workflow ran none of the approved checks
		}
		if n > 0 {
			note = fmt.Sprintf(" Every verify runs its %s.", countText(n, "check", "checks"))
		}
		if plan != "" {
			return Result{Content: "Workflow started at build from the approved plan " + planFile + "." + note + " " + hintFor(env, "build"), Display: "build · " + planFile}
		}
		return Result{Content: "Workflow started at the plan phase." + note + " " + hintFor(env, "plan"), Display: "plan · " + firstLine(goal, 60)}
	case "stop":
		return stopWorkflow(ctx, env, args)
	case "checks":
		return changeChecks(ctx, env, args)
	case "status":
		_, wf := s.Snapshot()
		if wf == nil {
			return Result{Content: "No workflow is running.", Display: "no workflow"}
		}
		return Result{Content: fmt.Sprintf("Goal: %s\nPhase: %s\nFix rounds used: %d of 3", wf.Goal, wf.Phase, wf.Round), Display: wf.Phase}
	case "advance":
	default:
		return errResult("action must be start, advance, status, checks or stop")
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
	if result == "" && to == "done" {
		result = "The final checks passed." // what done needs is checked below
	}
	if result == "" {
		return errResult("give the result of the %s phase", wf.Phase)
	}

	if busy := workingAgents(env, wf, to); busy != "" {
		return errResult("%s still working: wait for its report (jobs wait) before you leave the %s phase; the user can be answered meanwhile", busy, wf.Phase)
	}
	plan := ""
	if wf.Phase == "plan" && to == "build" {
		p, res, ok := approvePlanPhase(ctx, env, wf, args, result)
		if !ok {
			return res
		}
		plan = p
	}
	switch {
	case to == "review" && s.Unverified():
		if s.ShotDue() {
			return errResult(shotNeeded)
		}
		return errResult("the build is not finished: the verify tool has not passed since the last change. Run it (the plan's checks, the project's and the tests you added; a screenshot for a screen change), fix what fails, then advance")
	case wf.Phase == "critique" && to == "final_checks" && s.ChangedSince(wf.PhaseStart["review"]):
		return errResult("files changed in the review or the critique, which change nothing: advance to fix with what you changed and why, then run the final checks")
	case to == "done" && s.ChangedSince(wf.PhaseStart["final_checks"]):
		return errResult("files changed in the final checks, which only check: advance to fix with what you changed and why, then run the final checks again")
	case to == "done" && (s.Unverified() || !s.PassedSince(wf.PhaseStart["final_checks"])):
		if s.ShotDue() && s.PassedSince(wf.PhaseStart["final_checks"]) {
			return errResult(shotNeeded)
		}
		return errResult("the final checks have not passed: run verify in final_checks, after the last change; if it fails, go to fix")
	case to == "fix" && wf.Round >= 3:
		return endAfterFixRounds(env, wf, result)
	}
	s.mu.Lock()
	recorded, unproved, checksNote := result, false, ""
	if wf.Phase == "plan" && to == "build" {
		// The plan is approved: its checks are the workflow's from now on,
		// and the scripts they run are what is agreed. A verify that passed
		// before the workflow began ran none of them.
		changed := s.adoptPlanChecksLocked(env.Root, plan)
		unproved = changed || len(s.Workflow.Checks) > 0 && (s.testsOK.IsZero() || s.testsOK.Before(wf.Started))
		if s.Workflow.PlanFile != "" {
			recorded, _ = Cap(plan, 20000)
		}
		if n := len(s.Workflow.Checks); n > 0 {
			checksNote = fmt.Sprintf(" Every verify runs its %s.", countText(n, "check", "checks"))
		}
	}
	s.Workflow.Results[wf.Phase] = recorded
	if to == "fix" {
		s.Workflow.Round++
	}
	now := time.Now()
	s.Workflow.PhaseEnd[wf.Phase] = now
	s.Workflow.PhaseStart[to] = now
	delete(s.Workflow.PhaseEnd, to) // a phase run again (after a fix) starts afresh
	if to == "done" {
		s.Workflow.PhaseEnd["done"] = now
	}
	s.Workflow.Phase = to
	if wf.Phase == "build" || wf.Phase == "fix" {
		s.lockNewCheckFilesLocked(env.Root) // the scripts the builder wrote for the plan's checks
	}
	s.mu.Unlock()
	if unproved {
		s.ResetProof() // what passed before does not prove the approved checks
	}
	content := fmt.Sprintf("Now in %s.%s %s", to, checksNote, hintFor(env, to))
	if to == "done" && len(wf.CheckChanges) > 0 {
		content += " The checks were changed during the workflow without asking the user: " + strings.Join(wf.CheckChanges, "; ") + ". Say so, with why, in the summary."
	}
	display := wf.Phase + " → " + to
	if to == "done" {
		display += " · " + Took(time.Since(wf.Started))
	}
	return Result{Content: content, Display: display}
}

// rePlanPath is a plan file named in a phase's result.
var rePlanPath = regexp.MustCompile(`\.kyro/plans/[A-Za-z0-9._/-]+\.md`)

// namedPlanFile is the plan file an advance from plan is about: plan_file,
// else the workflow's own plan file once it has one (approved with
// approve_plan, or named at an earlier advance), else the one plan file the
// result names ("" when there is none, or the result names two). A result
// that only mentions another plan file never replaces the workflow's.
func namedPlanFile(env *Env, wf *Workflow, args map[string]any, result string) (string, Result, bool) {
	if rel := strings.TrimSpace(str(args, "plan_file")); rel != "" {
		p := Resolve(env.Root, rel)
		if !IsPlanFile(env.Root, p) {
			return "", errResult("a plan file lives under %s/ and ends in .md", PlansDir), false
		}
		if _, err := os.Stat(p); err != nil {
			return "", errResult("cannot read the plan: %v", err), false
		}
		return Rel(env.Root, p), Result{}, true
	}
	if wf.PlanFile != "" {
		return wf.PlanFile, Result{}, true
	}
	var found []string
	for _, m := range rePlanPath.FindAllString(result, -1) {
		p := Resolve(env.Root, m)
		if _, err := os.Stat(p); err != nil || !IsPlanFile(env.Root, p) || slices.Contains(found, p) {
			continue
		}
		found = append(found, p)
	}
	if len(found) == 1 {
		return Rel(env.Root, found[0]), Result{}, true
	}
	return "", Result{}, true
}

// approvePlanPhase has the plan reviewed and approved by the user as the
// plan phase ends, and returns the plan as approved. A plan written to a
// file is shown, reviewed and recorded as that file; a plan given only as
// the result is shown as it is.
func approvePlanPhase(ctx context.Context, env *Env, wf *Workflow, args map[string]any, result string) (string, Result, bool) {
	s := env.State
	rel, res, ok := namedPlanFile(env, wf, args, result)
	if !ok {
		return "", res, false
	}
	if rel == "" {
		if unreadableChecks(result) {
			return "", errResult(noCheckLine), false
		}
		key := "workflow " + wf.Started.Format(time.RFC3339Nano)
		ready, note, res := reviewPlan(ctx, env, key, "the plan below (for: "+firstLine(wf.Goal, 200)+")", result, "advance to build again with the revised plan as result")
		if !ready {
			return "", res, false
		}
		if env.AutoApprove || env.Ask == nil {
			return result, Result{}, true
		}
		text := "Approve this plan?"
		if note = startChecksNote(note, wf.StartChecks, planChecks(result)); note != "" {
			text += "\n" + note
		}
		approved, ans, err := askShown(env, key, result, func() (bool, string, error) {
			ans, err := env.Ask(ctx, Question{Header: "Plan", Show: result, Text: text, Recommended: -1,
				Options: []string{"Approve"}, Details: []string{"build it as planned"}, Other: "Change it", OtherDetail: "say what to change"})
			return err == nil && isApprove(ans), ans, err
		})
		if err != nil {
			return "", errResult("could not ask for approval: %v", err), false
		}
		if !approved {
			return "", Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nRevise the plan and advance again.", Display: "plan sent back", IsError: true}, false
		}
		return result, Result{}, true
	}
	abs := Resolve(env.Root, rel)
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", errResult("cannot read the plan: %v", err), false
	}
	plan := string(b)
	if unreadableChecks(plan) {
		return "", errResult(noCheckLine), false
	}
	s.mu.Lock()
	s.Workflow.PlanFile = rel
	s.mu.Unlock()
	if env.Approvals.Approved(abs) {
		return plan, Result{}, true
	}
	// The key is the file, as for approve_plan and start with plan_file, so
	// the review rounds are shared and follow the file's own content.
	// A plan a review found something in, or the user sent back, has been
	// changed since: the result's first line says how.
	rv := s.planReview(rel)
	revised := rv.lastSum != "" || rv.shown != ""
	ready, note, res := reviewPlan(ctx, env, rel, "the plan file "+rel, plan, "advance to build again with plan_file")
	if !ready {
		return "", res, false
	}
	note = startChecksNote(note, wf.StartChecks, planChecks(plan))
	if r := strings.TrimSpace(result); revised && strings.Contains(r, "\n") {
		if note != "" {
			note += "\n"
		}
		note += "What changed since the review: " + firstLine(r, 200)
	}
	approved, ans, err := askShown(env, rel, plan, func() (bool, string, error) { return askApproval(ctx, env, abs, note) })
	if err != nil {
		return "", errResult("could not ask for approval: %v", err), false
	}
	if !approved {
		return "", Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nChange the plan file as they say, then advance to build again with plan_file.", Display: "plan sent back", IsError: true}, false
	}
	return plan, Result{}, true
}

// endAfterFixRounds ends a workflow whose checks still fail once its three
// fix rounds are used up: it is kept as stopped in its phase, the agents
// and jobs it started are stopped, and the files stay as they are.
func endAfterFixRounds(env *Env, wf *Workflow, result string) Result {
	s := env.State
	running := workflowWork(env, wf)
	names := stopWork(env, running, "Kyro")
	now := time.Now()
	s.mu.Lock()
	in := s.Workflow.Phase
	if s.Workflow.Results == nil {
		s.Workflow.Results = map[string]string{}
	}
	if s.Workflow.PhaseEnd == nil {
		s.Workflow.PhaseEnd = map[string]time.Time{}
	}
	s.Workflow.Results[in] = result
	s.Workflow.Stopped, s.Workflow.StoppedIn = "the checks still fail after 3 fix rounds", in
	s.Workflow.PhaseEnd[in] = now
	s.Workflow.PhaseEnd["done"] = now
	s.Workflow.Phase = "done"
	s.mu.Unlock()
	settleWork(env, running)
	msg := fmt.Sprintf("Three fix rounds are used up, so Kyro has ended the workflow in %s.", in)
	if len(names) > 0 {
		msg += " Stopped with it: " + strings.Join(names, ", ") + "."
	}
	msg += " Tell the user what still fails and why (each failing check and the cause you found), what you tried, and what you would try next. Do not carry on with its work unless they ask."
	return Result{Content: msg, Display: "stopped · " + in + " · 3 fix rounds used"}
}

// shotNeeded is the gate's answer when the checks passed after the last
// change and only the screenshot of a changed screen is missing.
const shotNeeded = "the checks passed, but a changed file draws a screen: take a screenshot of it (screenshot tool), then advance"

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
// changing one is also how a test is weakened, so the user decides.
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
	if slices.Equal(next, wf.Checks) {
		return errResult("that is the list the workflow already runs: nothing to approve. A check script stays as agreed; to correct one, write it under a new name and give the list naming that file")
	}
	if wf.Phase == "plan" {
		// The plan is not approved yet: the user approves its checks with it.
		s.mu.Lock()
		s.Workflow.Checks = next
		s.Workflow.StartChecks = append([]string(nil), next...)
		s.mu.Unlock()
		s.ResetProof()
		return Result{Content: fmt.Sprintf("Checks changed (%s now). The user approves them with the plan: put them in the plan as well. The plan's Checks become the workflow's checks when the user approves it.", countText(len(next), "check", "checks")), Display: "checks changed · approved with the plan"}
	}
	if env.Ask == nil {
		return errResult("the checks were agreed at the start and change only with the user's approval, which cannot be asked here: stop, and tell the user which check is wrong and why")
	}
	if env.AutoApprove {
		// Bypass: the user asked for no questions, so a check that cannot
		// work as written is put right without one (as re-approving the plan
		// would do), never silently: the change shows as a diff with its
		// reason and goes into the closing summary.
		old := append([]string(nil), wf.Checks...)
		s.mu.Lock()
		s.Workflow.Checks = next
		s.Workflow.StartChecks = keptChecks(s.Workflow.StartChecks, next)
		s.Workflow.CheckChanges = append(s.Workflow.CheckChanges, reason+": "+strings.Join(old, " | ")+" → "+strings.Join(next, " | "))
		s.lockCheckFilesLocked(env.Root)
		s.mu.Unlock()
		s.ResetProof()
		return Result{
			Content: fmt.Sprintf("Bypass: the checks are changed without asking (%s now), and the user sees the change and your reason. Change a check only when it cannot work as written, never to make failing work pass. Say so in your closing summary. Verify again.", countText(len(next), "check", "checks")),
			Display: "checks changed without asking (Bypass) · " + firstLine(reason, 80),
			Diff:    checksDiff(old, next),
		}
	}
	var show strings.Builder
	show.WriteString("## Now\n")
	for _, c := range wf.Checks {
		show.WriteString("- `" + c + "`\n")
	}
	show.WriteString("\n## Proposed\n")
	for _, c := range next {
		show.WriteString("- `" + c + "`\n")
	}
	ans, err := env.Ask(ctx, Question{Header: "Checks", Show: show.String(), Recommended: -1,
		Text:    "Change the workflow's checks? Reason given: " + reason,
		Options: []string{"Change them"}, Details: []string{"verify runs the proposed list from now on"},
		Other: "Keep them", OtherDetail: "say why"})
	if err != nil {
		return errResult("could not ask: %v", err)
	}
	if !strings.EqualFold(strings.TrimSpace(ans), "Change them") {
		return Result{Content: "The user kept the checks. Their answer: " + ans + "\n" + NoWayAround, Display: "checks kept", IsError: true}
	}
	s.mu.Lock()
	s.Workflow.Checks = next
	s.Workflow.StartChecks = keptChecks(s.Workflow.StartChecks, next)
	s.lockCheckFilesLocked(env.Root) // the user approved these: their scripts are what is agreed now
	s.mu.Unlock()
	s.ResetProof() // what passed before does not prove the new list
	return Result{Content: fmt.Sprintf("The user approved the new checks; every verify runs these %s from now on. Verify again.", countText(len(next), "check", "checks")), Display: "checks changed"}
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

// stopWords is a request to stop, in the user's own words.
var stopWords = regexp.MustCompile(`(?i)\b(stop|cancel|abort|halt|quit|kill|scrap|abandon)\b|\b(end|drop|forget) (it|this|that|the)\b|\benough\b|\bleave it\b|\bno longer\b|\bdon'?t (do|build|continue|carry on|go on|bother)\b`)

// stopWorkflow ends a running workflow at the user's request: the agents and
// jobs it started are stopped, the files stay as they are, and the workflow
// is kept as stopped in its phase. Without the user's own words asking for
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
	if env.UserWords == nil || !stopWords.MatchString(env.UserWords()) {
		if env.AutoApprove || env.Ask == nil {
			return errResult("a workflow stops only when the user asks for it, and they have not: carry on with the %s phase", wf.Phase)
		}
		detail := "files stay as they are"
		if len(running) > 0 {
			detail = workWord(running) + " it started stop too; " + detail
		}
		ans, err := env.Ask(ctx, Question{Header: "Workflow", Recommended: -1,
			Text:    fmt.Sprintf("Stop the workflow in the %s phase? Reason given: %s", phaseTitle(wf.Phase), reason),
			Options: []string{"Stop it"}, Details: []string{detail},
			Other: "Keep going", OtherDetail: "say why"})
		if err != nil {
			return errResult("could not ask: %v", err)
		}
		if !strings.EqualFold(strings.TrimSpace(ans), "Stop it") {
			return Result{Content: "The user kept the workflow going. Their answer: " + ans + "\n" + NoWayAround, Display: "workflow kept", IsError: true}
		}
	}
	names := stopWork(env, running, "the user")
	now := time.Now()
	s.mu.Lock()
	in := s.Workflow.Phase
	s.Workflow.Stopped, s.Workflow.StoppedIn = reason, in
	if s.Workflow.PhaseEnd == nil {
		s.Workflow.PhaseEnd = map[string]time.Time{}
	}
	s.Workflow.PhaseEnd[in] = now
	s.Workflow.PhaseEnd["done"] = now
	s.Workflow.Phase = "done"
	s.mu.Unlock()
	settleWork(env, running)
	msg := fmt.Sprintf("The workflow is stopped in the %s phase (%s).", in, reason)
	display := "stopped · " + in
	if len(names) > 0 {
		msg += " Stopped with it: " + strings.Join(names, ", ") + "."
		display += " · " + workWord(running) + " stopped"
	}
	msg += " Files stay as they are: nothing was undone. Tell the user in a few lines what was done before it stopped and what was not, and do not carry on with its work unless they ask."
	return Result{Content: msg, Display: display}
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
var phaseNames = map[string]string{"plan": "Plan", "build": "Build", "review": "Review", "critique": "Critique", "fix": "Fix", "final_checks": "Final checks", "done": "Done"}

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

// changePhases are the phases of a running workflow in which files change.
var changePhases = map[string]bool{"build": true, "fix": true, "done": true}

// heldByPhase refuses a change to a file while the workflow is in a phase
// that changes nothing (plan, review, critique, final_checks), and says
// what to do instead. Plan files are the plan's own record and are not
// held, nor are throwaway files: scratch says that real (path with its
// links followed) is in the scratch folder, $KYRO_TMP. linked says it is
// there but has other names, which a write would change too: it is held,
// and the model is told why. A locked check script is refused by real as
// well as by path, so a link does not get round the lock.
func heldByPhase(env *Env, path, real string, scratch, linked bool) (Result, bool) {
	_, wf := env.State.Snapshot()
	for _, p := range []string{path, inRoot(env, real)} {
		if lockedCheckFile(env, p) {
			rel := Rel(env.Root, p)
			if env.Sub != "" { // a step agent: the checks are not its to change
				return errResult("%s is a check script the approved plan's checks run, and only the user can change it. If it tests the wrong thing, write the corrected check as %s, say in your report which check is wrong and why, and finish the rest of your task: the main agent asks the user to switch to the new check.", rel, nextCheckName(env.Root, rel)), true
			}
			return errResult("%s is a check script the approved plan's checks run, and it stays as agreed. Change a check only when it tests the wrong thing, never for a comment or its wording. If it does: write the corrected check as %s, then workflow action checks with the list naming it in place of this one, and the reason (the user approves it).", rel, nextCheckName(env.Root, rel)), true
		}
	}
	if wf == nil || scratch || changePhases[wf.Phase] || IsPlanFile(env.Root, path) || IsCheckFile(env.Root, path) && wf.Phase == "plan" {
		return Result{}, false
	}
	if linked {
		return errResult("%s is under $KYRO_TMP but has other names (a hard link, as ln, cp -l or uv make), so a write would change those files too; copy it with cp and change the copy.", Rel(env.Root, path)), true
	}
	if wf.Phase == "plan" {
		return errResult("%s is not a plan file (.kyro/plans/*.md), a check script (.kyro/checks/) or a throwaway file under $KYRO_TMP, and only those change in the plan phase. Write the change into the plan; it is made in build.", Rel(env.Root, path)), true
	}
	return errResult("The workflow is in the %s phase, which changes no project files (plan files and throwaway files under $KYRO_TMP are fine). Note what to change, advance to fix, then change it.", wf.Phase), true
}

// delegated reports whether a workflow's steps go to subagents: the main
// agent plans with the user, hands each step after that to an agent in the
// background, checks its report and stays free for the user meanwhile.
// Without subagents the main agent does every step itself.
func delegated(env *Env) bool {
	return env.Sub == "" && env.SpawnBackground != nil && env.Agents != nil && env.Agents() > 0
}

// hintFor is what the model is told as a phase begins, for who does it.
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
const handOff = " Tell the user in one short line who is on it, then end your turn: you stay free to answer them, and Kyro wakes you with the report. While an agent works on a step, change no files yourself; a change the user asks for goes to it (jobs tell with its number and the change: it reads it at its next step; stop and restart it only when its work so far is of no use) or to the fix step. Asked how it is going, look with jobs and say what the agent is on."

// fromPlan is what build and fix are told about questions: the approved
// plan has already settled what it says.
const fromPlan = " Decide from the approved plan; ask only if the work cannot go on."

// delegatedHint replaces phaseHint where the steps go to subagents.
var delegatedHint = map[string]string{
	"build":    "Hand the build to a builder: the agent tool with role builder and background true, giving it the plan (or its file), the checks and what must be true when it is done." + handOff + " When it reports, read the report. If Kyro says its verify passed after its last change, advance to review; otherwise run the verify tool yourself (the plan's checks, the project's and the new tests; a screenshot for a screen change): when it passes, advance to review; when it fails, start the builder again with what failed." + fromPlan + " If a project check fails on the last commit too (try_checks where head), ask the user (ask_user) whether to fix it in this work: a project check cannot be left out of verify.",
	"review":   "Start the reviewer in the background: the agent tool with role reviewer and background true, giving it the goal, the plan and the changed files." + handOff + " When its report comes, advance to critique with its findings.",
	"critique": "Start the critic in the background: the agent tool with role critic and background true, giving it what to attack and the review's findings (known and accepted, so it does not report them again); Kyro adds the workflow's goal, plan, checks and change itself." + handOff + " When its report comes, advance to fix with the findings of the review and the critique, or to final_checks if there are none.",
	"fix":      "Hand the fixes to a builder: the agent tool with role builder and background true, giving it each finding of the review and the critique to fix, or to reject with a reason; never weakening, skipping or deleting a test or a check." + handOff + " When it reports: if Kyro says its verify passed after its last change, advance to final_checks with what was fixed and what was rejected and why; otherwise run the verify tool yourself first, and if it fails start the builder again with what failed." + fromPlan,
}

// soloHint replaces phaseHint where no subagent can run: the main agent
// does the review and the critique itself.
var soloHint = map[string]string{
	"review":   "Review the change yourself, as a fresh reviewer would (no subagent runs here): read the whole diff against the plan, hunk by hunk, and the code around each change. Change nothing in this phase: write down each finding (severity, file:line, what goes wrong, how to fix it). Then advance to critique with the findings.",
	"critique": "Try to break it yourself (no subagent runs here): empty and huge input, wrong types, missing files, failure paths, concurrency, permissions, injection, edge cases; prove each problem by running it where you can, with throwaway files under $KYRO_TMP. Change nothing in this phase. Then advance to fix with the findings of the review and the critique to fix, or to final_checks if there are none.",
}

// phaseHint is what the model is told as each phase begins.
var phaseHint = map[string]string{
	"plan":         "Read what you need (read-only): the code involved, how it is called, its tests. Do not build or run prototypes, probes or measurements in this phase: decide from reading, and put what only the build can settle under Risks. Ask the user (ask_user, one question at a time) what the code and sensible defaults cannot decide; a choice the project already makes one way elsewhere (what a command prints on success, its error messages and exit codes, how items are numbered) is not open: follow it and list it under Decisions as a default. Then write the plan to .kyro/plans/<short-kebab-name>.md with: # Title; ## Goal (what will be true when it is done); ## Context (what exists today, with file:line); ## Decisions (each question asked and its answer, and each default taken from the project's own patterns); ## Changes (each file and what changes in it); ## Tests (to add or update, and what each proves: the fewest that cover each behaviour and each error once; an expected output of code that already exists comes from running it on throwaway data under $KYRO_TMP, never from guessing how it orders or prints); ## Checks (one per line as - `command`: what it proves: the project's test command and a few short commands, each failing now and passing once the work is done (try_checks shows it); a check too long for a short command, never a long one-line command with nested quotes, is a script named here as - `sh .kyro/checks/<name>.sh`: what it proves, which the builder writes first in build); ## Risks. Keep it short, a screen or two: decisions and what changes in each file, not the code itself. In this phase write only the plan file. Then advance to build with plan_file set to that file and a one-line result. Kyro has a fresh reviewer go through the file before the user sees it (do not start reviewers yourself): fix what it finds in the file and advance again. The user approves the file itself.",
	"build":        "Make the changes in the plan, nothing more: the smallest change that does the job, in the project's style. Read each file before changing it. Write or update the tests that prove the change and run them as you go. The build is finished when the verify tool passes after your last change (the plan's checks, the project's own and the tests you added), with a screenshot when a changed file draws a screen; then advance to review. A check that cannot work as written (a typo in the command) changes only with the user's approval: fix it in the plan file and call approve_plan, or use action checks with the reason; never to make failing work pass." + fromPlan + " If a project check fails on the last commit too (try_checks where head), ask the user (ask_user) whether to fix it in this work: a project check cannot be left out of verify.",
	"review":       "Get a fresh-eyes review: use the agent tool with role reviewer and give it the goal, the plan and the changed files. Without subagents, review the diff yourself against the plan, hunk by hunk. Change nothing in this phase: findings are fixed in fix. Then advance to critique with the findings.",
	"critique":     "Try to break it: use the agent tool with role critic and give it what to attack and the review's findings (known and accepted, so it does not report them again); Kyro adds the workflow's goal, plan, checks and change itself. Without subagents, try it yourself: bad and huge input, edge cases, failure paths, security, speed. Change nothing in this phase. Then advance to fix with the findings of the review and the critique to fix, or to final_checks if there are none.",
	"fix":          "Take each finding from the review and the critique in turn: fix it, or reject it and say why. Fix the cause, not the symptom. Never weaken, skip or delete a test or a check to make it pass, and never special-case what a check looks for. Then advance to final_checks." + fromPlan,
	"final_checks": "Run verify. It always runs the project's checks and the workflow's (the approved plan's and any given at start: do not list them again). Add only what none of them runs: the whole test suite if no check runs it (that covers the tests added for this change; do not run those again on their own), and a screenshot for a screen change. Change nothing in this phase. When everything passes, advance to done; when anything fails or is missing, advance to fix (at most 3 fix rounds in all).",
	"done":         "The workflow is finished: no more workflow calls. Write the closing summary as your reply, in about ten short lines at most (fewer when the user's instructions ask for short replies): what now works, the files changed, the checks that passed in one line, each finding fixed or rejected in a few words (why, for a rejection), and anything not done. Leave out how the agents worked (rounds, mutants, fuzzing, counts of commands).",
}
