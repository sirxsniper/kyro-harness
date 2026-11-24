package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
	return "Run a bigger task through plan, build, verify, review, critique, fix, done. start (with goal) begins at plan; advance (with phase and result) moves on when a phase is finished; status shows where you are. Not while a task list is open."
}
func (WorkflowTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action": map[string]any{"type": "string", "enum": []string{"start", "advance", "status"}},
		"goal":   prop("string", "For start: what the work must achieve."),
		"phase":  map[string]any{"type": "string", "enum": Phases, "description": "For advance: the next phase."},
		"result": prop("string", "For advance: what the phase produced (plan, changes, findings…)."),
	})
}

var nextPhase = map[string][]string{
	"plan":     {"build"},
	"build":    {"verify"},
	"verify":   {"review", "fix"},
	"review":   {"critique", "fix"},
	"critique": {"fix", "done"},
	"fix":      {"verify"},
}

func (WorkflowTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	switch str(args, "action") {
	case "start":
		if s.TodosOpen() {
			return errResult("a task list is open for this task; finish it, or clear it with todo_write and an empty list, before starting a workflow")
		}
		goal := strings.TrimSpace(str(args, "goal"))
		if goal == "" {
			return errResult("goal is required to start a workflow")
		}
		s.mu.Lock()
		now := time.Now()
		s.Workflow = &Workflow{Goal: goal, Phase: "plan", Results: map[string]string{}, Started: now,
			PhaseStart: map[string]time.Time{"plan": now}, PhaseEnd: map[string]time.Time{}}
		s.Todos = nil
		s.mu.Unlock()
		return Result{Content: "Workflow started at the plan phase. Read what you need (read-only), then advance to build with the plan as result: the files to change, the approach, and how verify will prove it works.", Display: "plan · " + firstLine(goal, 60)}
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
	allowed := nextPhase[wf.Phase]
	ok := false
	for _, p := range allowed {
		if p == to {
			ok = true
		}
	}
	if !ok {
		return errResult("from %s you can go to %s, not %q", wf.Phase, strings.Join(allowed, " or "), to)
	}
	if result == "" {
		return errResult("give the result of the %s phase", wf.Phase)
	}
	switch {
	case wf.Phase == "plan" && to == "build" && !env.AutoApprove && env.Ask != nil:
		ans, err := env.Ask(ctx, Question{Text: "Approve this plan?\n\n" + result, Options: []string{"Approve", "Change it"}})
		if err != nil {
			return errResult("could not ask for approval: %v", err)
		}
		if !strings.EqualFold(ans, "Approve") {
			return Result{Content: "The user did not approve the plan. Their answer: " + ans + "\nRevise the plan and advance again.", Display: "plan sent back", IsError: true}
		}
	case to == "review" && s.Unverified():
		return errResult("verify has not passed since the last change; run the verify tool (and a screenshot for screen changes) first")
	case to == "done" && s.Unverified():
		return errResult("files changed since the last passing check; go to fix or run verify before done")
	case wf.Phase == "fix" && wf.Round >= 3:
		return errResult("three fix rounds are used up; stop and tell the user what is still failing and why")
	}
	s.mu.Lock()
	s.Workflow.Results[wf.Phase] = result
	if wf.Phase == "fix" {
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
	hint := map[string]string{
		"build":    "Make the changes in the plan: the smallest change that does the job, in the project's style. Run the code as you go.",
		"verify":   "Run the verify tool; take a screenshot if a changed file draws a screen.",
		"review":   "Review the diff against the plan with fresh eyes: use the agent tool with role reviewer if available.",
		"critique": "Try to break it: bad input, edge cases, security, speed. Use the agent tool with role critic if available.",
		"fix":      "Fix the accepted findings, then advance to verify.",
		"done":     "Write the closing summary: what was done, the checks that passed, and anything not done.",
	}[to]
	return Result{Content: fmt.Sprintf("Now in %s. %s", to, hint), Display: wf.Phase + " → " + to}
}

// ---- ask_user -----------------------------------------------------------------

type AskUser struct{}

func (AskUser) Name() string { return "ask_user" }
func (AskUser) Description() string {
	return "Ask the user when the code and sensible defaults cannot decide. Give 2 to 4 short options; they can also type an answer."
}
func (AskUser) Schema() map[string]any {
	return schema([]string{"question"}, map[string]any{
		"question": prop("string", "The question, complete on its own."),
		"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	})
}

func (AskUser) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.AutoApprove { // Bypass: the user wants no questions
		return Result{Content: "The user is in Bypass mode and wants no questions. Choose the sensible option yourself, carry on, and say what you chose in your reply.", Display: "no questions in Bypass; deciding"}
	}
	if env.Ask == nil {
		return errResult("no one can answer in headless mode; pick the sensible default and say what you assumed")
	}
	var opts []string
	if raw, ok := args["options"].([]any); ok {
		for _, o := range raw {
			if s, ok := o.(string); ok && strings.TrimSpace(s) != "" {
				opts = append(opts, s)
			}
		}
	}
	ans, err := env.Ask(ctx, Question{Text: str(args, "question"), Options: opts})
	if err != nil {
		return errResult("no answer: %v", err)
	}
	return Result{Content: "The user answered: " + ans, Display: ans}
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
