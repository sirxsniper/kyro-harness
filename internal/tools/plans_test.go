package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func planEnv(t *testing.T, answers ...string) (*Env, *[]Question) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, PlansDir), 0o755)
	var asked []Question
	i := 0
	env := &Env{Root: root, State: NewState(), Approvals: NewApprovals(filepath.Join(t.TempDir(), "approvals.json")), Checks: []string{"true"},
		Ask: func(ctx context.Context, q Question) (string, error) {
			asked = append(asked, q)
			a := "Approve"
			if i < len(answers) {
				a = answers[i]
			}
			i++
			return a, nil
		}}
	return env, &asked
}

func TestApprovePlan(t *testing.T) {
	env, asked := planEnv(t, "Change it", "Approve")
	plan := filepath.Join(env.Root, PlansDir, "units.md")
	os.WriteFile(plan, []byte("# Units\n## Goal\nAdd --units.\n"), 0o644)
	if r := (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": "main.go"}); !r.IsError {
		t.Fatal("only a plan under .kyro/plans/ is approved")
	}
	r := (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": ".kyro/plans/units.md"})
	if !r.IsError || !strings.Contains(r.Content, "Their answer: Change it") {
		t.Fatalf("changes asked: %+v", r)
	}
	q := (*asked)[0]
	if q.Header != "Plan" || !strings.Contains(q.Show, "Add --units.") || q.Options[0] != "Approve" {
		t.Fatalf("the plan is shown with the question: %+v", q)
	}
	if r := (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": ".kyro/plans/units.md"}); r.IsError || !strings.Contains(r.Content, "approved") {
		t.Fatalf("approved: %+v", r)
	}
	if r := (ApprovePlan{}).Run(context.Background(), env, map[string]any{"plan_file": ".kyro/plans/units.md"}); !strings.Contains(r.Content, "already approved") || len(*asked) != 2 {
		t.Fatalf("approved once is approved: %+v", r)
	}
	os.WriteFile(plan, []byte("# Units\n## Goal\nAdd --units and --scale.\n"), 0o644)
	if env.Approvals.Approved(plan) {
		t.Fatal("a plan changed since is not approved")
	}
	// The record outlives the session: a new one reads it.
	again := NewApprovals(env.Approvals.path)
	os.WriteFile(plan, []byte("# Units\n## Goal\nAdd --units.\n"), 0o644)
	if !again.Approved(plan) {
		t.Fatal("the approval is kept")
	}
}

func TestWorkflowFromApprovedPlanWithChecks(t *testing.T) {
	env, asked := planEnv(t, "Approve")
	plan := filepath.Join(env.Root, PlansDir, "units.md")
	os.WriteFile(plan, []byte("# Units\n"), 0o644)
	r := (WorkflowTool{}).Run(context.Background(), env, map[string]any{"action": "start", "plan_file": ".kyro/plans/units.md", "checks": []any{"echo criterion-one"}})
	if r.IsError || len(*asked) != 1 || !strings.Contains(r.Content, "started at build from the approved plan .kyro/plans/units.md") || !strings.Contains(r.Content, "Every verify runs its 1 check") {
		t.Fatalf("start: %+v (asked %d)", r, len(*asked))
	}
	_, wf := env.State.Snapshot()
	if wf.Phase != "build" || wf.Results["plan"] != "# Units\n" || wf.PlanFile != ".kyro/plans/units.md" || wf.Goal != "Build .kyro/plans/units.md" {
		t.Fatalf("workflow: %+v", wf)
	}
	v := (Verify{}).Run(context.Background(), env, map[string]any{})
	if v.IsError || !strings.Contains(v.Content, "echo criterion-one") {
		t.Fatalf("verify runs the workflow's checks: %s", v.Content)
	}
	// Started again from the same, unchanged plan: no second question.
	env.State.Workflow = nil
	(WorkflowTool{}).Run(context.Background(), env, map[string]any{"action": "start", "plan_file": ".kyro/plans/units.md"})
	if len(*asked) != 1 {
		t.Fatal("an approved plan is not asked again")
	}
}

func TestPlanFilesAreNotCodeToCheck(t *testing.T) {
	env, _ := planEnv(t)
	(WriteFile{}).Run(context.Background(), env, map[string]any{"file_path": ".kyro/plans/x.md", "content": "# X\n"})
	if env.State.Unverified() {
		t.Fatal("writing a plan leaves nothing to verify")
	}
	(WriteFile{}).Run(context.Background(), env, map[string]any{"file_path": "main.go", "content": "package main\n"})
	if !env.State.Unverified() {
		t.Fatal("code does")
	}
}

func TestAskUserOptions(t *testing.T) {
	env, asked := planEnv(t, "Postgres")
	r := (AskUser{}).Run(context.Background(), env, map[string]any{
		"question": "Which database?", "header": "Database",
		"options": []any{
			map[string]any{"label": "SQLite", "description": "one file, nothing to run"},
			map[string]any{"label": "Postgres", "description": "what production uses", "recommended": true},
			"MySQL",
		},
	})
	q := (*asked)[0]
	if q.Header != "Database" || strings.Join(q.Options, "|") != "SQLite|Postgres|MySQL" || q.Details[0] != "one file, nothing to run" || q.Details[2] != "" || q.Recommended != 1 {
		t.Fatalf("question: %+v", q)
	}
	if r.Content != "The user answered: Postgres" {
		t.Fatal(r.Content)
	}
	if r := (AskUser{}).Run(context.Background(), env, map[string]any{"question": " "}); !r.IsError {
		t.Fatal("a question is needed")
	}
}
