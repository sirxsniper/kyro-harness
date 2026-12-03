package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// An agent's report starts flush under its heading, as its task does, and
// keeps to the pane.
func TestWorkViewReportLinesUpWithTheTask(t *testing.T) {
	m := reportedModel(t, "Tags are parsed in notes/cli.py, in parse_tags, which splits on commas and drops the empty words before it sorts them.\n\n- notes/store.py keeps them sorted\n\nLast line of the report.")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the tasks, then the agent
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {80, 24}} {
		m.Update(teaSize(sz[0], sz[1]))
		rows := strings.Split(ansi.Strip(m.View()), "\n")
		// lead is how many spaces the pane's row starts with, after the
		// list beside it.
		lead := func(r string) int {
			_, pane, _ := strings.Cut(r, "│")
			return len(pane) - len(strings.TrimLeft(pane, " "))
		}
		col := func(heading string) (int, string) {
			for i, r := range rows {
				if strings.HasSuffix(strings.TrimRight(r, " │┃"), heading) && i+1 < len(rows) {
					if lead(r) != 1 {
						t.Fatalf("%dx%d: the heading: %q", sz[0], sz[1], r)
					}
					return lead(rows[i+1]), rows[i+1]
				}
			}
			t.Fatalf("%dx%d: no %s:\n%s", sz[0], sz[1], heading, strings.Join(rows, "\n"))
			return 0, ""
		}
		task, tr := col("ITS TASK")
		report, rr := col("ITS REPORT")
		if task != report || !strings.Contains(rr, "Tags are parsed") {
			t.Fatalf("%dx%d: the task at %d, the report at %d:\n%s\n%s", sz[0], sz[1], task, report, tr, rr)
		}
	}
}
