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
		if c.whole != strings.Contains(plain, e.Summary) || !strings.HasPrefix(plain, " Shell go test ./...") {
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
	if got := ansi.Strip(outputHead(&read, 1, 3, 100)); got != " Read calc.go · 3 lines · 2 of 3 · ← → other outputs · c copy · esc close" {
		t.Errorf("a result that repeats the summary gives only the rest: %q", got)
	}
	bare := agent.Event{Tool: "verify", Display: "2 checks passed"}
	if got := ansi.Strip(outputHead(&bare, 0, 1, 100)); !strings.HasPrefix(got, " Checks 2 checks passed · 1 of 1") {
		t.Errorf("no summary: %q", got)
	}
	long := agent.Event{Tool: "run_shell_command", Summary: strings.Repeat("make all ", 20)}
	got := ansi.Strip(outputHead(&long, 0, 1, 100))
	if lipgloss.Width(got) != 100 || strings.Count(got, "…") != 1 || !strings.HasSuffix(got, " · 1 of 1 · ← → other outputs · c copy · esc close") {
		t.Errorf("no result: the summary fills the room: %q", got)
	}
	e := agent.Event{Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1 · 2.1s · stopped by the user after a long wait", IsError: true}
	got = ansi.Strip(outputHead(&e, 0, 1, 60))
	if lipgloss.Width(got) > 60 || strings.Contains(got, "go test") || !strings.HasPrefix(got, " Shell · "+exitShown("1")+" · 2.1s") || !strings.HasSuffix(got, " · 1 of 1 · ← → · c copy · esc") {
		t.Errorf("at the narrowest the summary goes first, then the result is cut: %q", got)
	}
}
