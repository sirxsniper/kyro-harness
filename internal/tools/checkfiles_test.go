package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanCheckLabels(t *testing.T) {
	got := planCheckLabels("# P\n## Checks\n- `sh .kyro/checks/no-filler.sh` — no filler words in the copy\n- `go test ./...`\n- `test -f x` : the file exists\n## Risks\n- `nope` — not a check\n")
	if got["sh .kyro/checks/no-filler.sh"] != "no filler words in the copy" || got["test -f x"] != "the file exists" || len(got) != 2 {
		t.Fatalf("%q", got)
	}
}

// A check script is written with the plan, locked once it is approved, shown
// by what it proves, and a change made to it behind the plan's back fails.
func TestCheckScriptsAreAgreedWithThePlan(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	script := ".kyro/checks/greeting.sh"
	check := "sh " + script
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{check}})
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "echo 'checks the greeting'\ngrep -q hello greeting.txt\n"}); r.IsError {
		t.Fatalf("written with the plan: %s", r.Content)
	}
	if env.State.Unverified() {
		t.Fatal("a check script is not code to check")
	}
	plan := "# Greeting\n## Checks\n- `" + check + "` — the greeting says hello\n"
	toBuildWith(t, env, plan)
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"}); !r.IsError || !strings.Contains(r.Content, "stays as agreed") ||
		!strings.Contains(r.Content, "write the corrected check as .kyro/checks/greeting-2.sh") || !strings.Contains(r.Content, "never for a comment") {
		t.Fatalf("locked once the plan is approved, with the name to write a correction under: %s", r.Content)
	}
	// The same list again is nothing to approve.
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{check}, "reason": "fix a comment"}); !r.IsError || !strings.Contains(r.Content, "already runs: nothing to approve") {
		t.Fatalf("an unchanged list: %s", r.Content)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "greeting.txt", "content": "hello\n"})
	r := run(t, env, Verify{}, nil)
	if r.IsError || !strings.Contains(r.Content, "PASS  the greeting says hello — sh .kyro/checks/greeting.sh") {
		t.Fatalf("verify shows what the check proves: %s", r.Content)
	}
	// Weakened behind the plan's back, by a shell command.
	os.WriteFile(filepath.Join(env.Root, script), []byte("true\n"), 0o644)
	r = run(t, env, Verify{}, nil)
	if !r.IsError || !strings.Contains(r.Content, ".kyro/checks/greeting.sh changed since the checks were agreed") {
		t.Fatalf("a changed check script fails: %s", r.Content)
	}
}

// toBuildWith advances a workflow from plan to build with plan as its text.
func toBuildWith(t *testing.T, env *Env, plan string) {
	t.Helper()
	advance := map[string]any{"action": "advance", "phase": "build", "result": plan}
	run(t, env, WorkflowTool{}, advance) // reviewed first, by the model itself here
	if r := run(t, env, WorkflowTool{}, advance); r.IsError {
		t.Fatal(r.Content)
	}
}

func TestShortLabel(t *testing.T) {
	if got := shortLabel("the greeting says hello.", 70); got != "the greeting says hello" {
		t.Fatal(got)
	}
	got := shortLabel("end-to-end against the real CLI with a temp NOTES_FILE: prints 5 for two notes while list shows a pin marker", 70)
	if len([]rune(got)) > 71 || !strings.HasSuffix(got, "…") || strings.Contains(got, "  ") {
		t.Fatalf("%q", got)
	}
}
