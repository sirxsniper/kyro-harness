package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// exitShown is an exit code as the conversation's line draws it, without
// its colour.
func exitShown(code string) string {
	return ansi.Strip(colourCounts("exit " + code))
}

// The viewer's first row keeps what the output gave whole (its exit code
// and time): the command takes the room left, and the keys' hint gets
// shorter before that is cut.
func TestOutputViewerHeadKeepsTheResultWhole(t *testing.T) {
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./... -run TestTagCommand -count=1",
		Display: "exit 1 · 2.1s", IsError: true, Output: "exit_code: 1\nstdout:\n--- FAIL: TestTagCommand (0.00s)\nFAIL\n"}
	for _, c := range []struct {
		cols  int
		hint  string
		whole bool // the command shown whole
	}{
		{160, " · 1 of 1 · ← → other outputs · c copy · esc close", true},
		{120, " · 1 of 1 · ← → other outputs · c copy · esc close", true},
		{100, " · 1 of 1 · ← → other outputs · c copy · esc close", false},
		{80, " · 1 of 1 · ← → · c copy · esc", false},
	} {
		m := fullModel(t, c.cols, 30)
		m.onEvent(e)
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		row := strings.Split(m.View(), "\n")[0]
		plain := ansi.Strip(row)
		if !strings.Contains(plain, exitShown("1")+" · 2.1s"+c.hint) {
			t.Errorf("%d columns: the result and the hint are whole: %q", c.cols, plain)
		}
		if n := strings.Count(plain, "…"); n > 1 || c.whole && n > 0 {
			t.Errorf("%d columns: at most the command is cut, once: %q", c.cols, plain)
		}
		if c.whole != strings.Contains(plain, e.Summary) || !strings.HasPrefix(plain, "  Shell go test ./...") {
			t.Errorf("%d columns: the command takes the room left: %q", c.cols, plain)
		}
		if w := lipgloss.Width(row); w > c.cols-1 {
			t.Errorf("%d columns: the row is %d wide", c.cols, w)
		}
	}
}

// With no summary the result follows the tool's name; with no result the
// summary has the room; at the narrowest the result is cut last of all.
func TestOutputViewerHeadAtItsEdges(t *testing.T) {
	read := agent.Event{Tool: "read_file", Summary: "calc.go", Display: "calc.go · 3 lines"}
	if got := ansi.Strip(outputHead(&read, 1, 3, 100)); got != "  Read calc.go · 3 lines · 2 of 3 · ← → other outputs · c copy · esc close" {
		t.Errorf("a result that repeats the summary gives only the rest: %q", got)
	}
	bare := agent.Event{Tool: "verify", Display: "2 checks passed"}
	if got := ansi.Strip(outputHead(&bare, 0, 1, 100)); !strings.HasPrefix(got, "  Checks 2 checks passed · 1 of 1") {
		t.Errorf("no summary: %q", got)
	}
	long := agent.Event{Tool: "run_shell_command", Summary: strings.Repeat("make all ", 20)}
	got := ansi.Strip(outputHead(&long, 0, 1, 100))
	if lipgloss.Width(got) != 100 || strings.Count(got, "…") != 1 || !strings.HasSuffix(got, " · 1 of 1 · ← → other outputs · c copy · esc close") {
		t.Errorf("no result: the summary fills the room: %q", got)
	}
	e := agent.Event{Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1 · 2.1s · stopped by the user after a long wait", IsError: true}
	got = ansi.Strip(outputHead(&e, 0, 1, 60))
	if lipgloss.Width(got) > 60 || strings.Contains(got, "go test") || !strings.HasPrefix(got, "  Shell · "+exitShown("1")+" · 2.1s") || !strings.HasSuffix(got, " · 1 of 1 · ← → · c copy · esc") {
		t.Errorf("at the narrowest the summary goes first, then the result is cut: %q", got)
	}
}

// landsOnOneRow reports whether row, written alone on the top row of a
// terminal cols wide, stays on that row without wrapping.
func landsOnOneRow(row string, cols int) bool {
	vt := newVT(cols, 3)
	vt.Write([]byte(row))
	return vt.wraps == 0 && vt.scrolls == 0 && vt.y == 0
}

// A call's summary and result come from the model and the tool: the row
// draws them safe to draw (a move along the row, a link with no end, tabs
// and C1 controls among them go) and within the window, while the call the
// viewer keeps, for c to copy, stays as it came.
func TestOutputViewerHeadDrawsOutsideTextSafely(t *testing.T) {
	for _, c := range []struct{ sum, disp, want string }{
		{"python3 build.py \x1b[999Gand the rest of the command line", "exit 1 · 0.8s \x1b[999Gtail", "  Shell python3 build.py and the rest of the command line"},
		{"python3 build.py \x1b]8;;http://x and the rest of the command line", "exit 1 · 0.8s", "  Shell python3 build.py "},
		{"make\tall \x1b[2J\u0085now", "exit 2\x0c · 1.0s", "  Shell make    all now"},
	} {
		for _, cols := range []int{203, 80, 50} {
			m := fullModel(t, cols, 24)
			m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: c.sum, Display: c.disp, IsError: true, Output: "exit_code: 1\n"})
			m.View()
			m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
			row := strings.Split(m.View(), "\n")[0]
			if kind, what := strayIn(row); kind != "" {
				t.Errorf("%d columns, %q: the row carries %s %s", cols, c.sum, kind, what)
			}
			if !landsOnOneRow(row, cols) {
				t.Errorf("%d columns, %q: the row does not fit on its row: %q", cols, c.sum, row)
			}
			if plain := ansi.Strip(row); cols == 203 && !strings.HasPrefix(plain, c.want) {
				t.Errorf("%d columns: %q, want it to start %q", cols, plain, c.want)
			}
			if got := m.work.out.list[0].ev; got.Summary != c.sum || got.Display != c.disp {
				t.Errorf("the call kept for copying changed: %q %q", got.Summary, got.Display)
			}
		}
	}
}
