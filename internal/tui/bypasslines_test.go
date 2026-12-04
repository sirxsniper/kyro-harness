package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The Bypass line on the start screen is whole at every width from 40
// columns up, as the tips above it are.
func TestWelcomeBypassLineStaysWhole(t *testing.T) {
	m := memoryModel(t)
	m.a.SetMode(permission.Full)
	for w := 40; w <= 120; w++ {
		var line string
		for _, row := range strings.Split(ansi.Strip(m.welcome(w, 12)), "\n") {
			if strings.Contains(row, "Bypass") {
				line = row
			}
		}
		if strings.TrimSpace(line) != "Bypass: commands and edits run unasked" {
			t.Errorf("width %d: %q", w, line)
		}
	}
}

// The Bypass choice is whole at 80 columns, what it does included: in
// /mode, and in /settings → Default mode with any mode in use.
func TestBypassChoiceIsWholeAt80Columns(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(80, 30))
	row := func(want string) {
		t.Helper()
		for _, l := range strings.Split(ansi.Strip(m.viewPicker()), "\n") {
			if strings.Contains(l, "Bypass") {
				if !strings.Contains(l, want) || strings.Contains(l, "…") {
					t.Errorf("the Bypass row is cut: %q", l)
				}
				return
			}
		}
		t.Errorf("no Bypass row")
	}
	for _, mode := range []permission.Mode{permission.Ask, permission.Full} {
		m.a.SetMode(mode)
		m.cmdMode("")
		row("runs commands and edits unasked; still asks you to decide")
	}
	for _, saved := range []string{"ask", "auto", "bypass"} {
		m.o.Settings.Mode = saved
		m.configItem("mode")
		row("this session only; commands and edits run unasked")
	}
}

// The Bypass banner says the exception and every decision still put to the
// user.
func TestBypassBannerSaysWhatIsStillAsked(t *testing.T) {
	text := strings.Join(boxText(fullBanner(200), 1), " ")
	for _, want := range []string{
		"Kyro runs commands and changes files without asking, even deleting, pushing or stopping, but asks before changing its own files.",
		"It still asks you to decide: its questions, plan approval, goal criteria, check changes, replacing a goal, stopping a workflow and who to commit as.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the banner lacks %q: %s", want, text)
		}
	}
}
