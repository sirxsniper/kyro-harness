package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ---- todo_write ---------------------------------------------------------------

type TodoWrite struct{}

func (TodoWrite) Name() string { return "todo_write" }
func (TodoWrite) Description() string {
	return "Task list for a small task (2 to 6 steps). Send the whole list each time. Not while a workflow runs."
}
func (TodoWrite) Schema() map[string]any {
	return schema([]string{"todos"}, map[string]any{
		"todos": map[string]any{
			"type": "array",
			"items": schema([]string{"content", "status"}, map[string]any{
				"content": prop("string", "The step."),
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
	return "Run a big task through plan, build (with its tests, until verify passes), review, critique, fix and final_checks, then done. start (with goal) begins at plan; start with plan_file begins at build from an approved plan; checks given at start run on every verify. advance (with phase and result) moves on when a phase is finished; status shows where you are; stop (with reason) ends it when the user asks, and stops the agents and jobs it started. Not while a task list is open."
}
func (WorkflowTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action":    map[string]any{"type": "string", "enum": []string{"start", "advance", "status", "checks", "stop"}},
		"goal":      prop("string", "For start: what the work must achieve."),
		"plan_file": prop("string", "For start: an approved plan under .kyro/plans/ to build."),
		"checks":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For start: commands that prove the goal is met; every verify runs them. For checks: the whole new list, which the user must approve."},
		"reason":    prop("string", "For checks: why a check is wrong (a typo, a command that cannot work), never to make failing work pass. For stop: what the user asked."),
		"phase":     map[string]any{"type": "string", "enum": Phases, "description": "For advance: the next phase."},
		"result":    prop("string", "For advance: what the phase produced (plan, changes, findings…)."),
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
		if planFile != "" {
			p := Resolve(env.Root, planFile)
			if !IsPlanFile(env.Root, p) {
				return errResult("a plan file lives under %s/ and ends in .md", PlansDir)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return errResult("cannot read the plan: %v", err)
			}
			if !env.Approvals.Approved(p) {
				rel := Rel(env.Root, p)
				ready, note, res := reviewPlan(ctx, env, rel, "the plan file "+rel, string(b), "start the workflow again")
				if !ready {
					return res
				}
				ans, err := askApproval(ctx, env, p, note)
				if err != nil {
					return errResult("could not ask for approval: %v", err)
				}
				if ans != "" {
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
		s.mu.Lock()
		now := time.Now()
		wf := &Workflow{Goal: goal, Checks: checks, PlanFile: planFile, Phase: "plan", Results: map[string]string{}, Started: now,
			PhaseStart: map[string]time.Time{"plan": now}, PhaseEnd: map[string]time.Time{}}
		if plan != "" { // the plan is approved: it is the plan phase's result
			wf.Results["plan"], wf.PhaseEnd["plan"], wf.Phase = plan, now, "build"
			wf.PhaseStart["build"] = now
			wf.CheckLabels = planCheckLabels(plan)
		}
		s.Workflow = wf
		if plan != "" {
			s.lockCheckFilesLocked(env.Root)
		}
		s.Todos = nil
		s.mu.Unlock()
		note := ""
		if len(checks) > 0 {
			note = fmt.Sprintf(" Every verify runs its %d check%s.", len(checks), map[bool]string{true: "", false: "s"}[len(checks) == 1])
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
		return errResult("action must be start, advance or status")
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
	if to == wf.Phase && len(allowed) == 1 {
		// "advance, build" in build: the phase it finished. Only one phase
		// comes next, so that is the one meant.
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
	note := ""
	approvedFile := wf.PlanFile != "" && env.Approvals.Approved(Resolve(env.Root, wf.PlanFile))
	if wf.Phase == "plan" && to == "build" && !approvedFile {
		ready, n, res := reviewPlan(ctx, env, "workflow "+wf.Started.Format(time.RFC3339Nano), "the plan below (for: "+firstLine(wf.Goal, 200)+")", result, "advance to build again with the revised plan as result")
		if !ready {
			return res
		}
		note = n
	}
	switch {
	case wf.Phase == "plan" && to == "build" && !env.AutoApprove && env.Ask != nil && !approvedFile:
		text := "Approve this plan?"
		if note != "" {
			text += "\n" + note
		}
		ans, err := env.Ask(ctx, Question{Header: "Plan", Show: result, Text: text, Recommended: -1,
			Options: []string{"Approve"}, Details: []string{"build it as planned"}, Other: "Change it", OtherDetail: "say what to change"})
		if err != nil {
			return errResult("could not ask for approval: %v", err)
		}
		if !strings.EqualFold(ans, "Approve") {
			return Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nRevise the plan and advance again.", Display: "plan sent back", IsError: true}
		}
	case to == "review" && s.Unverified():
		return errResult("the build is not finished: the verify tool has not passed since the last change. Run it (the plan's checks, the project's and the tests you added; a screenshot for a screen change), fix what fails, then advance")
	case wf.Phase == "critique" && to == "final_checks" && s.ChangedSince(wf.PhaseStart["review"]):
		return errResult("files changed in the review or the critique, which change nothing: advance to fix with what you changed and why, then run the final checks")
	case to == "done" && s.ChangedSince(wf.PhaseStart["final_checks"]):
		return errResult("files changed in the final checks, which only check: advance to fix with what you changed and why, then run the final checks again")
	case to == "done" && (s.Unverified() || !s.PassedSince(wf.PhaseStart["final_checks"])):
		return errResult("the final checks have not passed: run verify in final_checks, after the last change; if it fails, go to fix")
	case to == "fix" && wf.Round >= 3:
		return errResult("three fix rounds are used up; stop and tell the user what is still failing and why")
	}
	s.mu.Lock()
	if wf.Phase == "plan" && to == "build" {
		labels := planCheckLabels(result)
		if wf.PlanFile != "" {
			if b, err := os.ReadFile(Resolve(env.Root, wf.PlanFile)); err == nil {
				for k, v := range planCheckLabels(string(b)) {
					labels[k] = v
				}
			}
		}
		s.Workflow.CheckLabels = labels
		s.lockCheckFilesLocked(env.Root) // the plan is approved: its check scripts are now agreed
	}
	s.Workflow.Results[wf.Phase] = result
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
	s.mu.Unlock()
	content := fmt.Sprintf("Now in %s. %s", to, hintFor(env, to))
	if to == "done" && len(wf.CheckChanges) > 0 {
		content += " The checks were changed during the workflow without asking the user: " + strings.Join(wf.CheckChanges, "; ") + ". Say so, with why, in the summary."
	}
	return Result{Content: content, Display: wf.Phase + " → " + to}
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
// changing one is also how a test is weakened, so the user decides.
func changeChecks(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	_, wf := s.Snapshot()
	if wf == nil || wf.Phase == "done" {
		return errResult("no workflow is running")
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
	if wf.Phase == "plan" {
		// The plan is not approved yet: the user approves its checks with it.
		s.mu.Lock()
		s.Workflow.Checks = next
		s.mu.Unlock()
		s.ResetProof()
		return Result{Content: fmt.Sprintf("Checks changed (%s now). The user approves them with the plan: put them in the plan as well.", countText(len(next), "check", "checks")), Display: "checks changed · approved with the plan"}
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
		return Result{Content: "The user kept the checks. Their answer: " + ans, Display: "checks kept", IsError: true}
	}
	s.mu.Lock()
	s.Workflow.Checks = next
	s.lockCheckFilesLocked(env.Root) // the user approved these: their scripts are what is agreed now
	s.mu.Unlock()
	s.ResetProof() // what passed before does not prove the new list
	return Result{Content: fmt.Sprintf("The user approved the new checks; every verify runs these %s from now on. Verify again.", countText(len(next), "check", "checks")), Display: "checks changed"}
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
	var running []BackgroundItem
	for _, it := range env.bg().List() {
		if it.Running && !it.Started.Before(wf.Started) {
			running = append(running, it)
		}
	}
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
			return Result{Content: "The user kept the workflow going. Their answer: " + ans, Display: "workflow kept", IsError: true}
		}
	}
	var names []string
	for _, it := range running {
		env.bg().Stop(it.ID, "the user")
		names = append(names, it.Name())
	}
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
	for _, it := range running {
		if got, _, _ := env.bg().Wait(context.Background(), it.ID, 5*time.Second); !got.Running {
			env.bg().MarkSeen(it.ID) // told in this result: no wake, no second note
		}
	}
	msg := fmt.Sprintf("The workflow is stopped in the %s phase (%s).", in, reason)
	display := "stopped · " + in
	if len(names) > 0 {
		msg += " Stopped with it: " + strings.Join(names, ", ") + "."
		display += " · " + workWord(running) + " stopped"
	}
	msg += " Files stay as they are: nothing was undone. Tell the user in a few lines what was done before it stopped and what was not, and do not carry on with its work unless they ask."
	return Result{Content: msg, Display: display}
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

func phaseTitle(p string) string {
	if p == "" {
		return p
	}
	return strings.ToUpper(p[:1]) + p[1:]
}

// planChecks reads the commands under a plan's ## Checks heading, written
// one per line as - `command`.
func planChecks(plan string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(plan, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "## ") {
			in = strings.EqualFold(strings.TrimSpace(t[3:]), "checks")
			continue
		}
		if !in || !strings.HasPrefix(t, "- `") {
			continue
		}
		body := t[3:]
		if i := strings.LastIndex(body, "`"); i > 0 {
			out = append(out, strings.TrimSpace(body[:i]))
		}
	}
	return out
}

// changePhases are the phases of a running workflow in which files change.
var changePhases = map[string]bool{"build": true, "fix": true, "done": true}

// heldByPhase refuses a change to a file while the workflow is in a phase
// that changes nothing (plan, review, critique, final_checks), and says
// which phase to go to. Plan files are the plan's own record and are not
// held.
func heldByPhase(env *Env, path string) (Result, bool) {
	_, wf := env.State.Snapshot()
	if lockedCheckFile(env, path) {
		return errResult("%s is a check script the approved plan's checks run: it changes only with the checks. Write the corrected check as a new script and change the checks with workflow action checks (the user approves it), with the reason.", Rel(env.Root, path)), true
	}
	if wf == nil || changePhases[wf.Phase] || IsPlanFile(env.Root, path) || IsCheckFile(env.Root, path) && wf.Phase == "plan" {
		return Result{}, false
	}
	next := "fix"
	if wf.Phase == "plan" {
		next = "build (with the plan as result)"
	}
	return errResult("the workflow is in the %s phase, which changes no files. Note what to change, advance to %s, then change it.", wf.Phase, next), true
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
const handOff = " Tell the user in one short line who is on it, then end your turn: you stay free to answer them, and Kyro wakes you with the report. While an agent works on a step, change no files yourself; a change the user asks for goes to it (stop it with jobs stop and start it again with the change) or to the fix step. Asked how it is going, look with jobs and say what the agent is on."

// delegatedHint replaces phaseHint where the steps go to subagents.
var delegatedHint = map[string]string{
	"build":    "Hand the build to a builder: the agent tool with role builder and background true, giving it the plan (or its file), the checks and what must be true when it is done." + handOff + " When it reports, check its work: read the report and run the verify tool yourself (the plan's checks, the project's and the new tests; a screenshot for a screen change). When verify passes, advance to review; when it fails, start the builder again with what failed.",
	"review":   "Start the reviewer in the background: the agent tool with role reviewer and background true, giving it the goal, the plan and the changed files." + handOff + " When its report comes, advance to critique with its findings.",
	"critique": "Start the critic in the background: the agent tool with role critic and background true, giving it the same." + handOff + " When its report comes, advance to fix with the findings of the review and the critique, or to final_checks if there are none.",
	"fix":      "Hand the fixes to a builder: the agent tool with role builder and background true, giving it each finding of the review and the critique to fix, or to reject with a reason; never weakening, skipping or deleting a test or a check." + handOff + " When it reports, run the verify tool yourself, then advance to final_checks with what was fixed and what was rejected and why.",
}

// soloHint replaces phaseHint where no subagent can run: the main agent
// does the review and the critique itself.
var soloHint = map[string]string{
	"review":   "Review the change yourself, as a fresh reviewer would (no subagent runs here): read the whole diff against the plan, hunk by hunk, and the code around each change. Change nothing in this phase: write down each finding (severity, file:line, what goes wrong, how to fix it). Then advance to critique with the findings.",
	"critique": "Try to break it yourself (no subagent runs here): empty and huge input, wrong types, missing files, failure paths, concurrency, permissions, injection, edge cases; prove each problem by running it where you can, with throwaway files under $KYRO_TMP. Change nothing in this phase. Then advance to fix with the findings of the review and the critique to fix, or to final_checks if there are none.",
}

// phaseHint is what the model is told as each phase begins.
var phaseHint = map[string]string{
	"plan":         "Read what you need (read-only): the code involved, how it is called, its tests. Ask the user (ask_user, one question at a time) what the code and sensible defaults cannot decide. Then advance to build with the plan as result: the goal, each file to change and how, the tests to add or update, and the checks that will prove it works (each as - `command` — what it proves; anything longer than a short command as a script under .kyro/checks/ that you write now, with the plan, never a long one-line command with nested quotes). When you advance, Kyro itself has the plan reviewed by a fresh reviewer before the user approves it (do not start reviewers for the plan yourself): fix what it finds and advance again; it checks your fixes.",
	"build":        "Make the changes in the plan, nothing more: the smallest change that does the job, in the project's style. Read each file before changing it. Write or update the tests that prove the change and run them as you go. The build is finished when the verify tool passes after your last change (the plan's checks, the project's own and the tests you added), with a screenshot when a changed file draws a screen; then advance to review. A check that cannot work as written (a typo in the command) changes only with the user's approval: fix it in the plan file and call approve_plan, or use action checks with the reason; never to make failing work pass.",
	"review":       "Get a fresh-eyes review: use the agent tool with role reviewer and give it the goal, the plan and the changed files. Without subagents, review the diff yourself against the plan, hunk by hunk. Change nothing in this phase: findings are fixed in fix. Then advance to critique with the findings.",
	"critique":     "Try to break it: use the agent tool with role critic and give it the same. Without subagents, try it yourself: bad and huge input, edge cases, failure paths, security, speed. Change nothing in this phase. Then advance to fix with the findings of the review and the critique to fix, or to final_checks if there are none.",
	"fix":          "Take each finding from the review and the critique in turn: fix it, or reject it and say why. Fix the cause, not the symptom. Never weaken, skip or delete a test or a check to make it pass, and never special-case what a check looks for. Then advance to final_checks.",
	"final_checks": "Run the final checks with verify: the whole suite, the project's checks, the workflow's checks and the tests added for this change, and a screenshot for a screen change. Change nothing in this phase. When everything passes, advance to done; when anything fails or is missing, advance to fix (at most 3 fix rounds in all).",
	"done":         "Write the closing summary: what was done, the checks that passed, the findings fixed and the ones rejected with why, and anything not done.",
}

// ---- ask_user -----------------------------------------------------------------

type AskUser struct{}

func (AskUser) Name() string { return "ask_user" }
func (AskUser) Description() string {
	return "Ask the user one question when the code and sensible defaults cannot decide. Give 2 to 4 options, each with a short description, and mark the one you recommend; the user can always type their own answer instead. With no options the user types the answer. Whenever you stop for the user to choose, ask with this tool and the choices; never ask them to type a phrase such as \"say stop\". In Bypass nothing waits: decide what you can yourself; for what only the user can decide, the choices show after your reply and their pick is their next message."
}
func (AskUser) Schema() map[string]any {
	return schema([]string{"question"}, map[string]any{
		"question": prop("string", "The question, complete on its own."),
		"header":   prop("string", "A label of one to three words shown above it, such as Scope or Database."),
		"options": map[string]any{"type": "array", "description": "2 to 4 choices.", "items": schema([]string{"label"}, map[string]any{
			"label":       prop("string", "The choice, in a few words."),
			"description": prop("string", "What choosing it means, in one short sentence."),
			"recommended": prop("boolean", "True for the one you recommend (at most one)."),
		})},
		"other": prop("string", "Optional: the label of the last choice, where the user types their own answer (default Something else), such as Change them. It is added for you: do not list it in options too."),
	})
}

// freeText are choices that mean "let me say it myself".
var freeText = map[string]bool{"other": true, "something else": true, "other (specify)": true, "none of these": true, "custom": true}

func (AskUser) Run(ctx context.Context, env *Env, args map[string]any) Result {
	offer := env.AutoApprove && env.Offer != nil
	if env.AutoApprove && !offer { // Bypass: the user wants no questions
		return Result{Content: "The user is in Bypass mode and wants no questions. Choose the sensible option yourself, carry on, and say what you chose in your reply.", Display: "no questions in Bypass; deciding"}
	}
	if env.Ask == nil {
		return errResult("no one can answer in headless mode; pick the sensible default and say what you assumed")
	}
	q := Question{Text: str(args, "question"), Header: strings.TrimSpace(str(args, "header")), Recommended: -1, Other: strings.TrimSpace(str(args, "other"))}
	if q.Other != "" {
		q.OtherDetail = "type your own answer"
	}
	if raw, ok := args["options"].([]any); ok {
		for _, o := range raw {
			label, detail, rec := "", "", false
			switch v := o.(type) {
			case string:
				label = v
			case map[string]any:
				label, detail = str(v, "label"), str(v, "description")
				rec, _ = v["recommended"].(bool)
			}
			if label = strings.TrimSpace(label); label == "" || len(q.Options) == 6 {
				continue
			}
			// The box always ends with a choice to answer in words: a choice
			// that is the same thing becomes that last row, not a second one.
			if strings.EqualFold(label, q.Other) || q.Other == "" && freeText[strings.ToLower(label)] {
				q.Other = label
				if d := strings.TrimSpace(detail); d != "" {
					q.OtherDetail = d
				} else if q.OtherDetail == "" {
					q.OtherDetail = "type your own answer"
				}
				continue
			}
			if rec && q.Recommended < 0 {
				q.Recommended = len(q.Options)
			}
			q.Options = append(q.Options, label)
			q.Details = append(q.Details, strings.TrimSpace(detail))
		}
	}
	if strings.TrimSpace(q.Text) == "" {
		return errResult("question is required")
	}
	if offer {
		if len(q.Options) == 0 {
			return Result{Content: "The user is in Bypass mode and wants no questions. Choose the sensible option yourself, carry on, and say what you chose in your reply.", Display: "no questions in Bypass; deciding"}
		}
		// Bypass: nothing waits. The choices show once the turn is over and
		// the pick comes as the user's next message.
		env.Offer(q)
		return Result{Content: "The user is in Bypass mode, so nothing waits for an answer: your question is shown with its choices after your reply, and what they pick comes as their next message. Only a decision only they can make belongs there; anything you can decide, decide yourself and carry on. If you are waiting for this answer, end your turn now with a short reply, without repeating the choices in it.", Display: "choices shown after the reply"}
	}
	ans, err := env.Ask(ctx, q)
	if err != nil {
		return errResult("no answer: %v", err)
	}
	return Result{Content: "The user answered: " + ans, Display: "→ " + ans}
}

// ---- save_memory --------------------------------------------------------------

type SaveMemory struct{}

func (SaveMemory) Name() string { return "save_memory" }
func (SaveMemory) Description() string {
	return "Remember one fact about this project or the user for later sessions (a preference, a decision, a command that works)."
}
func (SaveMemory) Schema() map[string]any {
	return schema([]string{"fact"}, map[string]any{"fact": prop("string", "The fact, in one or two sentences.")})
}

func (SaveMemory) Run(ctx context.Context, env *Env, args map[string]any) Result {
	fact := strings.TrimSpace(str(args, "fact"))
	if fact == "" {
		return errResult("fact is required")
	}
	if env.MemDir == "" {
		return errResult("memory is not available")
	}
	os.MkdirAll(env.MemDir, 0o700)
	f := filepath.Join(env.MemDir, time.Now().Format("20060102-150405")+".md")
	if err := os.WriteFile(f, []byte(fact+"\n"), 0o600); err != nil {
		return errResult("cannot save: %v", err)
	}
	return Result{Content: "Saved to memory.", Display: firstLine(fact, 70)}
}

// LoadMemory returns saved notes, newest last, within maxChars.
func LoadMemory(dir string, maxChars int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var notes []string
	total := 0
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		n := strings.TrimSpace(string(b))
		if total+len(n) > maxChars {
			break
		}
		total += len(n)
		notes = append([]string{n}, notes...)
	}
	return notes
}
