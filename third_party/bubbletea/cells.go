package tea

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// Terminals do not agree on the width of every character. Most count one
// character after another (wcwidth): a joined emoji such as a family, or a
// letter with a skin tone, takes the cells of all its parts, and a vowel
// sign that spaces takes a cell of its own. Others draw a whole cluster as
// one character. A narrow character followed by VS16 is two cells in most
// and one in some. A line wider on the terminal than it was measured wraps
// onto the next row, and on the full window that scrolls the screen under
// the renderer. So every line is measured here as the widest of those, and
// cut to the window by that measure it never wraps in any of them.

// CellWidth is how many cells s takes on the terminal at most: escape
// sequences and control characters take none, a byte that is not UTF-8
// one (terminals draw it as U+FFFD), and each cluster the widest of its
// width as one character and the widths of its characters added up.
func CellWidth(s string) int {
	_, hi := CellRange(s)
	return hi
}

// Uneven reports whether terminals may draw s at different widths: in
// some it ends short of CellWidth.
func Uneven(s string) bool {
	lo, hi := CellRange(s)
	return lo != hi
}

// JoinsNext reports whether the last character of s joins whatever is
// written straight after it into one cluster, as a prepended concatenation
// mark does (U+0600 to U+0605, U+06DD, U+070F, U+0890, U+0891, U+08E2,
// U+110BD). A terminal that draws a cluster as one character then draws a
// space after it, or a border, with the mark and in no cell of its own, so
// a row ending in one is drawn unevenly once anything follows it, although
// it is even by itself. An escape sequence after the mark ends the cluster.
// Rows are read for it on every frame, so it allocates nothing.
func JoinsNext(s string) bool {
	r, n := utf8.DecodeLastRuneInString(s)
	if r < 0x80 || r == utf8.RuneError {
		return false
	}
	var b [utf8.UTFMax + 1]byte
	copy(b[:], s[len(s)-n:])
	b[n] = ' '
	_, _, used, _ := ansi.DecodeSequence(b[:n+1], 0, nil)
	return used > n
}

// CellRange is the fewest and the most cells terminals may draw s in: hi
// is CellWidth, and s is Uneven when lo is less. Both come from one pass
// over s, so a line drawn on every frame is read once for both.
func CellRange(s string) (lo, hi int) {
	if plainASCII(s) {
		return len(s), len(s)
	}
	s = validText(s)
	var state byte
	for s != "" {
		seq, cw, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			break
		}
		l, h := seqRange(seq, cw, st)
		lo, hi = lo+l, hi+h
		s = s[n:]
	}
	return lo, hi
}

// CutCells cuts s to at most w cells by CellWidth, keeping its escape
// sequences, and ends it with tail (counted in w) when it was cut. A move
// to a column after the cut goes with what it placed, so the cut line never
// sends the cursor further along the row than it reaches.
func CutCells(s string, w int, tail string) string {
	if CellWidth(s) <= w {
		return s
	}
	s = validText(s)
	room := w - CellWidth(tail)
	var b strings.Builder
	used, cut := 0, false
	var state byte
	for s != "" {
		seq, cw, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			break
		}
		s = s[n:]
		c := seqCells(seq, cw, st)
		if c == 0 {
			if !cut || seq[0] == ansi.ESC && !columnMove(seq) {
				b.WriteString(seq) // styles after the cut still close
			}
			continue
		}
		if cut {
			continue
		}
		if used+c > room {
			cut = true
			b.WriteString(tail)
			continue
		}
		used += c
		b.WriteString(seq)
	}
	return b.String()
}

// LastCells is the end of s that fits in w cells by CellWidth, cut
// between characters. The escape sequences of the part that goes are kept,
// so its styles still apply; a byte that is not UTF-8 becomes U+FFFD. It
// measures s once and cuts it in one pass, so a long line costs no more
// than reading it twice.
func LastCells(s string, w int) string {
	w = max(w, 0)
	if plainASCII(s) {
		if len(s) <= w {
			return s
		}
		return s[len(s)-w:]
	}
	s = validText(s)
	over := CellWidth(s) - w
	if over <= 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	var state byte
	for rest := s; rest != ""; {
		if over <= 0 {
			b.WriteString(rest) // what fits stays as it is
			break
		}
		seq, cw, n, st := ansi.DecodeSequence(rest, state, nil)
		state = st
		if n <= 0 {
			break
		}
		rest = rest[n:]
		if c := seqCells(seq, cw, st); c > 0 {
			over -= c // a wide character goes whole
			continue
		}
		b.WriteString(seq)
	}
	return b.String()
}

// columnMove reports whether seq moves the cursor to a column (CHA).
func columnMove(seq string) bool {
	return len(seq) > 2 && seq[1] == '[' && seq[len(seq)-1] == 'G'
}

// seqCells is the most cells one piece of a line takes.
func seqCells(seq string, cw int, state byte) int {
	_, hi := seqRange(seq, cw, state)
	return hi
}

// seqRange is the fewest and the most cells one piece of a line takes: a
// sequence or a control none, a printable ASCII character one, and a
// cluster clusterRange.
func seqRange(seq string, cw int, state byte) (lo, hi int) {
	switch c := seq[0]; {
	case state != 0 || c == ansi.ESC:
		return 0, 0
	case c < 0x20 || c == 0x7f:
		return 0, 0
	case c < 0x80:
		return 1, 1
	}
	return clusterRange(seq, cw)
}

// clusterRange is the fewest and the most cells a cluster takes: as one
// character (cw, the screen library's measure) or one character after
// another, where each narrow character followed by VS16 (U+FE0F, which
// asks for the character drawn as emoji) is wide or stays narrow, a later
// character of a joined emoji as much as the first. A VS16 that starts a
// cluster follows an ASCII character.
func clusterRange(cl string, cw int) (lo, hi int) {
	sum, wide, prev := 0, 0, 1
	for _, r := range cl {
		rc := runeCells(r)
		if r == 0xfe0f && prev == 1 {
			wide++
		}
		sum += rc
		prev = rc
	}
	return min(cw, sum), max(cw, sum+wide)
}

var narrowCond = &runewidth.Condition{EastAsianWidth: false}

// runeCells is a character's cells as terminals that count one character
// after another do: marks, format characters, controls and the vowels and
// finals of Hangul syllables none; the soft hyphen and the line and
// paragraph separators one; East Asian wide characters and emoji two, the
// letters of flags among them.
func runeCells(r rune) int {
	switch {
	case r < 0x20 || r >= 0x7f && r <= 0x9f:
		return 0
	case r < 0x300:
		return 1 // the soft hyphen among them
	case r == 0x2028 || r == 0x2029:
		return 1
	case r >= 0x1f1e6 && r <= 0x1f1ff:
		return 2
	case r >= 0x1160 && r <= 0x11ff, r >= 0xd7b0 && r <= 0xd7ff:
		return 0
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	}
	return narrowCond.RuneWidth(r)
}

// plainASCII reports whether s is printable ASCII only.
func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

// validText is s with each byte that is not UTF-8 replaced by U+FFFD, as
// terminals draw them.
func validText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// screenLine is a line of a frame as it may reach the terminal: text,
// colours, a move to the column of the same row the line has reached, an
// erase to its end, and the marks that take no room (OSC 133 and 8) when
// they end, each ended with BEL or ESC \ (markEnd). Anything else that
// could move the cursor to another row, back over what the row holds or
// further along it than the line was measured to, erase what it holds, or
// print what was not measured goes: control
// characters (tabs among them), other escape sequences, a mark with no
// end (the terminal would take the rest of the line and the frame after
// it into it), C1 controls. A line separator becomes a space and a byte
// that is not UTF-8 U+FFFD. What goes took no cells by CellWidth, so the
// line's width stays the same.
func screenLine(s string) string {
	if plainASCII(s) {
		return s
	}
	s = validText(s)
	if cleanLine(s) {
		return s
	}
	var b strings.Builder
	used := 0 // the cells of the line so far, by CellWidth
	var state byte
	for s != "" {
		seq, cw, n, st := ansi.DecodeSequence(s, state, nil)
		if n <= 0 {
			break
		}
		s, state = s[n:], st
		used += seqCells(seq, cw, st)
		switch c := seq[0]; {
		case c == ansi.ESC:
			if keptSequence(seq, used) {
				b.WriteString(markEnd(seq))
			}
		case c < 0x20 || c == 0x7f:
		case c < 0x80:
			b.WriteString(seq)
		default:
			for _, r := range seq {
				switch {
				case r >= 0x80 && r <= 0x9f:
				case r == 0x2028 || r == 0x2029:
					b.WriteByte(' ')
				default:
					b.WriteRune(r)
				}
			}
		}
	}
	return b.String()
}

// cleanLine reports whether a valid UTF-8 line has nothing screenLine
// would take out, without building a new one.
func cleanLine(s string) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == ansi.ESC:
			j := i + 2
			if j > len(s) || s[i+1] != '[' {
				return false
			}
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
				j++
			}
			if j == len(s) || s[j] != 'm' {
				return false
			}
			i = j
		case c < 0x20 || c == 0x7f:
			return false
		case c == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f:
			return false // a C1 control
		case c == 0xe2 && i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xa8 || s[i+2] == 0xa9):
			return false // a line or paragraph separator
		}
	}
	return true
}

// markEnd is a kept mark ended the way every terminal ends a string: one
// that ends with the 8-bit string terminator written as a character
// (U+009C) ends with ESC \ instead. Terminals that end a string only with
// BEL or ESC \ would otherwise read on through the rest of the line and the
// rows after it, which would never be drawn.
func markEnd(seq string) string {
	if strings.HasSuffix(seq, "\u009c") {
		return seq[:len(seq)-len("\u009c")] + "\x1b\\"
	}
	return seq
}

// keptSequence reports whether an escape sequence may stay in a line that
// has taken used cells before it: a colour (SGR), the column the line has
// reached on the same row (CHA to used+1), an erase from the cursor to the
// end of the row (EL with no parameter or 0), or a mark (OSC 133, a
// hyperlink) that ends, which markEnd ends with ESC \ where it ends with
// U+009C.
func keptSequence(seq string, used int) bool {
	if len(seq) < 3 {
		return false
	}
	switch seq[1] {
	case '[':
		body := seq[2 : len(seq)-1]
		for i := 0; i < len(body); i++ {
			if c := body[i]; !(c >= '0' && c <= '9' || c == ';' || c == ':') {
				return false
			}
		}
		switch seq[len(seq)-1] {
		case 'm':
			return true
		case 'K':
			// An erase of the row's start or of the whole row would take
			// what the line has drawn before it.
			return body == "" || body == "0"
		case 'G':
			// A move further on would put what follows past where the
			// line was measured to, and could wrap it; one back would draw
			// what follows over what the line holds. Only a move to where
			// the line has reached by its measure stays: it lines up what
			// follows in a terminal that drew the line narrower.
			col, ok := chaColumn(body)
			return ok && col-1 == used
		}
	case ']':
		ends := strings.HasSuffix(seq, "\x07") || strings.HasSuffix(seq, "\x1b\\") || strings.HasSuffix(seq, "\u009c")
		return ends && (strings.HasPrefix(seq, "\x1b]133;") || strings.HasPrefix(seq, "\x1b]8;"))
	}
	return false
}

// chaColumn is the column (from 1) a CHA's parameters move to: none or 0
// is the first. ok is false for more than one parameter.
func chaColumn(body string) (col int, ok bool) {
	col = 0
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		if col < 1<<20 {
			col = col*10 + int(c-'0')
		}
	}
	return max(col, 1), true
}
