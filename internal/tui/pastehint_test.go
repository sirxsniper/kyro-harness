package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const tellHint = "enter: at its next step · tab: after this turn"

// While Kyro works, the status line offers Enter and Tab only when the box
// holds something they would send: a paste of only tabs and line ends is
// not, as typed spaces are not, so the line says instead that what Kyro has
// not read can be taken back.
func TestBlankPasteOffersNoTellHint(t *testing.T) {
	m := pasteWorkModel(t)
	typeIn(m, "and keep it short")
	m.Update(press1(tea.KeyTab))
	if len(m.queued) != 1 {
		t.Fatalf("queued %q", m.queued)
	}
	m.Update(pasted("\t\n\t\n"))
	m.Update(press1(tea.KeyTab))
	if v := m.ta.Value(); v != "[pasted text 1 · 2 lines · 4 B]" || len(m.queued) != 1 {
		t.Fatalf("the box holds %q, queued %q", v, m.queued)
	}
	bar := ansi.Strip(m.statusBar())
	if strings.Contains(bar, "tab: after this turn") || strings.Contains(bar, "enter: at its next step") {
		t.Fatalf("the status line offers what neither key does:\n%s", bar)
	}
	if !strings.Contains(bar, "alt+↑ takes back what it has not read") {
		t.Fatalf("the status line:\n%s", bar)
	}
	// Words typed after the paste make it a message again.
	typeIn(m, "and the tests")
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, tellHint) {
		t.Fatalf("the status line:\n%s", bar)
	}
}

// With nothing waiting, the same paste leaves the status line's usual hint,
// as an empty box does; a paste with words in it is offered to Kyro.
func TestBlankPasteKeepsTheUsualHint(t *testing.T) {
	m := pasteWorkModel(t)
	empty := ansi.Strip(m.statusBar())
	m.Update(pasted("\t\n\t\n"))
	bar := ansi.Strip(m.statusBar())
	if strings.Contains(bar, tellHint) || !strings.Contains(bar, "shift+tab mode · / commands") || bar != empty {
		t.Fatalf("the status line:\n%s\nwith an empty box:\n%s", bar, empty)
	}
	m.clearInput()
	m.Update(pasted("\tgo build ./...\n"))
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, tellHint) {
		t.Fatalf("the status line:\n%s", bar)
	}
}

// saysSomething gives what writing the pastes out and trimming would give.
func TestSaysSomething(t *testing.T) {
	pastes := map[int]string{1: "\t\n\t\n", 2: "\tgo build\n", 3: ""}
	for _, c := range []struct {
		text string
		want bool
	}{
		{"", false},
		{"  \n\t", false},
		{"hello", true},
		{pasteToken(1, pastes[1]), false},
		{" " + pasteToken(1, pastes[1]) + "\n" + pasteToken(1, pastes[1]), false},
		{pasteToken(1, pastes[1]) + " x", true},
		{pasteToken(2, pastes[2]), true},
		{"[pasted text 3 · 1 line · 0 B]", false},
		{"[pasted text 9 · 1 line · 4 B]", true}, // no such paste: the token is text
	} {
		if got := saysSomething(c.text, pastes); got != c.want {
			t.Errorf("saysSomething(%q) = %v, want %v", c.text, got, c.want)
		}
		if want := strings.TrimSpace(expandPastes(c.text, pastes)) != ""; c.want != want {
			t.Errorf("%q: the case disagrees with writing the pastes out", c.text)
		}
	}
}
