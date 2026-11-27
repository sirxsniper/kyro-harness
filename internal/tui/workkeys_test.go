package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// workKeysRow is the work view's last row, as drawn.
func workKeysRow(m *model) string {
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	return strings.TrimSpace(rows[len(rows)-1])
}

// The work view's keys fit the window whole: the short wording when the
// long one does not fit, and c and esc kept at every width. enter is
// offered only on the workflow, whose phases it folds.
func TestWorkViewKeysFit(t *testing.T) {
	m := reportedModel(t, longReport(4))
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the tasks, then the agent
	for _, w := range []int{160, 120, 100, 80, 60} {
		m.Update(teaSize(w, 30))
		row := workKeysRow(m)
		if ansi.StringWidth(row) > w-2 || strings.Contains(row, "…") {
			t.Fatalf("%d: cut: %q", w, row)
		}
		if !strings.HasSuffix(row, " · esc back") || !strings.Contains(row, "c copies") {
			t.Fatalf("%d: %q", w, row)
		}
		if strings.Contains(row, "enter") {
			t.Fatalf("%d: enter folds nothing on an agent: %q", w, row)
		}
	}
	m.Update(teaSize(160, 30))
	if row := workKeysRow(m); row != "click, ↑↓ or tab choose · s stops the chosen agent or job · c copies · esc back" {
		t.Fatalf("the long wording where it fits: %q", row)
	}
	m.Update(teaSize(80, 30))
	if row := workKeysRow(m); row != "↑↓ choose · c copies · s stops · esc back" {
		t.Fatalf("the short wording at 80: %q", row)
	}

	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "build", Started: now.Add(-time.Minute),
		PhaseStart: map[string]time.Time{"plan": now.Add(-time.Minute), "build": now.Add(-30 * time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-31 * time.Second)}}
	m.work.sel = 0
	for _, w := range []int{160, 80} {
		m.Update(teaSize(w, 30))
		if items := m.workItems(); items[0].kind != "workflow" {
			t.Fatalf("the first item: %s", items[0].kind)
		}
		if row := workKeysRow(m); !strings.Contains(row, "enter folds") || !strings.HasSuffix(row, " · esc back") || ansi.StringWidth(row) > w-2 {
			t.Fatalf("%d on the workflow: %q", w, row)
		}
	}
}
