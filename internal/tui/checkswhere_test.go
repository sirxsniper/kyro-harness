package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The try_checks box says the checks run in a fresh copy only when the
// tool really makes one: an empty list of variants, however it is written,
// runs them in the project.
func TestTryChecksBoxSaysWhereTheVariantsRun(t *testing.T) {
	variant := map[string]any{"name": "off by one", "file_path": "calc.py", "old_string": "n + 1", "new_string": "n"}
	for _, c := range []struct {
		name     string
		variants any
		copy     bool
	}{
		{"none", nil, false},
		{"empty list", []any{}, false},
		{"empty text", "", false},
		{"null", "null", false},
		{"spaced list", "[ ]", false},
		{"tight list", "[]", false},
		{"a list", []any{variant}, true},
		{"a list as text", `[{"name": "off by one", "file_path": "calc.py", "old_string": "n + 1", "new_string": "n"}]`, true},
	} {
		m := fullModel(t, 160, 45)
		args := map[string]any{"checks": []any{"rm -f notes/x.py"}}
		if c.variants != nil {
			args["variants"] = c.variants
		}
		askPerm(m, agent.PermissionRequest{Tool: "try_checks", Summary: "1 check given", Args: args,
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -f notes/x.py"}})
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "Kyro wants to run these checks") {
			t.Fatalf("%s: no box:\n%s", c.name, v)
		}
		if got := strings.Contains(v, "Kyro wants to run these checks in a fresh copy of the project"); got != c.copy {
			t.Fatalf("%s: fresh copy %v, want %v:\n%s", c.name, got, c.copy, v)
		}
	}
}
