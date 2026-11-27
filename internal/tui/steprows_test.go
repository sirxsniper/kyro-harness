package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// stepRowsOf is the sidebar's rows under the current step.
func stepRowsOf(t *testing.T, m *model) []string {
	t.Helper()
	side := strings.Split(ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 44), "\n")), "\n")
	for i, l := range side {
		if strings.Contains(l, "Build") {
			return side[i+1 : i+3]
		}
	}
	t.Fatalf("no Build step:\n%s", strings.Join(side, "\n"))
	return nil
}

// The step agent's rows in the sidebar: its role, tokens and time, then
// what it is on, each cut once at most (t70 at 300 s).
func TestSidebarStepAgentRows(t *testing.T) {
	m := buildScene(t, 160, 45)
	rows := stepRowsOf(t, m)
	if r := strings.TrimSpace(rows[0]); !strings.HasPrefix(r, "builder · 336k tokens · ") {
		t.Errorf("the agent's row: %q", r)
	}
	if r := strings.TrimSpace(rows[1]); !strings.HasPrefix(r, "Shell python3 -m unittest") {
		t.Errorf("what it is on: %q", r)
	}
	if n := strings.Count(strings.Join(rows, "\n"), "…"); n > 1 {
		t.Errorf("cut %d times:\n%s", n, strings.Join(rows, "\n"))
	}
	for _, r := range rows {
		if !strings.HasPrefix(r, "   ") || ansi.StringWidth(r) > m.sideW() {
			t.Errorf("row %q", r)
		}
	}

	// A question for the builder: its row says so.
	m.perm = &permState{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -f notes.db", Sub: "builder"}, shown: time.Now()}
	if r := strings.TrimSpace(stepRowsOf(t, m)[1]); r != "waiting for your permission" {
		t.Errorf("waiting: %q", r)
	}
	// One for another agent does not.
	m.perm.req.Sub = "reviewer"
	if r := strings.TrimSpace(stepRowsOf(t, m)[1]); strings.Contains(r, "waiting") {
		t.Errorf("a question for another agent: %q", r)
	}
}

// With no agent in the step, one row says what the main agent does.
func TestSidebarStepMainAgentRow(t *testing.T) {
	m := buildScene(t, 160, 45)
	m.fr.runs = func() []agent.Run { return nil }
	m.activeTool = &agent.Event{Tool: "verify", Summary: "python3 -m unittest -q"}
	rows := m.stepNowLines(m.a.State().Workflow, "build", 41)
	if len(rows) != 1 || !strings.Contains(ansi.Strip(rows[0]), "python3 -m unittest -q") {
		t.Fatalf("rows: %q", rows)
	}
	m.running, m.activeTool = false, nil
	if rows := m.stepNowLines(m.a.State().Workflow, "build", 41); len(rows) != 0 {
		t.Fatalf("nothing to say, no row: %q", rows)
	}
}

// Times read one way everywhere.
func TestSpanIsTook(t *testing.T) {
	for _, d := range []time.Duration{400 * time.Millisecond, 41 * time.Second, 178 * time.Second, 3840 * time.Second} {
		if span(d) != tools.Took(d) {
			t.Errorf("span(%s) = %q, Took %q", d, span(d), tools.Took(d))
		}
	}
}
