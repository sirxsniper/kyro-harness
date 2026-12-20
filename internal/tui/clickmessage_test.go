package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// cellOf is the screen cell where s starts on the window's row that holds
// it, -1, -1 for none.
func cellOf(m *model, s string) (x, y int) {
	for i, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if j := strings.Index(l, s); j >= 0 {
			return cells(l[:j]), i
		}
	}
	return -1, -1
}

// clickAt presses and lets go of the left button at x, y, then types a
// letter, which shows where the cursor went; clickOn does it where s
// starts.
func clickAt(t *testing.T, m *model, x, y int) {
	t.Helper()
	if x < 0 || y < 0 {
		t.Fatal("not on the screen")
	}
	press(m, x, y)
	release(m, x, y)
	typeIn(m, "X")
}

func clickOn(t *testing.T, m *model, s string) {
	t.Helper()
	x, y := cellOf(m, s)
	clickAt(t, m, x, y)
}

// A click in the message puts the cursor on the character clicked: in a
// one-line message, on either row of a two-line one, at a row's end past
// it, and at its start on the "› ".
func TestClickInTheMessagePutsTheCursorThere(t *testing.T) {
	m := fullModel(t, 100, 30)
	typeIn(m, "fix the tests now")
	clickOn(t, m, "tests now")
	if got := m.ta.Value(); got != "fix the Xtests now" {
		t.Fatalf("one line: %q", got)
	}

	text := "first line here\nsecond line words"
	m.setInput([]rune(text), len([]rune(text)))
	clickOn(t, m, "line here")
	if got := m.ta.Value(); got != "first Xline here\nsecond line words" {
		t.Fatalf("the first of two rows: %q", got)
	}
	clickOn(t, m, "words")
	if got := m.ta.Value(); got != "first Xline here\nsecond line Xwords" {
		t.Fatalf("the second row: %q", got)
	}
	_, y2 := cellOf(m, "second line")
	clickAt(t, m, 60, y2)
	if got := m.ta.Value(); got != "first Xline here\nsecond line XwordsX" {
		t.Fatalf("past the row's end: %q", got)
	}
	clickOn(t, m, "› first")
	if got := m.ta.Value(); got != "Xfirst Xline here\nsecond line XwordsX" {
		t.Fatalf("on the › : %q", got)
	}

	// A message taller than the box shows its end: the row clicked is the
	// one on the screen, wherever the box has scrolled to.
	var rows []string
	for i := 1; i <= 14; i++ {
		rows = append(rows, "row "+string(rune('a'+i-1))+" text")
	}
	text = strings.Join(rows, "\n")
	m.setInput([]rune(text), len([]rune(text)))
	if _, y := cellOf(m, "row a text"); y >= 0 {
		t.Fatal("the box shows the message's end")
	}
	clickOn(t, m, "row f text")
	if got := strings.Split(m.ta.Value(), "\n")[5]; got != "Xrow f text" {
		t.Fatalf("a row of a box that scrolled: %q", got)
	}
}

// A press in the message that drags selects and copies nothing; one in the
// conversation still selects.
func TestDragFromTheMessageSelectsNothing(t *testing.T) {
	got := catchCopy(t)
	m := fullModel(t, 100, 30)
	m.emit(func(int) string { return "  alpha one" })
	typeIn(m, "fix the tests")
	x, y := cellOf(m, "the tests")
	press(m, x, y)
	drag(m, 2, rowOf(m, "alpha one"))
	release(m, 2, rowOf(m, "alpha one"))
	if len(*got) != 0 || m.fv.sel.shown {
		t.Fatalf("a drag from the message selected %q", *got)
	}
	typeIn(m, "X")
	if v := m.ta.Value(); v != "fix Xthe tests" {
		t.Fatalf("the press put the cursor there: %q", v)
	}
	ya := rowOf(m, "alpha one")
	press(m, 2, ya)
	drag(m, 7, ya)
	release(m, 7, ya)
	if len(*got) != 1 || (*got)[0] != "alpha" {
		t.Fatalf("the conversation still selects: %q", *got)
	}
}
