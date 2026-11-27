package tui

import (
	"strings"
	"testing"
)

// With colours on, a model with no reasoning set leaves no dot at the end
// of the one-line header.
func TestOneLineHeaderEndsWithoutADot(t *testing.T) {
	frameTrueColour(t)
	for _, sz := range [][2]int{{60, 24}, {70, 24}, {80, 24}, {120, 16}, {200, 16}} {
		row := headerRows(t, sz[0], sz[1], "code/notes")[0]
		if strings.HasSuffix(strings.TrimRight(row, " "), "·") {
			t.Errorf("%dx%d: %q", sz[0], sz[1], row)
		}
		if i := strings.Index(row, "CPU"); i > 0 && strings.HasSuffix(strings.TrimRight(row[:i], " "), "·") {
			t.Errorf("%dx%d: a dot before the machine: %q", sz[0], sz[1], row)
		}
	}
}
