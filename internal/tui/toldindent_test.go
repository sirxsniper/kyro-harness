package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A paste told to Kyro while it works reaches its inbox as pasted, the
// indent of its first line kept: only the blank lines around it and the
// spaces at its end go.
func TestToldPasteKeepsItsFirstIndent(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\n\tdef run():\n\t\treturn 1\n\n"))
	m.Update(press1(tea.KeyEnter))
	if got := m.a.TakeInbox(); got != "\tdef run():\n\t\treturn 1" {
		t.Fatalf("Kyro reads %q", got)
	}
}

// Taken back with alt+up, such a paste comes back as its token, its inbox
// text matching what was kept for it.
func TestToldIndentedPasteTakenBackAsItsToken(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\tmake deploy\n"))
	box := m.ta.Value()
	m.Update(press1(tea.KeyEnter))
	m.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	if v := m.ta.Value(); v != box {
		t.Fatalf("taken back as %q, want %q", v, box)
	}
	typeIn(m, " now")
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "" {
		t.Fatalf("a turn started while Kyro works: %q", m.sentInput.Text)
	}
	if got := m.a.TakeInbox(); got != "\tmake deploy\n now" {
		t.Fatalf("Kyro reads %q", got)
	}
}
