package tools

import (
	"context"
	"strings"
	"testing"
)

func TestWorkflowStepsFollowWhoDoesThem(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"true"}
	n := 0
	env.Agents = func() int { return n }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { return BackgroundItem{ID: 1}, nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	toBuild(t, env)
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	// No subagents: the main agent reviews and critiques itself.
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"})
	if r.IsError || !strings.Contains(r.Content, "Review the change yourself") || strings.Contains(r.Content, "agent tool") {
		t.Fatalf("alone, the main agent reviews: %s", r.Content)
	}
	// One subagent: the step goes to an agent in the background, and the
	// main agent stays free.
	n = 1
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "no findings"})
	if r.IsError || !strings.Contains(r.Content, "role critic and background true") || !strings.Contains(r.Content, "end your turn") {
		t.Fatalf("with agents, the critique goes to a critic in the background: %s", r.Content)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "1 finding"})
	if r.IsError || !strings.Contains(r.Content, "role builder") || !strings.Contains(r.Content, "run the verify tool yourself") {
		t.Fatalf("the fixes go to a builder, checked by the main agent: %s", r.Content)
	}
	// A subagent's own environment never hands steps on.
	env.Sub = "builder"
	if delegated(env) {
		t.Fatal("only the main agent delegates")
	}
}

func TestBuilderOnlyForBuildAndFix(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "done", nil }
	started := 0
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) {
		started++
		return env.BG.StartAgentWith(AgentStart{Role: role, Task: task}, func(ctx context.Context, p Progress) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		}), nil
	}
	builder := map[string]any{"role": "builder", "task": "build it", "background": true}
	if r := run(t, env, AgentTool{}, builder); !r.IsError || !strings.Contains(r.Content, "build or fix step") {
		t.Fatalf("no workflow, no builder: %s", r.Content)
	}
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	if r := run(t, env, AgentTool{}, builder); !r.IsError {
		t.Fatal("not while planning")
	}
	toBuild(t, env)
	if r := run(t, env, AgentTool{}, builder); r.IsError || started != 1 {
		t.Fatalf("in build: %s", r.Content)
	}
	if r := run(t, env, AgentTool{}, builder); !r.IsError || !strings.Contains(r.Content, "still working on this step") {
		t.Fatalf("one builder at a time: %s", r.Content)
	}
	env.BG.StopAll()
}

func TestChecksChangeFreelyWhilePlanning(t *testing.T) {
	env, asked := planEnv(t)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"false"}})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"true"}, "reason": "typo"})
	_, wf := env.State.Snapshot()
	if r.IsError || len(*asked) != 0 || strings.Join(wf.Checks, "|") != "true" {
		t.Fatalf("while planning, no question of its own: %s (asked %d)", r.Content, len(*asked))
	}
}

func TestStepAgentsAlwaysWorkInTheBackground(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"true"}
	env.Agents = func() int { return 1 }
	inline, background := 0, 0
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { inline++; return "report", nil }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) {
		background++
		return BackgroundItem{ID: 3}, nil
	}
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	toBuild(t, env)
	r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"})
	if r.IsError || background != 1 || inline != 0 || !strings.Contains(r.Content, "end your turn") {
		t.Fatalf("a step's builder works beside the main agent, flag or not: %s", r.Content)
	}
	if run(t, env, AgentTool{}, map[string]any{"role": "explorer", "task": "find x"}); inline != 1 {
		t.Fatal("an explorer the main agent waits for is not a step")
	}
}

// The closing step is told about checks changed without asking.
func TestDoneSaysChecksChangedWithoutAsking(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Ask = func(context.Context, Question) (string, error) { return "", nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"grep -q nothere x"}})
	toBuild(t, env)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"true"}, "reason": "typo in the pattern"}); r.IsError {
		t.Fatal(r.Content)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	for _, p := range []string{"review", "critique", "final_checks"} {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": p, "result": p + " done"}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
	run(t, env, Verify{}, nil)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	if r.IsError || !strings.Contains(r.Content, "changed during the workflow without asking the user: typo in the pattern") {
		t.Fatalf("the summary is told: %s", r.Content)
	}
}

func TestBypassQuestionIsOfferedAfterTheReply(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	var offered *Question
	env.Offer = func(q Question) { offered = &q }
	env.Ask = func(context.Context, Question) (string, error) { t.Fatal("nothing waits in Bypass"); return "", nil }
	r := run(t, env, AskUser{}, map[string]any{"question": "Stop the workflow or fix the check?", "options": []any{
		map[string]any{"label": "Fix the check", "recommended": true}, map[string]any{"label": "Stop the workflow"}}})
	if r.IsError || offered == nil || len(offered.Options) != 2 || offered.Recommended != 0 || !strings.Contains(r.Content, "end your turn now") {
		t.Fatalf("offered after the reply: %+v / %+v", r, offered)
	}
	offered = nil
	r = run(t, env, AskUser{}, map[string]any{"question": "What name?"})
	if offered != nil || !strings.Contains(r.Content, "Choose the sensible option yourself") {
		t.Fatal("a question with no choices is decided by the model in Bypass")
	}
}

// Every workflow step agent gets the goal, the plan and the checks from
// Kyro, however short the model's own brief is.
func TestStepAgentsGetTheWorkflowBrief(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Agents = func() int { return 2 }
	var got string
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { got = task; return BackgroundItem{ID: 1}, nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags to notes", "checks": []any{"python3 -m unittest -q"}})
	toBuild(t, env)
	if r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"}); r.IsError {
		t.Fatalf("the builder did not start: %s", r.Content)
	}
	for _, want := range []string{"build it", "[Kyro] The workflow this step belongs to", "Goal: Add tags to notes", "python3 -m unittest -q", "git status and git diff"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}
