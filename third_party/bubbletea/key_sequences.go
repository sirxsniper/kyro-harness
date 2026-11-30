package tea

import (
	"bytes"
	"sort"
	"strings"
	"unicode/utf8"
)

// extSequences is used by the map-based algorithm below. It contains
// the sequences plus their alternatives with an escape character
// prefixed, plus the control chars, plus the space.
// It does not contain the NUL character, which is handled specially
// by detectOneMsg.
var extSequences = func() map[string]Key {
	s := map[string]Key{}
	for seq, key := range sequences {
		key := key
		s[seq] = key
		if !key.Alt {
			key.Alt = true
			s["\x1b"+seq] = key
		}
	}
	for i := keyNUL + 1; i <= keyDEL; i++ {
		if i == keyESC {
			continue
		}
		s[string([]byte{byte(i)})] = Key{Type: i}
		s[string([]byte{'\x1b', byte(i)})] = Key{Type: i, Alt: true}
		if i == keyUS {
			i = keyDEL - 1
		}
	}
	s[" "] = Key{Type: KeySpace, Runes: spaceRunes}
	s["\x1b "] = Key{Type: KeySpace, Alt: true, Runes: spaceRunes}
	s["\x1b\x1b"] = Key{Type: KeyEscape, Alt: true}
	return s
}()

// seqLengths is the sizes of valid sequences, starting with the
// largest size.
var seqLengths = func() []int {
	sizes := map[int]struct{}{}
	for seq := range extSequences {
		sizes[len(seq)] = struct{}{}
	}
	lsizes := make([]int, 0, len(sizes))
	for sz := range sizes {
		lsizes = append(lsizes, sz)
	}
	sort.Slice(lsizes, func(i, j int) bool { return lsizes[i] > lsizes[j] })
	return lsizes
}()

// detectSequence uses a longest prefix match over the input
// sequence and a hash map.
func detectSequence(input []byte) (hasSeq bool, width int, msg Msg) {
	seqs := extSequences
	for _, sz := range seqLengths {
		if sz > len(input) {
			continue
		}
		prefix := input[:sz]
		key, ok := seqs[string(prefix)]
		if ok {
			if sz == 2 && escThenSequence(input) { //nolint:mnd
				// The Esc key, then a sequence with no alt form here,
				// such as a mouse report: the sequence is read next.
				return true, 1, KeyMsg{Type: KeyEscape}
			}
			return true, sz, KeyMsg(key)
		}
	}
	// Is this an unknown CSI sequence?
	if loc := unknownCSIRe.FindIndex(input); loc != nil {
		return true, loc[1], unknownCSISequenceMsg(bytes.Clone(input[:loc[1]]))
	}

	return false, 0, nil
}

// escThenSequence reports whether input is ESC ESC and the start of a
// CSI, OSC, DCS, APC or SS3 sequence. The bare ESC ESC (alt+esc) is then
// the Esc key pressed just before the terminal sent the sequence, such as
// a wheel report while the trackpad still scrolls.
func escThenSequence(input []byte) bool {
	return len(input) > 2 && input[0] == '\x1b' && input[1] == '\x1b' && //nolint:mnd
		strings.IndexByte("[]P_O", input[2]) >= 0
}

// detectBracketedPaste detects an input pasted while bracketed
// paste mode was enabled.
//
// Note: this function is a no-op if bracketed paste was not enabled
// on the terminal, since in that case we'd never see this
// particular escape sequence.
func detectBracketedPaste(input []byte) (hasBp bool, width int, msg Msg) {
	// Detect the start sequence.
	if len(input) < len(bpStart) || string(input[:len(bpStart)]) != bpStart {
		return false, 0, nil
	}

	// Skip over the start sequence.
	input = input[len(bpStart):]

	// If we saw the start sequence, then we must have an end sequence
	// as well. Find it.
	idx := bytes.Index(input, []byte(bpEnd))
	inputLen := len(bpStart) + idx + len(bpEnd)
	if idx == -1 {
		// We have encountered the end of the input buffer without seeing
		// the marker for the end of the bracketed paste.
		// Tell the outer loop we have done a short read and we want more.
		return true, 0, nil
	}

	// The paste is everything in-between.
	paste := input[:idx]

	// All there is in-between is runes, not to be interpreted further.
	k := Key{Type: KeyRunes, Paste: true}
	for len(paste) > 0 {
		r, w := utf8.DecodeRune(paste)
		if r != utf8.RuneError {
			k.Runes = append(k.Runes, r)
		}
		paste = paste[w:]
	}

	return true, inputLen, KeyMsg(k)
}

// detectReportFocus detects a focus report sequence.
func detectReportFocus(input []byte) (hasRF bool, width int, msg Msg) {
	if len(input) < 3 || input[0] != '\x1b' || input[1] != '[' { //nolint:mnd
		return false, 0, nil
	}
	switch input[2] {
	case 'I':
		return true, 3, FocusMsg{} //nolint:mnd
	case 'O':
		// ESC [ O and a letter is an arrow key on some terminals.
		if len(input) > 3 && strings.IndexByte("ABCDabcd", input[3]) >= 0 {
			return false, 0, nil
		}
		return true, 3, BlurMsg{} //nolint:mnd
	}
	return false, 0, nil
}

// The bracketed paste markers.
const (
	bpStart = "\x1b[200~"
	bpEnd   = "\x1b[201~"
)

// maxSeqLen is the longest an escape sequence may grow while the reader
// waits for its end; past it the bytes are read as they are.
const maxSeqLen = 4096

// seqUnfinished reports whether b starts with an escape sequence, or a
// UTF-8 character, that b does not finish, so that the next read may.
func seqUnfinished(b []byte) bool {
	switch {
	case len(b) == 0:
		return false
	case b[0] >= utf8.RuneSelf:
		return !utf8.FullRune(b)
	case b[0] != '\x1b':
		return false
	case len(b) == 1:
		return true
	}
	switch b[1] {
	case '[':
		return csiUnfinished(b)
	case ']', 'P', '_':
		return controlStringUnfinished(b)
	case 'O':
		return len(b) == 2 //nolint:mnd
	case '\x1b':
		// ESC ESC and a sequence: the sequence with alt, or the Esc key
		// and then the sequence; either way it must end first.
		return seqUnfinished(b[1:])
	}
	// ESC and a character: the character with alt.
	return b[1] >= utf8.RuneSelf && !utf8.FullRune(b[1:])
}

// csiUnfinished reports whether the CSI sequence (ESC [) that b starts
// with has not ended yet: parameter and intermediate bytes run to the end
// of b. A final byte ends it; any other byte breaks it, and it is read as
// it is.
func csiUnfinished(b []byte) bool {
	switch {
	case len(b) >= 3 && b[2] == 'M': //nolint:mnd
		// An X10 mouse report: three bytes of any value follow ESC [ M.
		return len(b) < 6 //nolint:mnd
	case len(b) == 3 && b[2] == 'O': //nolint:mnd
		// Focus lost, or the start of an arrow key on some terminals.
		return true
	}
	for i := 2; i < len(b); i++ {
		if i >= maxSeqLen || b[i] < 0x20 || b[i] > 0x3f {
			return false
		}
	}
	return true
}

// controlStringUnfinished reports whether the OSC, DCS or APC string that
// b starts with has not ended yet. BEL or ESC \ ends it; another control
// character breaks it, and it is read as it is.
func controlStringUnfinished(b []byte) bool {
	for i := 2; i < len(b); i++ {
		switch c := b[i]; {
		case i >= maxSeqLen, c == '\a':
			return false
		case c == '\x1b':
			return i == len(b)-1
		case c < 0x20 || c == 0x7f:
			return false
		}
	}
	return true
}

// detectControlString detects an OSC, DCS or APC string ended by BEL or
// ESC \, such as the terminal's answer to a question about its colours.
func detectControlString(input []byte) (found bool, width int, msg Msg) {
	if len(input) < 4 || input[0] != '\x1b' || (input[1] != ']' && input[1] != 'P' && input[1] != '_') { //nolint:mnd
		return false, 0, nil
	}
	for i := 2; i < len(input) && i < maxSeqLen; i++ {
		switch c := input[i]; {
		case i == 2 && (c == '\a' || c == '\x1b'): //nolint:mnd
			return false, 0, nil // nothing in it: alt and the key
		case c == '\a':
			return true, i + 1, unknownStringSequenceMsg(bytes.Clone(input[:i+1]))
		case c == '\x1b':
			if i+1 < len(input) && input[i+1] == '\\' {
				return true, i + 2, unknownStringSequenceMsg(bytes.Clone(input[:i+2])) //nolint:mnd
			}
			return false, 0, nil
		case c < 0x20 || c == 0x7f:
			return false, 0, nil
		}
	}
	return false, 0, nil
}
