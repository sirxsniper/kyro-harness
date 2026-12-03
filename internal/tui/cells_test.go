package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The screen's measure is the widest any terminal draws a line: never
// narrower than a terminal that counts character by character or one that
// draws clusters whole, and uneven exactly where they disagree.
func TestCellWidthIsTheWidestTerminal(t *testing.T) {
	for _, c := range []struct {
		s      string
		w      int
		uneven bool
	}{
		{"plain ascii", 11, false},
		{"表表 and 日志", 13, false},
		{"\x1b[31mred\x1b[0m", 3, false},
		{"rocket 🚀", 9, false},
		{"⚠\ufe0f warning", 10, true},        // VS16: two cells, or one where it is ignored
		{"1\ufe0f\u20e3 keycap", 9, true},    // the screen library counts the 1 alone
		{"👨\u200d👩\u200d👧 family", 13, true}, // the parts add up to six, or one picture of two
		{"👍🏽 thumbs", 11, true},              // the letter and its skin tone
		{"🧟\u200d♂\ufe0f zombie", 11, true},  // VS16 after a later character widens it too
		{"🕵\ufe0f\u200d♂\ufe0f", 4, true},    // and after each of them
		{"🇬🇧 flag", 9, true},                 // two letters of two, or one flag of two
		{"กำลัง", 4, true},                   // a spacing vowel takes a cell of its own
		{"tab\there", 7, false},              // a control takes none; the renderer drops it
		{"bad \xff byte", 10, false},         // drawn as U+FFFD
		{"cr\r and \x1b[2J", 7, false},       // what the renderer drops takes none
	} {
		if got := cells(c.s); got != c.w {
			t.Errorf("%+q: %d cells, want %d", c.s, got, c.w)
		}
		if got := tea.Uneven(c.s); got != c.uneven {
			t.Errorf("%+q: uneven %v, want %v", c.s, got, c.uneven)
		}
	}
	for _, s := range driftTexts {
		line := keepText(s)
		for _, compose := range []bool{false, true} {
			term := 0
			for rest := vtValid(ansi.Strip(line)); rest != ""; {
				cl, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
				if cl == "" {
					cl = rest[:1]
				}
				rest = rest[len(cl):]
				term += vtClusterWidth(cl, compose)
			}
			if w := cells(line); w < term {
				t.Errorf("%+q: measured %d, a terminal draws %d (compose %v)", s, w, term, compose)
			}
		}
	}
}

// A line cut to w cells is at most w cells, keeps its colours, and ends
// with the tail when it was cut.
func TestCutCells(t *testing.T) {
	for _, s := range append(driftTexts, "\x1b[1m👨\u200d👩\u200d👧👨\u200d👩\u200d👧👨\u200d👩\u200d👧\x1b[0m end", "1\ufe0f\u20e32\ufe0f\u20e33\ufe0f\u20e34\ufe0f\u20e3") {
		for w := 1; w < cells(s)+2; w++ {
			got := cutTo(s, w, "…")
			if cells(got) > w {
				t.Fatalf("%+q cut to %d is %d cells: %+q", s, w, cells(got), got)
			}
			if cells(s) > w && !strings.HasSuffix(ansi.Strip(got), "…") {
				t.Fatalf("%+q cut to %d has no tail: %+q", s, w, got)
			}
		}
	}
	if got := cutTo("\x1b[1mbold text\x1b[0m", 5, "…"); got != "\x1b[1mbold…\x1b[0m" {
		t.Fatalf("the reset after the cut goes: %q", got)
	}
	if got := lastCells("\x1b[2mone 漢字 two\x1b[0m", 7); cells(got) > 7 || !strings.HasSuffix(ansi.Strip(got), "字 two") {
		t.Fatalf("the end of a line: %q", got)
	}
}

// Text from outside is drawn without what would move the cursor or
// colour what follows, its tabs as spaces and its last carriage return's
// text kept.
func TestDrawable(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                              "plain",
		"a\tb":                               "a    b",
		"\x1b[31mred\x1b[0m":                 "red",
		"page\x0cbreak \x1b[2J\x1b[5Bdown":   "pagebreak down",
		"10%\r50%\r100%":                     "100%",
		"line\r\nnext":                       "line\nnext",
		"bad \xff\xfe":                       "bad \ufffd\ufffd",
		"c1 \u0085 \u009b31m":                "c1  31m",
		"sep\u2028line":                      "sep\nline",
		"keep 🚀 漢字 ⚠\ufe0f":                  "keep 🚀 漢字 ⚠\ufe0f",
		"bell\a nul\x00 del\x7f backspace\b": "bell nul del backspace",
	} {
		if got := drawable(in); got != want {
			t.Errorf("drawable(%+q) = %+q, want %+q", in, got, want)
		}
	}
	if got := drawableLine("one\ntwo\r\nthree"); got != "one two three" {
		t.Errorf("drawableLine: %q", got)
	}
	if got := drawableChunk("a\tb\r\nc\x1b[1A"); got != "a\tb\nc" {
		t.Errorf("drawableChunk: %q", got)
	}
}
