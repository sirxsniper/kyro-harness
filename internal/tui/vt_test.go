package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// vtTerm is a small model of a terminal, for checking what reaches it: a
// grid of cells, a cursor that wraps after the last column and scrolls at
// the bottom row, the escape sequences the renderer, or anything written
// past it, can send, and an alternate screen of its own: entering it keeps
// what the normal screen shows and its cursor, leaving it puts them back.
// Rows the normal screen scrolls off its top go into its scrollback, which
// an erase of the saved lines (CSI 3 J) empties.
// It counts what Kyro never means to happen on the full window: a
// character that wraps onto the next row, and the screen scrolling.
//
// Widths are counted as macOS Terminal and iTerm2 count them, character by
// character (wcwidth): East Asian wide characters and emoji 2, ambiguous
// ones 1, combining marks and joiners 0, each narrow character followed
// by VS16 2, in a joined emoji too; a joined emoji takes the cells of all
// its parts. With compose
// set, it counts as terminals that draw a whole cluster as one character
// do, as the screen's own measure does.
type vtTerm struct {
	cols, rows  int
	grid        [][]vtCell
	x, y        int
	wrapNext    bool // the last column is written: the next character goes on the next row
	top, bottom int  // the scrolling region
	noWrap      bool
	saveX       int
	saveY       int
	compose     bool
	esc         []byte // an escape sequence being read
	text        []byte // printable text not drawn yet (a cluster may go on)
	scrolls     int    // rows the screen scrolled up
	wraps       int    // characters that wrapped onto the next row
	syncDepth   int    // synchronised output begun and not ended
	syncs       int    // frames drawn in synchronised output
	strays      []string
	alt         bool       // on the alternate screen
	normal      [][]vtCell // what the normal screen shows, while on the alternate one
	normalX     int        // the normal screen's cursor, while on the alternate one
	normalY     int
	history     []string // the scrollback: rows the normal screen scrolled off its top
}

type vtCell struct {
	s    string // the cluster drawn, "" for blank
	cont bool   // the second cell of a wide character
}

func newVT(cols, rows int) *vtTerm {
	t := &vtTerm{cols: cols, rows: rows}
	t.resize(cols, rows)
	return t
}

// resize changes the window, keeping the top left of what it shows, as
// terminals do on the alternate screen.
func (t *vtTerm) resize(cols, rows int) {
	g := make([][]vtCell, rows)
	for y := range g {
		g[y] = make([]vtCell, cols)
		if y < len(t.grid) {
			copy(g[y], t.grid[y])
		}
	}
	t.grid, t.cols, t.rows = g, cols, rows
	t.top, t.bottom = 0, rows-1
	t.x, t.y = min(t.x, cols-1), min(t.y, rows-1)
	t.wrapNext = false
}

// shorten makes the window rows tall as terminals do on the normal screen:
// the bottom row stays where it is, and the rows above the new top go into
// the scrollback.
func (t *vtTerm) shorten(rows int) {
	k := t.rows - rows
	for y := range k {
		t.history = append(t.history, t.rowText(y))
	}
	t.grid, t.rows = t.grid[k:], rows
	t.top, t.bottom = 0, rows-1
	t.y = max(t.y-k, 0)
	t.wrapNext = false
}

func (t *vtTerm) Write(p []byte) (int, error) {
	for _, c := range p {
		t.byteIn(c)
	}
	t.flushText()
	return len(p), nil
}

func (t *vtTerm) byteIn(c byte) {
	if len(t.esc) > 0 {
		t.escIn(c)
		return
	}
	switch {
	case c == 0x1b:
		t.flushText()
		t.esc = append(t.esc[:0], c)
	case c < 0x20 || c == 0x7f:
		t.flushText()
		t.control(c)
	default:
		t.text = append(t.text, c)
	}
}

// escIn reads one byte of an escape sequence and carries it out once whole.
func (t *vtTerm) escIn(c byte) {
	t.esc = append(t.esc, c)
	seq := t.esc
	if len(seq) == 2 {
		switch c {
		case '[', ']', 'P', 'X', '^', '_', '(', ')', '*', '+', '#', '%':
			return // more to come
		}
		t.escape(c)
		t.esc = t.esc[:0]
		return
	}
	switch seq[1] {
	case '[':
		if c < 0x20 {
			// A control inside a CSI sequence is carried out at once.
			t.esc = t.esc[:len(t.esc)-1]
			t.control(c)
			return
		}
		if c >= 0x40 && c <= 0x7e {
			t.csi(string(seq[2:len(seq)-1]), c)
			t.esc = t.esc[:0]
		}
	case ']', 'P', 'X', '^', '_':
		// A string: ends with BEL (OSC) or ESC \.
		if seq[1] == ']' && c == 0x07 || len(seq) >= 2 && seq[len(seq)-2] == 0x1b && c == '\\' {
			t.esc = t.esc[:0]
		}
	default:
		t.esc = t.esc[:0] // a charset designation: one byte more
	}
}

func (t *vtTerm) escape(c byte) {
	switch c {
	case '7':
		t.saveX, t.saveY = t.x, t.y
	case '8':
		t.x, t.y, t.wrapNext = t.saveX, t.saveY, false
	case 'D':
		t.lineFeed()
	case 'E':
		t.x = 0
		t.lineFeed()
	case 'M':
		t.reverseIndex()
	case 'c':
		t.strays = append(t.strays, "a full reset")
		t.erase(0, 0, t.rows-1, t.cols-1)
		t.x, t.y, t.top, t.bottom = 0, 0, 0, t.rows-1
	}
}

func (t *vtTerm) control(c byte) {
	switch c {
	case '\r':
		t.x, t.wrapNext = 0, false
	case '\n', 0x0b, 0x0c:
		t.lineFeed()
	case '\b':
		if t.wrapNext {
			t.wrapNext = false
		} else if t.x > 0 {
			t.x--
		}
	case '\t':
		t.x = min((t.x/8+1)*8, t.cols-1)
	}
}

func (t *vtTerm) lineFeed() {
	t.wrapNext = false
	if t.y == t.bottom {
		t.scrollUp(1)
		t.scrolls++
		return
	}
	if t.y < t.rows-1 {
		t.y++
	}
}

func (t *vtTerm) reverseIndex() {
	t.wrapNext = false
	if t.y == t.top {
		t.scrollDown(1)
		return
	}
	if t.y > 0 {
		t.y--
	}
}

func (t *vtTerm) scrollUp(n int) {
	for ; n > 0; n-- {
		if t.top == 0 && !t.alt {
			t.history = append(t.history, t.rowText(0))
		}
		copy(t.grid[t.top:t.bottom], t.grid[t.top+1:t.bottom+1])
		t.grid[t.bottom] = make([]vtCell, t.cols)
	}
}

func (t *vtTerm) scrollDown(n int) {
	for ; n > 0; n-- {
		copy(t.grid[t.top+1:t.bottom+1], t.grid[t.top:t.bottom])
		t.grid[t.top] = make([]vtCell, t.cols)
	}
}

func (t *vtTerm) erase(y0, x0, y1, x1 int) {
	for y := y0; y <= y1; y++ {
		from, to := 0, t.cols-1
		if y == y0 {
			from = x0
		}
		if y == y1 {
			to = x1
		}
		for x := max(from, 0); x <= min(to, t.cols-1); x++ {
			t.grid[y][x] = vtCell{}
		}
	}
}

func vtParams(s string) (private byte, ps []int) {
	if s != "" && s[0] >= '<' && s[0] <= '?' {
		private, s = s[0], s[1:]
	}
	s = strings.TrimRight(s, " !\"#$%&'()*+,-./")
	for _, f := range strings.Split(s, ";") {
		n, _ := strconv.Atoi(strings.SplitN(f, ":", 2)[0])
		ps = append(ps, n)
	}
	return private, ps
}

func (t *vtTerm) csi(params string, final byte) {
	private, ps := vtParams(params)
	arg := func(i, def int) int {
		if i < len(ps) && ps[i] > 0 {
			return ps[i]
		}
		return def
	}
	clampX := func(x int) int { return max(0, min(x, t.cols-1)) }
	clampY := func(y int) int { return max(0, min(y, t.rows-1)) }
	if strings.ContainsAny(params, "$ ") && final != 'm' {
		return // a request or a cursor shape: nothing on screen
	}
	switch final {
	case 'H', 'f':
		t.y, t.x = clampY(arg(0, 1)-1), clampX(arg(1, 1)-1)
	case 'A':
		t.y = clampY(t.y - arg(0, 1))
	case 'B':
		t.y = clampY(t.y + arg(0, 1))
	case 'C':
		t.x = clampX(t.x + arg(0, 1))
	case 'D':
		t.x = clampX(t.x - arg(0, 1))
	case 'E':
		t.x, t.y = 0, clampY(t.y+arg(0, 1))
	case 'F':
		t.x, t.y = 0, clampY(t.y-arg(0, 1))
	case 'G', '`':
		t.x = clampX(arg(0, 1) - 1)
	case 'd':
		t.y = clampY(arg(0, 1) - 1)
	case 'J':
		switch arg(0, 0) {
		case 0:
			t.erase(t.y, t.x, t.rows-1, t.cols-1)
		case 1:
			t.erase(0, 0, t.y, t.x)
		case 3:
			t.history = nil
		default:
			t.erase(0, 0, t.rows-1, t.cols-1)
		}
	case 'K':
		switch arg(0, 0) {
		case 0:
			t.erase(t.y, t.x, t.y, t.cols-1)
		case 1:
			t.erase(t.y, 0, t.y, t.x)
		default:
			t.erase(t.y, 0, t.y, t.cols-1)
		}
	case 'S':
		t.scrollUp(arg(0, 1))
		t.scrolls += arg(0, 1)
	case 'T':
		t.scrollDown(arg(0, 1))
	case 'r':
		t.top, t.bottom = clampY(arg(0, 1)-1), clampY(arg(1, t.rows)-1)
		t.x, t.y = 0, 0
	case 'L', 'M':
		if t.y < t.top || t.y > t.bottom {
			break
		}
		top := t.top
		t.top = t.y
		if final == 'L' {
			t.scrollDown(arg(0, 1))
		} else {
			t.scrollUp(arg(0, 1))
		}
		t.top = top
	case 'X':
		t.erase(t.y, t.x, t.y, t.x+arg(0, 1)-1)
	case 'P':
		row := t.grid[t.y]
		n := min(arg(0, 1), t.cols-t.x)
		copy(row[t.x:], row[t.x+n:])
		for x := t.cols - n; x < t.cols; x++ {
			row[x] = vtCell{}
		}
	case '@':
		row := t.grid[t.y]
		n := min(arg(0, 1), t.cols-t.x)
		copy(row[t.x+n:], row[t.x:t.cols-n])
		for x := t.x; x < t.x+n; x++ {
			row[x] = vtCell{}
		}
	case 's':
		t.saveX, t.saveY = t.x, t.y
	case 'u':
		t.x, t.y = t.saveX, t.saveY
	case 'h', 'l':
		if private != '?' {
			break
		}
		on := final == 'h'
		for _, p := range ps {
			switch p {
			case 7:
				t.noWrap = !on
			case 47, 1047, 1049:
				t.altScreen(on)
			case 2026:
				if on {
					t.syncDepth++
				} else if t.syncDepth > 0 {
					t.syncDepth--
					t.syncs++
				}
			}
		}
	}
	t.wrapNext = false
}

// altScreen enters or leaves the alternate screen. Entering keeps the
// normal screen's rows and cursor and clears the window; leaving puts them
// back, on the window as it is now.
func (t *vtTerm) altScreen(on bool) {
	if on == t.alt {
		return
	}
	t.alt = on
	if on {
		t.normal = make([][]vtCell, len(t.grid))
		for y := range t.grid {
			t.normal[y] = append([]vtCell(nil), t.grid[y]...)
		}
		t.normalX, t.normalY = t.x, t.y
		t.erase(0, 0, t.rows-1, t.cols-1)
		return
	}
	for y := range t.grid {
		row := make([]vtCell, t.cols)
		if y < len(t.normal) {
			copy(row, t.normal[y])
		}
		t.grid[y] = row
	}
	t.x, t.y = min(t.normalX, t.cols-1), min(t.normalY, t.rows-1)
	t.normal = nil
}

// vtRuneWidth is a character's cells as the character-by-character
// terminals count them (wcwidth): marks, format characters and the
// vowels and finals of Hangul syllables take none; the soft hyphen is
// drawn.
func vtRuneWidth(r rune) int {
	switch {
	case r == 0xad:
		return 1
	case r >= 0x1f1e6 && r <= 0x1f1ff: // the letters of flags: emoji
		return 2
	case r >= 0x1160 && r <= 0x11ff, r >= 0xd7b0 && r <= 0xd7ff:
		return 0
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	}
	return vtCond.RuneWidth(r)
}

var vtCond = &runewidth.Condition{EastAsianWidth: false}

// vtClusterWidth is the cells a cluster takes in the terminal: one
// character after another, or the cluster as one character with compose.
func vtClusterWidth(cl string, compose bool) int {
	if compose {
		return ansi.StringWidth(cl)
	}
	w, prev := 0, -1
	for _, r := range cl {
		rw := vtRuneWidth(r)
		if r == 0xfe0f && prev == 1 {
			w++ // VS16 makes the narrow character before it wide
		}
		w += rw
		prev = rw
	}
	return w
}

// flushText draws the printable text read so far, a cluster at a time.
func (t *vtTerm) flushText() {
	if len(t.text) == 0 {
		return
	}
	s := string(t.text)
	t.text = t.text[:0]
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	for s != "" {
		cl, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cl == "" {
			cl = s[:1]
		}
		s = s[len(cl):]
		r, _ := utf8.DecodeRuneInString(cl)
		switch {
		case r >= 0x80 && r <= 0x9f:
			// A C1 control: these terminals carry some out.
			switch r {
			case 0x84:
				t.lineFeed()
			case 0x85:
				t.x = 0
				t.lineFeed()
			case 0x8d:
				t.reverseIndex()
			}
			continue
		case r == 0x2028 || r == 0x2029:
			t.put(" ", 1)
			continue
		}
		t.put(cl, vtClusterWidth(cl, t.compose))
	}
}

func (t *vtTerm) put(cl string, w int) {
	if w == 0 {
		// Joins the character before it.
		x := t.x - 1
		if t.wrapNext {
			x = t.x
		}
		if x >= 0 {
			for x > 0 && t.grid[t.y][x].cont {
				x--
			}
			t.grid[t.y][x].s += cl
		}
		return
	}
	if t.wrapNext && !t.noWrap {
		t.x = 0
		t.lineFeed()
		t.wraps++
	}
	if t.x+w > t.cols {
		if t.noWrap {
			t.x = max(t.cols-w, 0)
		} else {
			t.x = 0
			t.lineFeed()
			t.wraps++
		}
	}
	row := t.grid[t.y]
	// A wide character written over half of another clears the other half.
	if t.x > 0 && row[t.x].cont {
		row[t.x-1] = vtCell{}
	}
	end := min(t.x+w, t.cols)
	if end < t.cols && row[end].cont {
		row[end] = vtCell{}
	}
	row[t.x] = vtCell{s: cl}
	for x := t.x + 1; x < end; x++ {
		row[x] = vtCell{cont: true}
	}
	t.x = end
	t.wrapNext = false
	if t.x >= t.cols {
		t.x = t.cols - 1
		t.wrapNext = true
	}
}

// vtValid replaces each byte that is not UTF-8 with U+FFFD, as terminals
// draw them.
func vtValid(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteRune(0xfffd)
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// screen is what the window shows, a string a row, blanks as spaces.
func (t *vtTerm) screen() []string {
	out := make([]string, t.rows)
	for y := range t.grid {
		out[y] = t.rowText(y)
	}
	return out
}

// rowText is what row y shows, blanks as spaces.
func (t *vtTerm) rowText(y int) string {
	var b strings.Builder
	for _, c := range t.grid[y] {
		switch {
		case c.cont:
		case c.s == "":
			b.WriteByte(' ')
		default:
			b.WriteString(c.s)
		}
	}
	return b.String()
}

// boxEdgesOff checks the boxes in rows from to to: every row between a
// box's top and its bottom has its left side in column 1, a row with a
// box's left side in column 1 has the matching right side in column cols-2
// and nothing after it, and a box inside it, from column 4, has its left
// side in column 4 and its right side in the column of its top right
// corner on every row. It gives the first row that does not, and what it
// has there.
func (t *vtTerm) boxEdgesOff(from, to int) (int, string) {
	right := map[string]string{"╭": "╮", "│": "│", "╰": "╯"}
	open := false // between a box's top and its bottom
	inner := -1   // the column of the inner box's right side
	for y := max(from, 0); y < min(to, t.rows); y++ {
		row := t.grid[y]
		if len(row) < 6 {
			return -1, ""
		}
		want, ok := right[row[1].s]
		if !ok {
			if open {
				return y, fmt.Sprintf("column 1 holds %q, not the box's left side", row[1].s)
			}
			inner = -1
			continue
		}
		open = row[1].s != "╰"
		if got := row[len(row)-2]; got.s != want {
			return y, fmt.Sprintf("column %d holds %q, not %q", len(row)-2, got.s, want)
		}
		if last := row[len(row)-1]; last.s != "" || last.cont {
			return y, fmt.Sprintf("the last column holds %q", last.s)
		}
		switch row[4].s {
		case "╭":
			inner = -1
			for x := 5; x < len(row)-2; x++ {
				if row[x].s == "╮" {
					inner = x
					break
				}
			}
			if inner < 0 {
				return y, "a box inside it has no top right corner"
			}
		case "│", "╰":
			if inner < 0 {
				break
			}
			if got := row[inner].s; got != right[row[4].s] {
				return y, fmt.Sprintf("the box inside it has %q in column %d, not %q", got, inner, right[row[4].s])
			}
			if row[4].s == "╰" {
				inner = -1
			}
		default:
			if inner >= 0 && row[1].s == "│" {
				return y, fmt.Sprintf("column 4 holds %q, not the left side of the box inside it", row[4].s)
			}
			inner = -1
		}
	}
	return -1, ""
}
