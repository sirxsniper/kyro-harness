package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowStepsFollowWhoDoesThem(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	n := 0
	env.Agents = func() int { return n }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { return BackgroundItem{ID: 1}, nil }
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	// No subagents: the main agent critiques and reviews itself.
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"})
	if r.IsError || !strings.Contains(r.Content, "Critique the change yourself") || strings.Contains(r.Content, "agent tool") {
		t.Fatalf("alone, the main agent critiques: %s", r.Content)
	}
	// One subagent: the step goes to an agent in the background, and the
	// main agent stays free.
	n = 1
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "two proposals"})
	if r.IsError || !strings.Contains(r.Content, "role reviewer and background true") || !strings.Contains(r.Content, "end your turn") {
		t.Fatalf("with agents, the review goes to a reviewer in the background: %s", r.Content)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "fix", "result": "1 confirmed", "confirmed": []any{"name the file"}})
	if r.IsError || !strings.Contains(r.Content, "role builder") || !strings.Contains(r.Content, "run the verify tool yourself") {
		t.Fatalf("the fix goes to a builder, checked by the main agent: %s", r.Content)
	}
	// A subagent's own environment never hands steps on.
	env.Sub = "builder"
	if delegated(env) {
		t.Fatal("only the main agent delegates")
	}
}

func TestBuilderOnlyForBuildAndFix(t *testing.T) {
	env := newEnv(t)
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
	startBuild(t, env, map[string]any{"goal": "g"})
	if r := run(t, env, AgentTool{}, builder); r.IsError || started != 1 {
		t.Fatalf("in build: %s", r.Content)
	}
	if r := run(t, env, AgentTool{}, builder); !r.IsError || !strings.Contains(r.Content, "still working on this step") {
		t.Fatalf("one builder at a time: %s", r.Content)
	}
	env.BG.StopAll()
}

func TestStepAgentsAlwaysWorkInTheBackground(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.Agents = func() int { return 1 }
	inline, background := 0, 0
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { inline++; return "report", nil }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) {
		background++
		return BackgroundItem{ID: 3}, nil
	}
	startBuild(t, env, map[string]any{"goal": "g"})
	r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"})
	if r.IsError || background != 1 || inline != 0 || !strings.Contains(r.Content, "end your turn") {
		t.Fatalf("a step's builder works beside the main agent, flag or not: %s", r.Content)
	}
	if run(t, env, AgentTool{}, map[string]any{"role": "explorer", "task": "find x"}); inline != 1 {
		t.Fatal("an explorer the main agent waits for is not a step")
	}
}

// The closing step is told about checks changed without asking: a plan
// approved again where no one can answer, which brings in its checks.
func TestDoneSaysChecksChangedWithoutAsking(t *testing.T) {
	env := newEnv(t)
	startFrom(t, env, "x.md", "# X\n## Checks\n- `grep -q nothere x`: the word is there\n", map[string]any{"goal": "g"})
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n## Checks\n- `true`: it runs\n"), 0o644)
	if r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md"}); r.IsError || !strings.Contains(r.Content, "every verify runs its 1 check") {
		t.Fatalf("approved again: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	for _, p := range []string{"critique", "review", "final_checks"} {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": p, "result": p + " done", "confirmed": []any{}}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
	run(t, env, Verify{}, nil)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	if r.IsError || !strings.Contains(r.Content, "changed during the workflow without asking the user: plan .kyro/plans/x.md re-approved: grep -q nothere x \u2192 true") {
		t.Fatalf("the summary is told: %s", r.Content)
	}
}

// Every workflow step agent gets the goal, the plan and the checks from
// Kyro, however short the model's own brief is.
func TestStepAgentsGetTheWorkflowBrief(t *testing.T) {
	env := newEnv(t)
	env.Agents = func() int { return 2 }
	var got string
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { got = task; return BackgroundItem{ID: 1}, nil }
	startBuild(t, env, map[string]any{"goal": "Add tags to notes", "checks": []any{"python3 -m unittest -q"}})
	if r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"}); r.IsError {
		t.Fatalf("the builder did not start: %s", r.Content)
	}
	for _, want := range []string{"build it", "[Kyro] The workflow this step belongs to", "Goal: Add tags to notes", "python3 -m unittest -q", "git status and git diff"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}
