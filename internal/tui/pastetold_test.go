package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// tellBoth tells Kyro, while it works, a paste and then a typed message
// that holds the paste's text, and returns what the box held for the paste.
func tellBoth(t *testing.T, m *model, paste, typed string) string {
	t.Helper()
	m.Update(pasted(paste))
	box := m.ta.Value()
	m.Update(press1(tea.KeyEnter))
	typeIn(m, typed)
	m.Update(press1(tea.KeyEnter))
	return box
}

// A short told paste matches only its own message: a typed message after it
// that holds the same text goes on as typed, and the paste goes on whole.
func TestToldShortPasteLeavesATypedMessageAsTyped(t *testing.T) {
	m := pasteWorkModel(t)
	if box := tellBoth(t, m, "\t}\n", "close the block with } and run the tests"); box != "[pasted text 1 · 1 line · 3 B]" {
		t.Fatalf("the box held %q", box)
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if want := "\t}\n\n\nclose the block with } and run the tests"; m.sentInput.Text != want {
		t.Fatalf("went on as %q, want %q", m.sentInput.Text, want)
	}
	if len(m.told) != 0 {
		t.Fatalf("what was told is kept after the inbox emptied: %q", m.told)
	}
}

// Taken back with alt+up, the typed message comes back as typed and the
// paste as its token.
func TestToldShortPasteTakenBackAsTyped(t *testing.T) {
	m := pasteWorkModel(t)
	box := tellBoth(t, m, "\tgo test ./...\n", "then run go test ./... again")
	if box != "[pasted text 1 · 1 line · 15 B]" {
		t.Fatalf("the box held %q", box)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	if want := box + "\n\nthen run go test ./... again"; m.ta.Value() != want {
		t.Fatalf("taken back as %q, want %q", m.ta.Value(), want)
	}
}

// A message typed after Kyro read a paste with the same text comes back as
// typed: only what Kyro had not read is matched.
func TestTypedMessageAfterAReadPasteComesBackAsTyped(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("\tgo test ./...\n"))
	m.Update(press1(tea.KeyEnter))
	if got := m.a.TakeInbox(); got != "\tgo test ./..." { // Kyro reads it
		t.Fatalf("Kyro read %q", got)
	}
	typeIn(m, "go test ./...")
	m.Update(press1(tea.KeyEnter))
	m.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	if v := m.ta.Value(); v != "go test ./..." {
		t.Fatalf("taken back as %q", v)
	}
}

// A typed message with a password, told after a paste, is matched as the
// inbox keeps it, its password a name.
func TestToldMessageWithAPasswordMatchesWhole(t *testing.T) {
	m := pasteWorkModel(t)
	tellBoth(t, m, "\tmake deploy\n", "password: Hunter2!x then deploy")
	m.Update(turnDoneMsg{id: m.turnID})
	if want := "\tmake deploy\n\n\npassword: $KYRO_SECRET_1 then deploy"; m.sentInput.Text != want {
		t.Fatalf("went on as %q, want %q", m.sentInput.Text, want)
	}
}

// What the inbox holds is given back as it is when no run of the last
// messages told matches it whole.
func TestToldInBoxGivesBackWhatMatchesNothing(t *testing.T) {
	m := pasteWorkModel(t)
	m.told = []toldMsg{{inbox: "}", box: "[pasted text 1 · 1 line · 3 B]"}}
	if got := m.toldInBox("close the block with } now"); got != "close the block with } now" {
		t.Fatalf("given back as %q", got)
	}
	if m.told != nil {
		t.Fatalf("still kept: %q", m.told)
	}
}
