package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func printedText(m *model) []string {
	var out []string
	for _, b := range m.printed {
		out = append(out, strings.TrimRight(ansi.Strip(b(m.width)), " "))
	}
	return out
}

func TestStreamPrintsEachLineOnceInOrder(t *testing.T) {
	m := &model{width: 80}
	// chunks split mid-word and mid-line, with leading and doubled blank lines
	for _, c := range []string{"\n\nHel", "lo wor", "ld!\nSecond", " line\n\n\n", "```go\nx := 1\n```\nThird"} {
		m.streamFeed(c)
	}
	if live := ansi.Strip(m.streamLive()); !strings.Contains(live, "Third") {
		t.Fatalf("unfinished line should be live, got %q", live)
	}
	m.streamFlush()
	got := printedText(m)
	want := []string{"◆ Hello world!", "  Second line", "", "  ▎ x := 1", "  Third"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("printed:\n%q\nwant:\n%q", got, want)
	}
	if m.streamLive() != "" || m.stream.active {
		t.Fatal("stream state should reset after flush")
	}
}

func TestStreamWrapsLongLinesInsideIndent(t *testing.T) {
	m := &model{width: 40}
	m.streamFeed(strings.Repeat("word ", 20) + "\n")
	lines := strings.Split(printedText(m)[0], "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "◆ ") || !strings.HasPrefix(lines[1], "  ") {
		t.Fatalf("wrap: %q", lines)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 40 {
			t.Fatalf("line wider than the window: %q", l)
		}
	}
}
