package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A builder the main agent waits for comes back with Kyro's own word on
// its step; another agent's report comes back as it is.
func TestForegroundBuilderReportCarriesTheVerdict(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "Built it.", nil }
	var since time.Time
	env.BuilderVerdict = func(start time.Time) string {
		since = start
		return "It changed files after its last passing verify, or none passed: run the verify tool yourself."
	}
	startBuild(t, env, map[string]any{"goal": "g"})
	before := time.Now()
	r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"})
	if r.IsError || r.Content != "Built it.\n\n[Kyro] The builder has ended. It changed files after its last passing verify, or none passed: run the verify tool yourself." || since.Before(before) {
		t.Fatalf("the verdict follows the report: %q", r.Content)
	}
	if r := run(t, env, AgentTool{}, map[string]any{"role": "explorer", "task": "find x"}); r.Content != "Built it." {
		t.Fatalf("an explorer's report: %q", r.Content)
	}
	// One tracked while the main agent waits ends the same way.
	env.StartAgent = func(role, task, title string) (BackgroundItem, error) {
		return env.BG.StartAgentWith(AgentStart{Role: role, Task: task}, func(ctx context.Context, p Progress) (string, error) { return "Built it again.", nil }), nil
	}
	if r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"}); !strings.HasPrefix(r.Content, "Built it again.\n\n[Kyro] The builder has ended. It changed files") {
		t.Fatalf("a tracked builder: %q", r.Content)
	}
}
