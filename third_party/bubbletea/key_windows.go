//go:build windows
// +build windows

package tea

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/erikgeiser/coninput"
	localereader "github.com/mattn/go-localereader"
	"github.com/muesli/cancelreader"
	"golang.org/x/sys/windows"
)

func readInputs(ctx context.Context, msgs chan<- Msg, input io.Reader) error {
	if coninReader, ok := input.(*conInputReader); ok {
		return readConInputs(ctx, msgs, coninReader)
	}

	return readAnsiInputs(ctx, msgs, localereader.NewReader(input))
}

func readConInputs(ctx context.Context, msgsch chan<- Msg, con *conInputReader) error {
	var st conState
	more := func(wait time.Duration) []coninput.InputRecord { return moreConsInput(con, wait) }
	for {
		events, err := peekAndReadConsInput(con)
		if err != nil {
			return err
		}
		msgs := st.batchMsgs(events, more)

		// Send all messages to the channel
		for _, msg := range msgs {
			select {
			case msgsch <- msg:
			case <-ctx.Done():
				err := ctx.Err()
				if err != nil {
					return fmt.Errorf("coninput context error: %w", err)
				}
				return nil
			}
		}
	}
}

// conState is what reading console records keeps from one record to the
// next: the mouse buttons held and the last window size, which mouse and
// window records are read against.
type conState struct {
	ps coninput.ButtonState
	ws coninput.WindowBufferSizeEventRecord
}

// recordMsgs is the messages of one console record: a key press (repeated
// as often as it repeats), a mouse event or a new window size.
func recordMsgs(event coninput.InputRecord, ps *coninput.ButtonState, ws *coninput.WindowBufferSizeEventRecord) []Msg {
	var msgs []Msg
	switch e := event.Unwrap().(type) {
	case coninput.KeyEventRecord:
		msgs = keyMsgs(e)
	case coninput.WindowBufferSizeEventRecord:
		if e != *ws {
			*ws = e
			msgs = append(msgs, WindowSizeMsg{
				Width:  int(e.Size.X),
				Height: int(e.Size.Y),
			})
		}
	case coninput.MouseEventRecord:
		event := mouseEvent(*ps, e)
		if event.Type != MouseUnknown {
			msgs = append(msgs, event)
		}
		*ps = e.ButtonState
	case coninput.FocusEventRecord, coninput.MenuEventRecord:
		// ignore
	}
	return msgs
}

// keyMsgs is the messages of one key record. Key releases and the
// modifier keys pressed on their own give none. Shift+Enter and Ctrl+Enter
// are alt+enter, which a terminal sends as ESC CR. AltGr (Ctrl and right
// Alt together) types a character, so the character is not alt+ it.
func keyMsgs(e coninput.KeyEventRecord) []Msg {
	if !e.KeyDown || modifierOnly(e.VirtualKeyCode) {
		return nil
	}
	cks := e.ControlKeyState
	alt := cks.Contains(coninput.LEFT_ALT_PRESSED|coninput.RIGHT_ALT_PRESSED) && !altGr(cks)
	if e.VirtualKeyCode == coninput.VK_RETURN && cks.Contains(coninput.SHIFT_PRESSED|coninput.LEFT_CTRL_PRESSED|coninput.RIGHT_CTRL_PRESSED) {
		alt = true
	}
	var msgs []Msg
	for i := 0; i < int(e.RepeatCount); i++ {
		eventKeyType := keyType(e)
		var runes []rune

		// Add the character only if the key type is an actual character and not a control sequence.
		// This mimics the behavior in readAnsiInputs where the character is also removed.
		// We don't need to handle KeySpace here. See the comment in keyType().
		if eventKeyType == KeyRunes {
			runes = []rune{e.Char}
		}

		msgs = append(msgs, KeyMsg{
			Type:  eventKeyType,
			Runes: runes,
			Alt:   alt,
		})
	}
	return msgs
}

func modifierOnly(vk coninput.VirtualKeyCode) bool {
	switch vk { //nolint:exhaustive
	case coninput.VK_SHIFT, coninput.VK_CONTROL, coninput.VK_MENU, coninput.VK_LWIN, coninput.VK_RWIN, coninput.VK_CAPITAL:
		return true
	}
	return false
}

func altGr(cks coninput.ControlKeyState) bool {
	return cks.Contains(coninput.LEFT_CTRL_PRESSED) && cks.Contains(coninput.RIGHT_ALT_PRESSED)
}

// textRune is the character a key record types as text: a printable
// character (AltGr ones too), Enter as a new line or Tab as a tab, with no
// Ctrl or Alt held. Anything else is a key, not text.
func textRune(e coninput.KeyEventRecord) (rune, bool) {
	cks := e.ControlKeyState
	held := cks.Contains(coninput.LEFT_CTRL_PRESSED | coninput.RIGHT_CTRL_PRESSED | coninput.LEFT_ALT_PRESSED | coninput.RIGHT_ALT_PRESSED)
	switch e.VirtualKeyCode { //nolint:exhaustive
	case coninput.VK_RETURN:
		return '\n', !held && !cks.Contains(coninput.SHIFT_PRESSED)
	case coninput.VK_TAB:
		return '\t', !held && !cks.Contains(coninput.SHIFT_PRESSED)
	}
	r := e.Char
	if r < ' ' || r == 0x7f || (r >= 0x80 && r < 0xa0) || (held && !altGr(cks)) {
		return 0, false
	}
	return r, true
}

// textPrefix is the text that console records type, each key repeated as
// often as it repeats, up to the first record that is not text, and where
// that record is (len(recs) when every record is text). Key releases,
// modifier keys, focus and menu records are passed over, and so are mouse
// moves with no button held: the console reports every move of the pointer
// over the window, so a paste or a drop while it moves is still text. The
// moves are returned so they are still sent.
func textPrefix(recs []coninput.InputRecord) (text []rune, moves []coninput.InputRecord, n int) {
	for i, rec := range recs {
		switch e := rec.Unwrap().(type) {
		case coninput.KeyEventRecord:
			if !e.KeyDown || modifierOnly(e.VirtualKeyCode) {
				continue
			}
			r, isText := textRune(e)
			if !isText {
				return text, moves, i
			}
			for j := 0; j < int(e.RepeatCount); j++ {
				text = append(text, r)
			}
		case coninput.MouseEventRecord:
			if e.EventFlags != coninput.MOUSE_MOVED || e.ButtonState != 0 {
				return text, moves, i
			}
			moves = append(moves, rec)
		case coninput.FocusEventRecord, coninput.MenuEventRecord:
		default:
			return text, moves, i
		}
	}
	return text, moves, len(recs)
}

// joinSurrogates joins the halves of characters outside the Basic
// Multilingual Plane, which Windows sends as two records; a half on its
// own is dropped.
func joinSurrogates(rs []rune) []rune {
	out := rs[:0:0]
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if !utf16.IsSurrogate(r) {
			out = append(out, r)
			continue
		}
		if i+1 < len(rs) {
			if j := utf16.DecodeRune(r, rs[i+1]); j != utf8.RuneError {
				out = append(out, j)
				i++
			}
		}
	}
	return out
}

// batchMsgs turns one read of console records into messages. Windows
// sends pasted or dropped text as key presses, one record a character,
// and never marks a paste, so text that arrives together is taken as one:
//   - text that may be part of a paste (an Enter or a Tab inside, three
//     characters or more, a last Enter, or a read as long as a read can
//     be) waits up to 30 ms (more) for the rest, and again after every
//     piece that comes, whatever the piece ends with; the whole is then
//     decided on once, so a paste longer than one read and the Enter it
//     ends with are one paste;
//   - text with an Enter or a Tab inside, or with anything that came after
//     it, is one paste, so it is neither sent line by line nor taken as
//     Tab presses;
//   - text ending with an Enter that nothing follows is typed and the
//     Enter pressed, so typing ahead still sends;
//   - three characters or more are one paste, so a dropped path arrives
//     whole, and one or two are typed one by one, as they always were.
//
// A read with any other key, a click, a wheel turn or a window record
// keeps one message a record. When a piece that came while waiting holds
// one, the text before it joins the paste and the records from it on are
// read after the paste. Mouse moves with no button held do not end the
// text; they are sent after it.
func (s *conState) batchMsgs(recs []coninput.InputRecord, more func(time.Duration) []coninput.InputRecord) []Msg {
	rs, moves, n := textPrefix(recs)
	if n < len(recs) {
		return s.keyRecords(recs, more)
	}
	came := false
	var rest []coninput.InputRecord // a piece's records from its first that is not text
	enter := len(rs) > 0 && rs[len(rs)-1] == '\n'
	if len(rs) > 0 && (enter || len(recs) >= conInputBatch || pasteLike(joinSurrogates(rs))) {
		for idle := 0; idle < 4; {
			next := more(30 * time.Millisecond)
			if len(next) == 0 {
				break
			}
			nt, nm, n := textPrefix(next)
			moves = append(moves, nm...)
			if len(nt) > 0 {
				rs, came, idle = append(rs, nt...), true, 0
			} else if n == len(next) { // only key releases or moves
				idle++
			}
			if n < len(next) {
				rest = next[n:]
				break
			}
		}
	}
	msgs := textMsgs(joinSurrogates(rs), came)
	msgs = append(msgs, s.perRecord(moves)...)
	if len(rest) > 0 {
		msgs = append(msgs, s.batchMsgs(rest, more)...)
	}
	return msgs
}

// textMsgs is the messages of text read together; came is whether some of
// it came while waiting for more.
func textMsgs(rs []rune, came bool) []Msg {
	if len(rs) == 0 {
		return nil
	}
	last := rs[len(rs)-1]
	switch {
	case came || strings.ContainsAny(string(rs[:len(rs)-1]), "\n\t"):
		return []Msg{KeyMsg{Type: KeyRunes, Runes: rs, Paste: true}}
	case last == '\n':
		return append(typedRunes(rs[:len(rs)-1]), KeyMsg{Type: KeyEnter})
	case last == '\t':
		return append(typedRunes(rs[:len(rs)-1]), KeyMsg{Type: KeyTab})
	}
	return typedRunes(rs)
}

// pasteLike reports text that is a paste on its own: three characters or
// more, or an Enter or a Tab before its last character.
func pasteLike(rs []rune) bool {
	return len(rs) >= 3 || (len(rs) > 1 && strings.ContainsAny(string(rs[:len(rs)-1]), "\n\t"))
}

// typedRunes is text as typed: three characters or more are one paste,
// fewer one message each.
func typedRunes(rs []rune) []Msg {
	if len(rs) >= 3 {
		return []Msg{KeyMsg{Type: KeyRunes, Runes: rs, Paste: true}}
	}
	var msgs []Msg
	for _, r := range rs {
		msgs = append(msgs, KeyMsg{Type: KeyRunes, Runes: []rune{r}})
	}
	return msgs
}

// perRecord is one message a record, as the records always were read.
func (s *conState) perRecord(recs []coninput.InputRecord) []Msg {
	var msgs []Msg
	for _, r := range recs {
		msgs = append(msgs, recordMsgs(r, &s.ps, &s.ws)...)
	}
	return msgs
}

// keyRecords is one message a record, as perRecord, except that the
// characters a console in VT input mode sends for a key, from an ESC on,
// are read as the key (joinVT, vtkeys.go).
func (s *conState) keyRecords(recs []coninput.InputRecord, more func(time.Duration) []coninput.InputRecord) []Msg {
	var msgs []Msg
	for len(recs) > 0 {
		if p, c := vtPartOf(recs[0]); p != vtChar || c != '\x1b' {
			msgs = append(msgs, recordMsgs(recs[0], &s.ps, &s.ws)...)
			recs = recs[1:]
			continue
		}
		msg, used, all := joinVT(recs, vtPartOf, more)
		if msg != nil {
			msgs = append(msgs, msg)
		}
		recs = all[used:]
	}
	return msgs
}

// vtPartOf is a console record's part in the characters of a sequence: a
// key press with no virtual key code, as a console in VT input mode writes
// each character, is one; key releases, modifier keys on their own, focus
// and menu records are passed over; any other record ends them. A real
// key's record has its virtual key code, so the Esc key pressed on a
// console not in VT input mode is the Esc key at once, as before.
func vtPartOf(rec coninput.InputRecord) (vtPart, rune) {
	switch e := rec.Unwrap().(type) {
	case coninput.KeyEventRecord:
		switch {
		case !e.KeyDown || modifierOnly(e.VirtualKeyCode):
			return vtSkip, 0
		case e.VirtualKeyCode == 0 && e.RepeatCount <= 1:
			return vtChar, e.Char
		}
	case coninput.FocusEventRecord, coninput.MenuEventRecord:
		return vtSkip, 0
	}
	return vtOther, 0
}

// moreConsInput waits up to wait for more console records and reads them.
func moreConsInput(con *conInputReader, wait time.Duration) []coninput.InputRecord {
	deadline := time.Now().Add(wait)
	for {
		if con.isCanceled() {
			return nil
		}
		events, err := coninput.PeekNConsoleInputs(con.conin, conInputBatch)
		if err != nil {
			return nil
		}
		if len(events) > 0 {
			events, err = coninput.ReadNConsoleInputs(con.conin, intToUint32OrDie(len(events)))
			if err != nil || con.isCanceled() {
				return nil
			}
			return events
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil
		}
		waitConsInput(con, left)
	}
}

// waitConsInput waits until the console has input to read, the reader is
// cancelled or wait has passed (a wait below zero: no limit), and reports
// whether input is there. The console input handle is signalled while
// records wait in it, so the reader sleeps in the system until a key, a
// click or the end instead of looking every 16 ms. Without the cancel
// event, or when the wait itself fails (a handle closed under it), it
// sleeps a little and reports input, so the caller looks again and never
// spins.
func waitConsInput(con *conInputReader, wait time.Duration) bool {
	if con.cancel != 0 {
		ms := uint32(windows.INFINITE)
		if wait >= 0 {
			ms = uint32((wait + time.Millisecond - 1) / time.Millisecond)
		}
		ev, err := windows.WaitForMultipleObjects([]windows.Handle{con.conin, con.cancel}, false, ms)
		if err == nil {
			return ev == windows.WAIT_OBJECT_0
		}
	}
	if wait < 0 || wait > 16*time.Millisecond {
		wait = 16 * time.Millisecond
	}
	time.Sleep(wait)
	return true
}

// conInputBatch is how many console records one read takes: enough for a
// long paste to arrive in few reads.
const conInputBatch = 512

// Peek for new input in a tight loop and then read the input.
// windows.CancelIo* does not work reliably so peek first and only use the data if
// the console input is not cancelled.
func peekAndReadConsInput(con *conInputReader) ([]coninput.InputRecord, error) {
	events, err := peekConsInput(con)
	if err != nil {
		return events, err
	}
	events, err = coninput.ReadNConsoleInputs(con.conin, intToUint32OrDie(len(events)))
	if con.isCanceled() {
		return events, cancelreader.ErrCanceled
	}
	if err != nil {
		return events, fmt.Errorf("read coninput events: %w", err)
	}
	return events, nil
}

// Convert i to unit32 or panic if it cannot be converted. Check satisfies lint G115.
func intToUint32OrDie(i int) uint32 {
	if i < 0 {
		panic("cannot convert numEvents " + fmt.Sprint(i) + " to uint32")
	}
	return uint32(i) //nolint:gosec
}

// Keeps peeking until there is data or the input is cancelled. Between
// looks it waits for the console to have input or for the cancellation
// (waitConsInput): no wake-ups while nothing happens.
func peekConsInput(con *conInputReader) ([]coninput.InputRecord, error) {
	empty := 0 // looks that found nothing though the console said there was input
	for {
		events, err := coninput.PeekNConsoleInputs(con.conin, conInputBatch)
		if con.isCanceled() {
			return events, cancelreader.ErrCanceled
		}
		if err != nil {
			return events, fmt.Errorf("peek coninput events: %w", err)
		}
		if len(events) > 0 {
			return events, nil
		}
		if waitConsInput(con, -1) {
			if empty++; empty >= 2 {
				// Signalled with nothing to read: sleep a little rather
				// than spin.
				time.Sleep(16 * time.Millisecond)
			}
		} else {
			empty = 0
		}
	}
}

// buttonBits are the buttons of a mouse record's state. The high word of
// a wheel record's state is how far the wheel turned, not a button.
const buttonBits coninput.ButtonState = 0xFFFF

func mouseEventButton(p, s coninput.ButtonState) (button MouseButton, action MouseAction) {
	p, s = p&buttonBits, s&buttonBits
	btn := p ^ s
	action = MouseActionPress
	if btn&s == 0 {
		action = MouseActionRelease
	}

	if btn == 0 {
		switch {
		case s&coninput.FROM_LEFT_1ST_BUTTON_PRESSED > 0:
			button = MouseButtonLeft
		case s&coninput.FROM_LEFT_2ND_BUTTON_PRESSED > 0:
			button = MouseButtonMiddle
		case s&coninput.RIGHTMOST_BUTTON_PRESSED > 0:
			button = MouseButtonRight
		case s&coninput.FROM_LEFT_3RD_BUTTON_PRESSED > 0:
			button = MouseButtonBackward
		case s&coninput.FROM_LEFT_4TH_BUTTON_PRESSED > 0:
			button = MouseButtonForward
		}
		return button, action
	}

	switch btn {
	case coninput.FROM_LEFT_1ST_BUTTON_PRESSED: // left button
		button = MouseButtonLeft
	case coninput.RIGHTMOST_BUTTON_PRESSED: // right button
		button = MouseButtonRight
	case coninput.FROM_LEFT_2ND_BUTTON_PRESSED: // middle button
		button = MouseButtonMiddle
	case coninput.FROM_LEFT_3RD_BUTTON_PRESSED: // unknown (possibly mouse backward)
		button = MouseButtonBackward
	case coninput.FROM_LEFT_4TH_BUTTON_PRESSED: // unknown (possibly mouse forward)
		button = MouseButtonForward
	}

	return button, action
}

func mouseEvent(p coninput.ButtonState, e coninput.MouseEventRecord) MouseMsg {
	ev := MouseMsg{
		X:     int(e.MousePositon.X),
		Y:     int(e.MousePositon.Y),
		Alt:   e.ControlKeyState.Contains(coninput.LEFT_ALT_PRESSED | coninput.RIGHT_ALT_PRESSED),
		Ctrl:  e.ControlKeyState.Contains(coninput.LEFT_CTRL_PRESSED | coninput.RIGHT_CTRL_PRESSED),
		Shift: e.ControlKeyState.Contains(coninput.SHIFT_PRESSED),
	}
	switch e.EventFlags {
	case coninput.CLICK, coninput.DOUBLE_CLICK:
		ev.Button, ev.Action = mouseEventButton(p, e.ButtonState)
		if ev.Action == MouseActionRelease {
			ev.Type = MouseRelease
		}
		switch ev.Button { //nolint:exhaustive
		case MouseButtonLeft:
			ev.Type = MouseLeft
		case MouseButtonMiddle:
			ev.Type = MouseMiddle
		case MouseButtonRight:
			ev.Type = MouseRight
		case MouseButtonBackward:
			ev.Type = MouseBackward
		case MouseButtonForward:
			ev.Type = MouseForward
		}
	case coninput.MOUSE_WHEELED:
		if e.WheelDirection > 0 {
			ev.Button = MouseButtonWheelUp
			ev.Type = MouseWheelUp
		} else {
			ev.Button = MouseButtonWheelDown
			ev.Type = MouseWheelDown
		}
	case coninput.MOUSE_HWHEELED:
		if e.WheelDirection > 0 {
			ev.Button = MouseButtonWheelRight
			ev.Type = MouseWheelRight
		} else {
			ev.Button = MouseButtonWheelLeft
			ev.Type = MouseWheelLeft
		}
	case coninput.MOUSE_MOVED:
		ev.Button, _ = mouseEventButton(p, e.ButtonState)
		ev.Action = MouseActionMotion
		ev.Type = MouseMotion
	}

	return ev
}

func keyType(e coninput.KeyEventRecord) KeyType {
	code := e.VirtualKeyCode

	shiftPressed := e.ControlKeyState.Contains(coninput.SHIFT_PRESSED)
	ctrlPressed := e.ControlKeyState.Contains(coninput.LEFT_CTRL_PRESSED | coninput.RIGHT_CTRL_PRESSED)

	switch code { //nolint:exhaustive
	case coninput.VK_RETURN:
		return KeyEnter
	case coninput.VK_BACK:
		return KeyBackspace
	case coninput.VK_TAB:
		if shiftPressed {
			return KeyShiftTab
		}
		return KeyTab
	case coninput.VK_SPACE:
		return KeyRunes // this could be KeySpace but on unix space also produces KeyRunes
	case coninput.VK_ESCAPE:
		return KeyEscape
	case coninput.VK_UP:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftUp
		case shiftPressed:
			return KeyShiftUp
		case ctrlPressed:
			return KeyCtrlUp
		default:
			return KeyUp
		}
	case coninput.VK_DOWN:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftDown
		case shiftPressed:
			return KeyShiftDown
		case ctrlPressed:
			return KeyCtrlDown
		default:
			return KeyDown
		}
	case coninput.VK_RIGHT:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftRight
		case shiftPressed:
			return KeyShiftRight
		case ctrlPressed:
			return KeyCtrlRight
		default:
			return KeyRight
		}
	case coninput.VK_LEFT:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftLeft
		case shiftPressed:
			return KeyShiftLeft
		case ctrlPressed:
			return KeyCtrlLeft
		default:
			return KeyLeft
		}
	case coninput.VK_HOME:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftHome
		case shiftPressed:
			return KeyShiftHome
		case ctrlPressed:
			return KeyCtrlHome
		default:
			return KeyHome
		}
	case coninput.VK_END:
		switch {
		case shiftPressed && ctrlPressed:
			return KeyCtrlShiftEnd
		case shiftPressed:
			return KeyShiftEnd
		case ctrlPressed:
			return KeyCtrlEnd
		default:
			return KeyEnd
		}
	case coninput.VK_PRIOR:
		return KeyPgUp
	case coninput.VK_NEXT:
		return KeyPgDown
	case coninput.VK_DELETE:
		return KeyDelete
	case coninput.VK_F1:
		return KeyF1
	case coninput.VK_F2:
		return KeyF2
	case coninput.VK_F3:
		return KeyF3
	case coninput.VK_F4:
		return KeyF4
	case coninput.VK_F5:
		return KeyF5
	case coninput.VK_F6:
		return KeyF6
	case coninput.VK_F7:
		return KeyF7
	case coninput.VK_F8:
		return KeyF8
	case coninput.VK_F9:
		return KeyF9
	case coninput.VK_F10:
		return KeyF10
	case coninput.VK_F11:
		return KeyF11
	case coninput.VK_F12:
		return KeyF12
	case coninput.VK_F13:
		return KeyF13
	case coninput.VK_F14:
		return KeyF14
	case coninput.VK_F15:
		return KeyF15
	case coninput.VK_F16:
		return KeyF16
	case coninput.VK_F17:
		return KeyF17
	case coninput.VK_F18:
		return KeyF18
	case coninput.VK_F19:
		return KeyF19
	case coninput.VK_F20:
		return KeyF20
	default:
		switch {
		case e.ControlKeyState.Contains(coninput.LEFT_CTRL_PRESSED) && e.ControlKeyState.Contains(coninput.RIGHT_ALT_PRESSED):
			// AltGr is pressed, then it's a rune.
			fallthrough
		case !e.ControlKeyState.Contains(coninput.LEFT_CTRL_PRESSED) && !e.ControlKeyState.Contains(coninput.RIGHT_CTRL_PRESSED):
			return KeyRunes
		}

		switch e.Char {
		case '@':
			return KeyCtrlAt
		case '\x01':
			return KeyCtrlA
		case '\x02':
			return KeyCtrlB
		case '\x03':
			return KeyCtrlC
		case '\x04':
			return KeyCtrlD
		case '\x05':
			return KeyCtrlE
		case '\x06':
			return KeyCtrlF
		case '\a':
			return KeyCtrlG
		case '\b':
			return KeyCtrlH
		case '\t':
			return KeyCtrlI
		case '\n':
			return KeyCtrlJ
		case '\v':
			return KeyCtrlK
		case '\f':
			return KeyCtrlL
		case '\r':
			return KeyCtrlM
		case '\x0e':
			return KeyCtrlN
		case '\x0f':
			return KeyCtrlO
		case '\x10':
			return KeyCtrlP
		case '\x11':
			return KeyCtrlQ
		case '\x12':
			return KeyCtrlR
		case '\x13':
			return KeyCtrlS
		case '\x14':
			return KeyCtrlT
		case '\x15':
			return KeyCtrlU
		case '\x16':
			return KeyCtrlV
		case '\x17':
			return KeyCtrlW
		case '\x18':
			return KeyCtrlX
		case '\x19':
			return KeyCtrlY
		case '\x1a':
			return KeyCtrlZ
		case '\x1b':
			return KeyCtrlOpenBracket // KeyEscape
		case '\x1c':
			return KeyCtrlBackslash
		case '\x1f':
			return KeyCtrlUnderscore
		}

		switch code { //nolint:exhaustive
		case coninput.VK_OEM_4:
			return KeyCtrlOpenBracket
		case coninput.VK_OEM_6:
			return KeyCtrlCloseBracket
		}

		return KeyRunes
	}
}
