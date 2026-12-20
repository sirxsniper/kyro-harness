package tea

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// vtRec is a console record as joinVT sees it, for the tests.
type vtRec struct {
	p vtPart
	c rune
}

func vtRecPart(r vtRec) (vtPart, rune) { return r.p, r.c }

// vtChars is the records of s as a console in VT input mode writes it: a
// key press a UTF-16 character, no virtual key code.
func vtChars(s string) []vtRec {
	var out []vtRec
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, vtRec{vtChar, rune(u)})
	}
	return out
}

// vtReads hands out the given reads one by one, then nothing, and keeps
// the waits it was asked for.
type vtReads struct {
	reads [][]vtRec
	waits []time.Duration
}

func (r *vtReads) more(d time.Duration) []vtRec {
	r.waits = append(r.waits, d)
	if len(r.reads) == 0 {
		return nil
	}
	next := r.reads[0]
	r.reads = r.reads[1:]
	return next
}

func vtJoin(t *testing.T, recs []vtRec, later ...[]vtRec) (Msg, int, []vtRec, *vtReads) {
	t.Helper()
	r := &vtReads{reads: later}
	msg, used, all := joinVT(recs, vtRecPart, r.more)
	return msg, used, all, r
}

func vtName(m Msg) string {
	switch m := m.(type) {
	case KeyMsg:
		return m.String()
	case MouseMsg:
		return "mouse " + MouseEvent(m).String()
	case FocusMsg:
		return "focus"
	case BlurMsg:
		return "blur"
	case nil:
		return "nothing"
	}
	return "other"
}

// Every key a terminal sends as an escape sequence reads the same from a
// console's characters as from a terminal's bytes: the arrows with their
// modifiers, Home, End, Delete, PgUp, PgDn and the F keys, all of the
// table the ANSI reader reads.
func TestVTKeysReadAsTheTerminalReaderReadsThem(t *testing.T) {
	n := 0
	for seq := range sequences {
		if !strings.HasPrefix(seq, "\x1b") {
			continue
		}
		n++
		want, wantMsg := detectOneMsg([]byte(seq), false)
		msg, used, _, _ := vtJoin(t, vtChars(seq))
		if used != len([]rune(seq)) || want != len(seq) || vtName(msg) != vtName(wantMsg) {
			t.Errorf("%q: %s from %d of %d records, the terminal reader reads %s", seq, vtName(msg), used, len([]rune(seq)), vtName(wantMsg))
		}
	}
	if n < 100 {
		t.Fatalf("only %d sequences checked", n)
	}
	for seq, want := range map[string]string{
		"\x1b[D":    "left",
		"\x1bOD":    "left",
		"\x1b[C":    "right",
		"\x1b[1;5D": "ctrl+left",
		"\x1b[1;5C": "ctrl+right",
		"\x1b[1;3D": "alt+left",
		"\x1b[1;3C": "alt+right",
		"\x1b[H":    "home",
		"\x1b[F":    "end",
		"\x1b[1;5H": "ctrl+home",
		"\x1b[1;5F": "ctrl+end",
		"\x1b[3~":   "delete",
		"\x1b[5~":   "pgup",
		"\x1b[6~":   "pgdown",
		"\x1bOP":    "f1",
		"\x1b[15~":  "f5",
		"\x1b[A":    "up",
		"\x1b[Z":    "shift+tab",
	} {
		if msg, used, _, _ := vtJoin(t, vtChars(seq)); vtName(msg) != want || used != len(seq) {
			t.Errorf("%q: %s from %d records, want %s from %d", seq, vtName(msg), used, want, len(seq))
		}
	}
}

// ESC with nothing after it is the Esc key, once a short wait brings
// nothing; ESC and a letter is alt and the letter, and the letters after
// it are left for the next message.
func TestVTEscapeAloneAndAltLetters(t *testing.T) {
	msg, used, _, r := vtJoin(t, vtChars("\x1b"))
	if vtName(msg) != "esc" || used != 1 || len(r.waits) != 1 || r.waits[0] != vtSeqWait {
		t.Fatalf("a lone ESC: %s from %d, waits %v", vtName(msg), used, r.waits)
	}
	for in, want := range map[string]string{"\x1bb": "alt+b", "\x1bf": "alt+f", "\x1bv": "alt+v", "\x1b\r": "alt+enter", "\x1b\x7f": "alt+backspace"} {
		if msg, used, _, _ := vtJoin(t, vtChars(in)); vtName(msg) != want || used != 2 {
			t.Errorf("%q: %s from %d", in, vtName(msg), used)
		}
	}
	msg, used, all, _ := vtJoin(t, vtChars("\x1bbcd"))
	if vtName(msg) != "alt+b" || used != 2 || len(all) != 4 {
		t.Fatalf("alt+b and then two letters: %s from %d of %d", vtName(msg), used, len(all))
	}
	// Another key straight after an ESC ends it there: no wait.
	msg, used, _, r = vtJoin(t, append(vtChars("\x1b"), vtRec{p: vtOther}))
	if vtName(msg) != "esc" || used != 1 || len(r.waits) != 0 {
		t.Fatalf("ESC then another key: %s from %d, waits %v", vtName(msg), used, r.waits)
	}
}

// A sequence cut between two reads is joined: the rest is waited for.
// Key releases and the like between its characters are passed over and
// counted as taken.
func TestVTSequenceAcrossReads(t *testing.T) {
	msg, used, all, r := vtJoin(t, vtChars("\x1b["), vtChars("1;5D"), vtChars("x"))
	if vtName(msg) != "ctrl+left" || used != 6 || len(all) != 6 || len(r.waits) != 1 {
		t.Fatalf("%s from %d of %d records, %d waits", vtName(msg), used, len(all), len(r.waits))
	}
	recs := []vtRec{{vtChar, 0x1b}, {p: vtSkip}, {vtChar, '['}, {p: vtSkip}, {vtChar, 'D'}, {p: vtSkip}, {vtChar, 'a'}}
	msg, used, _, _ = vtJoin(t, recs)
	if vtName(msg) != "left" || used != 5 {
		t.Fatalf("with releases between: %s from %d", vtName(msg), used)
	}
	// A cut that nothing finishes is read as it is, as the terminal
	// reader reads it once its wait runs out: alt+[ and then the rest.
	msg, used, _, _ = vtJoin(t, vtChars("\x1b[1;"))
	if vtName(msg) != "alt+[" || used != 2 {
		t.Fatalf("a cut sequence: %s from %d", vtName(msg), used)
	}
}

// Mouse reports and focus reports read as from a terminal.
func TestVTMouseAndFocus(t *testing.T) {
	msg, used, _, _ := vtJoin(t, vtChars("\x1b[<0;10;5Mrest"))
	m, ok := msg.(MouseMsg)
	if !ok || used != 10 || m.X != 9 || m.Y != 4 || m.Button != MouseButtonLeft || m.Action != MouseActionPress {
		t.Fatalf("an SGR click: %s from %d", vtName(msg), used)
	}
	msg, _, _, _ = vtJoin(t, vtChars("\x1b[<65;3;2M"))
	if m, ok := msg.(MouseMsg); !ok || m.Button != MouseButtonWheelDown {
		t.Fatalf("a wheel turn: %s", vtName(msg))
	}
	if msg, used, _, _ := vtJoin(t, vtChars("\x1b[I")); vtName(msg) != "focus" || used != 3 {
		t.Fatalf("focus: %s from %d", vtName(msg), used)
	}
}

// A bracketed paste is one paste, line ends, tabs and characters outside
// the Basic Multilingual Plane included, also when it comes in several
// reads; one whose end never comes is still the text that came.
func TestVTBracketedPaste(t *testing.T) {
	text := "héllo\r\n\tw😀rld [D"
	recs := vtChars(bpStart + text + bpEnd + "z")
	msg, used, _, _ := vtJoin(t, recs)
	k, ok := msg.(KeyMsg)
	if !ok || !k.Paste || string(k.Runes) != text || used != len(recs)-1 {
		t.Fatalf("%+v from %d of %d", msg, used, len(recs))
	}
	first, rest := vtChars(bpStart+"one "), vtChars("two"+bpEnd)
	msg, used, all, r := vtJoin(t, first, rest)
	if k, ok := msg.(KeyMsg); !ok || !k.Paste || string(k.Runes) != "one two" || used != len(all) {
		t.Fatalf("over two reads: %+v from %d of %d", msg, used, len(all))
	}
	if len(r.waits) != 1 || r.waits[0] != vtPasteWait {
		t.Fatalf("a paste waits longer: %v", r.waits)
	}
	msg, used, _, _ = vtJoin(t, vtChars(bpStart+"cut"))
	if k, ok := msg.(KeyMsg); !ok || !k.Paste || string(k.Runes) != "cut" || used != len(bpStart)+3 {
		t.Fatalf("no end: %+v from %d", msg, used)
	}
}

// A character outside the Basic Multilingual Plane after ESC is alt and
// that character, its two halves taken together.
func TestVTAltWithAWideCharacter(t *testing.T) {
	msg, used, _, _ := vtJoin(t, vtChars("\x1b😀"))
	if k, ok := msg.(KeyMsg); !ok || !k.Alt || string(k.Runes) != "😀" || used != 3 {
		t.Fatalf("%+v from %d", msg, used)
	}
}
