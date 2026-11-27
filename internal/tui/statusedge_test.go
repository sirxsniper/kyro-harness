package tui

import (
	"strings"
	"testing"
)

// Every status line starts with a plain space, so the mode pill starts at
// the frame's left edge with the boxes and the rule.
func TestStatusBarStartsAtTheLeftEdge(t *testing.T) {
	frameTrueColour(t)
	for _, sz := range [][2]int{{80, 24}, {99, 30}, {100, 30}, {160, 45}} {
		m := frameScene(t, sz[0], sz[1], t.TempDir())
		for i, line := range strings.Split(m.statusBar(), "\n") {
			if !strings.HasPrefix(line, " ") {
				t.Errorf("%dx%d: status line %d starts %q", sz[0], sz[1], i+1, line[:min(len(line), 24)])
			}
		}
	}
}
