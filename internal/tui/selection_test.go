package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// catchCopy keeps what is copied instead of putting it on the clipboard.
func catchCopy(t *testing.T) *[]string {
	t.Helper()
	var got []string
	old := copyText
	copyText = func(text string) string { got = append(got, text); return "pbcopy" }
	t.Cleanup(func() { copyText = old })
	return &got
}

// rowOf is the screen row whose text holds s, -1 for none.
func rowOf(m *model, s string) int {
	for i, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(l, s) {
			return i
		}
	}
	return -1
}

func press(m *model, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
}

func drag(m *model, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
}

func release(m *model, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
}

// A drag in the conversation selects from where it started to where it
// is, drawn on the selection band, and letting go copies the text plain:
// no styles, no spaces at the ends of lines, and nothing of the sidebar,
// even when the drag goes over it.
func TestDragSelectsAndCopiesTheConversationOnly(t *testing.T) {
	inColour(t)
	got := catchCopy(t)
	m := fullModel(t, 160, 45)
	if m.sideW() == 0 {
		t.Fatal("no sidebar at 160 columns")
	}
	m.emit(func(int) string { return "  " + sBold.Render("alpha") + " one" })
	m.emit(func(int) string { return "  beta two" })
	m.emit(func(int) string { return "  gamma three" })
	ya, yg := rowOf(m, "alpha one"), rowOf(m, "gamma three")
	if ya < 0 || yg != ya+2 {
		t.Fatalf("rows %d and %d", ya, yg)
	}
	press(m, 2, ya)
	drag(m, 4, ya+1)
	drag(m, 6, yg)
	frame := strings.Split(m.View(), "\n")
	cw := m.contentWidth()
	for _, y := range []int{ya, ya + 1, yg} {
		if !strings.Contains(frame[y], selBandOn()) {
			t.Errorf("row %d is not on the band: %q", y, frame[y])
		}
		// The band ends in the conversation's column.
		last := strings.LastIndex(frame[y], selBandOn())
		end := strings.Index(frame[y][last:], "\x1b[0m")
		if end < 0 || cells(frame[y][:last+end]) > cw {
			t.Errorf("the band of row %d goes past the conversation", y)
		}
	}
	release(m, 6, yg)
	if len(*got) != 1 || (*got)[0] != "alpha one\n  beta two\n  gamma" {
		t.Fatalf("copied %q", *got)
	}
	if !strings.Contains(m.ta.Placeholder, "Copied the selection (3 lines)") {
		t.Errorf("the box says %q", m.ta.Placeholder)
	}

	// Dragged on over the sidebar, the line stops at the conversation's
	// last column.
	*got = nil
	press(m, 4, ya+1)
	drag(m, 150, ya+1)
	release(m, 150, ya+1)
	if len(*got) != 1 || (*got)[0] != "ta two" {
		t.Fatalf("over the sidebar: %q", *got)
	}

	// A drag that starts in the sidebar selects nothing.
	*got = nil
	press(m, cw+5, ya)
	drag(m, cw+12, yg)
	release(m, cw+12, yg)
	if len(*got) != 0 || strings.Contains(m.View(), selBandOn()) {
		t.Fatalf("a drag in the sidebar copied %q", *got)
	}
}

// A click that does not move copies nothing and leaves no selection.
func TestClickCopiesNothing(t *testing.T) {
	got := catchCopy(t)
	m := fullModel(t, 100, 30)
	m.emit(func(int) string { return "  some words" })
	y := rowOf(m, "some words")
	press(m, 3, y)
	release(m, 3, y)
	if len(*got) != 0 {
		t.Fatalf("copied %q", *got)
	}
	if _, _, on := m.selRange(); on {
		t.Fatal("a selection after a click")
	}
}

// A drag held below the conversation scrolls it a line at a time and
// selects on into the lines that come into view; held above it, it
// scrolls back.
func TestDragPastTheEdgeScrolls(t *testing.T) {
	got := catchCopy(t)
	m := fullModel(t, 100, 30)
	for i := 0; i < 200; i++ {
		n := i
		m.emit(func(int) string { return fmt.Sprintf("  row %03d", n) })
	}
	m.View()
	m.scroll(-1000)
	y := rowOf(m, "row 000")
	press(m, 2, y)
	m.Update(tea.MouseMsg{X: 2, Y: 29, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	if m.fv.sel.edge != 1 || !m.fv.sel.ticking {
		t.Fatalf("held below: edge %d, ticking %v (row %d, middle %d+%d, %+v)", m.fv.sel.edge, m.fv.sel.ticking, y, m.fv.midTop, m.fv.shown, m.fv.sel)
	}
	shown := m.fv.shown
	for i := 0; i < 5; i++ {
		m.Update(selEdgeMsg{})
		m.View()
	}
	if m.fv.top != 5 {
		t.Fatalf("five ticks scroll five lines: top %d", m.fv.top)
	}
	release(m, 2, 29)
	if m.Update(selEdgeMsg{}); m.fv.top != 5 { // a tick on its way ends quietly
		t.Fatal("the view scrolled after the drag ended")
	}
	lines := strings.Split((*got)[0], "\n")
	if len(lines) != shown+5 || lines[0] != "row 000" || lines[len(lines)-1] != fmt.Sprintf("  row %03d", shown+4) {
		t.Fatalf("copied %d lines: %q … %q", len(lines), lines[0], lines[len(lines)-1])
	}

	// Above the conversation (on the header) it scrolls back.
	y = rowOf(m, "row 010")
	press(m, 2, y)
	drag(m, 2, 0)
	for i := 0; i < 3; i++ {
		m.Update(selEdgeMsg{})
	}
	if m.fv.top != 2 {
		t.Fatalf("held above: top %d", m.fv.top)
	}
	release(m, 2, 0)
}

// The scrollbar takes a click, which moves the view there, and a drag of
// its thumb.
func TestScrollbarClickAndDrag(t *testing.T) {
	m := fullModel(t, 100, 30)
	for i := 0; i < 300; i++ {
		n := i
		m.emit(func(int) string { return fmt.Sprintf("  row %03d", n) })
	}
	m.View()
	fv := &m.fv
	if fv.thumb == 0 || fv.barX != 99 {
		t.Fatalf("thumb %d at column %d", fv.thumb, fv.barX)
	}
	top, bottom := fv.midTop, fv.midTop+fv.shown-1
	press(m, fv.barX, top)
	release(m, fv.barX, top)
	if fv.top != 0 || fv.follow {
		t.Fatalf("a click at the top: top %d", fv.top)
	}
	m.View()
	// The thumb is at the top now: dragged to the bottom, the view follows
	// the end again.
	press(m, fv.barX, top)
	drag(m, fv.barX, (top+bottom)/2)
	mid := fv.top
	if mid < 100 || mid > 200 {
		t.Fatalf("dragged half way: top %d", mid)
	}
	drag(m, fv.barX, bottom+3)
	release(m, fv.barX, bottom+3)
	m.View()
	if !fv.follow {
		t.Fatalf("dragged to the bottom: top %d, not following", fv.top)
	}
}

// The wheel scrolls three lines; with Alt held, fifteen.
func TestAltWheelScrollsFiveTimesAsFar(t *testing.T) {
	m := fullModel(t, 100, 30)
	for i := 0; i < 200; i++ {
		m.emit(func(int) string { return "  a row" })
	}
	m.View()
	end := m.fv.top
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	if m.fv.top != end-3 {
		t.Fatalf("the wheel: %d from %d", m.fv.top, end)
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Alt: true})
	if m.fv.top != end-18 {
		t.Fatalf("alt and the wheel: %d from %d", m.fv.top, end)
	}
}

// The Windows console reports every move of the pointer, with no button
// held too, and a release with the button it was; a drag reads the same
// from those reports.
func TestDragFromConsoleMouseRecords(t *testing.T) {
	got := catchCopy(t)
	m := fullModel(t, 100, 30)
	m.emit(func(int) string { return "  first line here" })
	y := rowOf(m, "first line")
	// Moves with no button held select nothing.
	m.Update(tea.MouseMsg{X: 1, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone, Type: tea.MouseMotion})
	m.Update(tea.MouseMsg{X: 2, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Type: tea.MouseLeft})
	m.Update(tea.MouseMsg{X: 5, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, Type: tea.MouseMotion})
	m.Update(tea.MouseMsg{X: 7, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, Type: tea.MouseMotion})
	m.Update(tea.MouseMsg{X: 7, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, Type: tea.MouseRelease})
	m.Update(tea.MouseMsg{X: 9, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone, Type: tea.MouseMotion})
	if len(*got) != 1 || (*got)[0] != "first" {
		t.Fatalf("copied %q", *got)
	}
}

// A new rendering of the conversation (another width) drops the selection.
func TestSelectionGoesWithANewRendering(t *testing.T) {
	catchCopy(t)
	m := fullModel(t, 100, 30)
	m.emit(func(int) string { return "  words to select" })
	y := rowOf(m, "words to select")
	press(m, 2, y)
	drag(m, 8, y)
	if _, _, on := m.selRange(); !on {
		t.Fatal("no selection")
	}
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m.View()
	if _, _, on := m.selRange(); on {
		t.Fatal("the selection outlived the rendering it was made in")
	}
}

// selected keeps the line's text and width and turns its own styles on
// again after the band.
func TestSelectedKeepsTheLine(t *testing.T) {
	inColour(t)
	line := "ab" + sBold.Render("cdef") + "gh"
	out := selected(line, 3, 5)
	if ansi.Strip(out) != ansi.Strip(line) || cells(out) != cells(line) {
		t.Fatalf("%q", out)
	}
	i := strings.Index(out, selBandOn())
	j := strings.LastIndex(out, "\x1b[0m"+sgrOf(sBold))
	if i < 0 || j < i {
		t.Fatalf("band or the bold after it missing: %q", out)
	}
	if got := plainCells(line, 3, 5); got != "de" {
		t.Fatalf("plainCells %q", got)
	}
	if got := plainCells("a界b", 1, 3); got != "界" {
		t.Fatalf("a wide character: %q", got)
	}
}
