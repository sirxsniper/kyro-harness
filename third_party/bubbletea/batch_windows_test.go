//go:build windows
// +build windows

package tea

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/erikgeiser/coninput"
)

// key is a key record as the console gives it.
func key(down bool, vk coninput.VirtualKeyCode, char rune, state coninput.ControlKeyState) coninput.InputRecord {
	r := coninput.InputRecord{EventType: coninput.KeyEventType}
	if down {
		binary.LittleEndian.PutUint32(r.Event[0:4], 1)
	}
	binary.LittleEndian.PutUint16(r.Event[4:6], 1)
	binary.LittleEndian.PutUint16(r.Event[6:8], uint16(vk))
	binary.LittleEndian.PutUint16(r.Event[10:12], uint16(char))
	binary.LittleEndian.PutUint32(r.Event[12:16], uint32(state))
	return r
}

// typed is the records of typing s: each character pressed and released,
// '\r' as Enter and '\t' as Tab.
func typed(s string) []coninput.InputRecord {
	var out []coninput.InputRecord
	for _, c := range s {
		vk := coninput.VirtualKeyCode(0)
		switch c {
		case '\r':
			vk = coninput.VK_RETURN
		case '\t':
			vk = coninput.VK_TAB
		}
		out = append(out, key(true, vk, c, 0), key(false, vk, c, 0))
	}
	return out
}

// mouse is a mouse record as the console gives it.
func mouse(flags coninput.EventFlags, buttons coninput.ButtonState, x, y uint16) coninput.InputRecord {
	r := coninput.InputRecord{EventType: coninput.MouseEventType}
	binary.LittleEndian.PutUint16(r.Event[0:2], x)
	binary.LittleEndian.PutUint16(r.Event[2:4], y)
	binary.LittleEndian.PutUint32(r.Event[4:8], uint32(buttons))
	binary.LittleEndian.PutUint32(r.Event[12:16], uint32(flags))
	return r
}

// batch is the messages of one read, read with nothing before it.
func batch(recs []coninput.InputRecord, more func(time.Duration) []coninput.InputRecord) []Msg {
	var s conState
	return s.batchMsgs(recs, more)
}

// later hands out the given reads one by one, then nothing.
func later(reads ...[]coninput.InputRecord) func(time.Duration) []coninput.InputRecord {
	return func(time.Duration) []coninput.InputRecord {
		if len(reads) == 0 {
			return nil
		}
		r := reads[0]
		reads = reads[1:]
		return r
	}
}

func names(msgs []Msg) []string {
	var out []string
	for _, m := range msgs {
		switch m := m.(type) {
		case KeyMsg:
			out = append(out, m.String())
		case MouseMsg:
			out = append(out, "mouse "+m.String())
		default:
			out = append(out, "?")
		}
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPastedLinesAreOnePaste(t *testing.T) {
	msgs := batch(typed("abc\rdef"), later())
	if len(msgs) != 1 {
		t.Fatalf("got %q", names(msgs))
	}
	k := msgs[0].(KeyMsg)
	if !k.Paste || string(k.Runes) != "abc\ndef" {
		t.Errorf("got %+v", k)
	}
	msgs = batch(typed("a\tb\tc\r"), later())
	if len(msgs) != 1 || !msgs[0].(KeyMsg).Paste || string(msgs[0].(KeyMsg).Runes) != "a\tb\tc\n" {
		t.Errorf("tabs and a last line end stay in the paste: %q", names(msgs))
	}
}

func TestTypedAheadEnterStillSends(t *testing.T) {
	got := names(batch(typed("ok\r"), later()))
	if !same(got, []string{"o", "k", "enter"}) {
		t.Errorf("got %q", got)
	}
	got = names(batch(typed("fix it\r"), later()))
	if !same(got, []string{"[fix it]", "enter"}) {
		t.Errorf("got %q", got)
	}
	got = names(batch(typed("\r"), later([]coninput.InputRecord{key(false, coninput.VK_RETURN, '\r', 0)})))
	if !same(got, []string{"enter"}) {
		t.Errorf("a lone Enter, released within the wait: %q", got)
	}
}

func TestTextAfterEnterJoinsThePaste(t *testing.T) {
	msgs := batch(typed("a\r"), later(typed("b")))
	if len(msgs) != 1 {
		t.Fatalf("got %q", names(msgs))
	}
	if k := msgs[0].(KeyMsg); !k.Paste || string(k.Runes) != "a\nb" {
		t.Errorf("got %+v", k)
	}
	got := names(batch(typed("ok\r"), later([]coninput.InputRecord{key(true, coninput.VK_UP, 0, 0)})))
	if !same(got, []string{"o", "k", "enter", "up"}) {
		t.Errorf("a key after the wait: %q", got)
	}
}

func TestPasteLongerThanOneReadIsOnePaste(t *testing.T) {
	// Six lines of 50 characters: 600 records, read as 512 and then 88, so
	// the last piece holds no Enter but its last.
	var text string
	for i := 0; i < 6; i++ {
		text += fmt.Sprintf("line %d of the failing test run, as it was printed\r", i)
	}
	recs := typed(text)
	if len(recs) != 600 {
		t.Fatalf("%d records", len(recs))
	}
	msgs := batch(recs[:conInputBatch], later(recs[conInputBatch:]))
	if len(msgs) != 1 {
		t.Fatalf("got %q", names(msgs))
	}
	want := strings.ReplaceAll(text, "\r", "\n")
	if k := msgs[0].(KeyMsg); !k.Paste || string(k.Runes) != want {
		t.Errorf("got %+v", k)
	}

	// One long line with no Enter, such as dropped paths, over two reads.
	line := strings.Repeat(`"C:\Users\sam\Pictures\shot.png" `, 10)
	recs = typed(line)
	msgs = batch(recs[:conInputBatch], later(recs[conInputBatch:]))
	if len(msgs) != 1 || !msgs[0].(KeyMsg).Paste || string(msgs[0].(KeyMsg).Runes) != line {
		t.Errorf("long line: %q", names(msgs))
	}
}

func TestPasteGoesOnWhateverAPieceEndsWith(t *testing.T) {
	msgs := batch(typed("a\r"), later(typed("bcd"), typed("ef\r")))
	if len(msgs) != 1 {
		t.Fatalf("got %q", names(msgs))
	}
	if k := msgs[0].(KeyMsg); !k.Paste || string(k.Runes) != "a\nbcdef\n" {
		t.Errorf("got %+v", k)
	}
	// A read of key releases only does not end the wait.
	ups := []coninput.InputRecord{key(false, coninput.VK_RETURN, '\r', 0)}
	msgs = batch(typed("abc"), later(ups, typed("def\r")))
	if len(msgs) != 1 || string(msgs[0].(KeyMsg).Runes) != "abcdef\n" {
		t.Errorf("got %q", names(msgs))
	}
}

func TestOtherKeysStayOneMessageARecord(t *testing.T) {
	recs := append(typed("ab"), key(true, coninput.VK_LEFT, 0, 0), key(false, coninput.VK_LEFT, 0, 0))
	recs = append(recs, typed("c\t")...)
	got := names(batch(recs, later()))
	if !same(got, []string{"a", "b", "left", "c", "tab"}) {
		t.Errorf("got %q", got)
	}
	if got := names(batch(typed("\t"), later())); !same(got, []string{"tab"}) {
		t.Errorf("a lone Tab: %q", got)
	}
	if got := names(batch([]coninput.InputRecord{key(true, coninput.VK_TAB, '\t', coninput.SHIFT_PRESSED)}, later())); !same(got, []string{"shift+tab"}) {
		t.Errorf("shift+tab: %q", got)
	}
	ctrlR := key(true, coninput.VirtualKeyCode('R'), '\x12', coninput.LEFT_CTRL_PRESSED)
	if got := names(batch(append(typed("abc"), ctrlR), later())); !same(got, []string{"a", "b", "c", "ctrl+r"}) {
		t.Errorf("ctrl+r: %q", got)
	}
}

func TestAltGrTypesItsCharacter(t *testing.T) {
	altGr := coninput.LEFT_CTRL_PRESSED | coninput.RIGHT_ALT_PRESSED
	recs := []coninput.InputRecord{
		key(true, coninput.VK_CONTROL, 0, altGr),
		key(true, coninput.VK_MENU, 0, altGr|coninput.ENHANCED_KEY),
		key(true, coninput.VirtualKeyCode('Q'), '@', altGr),
		key(false, coninput.VirtualKeyCode('Q'), '@', altGr),
		key(false, coninput.VK_MENU, 0, coninput.LEFT_CTRL_PRESSED),
		key(false, coninput.VK_CONTROL, 0, 0),
	}
	msgs := batch(recs, later())
	if len(msgs) != 1 {
		t.Fatalf("got %q", names(msgs))
	}
	if k := msgs[0].(KeyMsg); k.Type != KeyRunes || string(k.Runes) != "@" || k.Alt || k.Paste {
		t.Errorf("got %+v", k)
	}
}

func TestDroppedPathIsOnePaste(t *testing.T) {
	path := `"C:\Users\sam\Pictures\shot.png"`
	msgs := batch(typed(path), later())
	if len(msgs) != 1 || !msgs[0].(KeyMsg).Paste || string(msgs[0].(KeyMsg).Runes) != path {
		t.Errorf("got %q", names(msgs))
	}
	// A character outside the Basic Multilingual Plane comes as two halves.
	smile := []coninput.InputRecord{key(true, 0, 0xD83D, 0), key(true, 0, 0xDE00, 0), key(true, 0, 'x', 0)}
	msgs = batch(smile, later())
	if len(msgs) != 2 || string(msgs[0].(KeyMsg).Runes) != "\U0001F600" {
		t.Errorf("got %q", names(msgs))
	}
}

func TestShiftAndCtrlEnterMakeANewLine(t *testing.T) {
	for _, state := range []coninput.ControlKeyState{coninput.SHIFT_PRESSED, coninput.LEFT_CTRL_PRESSED, coninput.RIGHT_CTRL_PRESSED} {
		got := names(batch([]coninput.InputRecord{key(true, coninput.VK_RETURN, '\r', state)}, later()))
		if !same(got, []string{"alt+enter"}) {
			t.Errorf("%v: %q", state, got)
		}
	}
}

func TestPasteWhileTheMouseMoves(t *testing.T) {
	// The console reports every move of the pointer over the window, so
	// moves come in among the pasted text, in the first read or a later one.
	second := append(typed("line three\rline four\r"), mouse(coninput.MOUSE_MOVED, 0, 3, 4))
	got := names(batch(typed("line one\rline two\r"), later(second)))
	if !same(got, []string{"[line one\nline two\nline three\nline four\n]", "mouse motion"}) {
		t.Errorf("a move at the end of a later piece: %q", got)
	}

	path := typed(`"C:\Users\sam\Pictures\shot.png"`)
	recs := append([]coninput.InputRecord{mouse(coninput.MOUSE_MOVED, 0, 1, 1)}, path[:10]...)
	recs = append(recs, mouse(coninput.MOUSE_MOVED, 0, 2, 1))
	recs = append(recs, path[10:]...)
	got = names(batch(recs, later()))
	if !same(got, []string{`["C:\Users\sam\Pictures\shot.png"]`, "mouse motion", "mouse motion"}) {
		t.Errorf("moves among a dropped path: %q", got)
	}

	// A move with a button held is a drag, which ends the text.
	drag := mouse(coninput.MOUSE_MOVED, coninput.FROM_LEFT_1ST_BUTTON_PRESSED, 5, 5)
	got = names(batch(append(typed("ab"), drag), later()))
	if !same(got, []string{"a", "b", "mouse left motion"}) {
		t.Errorf("a drag: %q", got)
	}
}

func TestClickWhileWaitingForAPaste(t *testing.T) {
	press := mouse(coninput.CLICK, coninput.FROM_LEFT_1ST_BUTTON_PRESSED, 5, 6)
	release := mouse(coninput.CLICK, 0, 5, 6)
	var s conState
	piece := append(append(typed("gh"), press), typed("x")...)
	got := names(s.batchMsgs(typed("abc\rdef"), later(piece)))
	if !same(got, []string{"[abc\ndefgh]", "mouse left press", "x"}) {
		t.Errorf("the text before the click joins the paste: %q", got)
	}
	// The next read knows the button is held, so its release is the left one.
	if got := names(s.batchMsgs([]coninput.InputRecord{release}, later())); !same(got, []string{"mouse left release"}) {
		t.Errorf("the release after it: %q", got)
	}
	// A window size read after the paste is sent once, and again only when
	// it changes.
	size := coninput.InputRecord{EventType: coninput.WindowBufferSizeEventType}
	binary.LittleEndian.PutUint16(size.Event[0:2], 120)
	binary.LittleEndian.PutUint16(size.Event[2:4], 40)
	if n := len(s.batchMsgs(typed("abc\r"), later(append(typed("d"), size)))); n != 2 {
		t.Errorf("a paste and a new size: %d messages", n)
	}
	if n := len(s.batchMsgs([]coninput.InputRecord{size}, later())); n != 0 {
		t.Errorf("the same size again: %d messages", n)
	}
}

// vtTyped is the records a console in VT input mode writes for s: a key
// press a character, with no virtual key code and no release.
func vtTyped(s string) []coninput.InputRecord {
	var out []coninput.InputRecord
	for _, c := range s {
		out = append(out, key(true, 0, c, 0))
	}
	return out
}

// A console in VT input mode gives a key as the characters of its escape
// sequence. They read as the key, as from a terminal; text and keys around
// them read as before.
func TestVTInputSequencesReadAsKeys(t *testing.T) {
	for seq, want := range map[string]string{
		"\x1b[D": "left", "\x1b[C": "right", "\x1bOD": "left", "\x1b[1;5D": "ctrl+left", "\x1b[1;5C": "ctrl+right",
		"\x1b[1;3D": "alt+left", "\x1b[H": "home", "\x1b[F": "end", "\x1b[3~": "delete", "\x1b[5~": "pgup", "\x1b[6~": "pgdown",
		"\x1bOP": "f1", "\x1b[1;5H": "ctrl+home", "\x1bb": "alt+b", "\x1bf": "alt+f", "\x1bv": "alt+v",
	} {
		if got := names(batch(vtTyped(seq), later())); !same(got, []string{want}) {
			t.Errorf("%q: %q, want %s", seq, got, want)
		}
	}
	got := names(batch(vtTyped("ab\x1b[Dxyz"), later()))
	if !same(got, []string{"a", "b", "left", "x", "y", "z"}) {
		t.Errorf("text, an arrow and text: %q", got)
	}
	got = names(batch(vtTyped("\x1b[D\x1b[D\x1b[1;5C"), later()))
	if !same(got, []string{"left", "left", "ctrl+right"}) {
		t.Errorf("keys held down: %q", got)
	}
	// A sequence cut between reads is joined; an ESC alone is the Esc key.
	if got := names(batch(vtTyped("\x1b["), later(vtTyped("1;5D")))); !same(got, []string{"ctrl+left"}) {
		t.Errorf("across reads: %q", got)
	}
	if got := names(batch(vtTyped("\x1b"), later())); !same(got, []string{"esc"}) {
		t.Errorf("a lone ESC: %q", got)
	}
	// A pasted text in brackets is one paste.
	msgs := batch(vtTyped("\x1b[200~one\r\ntwo\x1b[201~"), later())
	if len(msgs) != 1 || !msgs[0].(KeyMsg).Paste || string(msgs[0].(KeyMsg).Runes) != "one\r\ntwo" {
		t.Errorf("a bracketed paste: %q", names(msgs))
	}
	// The Esc key on a console not in VT input mode has its virtual key
	// code: it is the Esc key at once, with no wait.
	esc := []coninput.InputRecord{key(true, coninput.VK_ESCAPE, '\x1b', 0), key(false, coninput.VK_ESCAPE, '\x1b', 0)}
	waited := false
	got = names(batch(esc, func(time.Duration) []coninput.InputRecord { waited = true; return nil }))
	if !same(got, []string{"esc"}) || waited {
		t.Errorf("the Esc key: %q, waited %v", got, waited)
	}
}
