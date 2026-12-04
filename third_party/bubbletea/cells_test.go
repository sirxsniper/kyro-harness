package tea

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// lastCellsByPass is the end of a line cut one character at a time,
// measuring the whole line again after each: what LastCells must give.
func lastCellsByPass(s string, w int) string {
	for CellWidth(s) > w && s != "" {
		var state byte
		cut := false
		var b strings.Builder
		for rest := s; rest != ""; {
			seq, _, n, st := ansi.DecodeSequence(rest, state, nil)
			state = st
			if n <= 0 {
				break
			}
			rest = rest[n:]
			if !cut && CellWidth(seq) > 0 {
				cut = true
				continue
			}
			b.WriteString(seq)
		}
		if !cut {
			break
		}
		s = b.String()
	}
	return s
}

// Each narrow character followed by VS16 is two cells on a terminal that
// counts character by character, a later character of a joined emoji as
// much as the first, so a line holding one is never measured short.
func TestCellWidthVS16(t *testing.T) {
	for _, c := range []struct {
		s string
		w int
	}{
		{"\u26a0\ufe0f", 2},                           // warning sign
		{"\u26a0\ufe0f\ufe0f", 2},                     // a second VS16 adds nothing
		{"1\ufe0f\u20e3", 2},                          // keycap
		{"\U0001f937\u200d\u2642\ufe0f", 4},           // person shrugging, man
		{"\U0001f575\ufe0f\u200d\u2642\ufe0f", 4},     // detective, man
		{"\U0001f441\ufe0f\u200d\U0001f5e8\ufe0f", 4}, // eye in speech bubble
		{"\U0001f9df\u200d\u2642\ufe0f", 4},           // zombie, man
		{"\U0001f9d4\u200d\u2642\ufe0f", 4},           // man with a beard
		{"\U0001f468\u200d\u2695\ufe0f", 4},           // man health worker
		{"\U0001f3f3\ufe0f\u200d\U0001f308", 4},       // rainbow flag
		{"\U0001f468\u200d\U0001f469\u200d\U0001f467", 6},
		{"zombie \U0001f9df\u200d\u2642\ufe0f\U0001f9df\u200d\u2642\ufe0f", 15},
	} {
		if got := CellWidth(c.s); got != c.w {
			t.Errorf("%+q: %d cells, want %d", c.s, got, c.w)
		}
		if got := CutCells(c.s+" end", c.w, ""); got != c.s {
			t.Errorf("%+q cut to %d cells: %+q", c.s, c.w, got)
		}
	}
	if !Uneven("\U0001f9df\u200d\u2642\ufe0f") {
		t.Error("a joined emoji is drawn at different widths")
	}
}

// A cut line keeps the styles after the cut but not a move to a column,
// which would send the cursor past where the line ends.
func TestCutCellsDropsColumnMovesAfterTheCut(t *testing.T) {
	line := "\x1b[1mabcdef\x1b[0m\x1b[8G\x1b[2m│\x1b[0m"
	if got := CutCells(line, 4, "…"); got != "\x1b[1mabc…\x1b[0m\x1b[2m\x1b[0m" {
		t.Fatalf("cut to 4: %q", got)
	}
	if got := CutCells("ab\x1b[3Gcdef", 3, ""); got != "ab\x1b[3Gc" {
		t.Fatalf("a move before the cut stays: %q", got)
	}
}

var lastCellsTexts = []string{
	"plain ascii words",
	"\x1b[2mone 漢字 two\x1b[0m",
	"\x1b[1m👨\u200d👩\u200d👧 family\x1b[0m and \x1b[31m⚠\ufe0f warning\x1b[0m",
	"1\ufe0f\u20e32\ufe0f\u20e3 keycaps 🇬🇧🇫🇷 flags 👍🏽 tone",
	"กำลัง ทำงาน é e\u0301 combining",
	"tab\there cr\r bell\a \x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ end",
	"bad \xff\xfe bytes 漢",
	"\x1b[38;2;234;89;27m" + strings.Repeat("abcdé 漢字 ", 6) + "\x1b[0m",
	"",
}

// The end of a line is the most of it that fits in w cells, cut between
// characters, with every escape sequence of the part that goes kept so
// its styles still apply.
func TestLastCells(t *testing.T) {
	for _, s := range lastCellsTexts {
		for w := -1; w <= CellWidth(s)+1; w++ {
			got := LastCells(s, w)
			if want := lastCellsByPass(validText(s), w); got != want {
				t.Fatalf("%+q to %d cells: %+q, want %+q", s, w, got, want)
			}
			if CellWidth(got) > max(w, 0) {
				t.Fatalf("%+q to %d cells is %d: %+q", s, w, CellWidth(got), got)
			}
		}
	}
	if got := LastCells("\x1b[1mbold text\x1b[0m", 4); got != "\x1b[1mtext\x1b[0m" {
		t.Fatalf("the bold of the part that goes is kept: %q", got)
	}
	if got := LastCells("abc漢字", 3); got != "字" {
		t.Fatalf("a wide character that does not fit goes whole: %q", got)
	}
	if got := LastCells("ascii only", 4); got != "only" {
		t.Fatalf("plain text: %q", got)
	}
}

// Cutting a long line costs no more than reading it twice: a
// 20,000-character line is cut in a few milliseconds and a couple of
// allocations, where measuring it again after each character took seconds.
func TestLastCellsLongLine(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 60000; i++ {
		b.WriteString("abcdé 漢字 ⚠\ufe0f 🚀 ")
		if i%7 == 0 {
			b.WriteString("\x1b[2mdim\x1b[0m ")
		}
	}
	s := b.String()
	if n := len([]rune(ansi.Strip(s))); n < 20000 {
		t.Fatalf("the line is %d characters", n)
	}
	got := LastCells(s, 40)
	if CellWidth(got) > 40 || CellWidth(got) < 38 || !strings.HasSuffix(got, "🚀 ") {
		t.Fatalf("the end of the line: %q", ansi.Strip(got))
	}
	best := time.Hour
	for range 3 {
		start := time.Now()
		LastCells(s, 40)
		best = min(best, time.Since(start))
	}
	if best > 50*time.Millisecond {
		t.Fatalf("cutting a 20,000-character line took %v", best)
	}
	if n := testing.AllocsPerRun(5, func() { LastCells(s, 40) }); n > 4 {
		t.Fatalf("cutting a long line made %v allocations", n)
	}
}

// A prepended concatenation mark joins whatever follows it into its cluster;
// nothing else at the end of a line does, and an escape sequence after the
// mark ends the cluster. Read for rows on every frame, it allocates nothing.
func TestJoinsNext(t *testing.T) {
	for _, s := range []string{"Total ؀", "؅", "ayah ۝", "܏", "࢐", "࣢", "\U000110bd"} {
		if !JoinsNext(s) {
			t.Errorf("JoinsNext(%q) = false", s)
		}
		if lo, hi := CellRange(s + " "); lo == hi {
			t.Errorf("%q with a space after it measures %d..%d, not unevenly", s, lo, hi)
		}
	}
	for _, s := range []string{"", "plain", "é", "‍", "\U0001f1ec", "ᄀ", "؀\x1b[0m", "؀x", "\xff", "\u009c"} {
		if JoinsNext(s) {
			t.Errorf("JoinsNext(%q) = true", s)
		}
	}
	if n := testing.AllocsPerRun(100, func() { JoinsNext("Total ؀") }); n > 0 {
		t.Errorf("JoinsNext made %v allocations", n)
	}
}
