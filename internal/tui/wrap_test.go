package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A code chip that runs over a line break is closed at the end of the line
// and opened again on the next; a list item's lines hang under its text.
func TestWrapKeepsStylesAndHangs(t *testing.T) {
	chip := "\x1b[38;2;1;2;3;48;2;4;5;6m"
	line := "• run " + chip + " export F=one; NOTES_FILE=$F python3 -m notes.cli add two \x1b[0m then more words here"
	got := wrapHang(line, 30, 2)
	if len(got) < 3 {
		t.Fatalf("lines: %q", got)
	}
	for i, l := range got {
		if w := ansi.StringWidth(l); w > 30 {
			t.Errorf("line %d is %d wide: %q", i, w, l)
		}
		if i > 0 && !strings.HasPrefix(ansi.Strip(l), "  ") {
			t.Errorf("line %d does not hang: %q", i, ansi.Strip(l))
		}
		// Every line leaves no style open behind it.
		if sgrAfter("", l) != "" {
			t.Errorf("line %d leaves a style open: %q", i, l)
		}
	}
	// The second line opens the chip's style again, after its indent.
	if !strings.HasPrefix(got[1], "  "+chip) {
		t.Errorf("the chip is not opened again: %q", got[1])
	}
	// Plain text and a line that fits are unchanged.
	if got := wrapLine("  short line", 40); len(got) != 1 || got[0] != "  short line" {
		t.Fatalf("%q", got)
	}
	if got := wrapLine("aaa bbb ccc ddd", 20+0); strings.Join(got, "|") != "aaa bbb ccc ddd" {
		t.Fatalf("%q", got)
	}
	// renderMarkdown hangs numbered and bulleted items under their text.
	out := ansi.Strip(renderMarkdown("1. "+strings.Repeat("word ", 20)+"\n- "+strings.Repeat("item ", 20), 40, true))
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[1], "     word") {
		t.Errorf("numbered item: %q", lines[1])
	}
	for _, l := range lines[2:] {
		if strings.Contains(l, "•") {
			continue
		}
		if strings.Contains(l, "item") && !strings.HasPrefix(l, "    item") {
			t.Errorf("bulleted item: %q", l)
		}
	}
}
