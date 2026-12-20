package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	rw "github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A change's lines keep their code's colours on the red and green bands,
// and the words that changed inside a changed line are lit with a
// stronger fill. Both are worked out from the diff's own rows when they
// are drawn. A run of changed rows is never split between what the printed
// line keeps and what it leaves out (slimTool), so the printed line,
// ctrl+o and a redraw at another width light the same words. A reopened
// session draws a change's counts only, never its diff.
//
// Colours: the highlighter runs down the diff in order as two streams, the
// file as it was (kept and removed rows) and as it is now (kept and added
// rows), so a block comment or a string over several rows colours right on
// both sides. A gap between parts starts both afresh.
//
// Changed words: in each run of removed and added rows, each removed row
// is paired with the added row it became, in order and by likeness, only
// where they are clearly the same line edited. Inside a pair the tokens
// the two do not share, by the same diff that finds the changed lines, are
// lit. Rows with no partner get no marks.

// diffPaint is how one line of a diff is coloured: its code's colours, and
// the parts of its text that changed from the line it pairs with.
type diffPaint struct {
	spans []hlSpan // the code's colours; nil draws the text as before
	hot   [][2]int // the changed words, as byte ranges of the text
}

// diffKind splits a line of a diff into its sign ('+', '-', ' ') and its
// text after the number; 0 for a line that is not one of the file's
// (empty, or a "…" gap).
func diffKind(l string) (byte, string) {
	if l == "" || strings.HasPrefix(strings.TrimSpace(l), "…") {
		return 0, ""
	}
	switch l[0] {
	case '+', '-':
		_, text := splitNum(l[1:])
		return l[0], text
	}
	_, text := splitNum(strings.TrimPrefix(l, " "))
	return ' ', text
}

// changedRow is a removed or an added line of a diff.
func changedRow(l string) bool {
	k, _ := diffKind(l)
	return k == '-' || k == '+'
}

// longRow is how long a row's text may be, in bytes, and still be coloured
// and lit. A longer one (a minified file, a lockfile on one line) is drawn
// plain on its band, as it was before colours: colouring and comparing it
// would cost far more than the one row of it the screen shows.
const longRow = 8 << 10

// pairBudget is how much one diff may spend on finding its changed words,
// from its top down in row order: each pair of lines compared costs the
// product of their token counts. Once it is spent, the pairs after are not
// compared and get no marks, so a huge rewrite costs no more than this.
const pairBudget = 4_000_000

// paintDiff colours every line of a diff for lang ("" leaves the code
// plain) and marks the changed words of its paired rows.
func paintDiff(lines []string, lang string) []diffPaint {
	paint := make([]diffPaint, len(lines))
	var was, now hlState
	for i, l := range lines {
		kind, text := diffKind(l)
		if kind == 0 || len(text) > longRow {
			// a gap, or a row too long to colour: what was open may not be
			// open after it, so both start afresh
			was, now = hlState{}, hlState{}
			continue
		}
		if lang == "" {
			continue
		}
		switch kind {
		case '-':
			paint[i].spans, was = highlight(text, lang, was)
		case '+':
			paint[i].spans, now = highlight(text, lang, now)
		default:
			paint[i].spans, now = highlight(text, lang, now)
			_, was = highlight(text, lang, was)
		}
	}
	budget := pairBudget
	for i := 0; i < len(lines); {
		if !changedRow(lines[i]) {
			i++
			continue
		}
		j := i
		for j < len(lines) && changedRow(lines[j]) {
			j++
		}
		markChanged(lines[i:j], paint[i:j], &budget)
		i = j
	}
	return paint
}

// lineTokens is a changed line cut into the tokens its words are compared
// by, after its indentation, which is never marked.
type lineTokens struct {
	text  string
	list  []string
	at    []int // where each token starts in text
	solid int   // bytes that are not spaces
}

func tokensOf(text string) lineTokens {
	t := lineTokens{text: text}
	i := len(text) - len(strings.TrimLeft(text, " \t"))
	for i < len(text) {
		r, n := utf8.DecodeRuneInString(text[i:])
		j := i + n
		switch c := text[i]; {
		case wideRune(r):
			// Chinese and Japanese have no spaces between words: each wide
			// character (Han, kana, Hangul) is a word of its own, or one
			// changed word in a string would light the whole string
		case wordByte(c) || (c == '%' || c == '$') && j < len(text) && wordByte(text[j]):
			// a word, or a format verb (%d) or variable ($user) whole
			for j < len(text) && wordByte(text[j]) {
				r, n := utf8.DecodeRuneInString(text[j:])
				if wideRune(r) {
					break
				}
				j += n
			}
		case c == ' ' || c == '\t':
			for j < len(text) && (text[j] == ' ' || text[j] == '\t') {
				j++
			}
		}
		t.list, t.at = append(t.list, text[i:j]), append(t.at, i)
		if text[i] != ' ' && text[i] != '\t' {
			t.solid += j - i
		}
		i = j
	}
	return t
}

// wordByte is a byte of a word or a name: letters, digits, _ and every
// byte of a character beyond ASCII.
func wordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// eastAsian measures characters by their East Asian width alone, whatever
// the locale says of the ambiguous ones.
var eastAsian = &rw.Condition{StrictEmojiNeutral: true}

// wideRune is an East Asian wide or fullwidth character, two cells wide:
// Han, kana, Hangul and their punctuation.
func wideRune(r rune) bool { return r >= 0x1100 && eastAsian.RuneWidth(r) == 2 }

// likeness is how much of two versions of a line is kept: the bytes of
// their shared tokens that are not spaces, over those of the longer one.
// keptA and keptB mark the shared tokens.
func likeness(a, b lineTokens) (float64, []bool, []bool) {
	if a.solid == 0 || b.solid == 0 {
		return 0, nil, nil
	}
	inA, inB := tools.SameTokens(a.list, b.list)
	kept := 0
	for k, in := range inA {
		if in && a.list[k][0] != ' ' && a.list[k][0] != '\t' {
			kept += len(a.list[k])
		}
	}
	return float64(kept) / float64(max(a.solid, b.solid)), inA, inB
}

// pairLike is how alike a removed and an added line must be to be taken
// as the same line edited: half of the longer one kept.
const pairLike = 0.5

// pairBand is how far a removed row's partner is looked for: among the
// added rows as far through their run as it is through the removed ones,
// give or take this many. A big rewrite then costs a few rows each.
const pairBand = 12

// markChanged pairs the removed and added rows of one run and marks the
// changed words of each pair, spending budget on the pairs it compares.
func markChanged(lines []string, paint []diffPaint, budget *int) {
	var gone, came []int // the run's removed and added rows, in order
	for i, l := range lines {
		if l[0] == '-' {
			gone = append(gone, i)
		} else {
			came = append(came, i)
		}
	}
	n, m := len(gone), len(came)
	if n == 0 || m == 0 {
		return
	}
	toks := make([]lineTokens, len(lines))
	for i, l := range lines {
		if _, text := diffKind(l); len(text) <= longRow {
			toks[i] = tokensOf(text) // a longer row stays empty: no marks
		}
	}
	// Each pair that could be the same line edited, row by row of the
	// removed ones, with the most a chain of such pairs, in order on both
	// sides, can keep when it ends in this one.
	type pair struct {
		i, j     int // the removed and the added row, by place in gone and came
		inA, inB []bool
		total    float64
		prev     int // the pair before it in that chain, -1 for none
	}
	var pairs []pair
	// best is a Fenwick tree over the added rows: best[x] is the pair with
	// the greatest total among those it covers, -1 for none. It holds the
	// pairs of the removed rows before the one being looked at, so a chain
	// only ever goes down both sides.
	best := make([]int, m+1)
	for x := range best {
		best[x] = -1
	}
	before := func(j int) int { // the best pair whose added row is before j
		b := -1
		for x := j; x > 0; x -= x & -x {
			if c := best[x]; c >= 0 && (b < 0 || pairs[c].total > pairs[b].total) {
				b = c
			}
		}
		return b
	}
	for i := 0; i < n; i++ {
		a, from := toks[gone[i]], len(pairs)
		mid := i * m / n
		for j := max(mid-pairBand, 0); j <= min(mid+pairBand, m-1); j++ {
			b := toks[came[j]]
			if a.solid == 0 || b.solid == 0 || float64(min(a.solid, b.solid)) < pairLike*float64(max(a.solid, b.solid)) {
				continue // too unlike in length to keep half: not compared
			}
			cost := len(a.list) * len(b.list)
			if cost > *budget {
				*budget = 0
				break
			}
			*budget -= cost
			like, inA, inB := likeness(a, b)
			if like < pairLike {
				continue
			}
			p := pair{i: i, j: j, inA: inA, inB: inB, total: like, prev: before(j)}
			if p.prev >= 0 {
				p.total += pairs[p.prev].total
			}
			pairs = append(pairs, p)
		}
		for c := from; c < len(pairs); c++ {
			for x := pairs[c].j + 1; x <= m; x += x & -x {
				if b := best[x]; b < 0 || pairs[c].total > pairs[b].total {
					best[x] = c
				}
			}
		}
	}
	end := -1 // the pair the best chain ends in
	for c := range pairs {
		if end < 0 || pairs[c].total > pairs[end].total {
			end = c
		}
	}
	for c := end; c >= 0; c = pairs[c].prev {
		p := pairs[c]
		paint[gone[p.i]].hot = hotRanges(toks[gone[p.i]], p.inA)
		paint[came[p.j]].hot = hotRanges(toks[came[p.j]], p.inB)
	}
}

// hotRanges are the byte ranges of the tokens of t not kept, joined where
// only a little punctuation or a space lies between them, so "Unix() +
// 3600" reads as one change rather than three. A range is then widened to
// whole brackets (wholeBrackets), so "Add(time.Hour)" is lit with its ")".
func hotRanges(t lineTokens, kept []bool) [][2]int {
	var out [][2]int
	for k, in := range kept {
		if in {
			continue
		}
		from, to := t.at[k], t.at[k]+len(t.list[k])
		if n := len(out); n > 0 && (out[n-1][1] == from || from-out[n-1][1] <= 2 && !hasWord(t.text[out[n-1][1]:from])) {
			out[n-1][1] = to
			continue
		}
		out = append(out, [2]int{from, to})
	}
	joined := out[:0]
	for _, r := range out {
		r = wholeBrackets(t.text, r)
		if n := len(joined); n > 0 && r[0] <= joined[n-1][1] {
			joined[n-1][1] = max(joined[n-1][1], r[1]) // widened into the one before
			continue
		}
		joined = append(joined, r)
	}
	return joined
}

// closer is the bracket that closes each opening one.
var closer = map[byte]byte{'(': ')', '[': ']', '{': '}'}

// wholeBrackets widens the range r of text over the brackets it leaves
// half done: one it opens and does not close takes in its closer when that
// follows straight after, with only spaces between, and one it closes that
// was opened straight before it takes in that opener.
func wholeBrackets(text string, r [2]int) [2]int {
	var open, shut []byte // what r opens and does not close (innermost last), and closes unopened (innermost first)
	for i := r[0]; i < r[1]; i++ {
		switch c := text[i]; c {
		case '(', '[', '{':
			open = append(open, c)
		case ')', ']', '}':
			if n := len(open); n > 0 && closer[open[n-1]] == c {
				open = open[:n-1]
			} else {
				shut = append(shut, c)
			}
		}
	}
	for n := len(open); n > 0; n-- {
		at := r[1]
		for at < len(text) && text[at] == ' ' {
			at++
		}
		if at == len(text) || text[at] != closer[open[n-1]] {
			break
		}
		r[1] = at + 1
	}
	for _, c := range shut {
		at := r[0] - 1
		for at >= 0 && text[at] == ' ' {
			at--
		}
		if at < 0 || closer[text[at]] != c {
			break
		}
		r[0] = at
	}
	return r
}

func hasWord(s string) bool {
	for i := 0; i < len(s); i++ {
		if wordByte(s[i]) {
			return true
		}
	}
	return false
}

// empty is a paint that draws the text as it was drawn before colours.
func (p diffPaint) empty() bool { return p.spans == nil && len(p.hot) == 0 }

// pieces hands out the paint of the pieces of a line drawn on rows of
// their own (ctrl+o's ↳ rows), in order. It carries its place in the spans
// and the lit ranges from one piece to the next, so a long line cut into
// many pieces is walked once, not once a piece.
type pieces struct {
	p    diffPaint
	span int // the first span that may reach into the next piece
	at   int // where that span starts in the text
	hot  int // the first lit range that may reach into the next piece
}

// next is the paint of text[from:to], the piece after the last one asked
// for.
func (s *pieces) next(from, to int) diffPaint {
	var q diffPaint
	if s.p.spans != nil {
		q.spans = []hlSpan{}
		for ; s.span < len(s.p.spans); s.span++ {
			sp := s.p.spans[s.span]
			if a, b := max(s.at, from), min(s.at+len(sp.text), to); a < b {
				q.spans = append(q.spans, hlSpan{sp.text[a-s.at : b-s.at], sp.kind})
			}
			if s.at+len(sp.text) > to {
				break // it goes on into the next piece
			}
			s.at += len(sp.text)
		}
	}
	for ; s.hot < len(s.p.hot); s.hot++ {
		r := s.p.hot[s.hot]
		if a, b := max(r[0], from), min(r[1], to); a < b {
			q.hot = append(q.hot, [2]int{a - from, b - from})
		}
		if r[1] > to {
			break
		}
	}
	return q
}

// litStyle is how a changed word is drawn: s on the word fill hot. On 16
// colours, which have no fills to spare, the word is reversed, as the
// pills are; on 256 it is in the text colour, as the code's colours are
// too few to read on every fill.
func litStyle(s lipgloss.Style, hot lipgloss.TerminalColor) lipgloss.Style {
	switch lipgloss.ColorProfile() {
	case termenv.ANSI:
		s = s.Reverse(true)
	case termenv.ANSI256:
		s = s.Foreground(cText)
	}
	return s.Background(hot)
}

// render draws text[from:to] with p's colours on top of plain: each piece
// of code in its colour, on bg, and the changed words on hot. A nil bg
// leaves the terminal's own background.
func (p diffPaint) render(text string, from, to int, plain lipgloss.Style, bg, hot lipgloss.TerminalColor) string {
	if from >= to {
		return ""
	}
	kinds := make([]hlKind, to-from) // of text[from:to] only
	if p.spans != nil {
		at := 0
		for _, sp := range p.spans {
			if at >= to {
				break
			}
			for k := max(at, from); k < min(at+len(sp.text), to); k++ {
				kinds[k-from] = sp.kind
			}
			at += len(sp.text)
		}
	}
	lit := make([]bool, to-from)
	for _, r := range p.hot {
		for k := max(r[0], from); k < min(r[1], to); k++ {
			lit[k-from] = true
		}
	}
	style := func(k hlKind, h bool) lipgloss.Style {
		s := plain
		if p.spans != nil {
			s = hlStyle(k)
		}
		switch {
		case h && hot != nil:
			s = litStyle(s, hot)
		case bg != nil:
			if p.spans != nil && !readable256(s.GetForeground(), bg) {
				s = s.Foreground(cText) // a code colour 256 colours cannot show on the band
			}
			s = s.Background(bg)
		}
		return s
	}
	var b strings.Builder
	for i := 0; i < to-from; {
		j := i + 1
		for j < to-from && kinds[j] == kinds[i] && lit[j] == lit[i] {
			j++
		}
		b.WriteString(style(kinds[i], lit[i]).Render(text[from+i : from+j]))
		i = j
	}
	return b.String()
}

// fit draws text with p's colours in room cells: cut with "…" when it is
// longer, and, with fill, the rest of the room in plain (the band) when it
// is shorter. A changed word cut off at the edge leaves the "…" lit, so the
// row still shows that something changed past it.
func (p diffPaint) fit(text string, room int, fill bool, plain lipgloss.Style, bg, hot lipgloss.TerminalColor) string {
	room = max(room, 8)
	end, tail := len(text), ""
	if cellWidth(text) > room {
		end, _ = takeCells(text, room-1, false)
		tail = "…"
	}
	out := p.render(text, 0, end, plain, bg, hot)
	if tail != "" {
		st := plain
		if hot != nil && len(p.hot) > 0 && p.hot[len(p.hot)-1][1] > end {
			st = litStyle(plain, hot)
		}
		out += st.Render(tail)
	}
	if fill {
		if gap := room - cellWidth(text[:end]) - cellWidth(tail); gap > 0 {
			out += plain.Render(strings.Repeat(" ", gap))
		}
	}
	return out
}

// onto carries p's marks onto rows that show text again in another layout
// (wrapped at spaces, runs of spaces made one, cut with "…"): each
// character of the rows is matched to the next same one of text. It is for
// text drawn without code colours, so only the marks are carried.
func (p diffPaint) onto(text string, rows []string) []diffPaint {
	lit := func(i int) bool {
		for _, r := range p.hot {
			if i >= r[0] && i < r[1] {
				return true
			}
		}
		return false
	}
	out := make([]diffPaint, len(rows))
	at := 0 // where in text the next character is looked for
	for k, row := range rows {
		var hot [][2]int
		mark := func(i, n int) {
			if h := len(hot); h > 0 && hot[h-1][1] == i {
				hot[h-1][1] = i + n
				return
			}
			hot = append(hot, [2]int{i, i + n})
		}
		for i := 0; i < len(row); {
			_, n := utf8.DecodeRuneInString(row[i:])
			c := row[i : i+n]
			if c == " " {
				if at < len(text) && (text[at] == ' ' || text[at] == '\t') && lit(at) {
					mark(i, n)
				}
				for at < len(text) && (text[at] == ' ' || text[at] == '\t') {
					at++
				}
			} else if j := strings.Index(text[at:], c); j >= 0 && strings.TrimSpace(text[at:at+j]) == "" {
				if lit(at + j) {
					mark(i, n)
				}
				at += j + n
			}
			i += n
		}
		out[k].hot = hot
	}
	return out
}
