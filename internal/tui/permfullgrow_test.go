package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// fullAndCutLines opens a permission box for a command of n lines in a
// window of w by h, and counts the lines of the command its cut view and
// its full view show. compact is true for the box too short for three rows
// of the preview.
func fullAndCutLines(t *testing.T, w, h, n int) (cut, full int, compact bool) {
	t.Helper()
	m := fullModel(t, w, h)
	for i := range 60 {
		m.emit(static(fmt.Sprintf("  conversation line %d", i)))
	}
	askPerm(m, shellReq(longScript(n, 0, "")))
	v := ansi.Strip(m.View())
	if strings.Contains(v, "… ctrl+o shows the change") {
		return 0, 0, true
	}
	cut = strings.Count(v, "print('line ")
	m.Update(boxKey("ctrl+o"))
	v = ansi.Strip(m.View())
	from, to, _, ok := shownLines(keysRow(v))
	if !ok {
		t.Fatalf("%dx%d: the full view says which lines show:\n%s", w, h, v)
	}
	return cut, to - from + 1, false
}

// In the box's usual shape each row more of the window is a line more of
// the full view, at every height. Where the box first takes its padding
// and the blank row under the title, at 30 rows, the full view shows fewer
// lines only by as many as the cut view does, so a window of 30 rows or
// more never shows fewer lines than one of 29 but by those rows.
func TestPermissionFullViewGrowsWithTheWindow(t *testing.T) {
	steps := 0
	for _, w := range []int{60, 80, 100, 160} {
		lastCut, lastFull := -1, -1
		for h := 14; h <= 46; h++ {
			cut, full, compact := fullAndCutLines(t, w, h, 100)
			if compact {
				lastCut, lastFull = -1, -1
				continue
			}
			if lastFull >= 0 {
				steps++
				fullStep, cutStep := full-lastFull, cut-lastCut
				switch {
				case h == 30 && fullStep != cutStep:
					t.Fatalf("%dx%d: the full view goes from %d to %d lines and the cut view from %d to %d: both lose the same rows", w, h, lastFull, full, lastCut, cut)
				case h != 30 && fullStep != 1:
					t.Fatalf("%dx%d: the full view goes from %d to %d lines with a row more of the window", w, h, lastFull, full)
				}
			}
			lastCut, lastFull = cut, full
		}
	}
	if steps == 0 {
		t.Fatal("no window drew the box's usual shape")
	}

	// The larger of two common windows shows the more lines.
	_, small, _ := fullAndCutLines(t, 80, 24, 40)
	_, large, _ := fullAndCutLines(t, 100, 30, 40)
	if large <= small {
		t.Fatalf("the full view shows %d lines at 100x30 and %d at 80x24", large, small)
	}
}
