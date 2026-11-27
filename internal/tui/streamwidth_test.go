package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The line being written and an open thought wrap at the width they are
// drawn at, not the terminal's, so nothing is cut at the conversation's
// edge beside the sidebar.
func TestLiveTextWrapsAtItsWidth(t *testing.T) {
	m := fullModel(t, 160, 45)
	words := strings.Repeat("streamed words without a newline ", 9)
	m.stream.buf.WriteString(words)
	cw := m.contentWidth()
	if cw >= 160 {
		t.Fatalf("no sidebar: %d", cw)
	}
	live := m.streamLive(cw)
	for _, r := range strings.Split(live, "\n") {
		if ansi.StringWidth(r) > cw {
			t.Fatalf("a live row is %d wide at %d: %q", ansi.StringWidth(r), cw, ansi.Strip(r))
		}
	}
	if got := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(live), "◆", "")), " "); got != strings.TrimSpace(words) {
		t.Fatalf("words lost: %q", got)
	}
	m.reason.open = true
	m.reason.text.WriteString(strings.Repeat("a long thought that keeps going ", 10))
	for _, r := range strings.Split(m.reasonLive(cw), "\n") {
		if ansi.StringWidth(r) > cw {
			t.Fatalf("a thought row is %d wide at %d", ansi.StringWidth(r), cw)
		}
	}
}

// A paragraph is measured for the space after it at the width it is drawn
// at: beside the sidebar it runs over two rows though the terminal is wide
// enough for one.
func TestParagraphMeasuredAtTheColumn(t *testing.T) {
	m := fullModel(t, 130, 40)
	cw := m.contentWidth()
	n := cw + 2 // one row at the terminal's width, two beside the sidebar
	if n > min(m.width-3, 110) {
		t.Fatalf("column %d leaves no room for the check", cw)
	}
	line := strings.Repeat("w", n-n/5*5) + strings.Repeat(" word", n/5)
	m.streamFeed(line + "\n")
	if !m.stream.prevTall {
		t.Fatalf("measured at the terminal's width (column %d, line %d)", cw, len(line))
	}
	c := &model{width: 130}
	c.streamFeed(line + "\n")
	if c.stream.prevTall {
		t.Fatal("the classic screen measures at the terminal's width")
	}
}
