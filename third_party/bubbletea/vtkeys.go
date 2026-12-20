package tea

import (
	"bytes"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// A Windows console in VT input mode can give a key as the characters of
// the escape sequence a terminal sends for it, one key record a character
// with no virtual key code: the left arrow as ESC, '[' and 'D'. joinVT
// reads those characters as readAnsiInputs reads a terminal's bytes, with
// the same sequence table, so the arrows (with ctrl, alt and shift), Home,
// End, Delete, PgUp, PgDn, the F keys, mouse reports and bracketed pastes
// read as they do from a terminal. An ESC with nothing after it is the Esc
// key, and ESC and a letter is alt and the letter. It knows nothing of the
// console's records, so it is tested on every system; key_windows.go
// hands it the records.

// vtPart is a console record's part in a sequence's characters.
type vtPart int

const (
	vtOther vtPart = iota // ends the characters: another key, a click, a new window size
	vtChar                // one of the characters
	vtSkip                // passed over: a key release, a focus or menu record
)

const (
	// vtSeqWait is how long joinVT waits for the rest of a sequence that
	// the records read so far start. A console writes a sequence's records
	// together, so the wait runs out only after an ESC with nothing after
	// it, which is the Esc key, and must be short.
	vtSeqWait = 15 * time.Millisecond
	// vtPasteWait is the wait inside a bracketed paste, which may come in
	// many reads.
	vtPasteWait = 100 * time.Millisecond
)

// joinVT reads the sequence whose ESC is recs[0]: the message it stands
// for and how many records it took. part tells each record's part in the
// characters and its character. While the records end part way through a
// sequence, more is asked for the next ones, waiting up to vtSeqWait
// (vtPasteWait in a paste); all is recs with what came, so the records
// after the ones taken are still read.
func joinVT[R any](recs []R, part func(R) (vtPart, rune), more func(time.Duration) []R) (msg Msg, used int, all []R) {
	for {
		units, at, open := vtUnits(recs, part)
		msg, n, ok := vtKey(units, !open)
		if !ok {
			if next := more(vtWait(units)); len(next) > 0 {
				recs = append(recs[:len(recs):len(recs)], next...)
				continue
			}
			msg, n, _ = vtKey(units, true)
		}
		return msg, at[n-1] + 1, recs
	}
}

// vtUnits is the characters of the records from the first on, each with
// the record it came in, and whether they run to the end of the records
// (open), so more may follow.
func vtUnits[R any](recs []R, part func(R) (vtPart, rune)) (units []rune, at []int, open bool) {
	for i, r := range recs {
		switch p, c := part(r); p {
		case vtChar:
			units, at = append(units, c), append(at, i)
		case vtOther:
			return units, at, false
		}
	}
	return units, at, true
}

// vtWait is how long to wait for more of the sequence units start.
func vtWait(units []rune) time.Duration {
	if b, _ := vtBytes(units); bytes.HasPrefix(b, []byte(bpStart)) {
		return vtPasteWait
	}
	return vtSeqWait
}

// vtKey reads the message that units, characters as the console gives
// them (UTF-16, a character outside the Basic Multilingual Plane in two
// halves) starting with ESC, stand for, and how many of them it takes.
// Unless final, it reports !ok for units that start a sequence or a
// bracketed paste they do not finish, as more may come; final reads them
// as they are, as readAnsiInputs does once its wait runs out.
func vtKey(units []rune, final bool) (msg Msg, n int, ok bool) {
	b, ends := vtBytes(units)
	if !final && (seqUnfinished(b) || pasteUnfinished(b)) {
		return nil, 0, false
	}
	w, msg := detectOneMsg(b, false)
	if w == 0 {
		// A bracketed paste whose end never came: what came is the paste.
		k := Key{Type: KeyRunes, Paste: true}
		for _, r := range string(b[min(len(bpStart), len(b)):]) {
			if r != utf8.RuneError {
				k.Runes = append(k.Runes, r)
			}
		}
		w, msg = len(b), KeyMsg(k)
	}
	for n < len(ends) && ends[n] <= w {
		n++
	}
	return msg, max(n, 1), true
}

// pasteUnfinished reports whether b starts a bracketed paste it does not
// end.
func pasteUnfinished(b []byte) bool {
	return bytes.HasPrefix(b, []byte(bpStart)) && !bytes.Contains(b[len(bpStart):], []byte(bpEnd))
}

// vtBytes is units in UTF-8, the halves of a character joined, and where
// each unit's bytes end; the first half of a character ends with the
// second.
func vtBytes(units []rune) (b []byte, ends []int) {
	ends = make([]int, len(units))
	for i := 0; i < len(units); i++ {
		r := units[i]
		if utf16.IsSurrogate(r) && i+1 < len(units) {
			if j := utf16.DecodeRune(r, units[i+1]); j != utf8.RuneError {
				b = utf8.AppendRune(b, j)
				ends[i], ends[i+1] = len(b), len(b)
				i++
				continue
			}
		}
		b = utf8.AppendRune(b, r)
		ends[i] = len(b)
	}
	return b, ends
}
