package tea

import (
	"bytes"
	"strings"
	"testing"
)

// fillRenderer is a renderer of a window w by h in FillWindow mode.
func fillRenderer(w, h int) (*standardRenderer, *bytes.Buffer) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: w, Height: h})
	r.handleMessages(fillWindowMsg{})
	return r, &out
}

func draw(r *standardRenderer, view string, printed ...string) {
	if len(printed) > 0 {
		r.handleMessages(printLineMessage{messageBody: strings.Join(printed, "\n")})
	}
	r.write(view)
	r.flush()
}

func TestFillWindowKeepsTheViewOnTheBottomRow(t *testing.T) {
	r, out := fillRenderer(40, 10)
	if !strings.Contains(out.String(), "\x1b[10;1H"+strings.Repeat("\n", 10)+"\x1b[H") {
		t.Fatalf("the window's contents go to the scrollback first: %q", out.String())
	}
	check := func(when string, top, lines int) {
		t.Helper()
		if r.top != top || r.linesRendered != lines {
			t.Fatalf("%s: top %d, lines %d; want top %d, lines %d", when, r.top, r.linesRendered, top, lines)
		}
	}

	draw(r, "input\nstatus")
	check("start", 0, 10) // eight blank lines, then the view

	draw(r, "input\nstatus", "logo 1", "logo 2", "logo 3")
	check("printed lines take blank rows", 3, 7)

	draw(r, "live\ninput\nstatus")
	check("a taller view takes blank rows", 3, 7)

	long := strings.Repeat("x", 100) // three rows of a 40-column window
	draw(r, "input\nstatus", long)
	check("a wrapped line counts every row", 6, 4)

	draw(r, "input\nstatus", "a", "b", "c", "d", "e", "f")
	check("the window is full and scrolls", 8, 2)

	draw(r, "1\n2\n3\n4\n5")
	check("a view taller than the room left scrolls", 5, 5)

	draw(r, "input\nstatus")
	check("a shorter view keeps the bottom row", 5, 5)
}

func TestFillPointPlacesTheBlankLines(t *testing.T) {
	r, out := fillRenderer(40, 8)
	draw(r, "logo")
	out.Reset()
	draw(r, "live 1\nlive 2\n"+FillPoint+"\ninput\nstatus", "you asked")
	want := []string{"live 1", "live 2", "", "", "", "input", "status"}
	if strings.Join(r.lastRenderedLines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", r.lastRenderedLines, want)
	}
	if strings.Contains(out.String(), FillPoint) {
		t.Fatal("the fill point is never drawn")
	}
	draw(r, FillPoint+"\ninput\nstatus", "live 1", "live 2")
	want = []string{"", "", "", "input", "status"} // rows 4 to 8; the live lines are rows 2 and 3
	if r.top != 3 || strings.Join(r.lastRenderedLines, "|") != strings.Join(want, "|") {
		t.Fatalf("printed where the live lines were: top %d, lines %q", r.top, r.lastRenderedLines)
	}
}

func TestFillWindowAfterClearAndResize(t *testing.T) {
	r, _ := fillRenderer(40, 10)
	draw(r, "input\nstatus", "a", "b", "c", "d")
	r.clearScreen()
	if r.top != 0 || !r.topKnown {
		t.Fatalf("a cleared screen starts on the top row: top %d", r.top)
	}
	draw(r, "input\nstatus", "a")
	if r.top != 1 || r.linesRendered != 9 {
		t.Fatalf("after the clear: top %d, lines %d", r.top, r.linesRendered)
	}
	r.handleMessages(WindowSizeMsg{Width: 40, Height: 20})
	draw(r, "input\nstatus")
	if r.top != 11 || r.linesRendered != 9 {
		t.Fatalf("a taller window keeps the bottom row: top %d, lines %d", r.top, r.linesRendered)
	}
}

func TestNoFillWithoutFillWindow(t *testing.T) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: 40, Height: 10})
	draw(r, FillPoint+"\ninput\nstatus", "a")
	if r.linesRendered != 2 || strings.Contains(out.String(), FillPoint) {
		t.Fatalf("without FillWindow the view is its own height, fill point unseen: %d", r.linesRendered)
	}
}
