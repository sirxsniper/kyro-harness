package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const blankToken = "[pasted text 1 · 2 lines · 4 B]"

// A paste of only tabs and line ends says nothing: Enter with it alone in
// the box starts no turn and keeps nothing in the history, as for an empty
// box, and the box keeps it.
func TestBlankPasteStartsNoTurn(t *testing.T) {
	m := memoryModel(t)
	m.Update(pasted("\t\n\t\n"))
	if v := m.ta.Value(); v != blankToken {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	if m.running || m.sentInput.Text != "" {
		t.Fatalf("a turn started with %q", m.sentInput.Text)
	}
	if len(m.history) != 0 {
		t.Fatalf("the history keeps %q", m.history)
	}
	if v := m.ta.Value(); v != blankToken {
		t.Fatalf("the box holds %q after Enter", v)
	}
}

// While Kyro works, the same paste is told to no one: no line says Kyro
// reads it, and its inbox stays empty.
func TestBlankPasteIsNotToldWhileKyroWorks(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\t\n\t\n"))
	m.Update(press1(tea.KeyEnter))
	if out := printed(m); strings.Contains(out, "Kyro reads it") || strings.Contains(out, "pasted text") {
		t.Fatalf("shown as told: %q", out)
	}
	if got := m.a.TakeInbox(); got != "" {
		t.Fatalf("Kyro reads %q", got)
	}
	if len(m.told) != 0 || len(m.history) != 0 || len(m.queued) != 0 {
		t.Fatalf("kept: told %q, history %q, queued %q", m.told, m.history, m.queued)
	}
}

// A message the inbox drops, being only spaces and line ends, is not kept
// as told, so nothing stands for it when the inbox is given back.
func TestKeepToldDropsABlankMessage(t *testing.T) {
	m := pasteWorkModel(t)
	m.keepTold("\t\n\t\n", blankToken)
	if len(m.told) != 0 {
		t.Fatalf("kept %q", m.told)
	}
}

// Tab while Kyro works keeps nothing for after the turn when the box holds
// only such a paste, as with typed spaces: the box keeps it, no line says
// it waits, and the turn's end starts no turn.
func TestBlankPasteIsNotQueuedWithTab(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\t\n\t\n"))
	m.Update(press1(tea.KeyTab))
	if len(m.queued) != 0 {
		t.Fatalf("queued %q", m.queued)
	}
	if out := printed(m); strings.Contains(out, "after this turn") || strings.Contains(out, "pasted text") {
		t.Fatalf("shown as kept: %q", out)
	}
	if v := m.ta.Value(); v != blankToken {
		t.Fatalf("the box holds %q after Tab", v)
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if m.running || m.sentInput.Text != "" {
		t.Fatalf("a turn started with %q", m.sentInput.Text)
	}
}

// A paste with text in it is still kept for after the turn with Tab, and
// goes on whole when the turn ends.
func TestPasteIsQueuedWithTab(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\tgo build ./...\n"))
	m.Update(press1(tea.KeyTab))
	if len(m.queued) != 1 || m.ta.Value() != "" {
		t.Fatalf("queued %q, the box holds %q", m.queued, m.ta.Value())
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if want := "\tgo build ./...\n"; !m.running || m.sentInput.Text != want {
		t.Fatalf("went on as %q, want %q", m.sentInput.Text, want)
	}
}
