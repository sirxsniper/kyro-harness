package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// gcbTrueColour draws styles in true colour for the test, so their colours can
// be told apart in a view.
func gcbTrueColour(t *testing.T) {
	t.Helper()
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
}

// keyRow is a view's last row.
func keyRow(m *model) string {
	lines := strings.Split(m.View(), "\n")
	return lines[len(lines)-1]
}

// The note after c is drawn as done only when the copy was made: a
// refusal, what c is for and a copy the terminal may not take are
// information, as /copy shows them.
func TestCopyNotesAreDoneOnlyWhenCopied(t *testing.T) {
	gcbTrueColour(t)
	how := "terminal"
	old := copyText
	copyText = func(string) string { return how }
	defer func() { copyText = old }()

	m := reportedModel(t, longReport(10))
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	press := func() string {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
		return keyRow(m)
	}
	row := press() // on the task list
	if note := "c copies an agent's report or a job's output: choose one in the list."; !strings.Contains(row, sDim.Render(note)) || strings.Contains(row, sOK.Render(note)) {
		t.Fatalf("what c is for is information: %q", row)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the agent
	row = press()
	if plain := strings.TrimSpace(ansi.Strip(row)); !strings.HasPrefix(plain, "Sent the report") || !strings.Contains(row, sDim.Render(plain)) || strings.Contains(row, sOK.Render(plain)) {
		t.Fatalf("a copy sent to the terminal is information: %q", row)
	}
	how = "pbcopy"
	row = press()
	if plain := strings.TrimSpace(ansi.Strip(row)); !strings.HasPrefix(plain, "Copied the report") || !strings.Contains(row, sOK.Render(plain)) {
		t.Fatalf("a copy made is done: %q", row)
	}

	// The output viewer draws its notes the same way.
	f := fullModel(t, 120, 40)
	f.onEvent(failingGoTest())
	f.View()
	f.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	how = "pbcopy"
	f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	made, _ := copiedNote("the output", rawOutput(f.work.out.list[f.work.out.at].ev), how)
	if row := keyRow(f); !strings.HasPrefix(made, "Copied the output (") || !strings.Contains(row, sOK.Render(made)) {
		t.Fatalf("a copy made is done: %q", row)
	}
	how = "terminal"
	f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	sent, _ := copiedNote("the output", rawOutput(f.work.out.list[f.work.out.at].ev), how)
	if row := keyRow(f); !strings.Contains(row, sDim.Render(sent)) || strings.Contains(row, sOK.Render(sent)) {
		t.Fatalf("a copy sent to the terminal is information: %q", row)
	}
	f.work.out.list[f.work.out.at].ev.Output = ""
	f.work.out.rowsAt = -1
	f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if row := keyRow(f); !strings.Contains(row, sDim.Render("Nothing to copy: this tool printed nothing.")) {
		t.Fatalf("nothing to copy is information: %q", row)
	}
}
