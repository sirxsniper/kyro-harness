package permission

import (
	"slices"
	"testing"
)

func TestCheckListIsWhatTheCheckerJudges(t *testing.T) {
	checks := []any{"python3 -m unittest -q", "", `rm -f "$NOTES_FILE"`}
	want := []string{"python3 -m unittest -q", `rm -f "$NOTES_FILE"`}
	for _, c := range []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"workflow", map[string]any{"action": "start", "goal": "tags", "plan_file": ".kyro/plans/tags.md", "checks": checks}, want},
		{"workflow", map[string]any{"action": "start", "goal": "tags", "checks": checks}, nil},
		{"workflow", map[string]any{"action": "checks", "checks": checks}, want},
		{"workflow", map[string]any{"action": "advance", "checks": checks}, nil},
		{"verify", map[string]any{"checks": checks}, want},
		{"verify", map[string]any{}, nil},
		{"try_checks", map[string]any{"where": "head", "checks": checks}, want},
		{"try_checks", map[string]any{"checks": `["go test ./..."]`}, []string{"go test ./..."}},
		{"run_shell_command", map[string]any{"command": "ls"}, nil},
	} {
		if got := CheckList(c.tool, c.args); !slices.Equal(got, c.want) {
			t.Errorf("%s %v: got %q, want %q", c.tool, c.args["action"], got, c.want)
		}
	}
}
