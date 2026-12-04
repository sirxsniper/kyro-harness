//go:build windows

package tea

import (
	"testing"

	"github.com/erikgeiser/coninput"
)

// A drag reads from console records as from a terminal's reports: the
// press, moves with the left button held as motion of the left button, a
// move with no button held as motion of none, and the release.
func TestConsoleDragRecords(t *testing.T) {
	left := coninput.FROM_LEFT_1ST_BUTTON_PRESSED
	rec := func(x uint16, buttons coninput.ButtonState, flags coninput.EventFlags) coninput.MouseEventRecord {
		return coninput.MouseEventRecord{MousePositon: coninput.Coord{X: x, Y: 3}, ButtonState: buttons, EventFlags: flags}
	}
	for _, c := range []struct {
		name   string
		before coninput.ButtonState
		r      coninput.MouseEventRecord
		button MouseButton
		action MouseAction
	}{
		{"press", 0, rec(2, left, coninput.CLICK), MouseButtonLeft, MouseActionPress},
		{"held move", left, rec(5, left, coninput.MOUSE_MOVED), MouseButtonLeft, MouseActionMotion},
		{"release", left, rec(7, 0, coninput.CLICK), MouseButtonLeft, MouseActionRelease},
		{"free move", 0, rec(9, 0, coninput.MOUSE_MOVED), MouseButtonNone, MouseActionMotion},
	} {
		ev := mouseEvent(c.before, c.r)
		if ev.Button != c.button || ev.Action != c.action || ev.X != int(c.r.MousePositon.X) || ev.Y != 3 {
			t.Errorf("%s: %+v", c.name, ev)
		}
	}
}

// The state of a wheel record carries how far the wheel turned in its
// high word; a press straight after it, with no move between, is still a
// press of the left button, and the drag after it reads as one.
func TestConsolePressAfterTheWheel(t *testing.T) {
	left := coninput.FROM_LEFT_1ST_BUTTON_PRESSED
	var ps coninput.ButtonState
	var ws coninput.WindowBufferSizeEventRecord
	read := func(flags coninput.EventFlags, buttons coninput.ButtonState, x uint16) []Msg {
		return recordMsgs(mouse(flags, buttons, x, 3), &ps, &ws)
	}
	if got := read(coninput.MOUSE_WHEELED, 0x00780000, 2); len(got) != 1 || got[0].(MouseMsg).Button != MouseButtonWheelUp {
		t.Fatalf("the wheel: %+v", got)
	}
	for _, c := range []struct {
		name    string
		flags   coninput.EventFlags
		buttons coninput.ButtonState
		action  MouseAction
	}{
		{"press", coninput.CLICK, left, MouseActionPress},
		{"held move", coninput.MOUSE_MOVED, left, MouseActionMotion},
		{"release", coninput.CLICK, 0, MouseActionRelease},
	} {
		got := read(c.flags, c.buttons, 4)
		if len(got) != 1 {
			t.Fatalf("%s: %d messages", c.name, len(got))
		}
		if ev := got[0].(MouseMsg); ev.Button != MouseButtonLeft || ev.Action != c.action {
			t.Errorf("%s: %+v", c.name, ev)
		}
	}
	// A wheel turn while the button is held keeps the drag.
	read(coninput.CLICK, left, 4)
	read(coninput.MOUSE_WHEELED, 0xFF880000|left, 4)
	if got := read(coninput.MOUSE_MOVED, left, 6); len(got) != 1 || got[0].(MouseMsg).Button != MouseButtonLeft || got[0].(MouseMsg).Action != MouseActionMotion {
		t.Fatalf("the move after the wheel: %+v", got)
	}
}
