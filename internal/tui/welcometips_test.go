package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The welcome's tips are whole at any width: a narrow window leaves the
// last ones out, and no tip runs past the frame's right edge.
func TestWelcomeTipsStayWhole(t *testing.T) {
	m := memoryModel(t)
	for w := 40; w <= 120; w++ {
		var tips []string
		for _, row := range strings.Split(ansi.Strip(m.welcome(w, 12)), "\n") {
			if strings.Contains(row, "commands") || strings.Contains(row, "mode") {
				tips = append(tips, row)
			}
		}
		if len(tips) != 2 {
			t.Fatalf("width %d: %d rows of tips", w, len(tips))
		}
		for _, row := range tips {
			if strings.Contains(row, "…") {
				t.Errorf("width %d: a tip is cut: %q", w, row)
			}
			if _, last := edges(row); last > w-2 {
				t.Errorf("width %d: a tip ends at %d: %q", w, last, row)
			}
		}
		if hasNewLine := strings.Contains(tips[0], "ctrl+j new line"); hasNewLine != (w >= 72) {
			t.Errorf("width %d: ctrl+j shown %v: %q", w, hasNewLine, tips[0])
		}
	}
}
