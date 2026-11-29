package tools

import (
	"os"
	"path/filepath"
	"testing"
)

// startFrom writes plan to .kyro/plans/<name>, records the user's approval
// of it as it is, and starts a workflow from it with the arguments in more
// (goal, checks). The workflow must start.
func startFrom(t *testing.T, env *Env, name, plan string, more map[string]any) Result {
	t.Helper()
	rel := PlansDir + "/" + name
	p := filepath.Join(env.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	if env.Approvals == nil {
		env.Approvals = NewApprovals("")
	}
	if err := env.Approvals.Record(p); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"action": "start", "plan_file": rel}
	for k, v := range more {
		args[k] = v
	}
	r := run(t, env, WorkflowTool{}, args)
	if r.IsError {
		t.Fatalf("start: %s", r.Content)
	}
	return r
}

// startBuild starts a workflow at build from a short approved plan, with
// the arguments in more (goal, checks).
func startBuild(t *testing.T, env *Env, more map[string]any) Result {
	t.Helper()
	return startFrom(t, env, "plan.md", "# Plan\n", more)
}
