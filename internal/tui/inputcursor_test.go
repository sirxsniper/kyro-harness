package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// longMessage is a first line one short of the box's width, so one more
// character wraps it, and then 1,500 short lines.
func longMessage(width int) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("x", width-1))
	for i := 1; i <= 1500; i++ {
		fmt.Fprintf(&b, "\nline %d", i)
	}
	return b.String()
}

// Typing at the start of a long message goes in at the start, also when it
// makes the box seat the text again with well over a thousand rows below
// the cursor.
func TestTypingAtTheStartOfALongMessage(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(100, 30))
	text := longMessage(m.ta.Width())
	m.setInput([]rune(text), len([]rune(text)))
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	if m.ta.Line() != 0 || m.cursorOffset() != 0 {
		t.Fatalf("ctrl+home: line %d, offset %d", m.ta.Line(), m.cursorOffset())
	}
	rows := m.fitRows
	typeIn(m, "y")
	if m.fitRows != rows+1 {
		t.Fatalf("the first line should wrap: %d rows, then %d", rows, m.fitRows)
	}
	if m.ta.Line() != 0 || m.cursorOffset() != 1 {
		t.Fatalf("after one key: line %d, offset %d", m.ta.Line(), m.cursorOffset())
	}
	typeIn(m, "Z")
	if v := m.ta.Value(); v != "yZ"+text {
		i := strings.Index(v, "Z")
		t.Fatalf("Z went in at byte %d of %d, not 1", i, len(v))
	}
}

// The text is seated with the cursor where it is asked for, however far
// from the end that is.
func TestSetInputPutsTheCursorAnywhere(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(100, 30))
	text := longMessage(m.ta.Width())
	rs := []rune(text)
	for _, cur := range []int{0, 5, strings.Index(text, "line 3\n") + 2, len(rs) - 3, len(rs)} {
		m.setInput(rs, cur)
		if got := m.cursorOffset(); got != cur {
			t.Errorf("asked for offset %d, the cursor is at %d (line %d)", cur, got, m.ta.Line())
		}
	}
}
