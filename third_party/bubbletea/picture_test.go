package tea

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPictureLineReadsBack(t *testing.T) {
	seq := "\x1b]1337;File=inline=1:AAAA\x07"
	line := PictureLine(seq, 5)
	if strings.ContainsAny(line[1:len(line)-1], "\x07\x1b\n") {
		t.Fatalf("the mark ends only at its end: %q", line)
	}
	got, rows, ok := pictureLine(line)
	if !ok || got != seq || rows != 5 {
		t.Fatalf("read back %q, %d, %v", got, rows, ok)
	}
	if n, ok := PictureRows(line); !ok || n != 5 {
		t.Fatalf("rows %d, %v", n, ok)
	}
	for _, l := range []string{"", "text", picturePrefix + "x;AAAA\x07", picturePrefix + "3;AAAA", "\x1b]8;;x\x07"} {
		if _, _, ok := pictureLine(l); ok {
			t.Errorf("%q is not a picture", l)
		}
	}
	if lineRows(line, 40, 24) != 5 || lineRows(PictureLine(seq, 0), 40, 24) != 0 || lineRows("text", 40, 24) != 1 {
		t.Error("a picture takes its own rows, a line one")
	}
	if lineRows(line, 40, 4) != 3 || lineRows(line, 40, 0) != 5 {
		t.Error("a picture keeps fewer rows than the window has")
	}
}

// On the normal screen a picture printed above the view gets rows of its
// own before it is drawn, is drawn from the first of them with the cursor
// saved, and leaves the cursor under them, as a printed line would.
func TestPrintedPictureDrawsIntoRowsOfItsOwn(t *testing.T) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: 40, Height: 10})
	seq := "\x1bPq#1~~\x1b\\"
	draw(r, "input", "before", PictureLine(seq, 3), "after")
	s := out.String()
	want := strings.Repeat(ansi.EraseLineRight+"\r\n", 3) + ansi.CursorUp(3) + ansi.SaveCursor + seq + ansi.RestoreCursor + ansi.CursorDown(3)
	i := strings.Index(s, want)
	if i < 0 {
		t.Fatalf("the picture is drawn into three rows kept for it: %q", s)
	}
	if b, a := strings.Index(s, "before"), strings.Index(s, "after"); b < 0 || a < 0 || b > i || a < i {
		t.Fatalf("the picture goes between the lines around it: %q", s)
	}
	if strings.Contains(s, "8889") {
		t.Fatalf("the mark itself never reaches the terminal: %q", s)
	}
	// A picture with more rows than the window has keeps all but one: the
	// first is still on the screen when the cursor goes back up to it.
	out.Reset()
	draw(r, "input", "before", PictureLine(seq, 30), "after")
	want = strings.Repeat(ansi.EraseLineRight+"\r\n", 9) + ansi.CursorUp(9) + ansi.SaveCursor + seq + ansi.RestoreCursor + ansi.CursorDown(9)
	if s := out.String(); !strings.Contains(s, want) || strings.Count(s, "\r\n") > 12 {
		t.Fatalf("a window of 10 rows keeps 9 rows for the picture: %q", s)
	}

	// A sequence that draws nothing is written where it goes, and the
	// cursor stays.
	out.Reset()
	draw(r, "input", PictureLine("\x1b_Gi=1;AAAA\x1b\\", 0), "cells")
	if s := out.String(); !strings.Contains(s, "\x1b_Gi=1;AAAA\x1b\\cells") {
		t.Fatalf("written as it is, ahead of the next line: %q", s)
	}
}

// A frame can carry a picture to send: it is written ahead of a frame on
// the alternate screen, once, and never before that screen is up.
func TestFramePictureWaitsForTheAlternateScreen(t *testing.T) {
	var out bytes.Buffer
	r := newRenderer(&out, false, 60).(*standardRenderer)
	r.handleMessages(WindowSizeMsg{Width: 40, Height: 5})
	up := "\x1b_Ga=T,i=7;AAAA\x1b\\"
	r.write("row one\nrow two" + PictureLine(up, 0))
	r.flush()
	if strings.Contains(out.String(), up) {
		t.Fatal("not on the normal screen")
	}
	if strings.Contains(out.String(), "8889") {
		t.Fatalf("the mark is not drawn: %q", out.String())
	}
	r.enterAltScreen()
	out.Reset()
	r.write("row one\nrow two")
	r.flush()
	s := out.String()
	if i, j := strings.Index(s, up), strings.Index(s, "row one"); i < 0 || j < i {
		t.Fatalf("sent ahead of the first frame on the alternate screen: %q", s)
	}
	out.Reset()
	r.write("row one\nrow 2")
	r.flush()
	if strings.Contains(out.String(), up) {
		t.Fatal("sent once")
	}
	// The same frame again draws nothing, but what it carries still goes.
	r.write("row one\nrow 2" + PictureLine(up, 0))
	out.Reset()
	r.flush()
	if s := out.String(); s != up {
		t.Fatalf("an unchanged frame writes only what it carries: %q", s)
	}
	r.write("row one\nrow 3" + PictureLine(up, 0))
	r.exitAltScreen()
	out.Reset()
	r.flush()
	if strings.Contains(out.String(), up) {
		t.Fatal("what was meant for the alternate screen goes with it")
	}
}
