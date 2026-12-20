package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// boxAt is the message with a | where the cursor is.
func boxAt(m *model) string {
	rs := []rune(m.ta.Value())
	c := m.cursorOffset()
	return string(rs[:c]) + "|" + string(rs[c:])
}

// The arrows move the cursor in the message, and what is typed goes in
// there, through everything a key passes on its way.
func TestPromptArrowsMoveTheCursor(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "fix the buton")
	sendKeys(m, keyOf(tea.KeyLeft), keyOf(tea.KeyLeft))
	typeIn(m, "t")
	if got := boxAt(m); got != "fix the butt|on" {
		t.Fatalf("left: %s", got)
	}
	sendKeys(m, keyOf(tea.KeyRight), keyOf(tea.KeyRight), keyOf(tea.KeyRight))
	typeIn(m, "s")
	if got := boxAt(m); got != "fix the buttons|" {
		t.Fatalf("right, and past the end: %s", got)
	}
	sendKeys(m, keyOf(tea.KeyHome), keyOf(tea.KeyDelete), keyOf(tea.KeyDelete), keyOf(tea.KeyDelete))
	typeIn(m, "Check")
	if got := boxAt(m); got != "Check| the buttons" {
		t.Fatalf("home and delete: %s", got)
	}
	sendKeys(m, keyOf(tea.KeyCtrlA))
	if c := m.cursorOffset(); c != 0 {
		t.Fatalf("ctrl+a: %d", c)
	}
	sendKeys(m, keyOf(tea.KeyCtrlE))
	if got := boxAt(m); got != "Check the buttons|" {
		t.Fatalf("ctrl+e: %s", got)
	}
}

// A word at a time, as text fields on Windows and macOS move: ctrl or alt
// with an arrow, alt+b and alt+f. A word stops at punctuation, so a link
// in the message moves part by part.
func TestPromptWordMoves(t *testing.T) {
	const text = "open http://192.168.1.20:8080/v1 now"
	back := []string{
		"open http://192.168.1.20:8080/v1 |now",
		"open http://192.168.1.20:8080/|v1 now",
		"open http://192.168.1.20:|8080/v1 now",
		"open http://192.168.1.|20:8080/v1 now",
	}
	fwd := []string{"open| http://192.168.1.20:8080/v1 now", "open http|://192.168.1.20:8080/v1 now", "open http://192|.168.1.20:8080/v1 now"}
	for _, keys := range [][2]tea.KeyMsg{
		{keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlRight)},
		{altOf(tea.KeyLeft), altOf(tea.KeyRight)},
		{altRune('b'), altRune('f')},
	} {
		m := memoryModel(t)
		typeIn(m, text)
		for i, want := range back {
			m.Update(keys[0])
			if got := boxAt(m); got != want {
				t.Fatalf("%s %d: %s, want %s", keys[0], i+1, got, want)
			}
		}
		m.Update(keyOf(tea.KeyHome))
		for i, want := range fwd {
			m.Update(keys[1])
			if got := boxAt(m); got != want {
				t.Fatalf("%s %d: %s, want %s", keys[1], i+1, got, want)
			}
		}
		if m.ta.Value() != text {
			t.Fatalf("moving changed the message: %q", m.ta.Value())
		}
	}
}

// Word moves go from line to line; Home and End stay on the line, and
// ctrl+home and ctrl+end go to the message's ends.
func TestPromptMovesAcrossLines(t *testing.T) {
	m := memoryModel(t)
	text := "first line\n\nsecond one"
	m.setInput([]rune(text), len([]rune(text)))
	steps := []struct {
		key  tea.KeyMsg
		want string
		line int
	}{
		{keyOf(tea.KeyCtrlLeft), "first line\n\nsecond |one", 2},
		{keyOf(tea.KeyCtrlLeft), "first line\n\n|second one", 2},
		{keyOf(tea.KeyCtrlLeft), "first |line\n\nsecond one", 0},
		{keyOf(tea.KeyCtrlRight), "first line|\n\nsecond one", 0},
		{keyOf(tea.KeyCtrlRight), "first line\n\nsecond| one", 2},
		{keyOf(tea.KeyHome), "first line\n\n|second one", 2},
		{keyOf(tea.KeyEnd), "first line\n\nsecond one|", 2},
		{keyOf(tea.KeyCtrlHome), "|first line\n\nsecond one", 0},
		{keyOf(tea.KeyCtrlEnd), "first line\n\nsecond one|", 2},
	}
	for i, s := range steps {
		m.Update(s.key)
		if got := boxAt(m); got != s.want || m.ta.Line() != s.line {
			t.Fatalf("step %d, %s: %q on line %d, want %q on line %d", i+1, s.key, got, m.ta.Line(), s.want, s.line)
		}
	}
}

// In a message taller than the box, a word move that leaves the rows on
// show scrolls the box to the cursor, as the arrows do.
func TestPromptWordMoveKeepsTheCursorInView(t *testing.T) {
	m := memoryModel(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	text := strings.Join(lines, "\n")
	m.setInput([]rune(text), len([]rune(text)))
	m.Update(keyOf(tea.KeyCtrlHome))
	if !strings.Contains(m.ta.View(), "line 1") {
		t.Fatalf("the top shows:\n%s", m.ta.View())
	}
	// Two words a line: forty moves end after "20", on the twentieth line.
	for i := 0; i < 40; i++ {
		m.Update(keyOf(tea.KeyCtrlRight))
	}
	rows := strings.Split(m.ta.View(), "\n")
	if got := boxAt(m); m.ta.Line() != 19 || !strings.Contains(got, "\nline 20|\n") {
		t.Fatalf("after 40 words: line %d, %q", m.ta.Line(), got[max(len(got)-40, 0):])
	}
	if strings.TrimSpace(rows[0]) != "line 11" || strings.TrimSpace(rows[len(rows)-1]) != "line 20" {
		t.Fatalf("the box shows:\n%s", m.ta.View())
	}
	// And back up, a word at a time, to the top.
	for i := 0; i < 40; i++ {
		m.Update(keyOf(tea.KeyCtrlLeft))
	}
	rows = strings.Split(m.ta.View(), "\n")
	if m.cursorOffset() != 0 || strings.TrimSpace(rows[0]) != "line 1" {
		t.Fatalf("back at offset %d; the box shows:\n%s", m.cursorOffset(), m.ta.View())
	}
}

// A key the user bound to an action does that action, not a word move.
func TestPromptWordKeyBoundByTheUser(t *testing.T) {
	m := memoryModel(t)
	m.keys = keyMap{"ctrl+left": "ctrl+l"}
	typeIn(m, "keep it here")
	m.Update(keyOf(tea.KeyCtrlLeft))
	if got := boxAt(m); got != "keep it here|" {
		t.Fatalf("the bound key moved the cursor: %s", got)
	}
	m.Update(altOf(tea.KeyLeft))
	if got := boxAt(m); got != "keep it |here" {
		t.Fatalf("alt+left still moves a word: %s", got)
	}
}
