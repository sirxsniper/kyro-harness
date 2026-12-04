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

// The Bypass choice is whole at 80 columns, what it does included (on a
// second row under itself where one is too short): in /mode, and in
// /settings → Default mode with any mode in use.
func TestBypassChoiceIsWholeAt80Columns(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(80, 30))
	inner := func(l string) string { return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│")) }
	row := func(want string) {
		t.Helper()
		lines := strings.Split(ansi.Strip(m.viewPicker()), "\n")
		for i, l := range lines {
			if strings.Contains(l, "Bypass") {
				text := inner(l)
				if i+1 < len(lines) && inner(lines[i+1]) != "" {
					text += " " + inner(lines[i+1])
				}
				if text = strings.Join(strings.Fields(text), " "); !strings.Contains(text, want) || strings.Contains(text, "…") {
					t.Errorf("the Bypass row is cut: %q", text)
				}
				for _, r := range lines[i : i+2] {
					if n := cellWidth(r); n > 80 {
						t.Errorf("%d columns: %q", n, r)
					}
				}
				return
			}
		}
		t.Errorf("no Bypass row")
	}
	for _, mode := range []permission.Mode{permission.Ask, permission.Full} {
		m.a.SetMode(mode)
		m.cmdMode("")
		row("runs commands, edits and decisions unasked; tells you what it decided")
	}
	for _, saved := range []string{"ask", "auto", "bypass"} {
		m.o.Settings.Mode = saved
		m.configItem("mode")
		row("this session only; commands and edits run unasked")
	}
}

// The Bypass banner says the exception, the decisions Kyro makes in the
// user's place, and when it still asks.
func TestBypassBannerSaysWhatIsStillAsked(t *testing.T) {
	text := strings.Join(boxText(fullBanner(200), 1), " ")
	for _, want := range []string{
		"Kyro runs commands and changes files without asking, even deleting, pushing or stopping, but asks before changing its own files.",
		"It also makes the decisions it would ask you for (its questions, plan approval, goal criteria, check changes, stopping a workflow) and tells you each in a line; /context lists them. It still asks when your message asks it to.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the banner lacks %q: %s", want, text)
		}
	}
}
