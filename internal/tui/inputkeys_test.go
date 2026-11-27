package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func press1(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t} }

// A message has no line limit: thirty lines made with ctrl+j stay thirty
// lines, each its own, while the box stays ten rows tall.
func TestNoLineLimitInTheInput(t *testing.T) {
	m := memoryModel(t)
	var want []string
	for i := 1; i <= 30; i++ {
		if i > 1 {
			m.Update(press1(tea.KeyCtrlJ))
		}
		line := fmt.Sprintf("line %d", i)
		typeIn(m, line)
		want = append(want, line)
	}
	if got := m.ta.Value(); got != strings.Join(want, "\n") {
		t.Fatalf("30 lines typed, the box holds %d:\n%s", m.ta.LineCount(), got)
	}
	if h := m.ta.Height(); h != inputRows {
		t.Fatalf("the box is %d rows tall, want %d", h, inputRows)
	}
}

// Up inside a long wrapped message moves the cursor; it does not replace
// the message with an earlier one.
func TestUpInAWrappedMessageMovesTheCursor(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(100, 30))
	m.history = []string{"run the tests"}
	text := strings.TrimSpace(strings.Repeat("a fairly long draft ", 15))[:290]
	m.setInput([]rune(text), len([]rune(text)))
	before := m.ta.LineInfo().RowOffset
	if before == 0 {
		t.Fatal("the draft should wrap")
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != text {
		t.Fatalf("Up replaced the draft with %q", m.ta.Value())
	}
	if after := m.ta.LineInfo().RowOffset; after != before-1 {
		t.Fatalf("Up moved the cursor from row %d to row %d", before, after)
	}
	m.Update(press1(tea.KeyDown))
	if m.ta.Value() != text {
		t.Fatalf("Down replaced the draft with %q", m.ta.Value())
	}
}

// Up and Down walk every earlier message, through one of three lines, and
// come back to the message being written.
func TestHistoryWalksThroughAThreeLineEntry(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"first", "a\nb\nc", "third"}
	typeIn(m, "my draft")
	var seen []string
	press := func(k tea.KeyType, n int) {
		for range n {
			m.Update(press1(k))
			if v := m.ta.Value(); len(seen) == 0 || seen[len(seen)-1] != v {
				seen = append(seen, v)
			}
		}
	}
	press(tea.KeyUp, 8)
	if want := []string{"third", "a\nb\nc", "first"}; strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Fatalf("Up gave %q, want %q", seen, want)
	}
	seen = nil
	press(tea.KeyDown, 8)
	if want := []string{"a\nb\nc", "third", "my draft"}; strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Fatalf("Down gave %q, want %q", seen, want)
	}
	if m.ta.Value() != "my draft" || m.cursorOffset() != len("my draft") {
		t.Fatalf("the draft comes back with the cursor at its end: %q at %d", m.ta.Value(), m.cursorOffset())
	}
}

// Ctrl+C clears the box but keeps what was in it: the box says so, and Up
// brings it back before any earlier message.
func TestCtrlCThenUpRestoresTheDraft(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"an older message"}
	typeIn(m, "half written thought")
	m.Update(press1(tea.KeyCtrlC))
	if m.ta.Value() != "" {
		t.Fatalf("Ctrl+C left %q in the box", m.ta.Value())
	}
	if m.ta.Placeholder != "Cleared · ↑ brings it back" {
		t.Fatalf("the box says %q", m.ta.Placeholder)
	}
	if m.running || !m.quitArmed.IsZero() {
		t.Fatal("clearing the box neither stops nor arms quitting")
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "half written thought" {
		t.Fatalf("Up after Ctrl+C gave %q", m.ta.Value())
	}
	if m.ta.Placeholder != placeholder {
		t.Fatalf("the note goes at the next key: %q", m.ta.Placeholder)
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "an older message" {
		t.Fatalf("the next Up walks the history: %q", m.ta.Value())
	}
	m.Update(press1(tea.KeyDown))
	if m.ta.Value() != "half written thought" {
		t.Fatalf("Down comes back to the draft: %q", m.ta.Value())
	}
}

// Once a message is sent, Up walks the history: an old cleared draft does
// not come back.
func TestSentMessageForgetsTheClearedDraft(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "dropped")
	m.Update(press1(tea.KeyCtrlC))
	typeIn(m, "/help")
	m.Update(press1(tea.KeyEnter))
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "/help" {
		t.Fatalf("Up after sending gave %q", m.ta.Value())
	}
}

// Ctrl+C on an earlier message shown from the history clears the box but
// keeps the draft that was put aside for it: Up brings that draft back, and
// the history is walked as before.
func TestCtrlCOnAHistoryEntryKeepsTheDraft(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"an older message"}
	typeIn(m, "my live draft")
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "an older message" {
		t.Fatalf("Up gave %q", m.ta.Value())
	}
	m.Update(press1(tea.KeyCtrlC))
	if m.ta.Value() != "" || m.ta.Placeholder != "Cleared · ↑ brings it back" {
		t.Fatalf("Ctrl+C left %q, the box says %q", m.ta.Value(), m.ta.Placeholder)
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "my live draft" {
		t.Fatalf("Up after Ctrl+C gave %q, want the draft", m.ta.Value())
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "an older message" {
		t.Fatalf("the next Up walks the history: %q", m.ta.Value())
	}
	m.Update(press1(tea.KeyDown))
	if m.ta.Value() != "my live draft" {
		t.Fatalf("Down comes back to the draft: %q", m.ta.Value())
	}
}

// With nothing written before the history was walked, Ctrl+C on an entry
// just clears the box: Up starts again from the newest message.
func TestCtrlCOnAHistoryEntryWithNoDraft(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"first", "second"}
	m.Update(press1(tea.KeyUp))
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "first" {
		t.Fatalf("two Ups gave %q", m.ta.Value())
	}
	m.Update(press1(tea.KeyCtrlC))
	if m.ta.Value() != "" || m.ta.Placeholder != placeholder {
		t.Fatalf("Ctrl+C left %q, the box says %q", m.ta.Value(), m.ta.Placeholder)
	}
	m.Update(press1(tea.KeyUp))
	if m.ta.Value() != "second" {
		t.Fatalf("Up after Ctrl+C gave %q, want the newest message", m.ta.Value())
	}
}
