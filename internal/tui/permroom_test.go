package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A permission box whose preview is cut takes every row the frame gives
// it: the full window draws no header over a box that tall, so no rows are
// kept for one, and the conversation keeps one row, in the cut view and in
// the full view.
func TestPermissionBoxLeavesOneConversationRow(t *testing.T) {
	sized := 0
	for _, w := range []int{60, 80, 100, 160} {
		for h := 18; h <= 45; h++ {
			m := fullModel(t, w, h)
			for i := range 60 {
				m.emit(static(fmt.Sprintf("  conversation line %d", i)))
			}
			askPerm(m, shellReq(longScript(40, 0, "")))
			for _, view := range []string{"cut", "full"} {
				if view == "full" {
					m.Update(boxKey("ctrl+o"))
				}
				lines := strings.Split(m.View(), "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d %s: %d rows", w, h, view, len(lines))
				}
				v := ansi.Strip(strings.Join(lines, "\n"))
				if strings.Contains(v, "… ctrl+o shows the change") {
					break // too short for three rows of the preview: another layout
				}
				if view == "cut" {
					sized++
				}
				if n := strings.Count(v, "conversation line"); n != 1 {
					t.Fatalf("%dx%d %s: %d rows of the conversation, not one:\n%s", w, h, view, n, v)
				}
				if !boxTopShows(v, "Kyro wants to run this command") || !strings.Contains(v, "python3 - <<'PY'") {
					t.Fatalf("%dx%d %s: the box's top and the command's first line show:\n%s", w, h, view, v)
				}
			}
		}
	}
	if sized == 0 {
		t.Fatal("no window drew the box with its preview")
	}
}

// At 80x24 and 100x30 the rows a header would have taken go to the
// preview: two rows more of the command than with them kept.
func TestPermissionBoxGivesHeaderRowsToThePreview(t *testing.T) {
	for _, sz := range [][3]int{{80, 24, 6}, {100, 30, 8}} {
		m := fullModel(t, sz[0], sz[1])
		for i := range 60 {
			m.emit(static(fmt.Sprintf("  conversation line %d", i)))
		}
		askPerm(m, shellReq(longScript(40, 0, "")))
		v := ansi.Strip(m.View())
		if n := strings.Count(v, "print('line "); n != sz[2] {
			t.Fatalf("%dx%d: %d lines of the script between its first and last, not %d:\n%s", sz[0], sz[1], n, sz[2], v)
		}
	}
}
