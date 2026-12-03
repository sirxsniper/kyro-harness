package tea

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// altRenderer is a renderer of a window w by h on the alternate screen.
func altRenderer(w, h int) (*standardRenderer, *bytes.Buffer) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: w, Height: h})
	r.enterAltScreen()
	return r, &out
}

// Lines are cut to the window by the widest measure, so one that some
// terminals draw wider never wraps; a line terminals draw unevenly has its
// row cleared first.
func TestLinesCutByTheWidestMeasure(t *testing.T) {
	r, out := altRenderer(10, 2)
	out.Reset()
	family := "👨\u200d👩\u200d👧" // six cells where the parts are counted, two where not
	draw(r, "ab "+family+" cdef\nok")
	s := out.String()
	if !strings.Contains(s, "\x1b[2Kab "+family+" \r\n") {
		t.Fatalf("the line is not cut to ten cells counted part by part: %q", s)
	}
	if CellWidth("ab "+family+" ") != 10 || !Uneven(family) || Uneven("ok 漢字") {
		t.Fatal("the measure")
	}
}

// When the frame is shorter than the last one, what is left below it is
// erased from the row under it: the last line, filling its row, keeps its
// last cell. A frame as tall as the window has nothing below it to erase.
func TestLeftOverRowsErasedUnderTheFrame(t *testing.T) {
	r, out := altRenderer(10, 4)
	draw(r, "1\n2\n3\n4")
	out.Reset()
	draw(r, "a\n0123456789")
	s := out.String()
	if !strings.HasSuffix(s, "0123456789\x1b[3;1H\x1b[J\x1b[2;H") {
		t.Fatalf("the rows below the frame: %q", s)
	}

	r, out = altRenderer(10, 4)
	draw(r, "1\n2\n3\n4\n5\n6")
	r.handleMessages(WindowSizeMsg{Width: 10, Height: 2})
	out.Reset()
	draw(r, "a\n0123456789")
	if s := out.String(); strings.Contains(s, "\x1b[J") || !strings.Contains(s, "0123456789") {
		t.Fatalf("a frame as tall as the window erased below it: %q", s)
	}
}

// A view with PaintAll is drawn in full, every row, after the terminal is
// set back; without it only rows that changed are written.
func TestPaintAllDrawsEveryRow(t *testing.T) {
	r, out := altRenderer(20, 3)
	draw(r, "one\ntwo\nthree")
	out.Reset()
	draw(r, "one\ntwo\nthree")
	if out.Len() != 0 {
		t.Fatalf("an unchanged frame wrote %q", out.String())
	}
	draw(r, PaintAll+"one\ntwo\nthree")
	s := out.String()
	if !strings.HasPrefix(s, paintReset) || !strings.Contains(s, "one") || !strings.Contains(s, "three") || strings.Contains(s, "paint-all") {
		t.Fatalf("a frame drawn in full: %q", s)
	}
	// A view between two frames keeps the mark for the next one.
	out.Reset()
	r.write(PaintAll + "one\ntwo\nthree")
	r.write("one\ntwo\nthree")
	r.flush()
	if !strings.Contains(out.String(), "two") {
		t.Fatalf("the mark was lost between frames: %q", out.String())
	}
}

// With synchronised output every frame comes whole, and a sequence for the
// terminal itself is written between frames.
func TestSyncOutputAndRaw(t *testing.T) {
	r, out := altRenderer(20, 2)
	r.syncOutput = true
	out.Reset()
	draw(r, "a\nb")
	if s := out.String(); !strings.HasPrefix(s, syncBegin) || !strings.HasSuffix(s, syncEnd) {
		t.Fatalf("not in synchronised output: %q", s)
	}
	out.Reset()
	r.handleMessages(rawMsg("\a"))
	if out.String() != "\a" {
		t.Fatalf("raw: %q", out.String())
	}
}

// Nothing in a line that moves the cursor off its row or back along it,
// erases what it drew or prints what was not measured reaches the
// terminal; colours, marks, a move to the column the line has reached and
// an erase to the row's end do.
func TestScreenLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                             "plain",
		"\x1b[1mbold\x1b[0m":                "\x1b[1mbold\x1b[0m",
		"tab\tff\x0cbs\b":                   "tabffbs",
		"\x1b[2J\x1b[5Bx\x1bDy\x1b]0;t\a":   "xy",
		"col\x1b[4G\x1b[K":                  "col\x1b[4G\x1b[K",
		"col\x1b[0K\x1b[1Kx\x1b[2K":         "col\x1b[0Kx",
		"col\x1b[12Gfar":                    "colfar",
		"back\x1b[1Gx\x1b[Gy":               "backxy",
		"back\x1b[3Gx":                      "backx",
		"two\x1b[1;2Gx\x1b[999999999999G":   "twox",
		"\x1b]8;;https://x\alink\x1b]8;;\a": "\x1b]8;;https://x\alink\x1b]8;;\a",
		"\x1b]8;;u\x1b\\st\x1b]8;;\x1b\\":   "\x1b]8;;u\x1b\\st\x1b]8;;\x1b\\",
		"\x1b]8;;u\u009cc1\x1b]8;;\u009c":   "\x1b]8;;u\x1b\\c1\x1b]8;;\x1b\\",
		"open\x1b]8;;https://x and more":    "open",
		"\x1b]133;A no end":                 "",
		"\x1b]133;A\amark":                  "\x1b]133;A\amark",
		"bad\xff":                           "bad\ufffd",
		"c1\u0085\u009b":                    "c1",
		"sep\u2028x":                        "sep x",
	} {
		if got := screenLine(in); got != want {
			t.Errorf("screenLine(%q) = %q, want %q", in, got, want)
		}
		if CellWidth(in) != CellWidth(screenLine(in)) {
			t.Errorf("%q changes width when cleaned", in)
		}
	}
}

// A column move is kept only to the column the line has reached by the
// measure: Kyro's own, after a line some terminals draw shorter, lands
// where it was measured to; one from text further on or back over what
// the row holds goes.
func TestScreenLineColumnMoves(t *testing.T) {
	family := "👨\u200d👩\u200d👧" // six cells by the measure, two in some terminals
	line := "ab " + family + "\x1b[10Gx"
	if got := screenLine(line); got != line {
		t.Errorf("a move to the measured column went: %q", got)
	}
	for _, col := range []string{"11", "9", "1", ""} {
		if got := screenLine("ab " + family + "\x1b[" + col + "Gx"); strings.Contains(got, "\x1b[") {
			t.Errorf("a move to column %q, not the measured 10, stayed: %q", col, got)
		}
	}
}

// A mark with no end in a frame takes nothing after it: the rows below and
// the end of synchronised output still reach the terminal, and nothing of
// the mark does.
func TestUnendedMarkDropped(t *testing.T) {
	r, out := altRenderer(30, 3)
	r.syncOutput = true
	out.Reset()
	draw(r, "one \x1b]8;;https://example.com and the rest\ntwo\nthree \x1b[999Gfar")
	s := out.String()
	if strings.Contains(s, "\x1b]8") || strings.Contains(s, "\x1b[999G") {
		t.Fatalf("a mark with no end or a far move reached the terminal: %q", s)
	}
	if !strings.Contains(s, "two") || !strings.Contains(s, "three far") || !strings.HasSuffix(s, syncEnd) {
		t.Fatalf("the frame after the mark: %q", s)
	}
}

// A mark ended by the 8-bit string terminator written as a character
// (U+009C) reaches the terminal ended by ESC \: a terminal that ends a
// string only with BEL or ESC \ would take the rest of the frame into it.
// What follows the mark is drawn, and nothing of U+009C reaches the
// terminal.
func TestMarkEndedByC1StringTerminator(t *testing.T) {
	r, out := altRenderer(30, 3)
	out.Reset()
	draw(r, "see \x1b]8;;mailto:a@b\u009cdocs\x1b]8;;\u009c here\n╭ input ╮\nstatus")
	s := out.String()
	if strings.Contains(s, "\u009c") {
		t.Fatalf("U+009C reached the terminal: %q", s)
	}
	if !strings.Contains(s, "see \x1b]8;;mailto:a@b\x1b\\docs\x1b]8;;\x1b\\ here") || !strings.Contains(s, "╭ input ╮") || !strings.Contains(s, "status") {
		t.Fatalf("the frame after the mark: %q", s)
	}
}

// printRenderer is a renderer of a window w by h on the normal screen,
// with a view drawn.
func printRenderer(w, h int, view string) (*standardRenderer, *bytes.Buffer) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: w, Height: h})
	draw(r, view)
	return r, &out
}

// Lines printed above the view on the normal screen go over the rows the
// view took, from the view's first row: those rows are erased before them,
// so a printed line the terminal draws shorter than it was measured to, or
// one that wraps, leaves nothing of the view beside it or under it. The
// whole view is written again after the printed lines.
func TestPrintedLinesEraseTheViewFirst(t *testing.T) {
	r, out := printRenderer(20, 10, "╭──────────────────╮\n│ input            │\n╰──────────────────╯")
	out.Reset()
	flags := "› 🇬🇧 🇯🇵 🇺🇸 ok"
	flags += strings.Repeat(" ", 20-CellWidth(flags))
	draw(r, "╭──────────────────╮\n│ input            │\n╰──────────────────╯", flags)
	s := out.String()
	up := "\x1b[2A"
	at := strings.Index(s, up+"\r\x1b[J"+flags)
	if at < 0 {
		t.Fatalf("the view's rows are not erased before the printed line: %q", s)
	}
	if !strings.Contains(s[at:], "│ input            │") || !strings.Contains(s[at:], "╰──────────────────╯") {
		t.Fatalf("the view is not written again after the printed line: %q", s)
	}

	// With no view drawn yet there is nothing to erase.
	var first bytes.Buffer
	r = newRenderer(&first, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: 20, Height: 10})
	draw(r, "view", "printed")
	if strings.Contains(first.String(), "\x1b[J") {
		t.Fatalf("the first frame erased the window: %q", first.String())
	}
}

// busyFrame is a frame of the full window at w by h as Kyro draws it while
// it works: box borders, text with colours and emoji, plain text, and a
// sidebar's rows.
func busyFrame(w, h int) string {
	rows := make([]string, h)
	for i := range rows {
		switch i % 4 {
		case 0:
			rows[i] = "╭" + strings.Repeat("─", w-2) + "╮"
		case 1:
			rows[i] = "│ The loop now keeps the \x1b[1mscore\x1b[0m and the waves → next step ✅ 🚀 漢字 ⚠️ 👍🏽 " + strings.Repeat("·", 40)
		case 2:
			rows[i] = strings.Repeat("plain text ", w/11)
		default:
			rows[i] = "  ● builder · Build step  Shell python3 -m unittest -q  ━━━━━━━━━━━━━━━━━━━━━━  336.4k"
		}
	}
	return strings.Join(rows, "\n")
}

// Drawing a frame in full reads each line once: measuring a line is most
// of what drawing it costs, so the renderer measures it one time for its
// width and whether terminals draw it unevenly, and again only when it
// cuts it. Two frames alike but for what their lines hold, one in box
// drawing characters and one in ASCII, which costs next to nothing to
// measure, differ in what drawing them costs by about one measure of their
// lines, where they differed by three.
func TestFrameDrawnInFullReadsEachLineOnce(t *testing.T) {
	best := func(f func()) time.Duration {
		b := time.Hour
		for range 15 {
			start := time.Now()
			for range 10 {
				f()
			}
			b = min(b, time.Since(start))
		}
		return b
	}
	frame := func(cell string) string {
		return strings.TrimSuffix(strings.Repeat(strings.Repeat(cell, 200)+"\n", 52), "\n")
	}
	drawn := func(frame string) time.Duration {
		r, out := altRenderer(203, 52)
		return best(func() {
			r.repaint()
			draw(r, frame)
			out.Reset()
		})
	}
	measured := func(frame string) time.Duration {
		lines := strings.Split(frame, "\n")
		return best(func() {
			for _, l := range lines {
				CellRange(l)
			}
		})
	}
	costly, cheap := frame("─"), frame("-")
	passes := float64(drawn(costly)-drawn(cheap)) / float64(measured(costly)-measured(cheap))
	if passes > 2 {
		t.Fatalf("drawing a frame in full measures each line %.1f times", passes)
	}
}

// The cost of a frame at the owner's 203x52 drawn in full, as after a
// scroll or a repaint, and of one where a single row changed.
func BenchmarkFrameDrawn(b *testing.B) {
	frame := busyFrame(203, 52)
	b.Run("in full", func(b *testing.B) {
		r, out := altRenderer(203, 52)
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r.repaint()
			draw(r, frame)
			out.Reset()
		}
	})
	b.Run("one row changed", func(b *testing.B) {
		r, out := altRenderer(203, 52)
		other := strings.Replace(frame, "336.4k", "336.5k", 1)
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if i%2 == 0 {
				draw(r, frame)
			} else {
				draw(r, other)
			}
			out.Reset()
		}
	})
}
