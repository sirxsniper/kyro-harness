package tui

import (
	"fmt"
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
	if live := ansi.Strip(m.streamLive(m.width)); !strings.Contains(live, "Third") {
		t.Fatalf("unfinished line should be live, got %q", live)
	}
	m.streamFlush()
	got := printedText(m)
	want := []string{"◆ Hello world!", "  Second line", "", "  ▎ go", "  ▎ x := 1", "", "  Third"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("printed:\n%q\nwant:\n%q", got, want)
	}
	if m.streamLive(m.width) != "" || m.stream.active {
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

// Prints must come out in emit order even when their commands run out of order.
func TestPrintsKeepOrderWhenCommandsRunLate(t *testing.T) {
	m := &model{width: 80}
	c1 := m.emit(static("first"))
	c2 := m.emit(static("second"))
	c3 := m.emit(static("third"))
	// run the commands in reverse order, as background commands may
	got3, got2, got1 := c3(), c2(), c1()
	if got3 == nil || got2 != nil || got1 != nil {
		t.Fatalf("the first command to run should print everything: %v %v %v", got3, got2, got1)
	}
	if s := fmt.Sprint(got3); !strings.Contains(s, "first\nsecond\nthird") {
		t.Fatalf("wrong order: %q", s)
	}
}
