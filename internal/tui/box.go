package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// boxLook is how a box with a rounded border is drawn: the colour of the
// border, the width inside it (the padding with it), the padding at the
// sides of the text and above and below it, the spaces before the box, and
// the column of the screen the box's line starts at (from 1), or 0 where
// that is not known.
type boxLook struct {
	border       lipgloss.TerminalColor
	width        int
	padX, padY   int
	margin, from int
	// flow, when set, paints the border cell by cell round its loop in
	// place of border (the message box in Bypass).
	flow *flowPaint
}

// draw is body in the box, laid out by the measure the renderer cuts by
// (cells): a row wider than the room for the text is wrapped to it, and
// every row is padded to it, so each row ends with the right border in the
// same column whatever it holds. A box laid out by another measure pads a
// joined emoji, a skin tone or a flag as narrower than terminals draw it,
// and the row goes past the window's edge, where its border is cut off.
// Where the box's column is known, a row terminals draw at different
// widths moves to the right border's column before it, so the border lines
// up in those that draw the row narrower too. So does a row ending in a
// mark that joins the padding after it into one cluster (tea.JoinsNext),
// which those terminals draw a cell narrower with its padding.
func (bx boxLook) draw(body string) string {
	width := max(bx.width, 2*bx.padX+1)
	room := width - 2*bx.padX
	edge := lipgloss.NewStyle().Foreground(bx.border)
	lead := strings.Repeat(" ", bx.margin)
	side, wall := strings.Repeat(" ", bx.padX), edge.Render("│")
	rows := boxRows(body, room)
	// The border's cells, numbered round from the top left corner: the top
	// row, down the right wall, the bottom row from the right and up the
	// left wall. A plain box draws them in one colour.
	n := len(rows) + 2*bx.padY
	loop := 2*(width+2) + 2*n
	top := func() string { return edge.Render("╭" + strings.Repeat("─", width) + "╮") }
	bottom := func() string { return edge.Render("╰" + strings.Repeat("─", width) + "╯") }
	left := func(int) string { return wall }
	right := func(int) string { return wall }
	if f := bx.flow; f != nil {
		top = func() string { return f.paintRun([]rune("╭"+strings.Repeat("─", width)+"╮"), 0, loop, false) }
		right = func(r int) string { return f.paintRun([]rune("│"), width+2+r, loop, false) }
		bottom = func() string {
			return f.paintRun([]rune("╰"+strings.Repeat("─", width)+"╯"), width+2+n, loop, true)
		}
		left = func(r int) string { return f.paintRun([]rune("│"), 2*(width+2)+n+(n-1-r), loop, false) }
	}
	var b strings.Builder
	b.WriteString(lead + top())
	at := 0 // the row inside the border
	blank := func() string {
		at++
		return "\n" + lead + left(at-1) + strings.Repeat(" ", width) + right(at-1)
	}
	for range bx.padY {
		b.WriteString(blank())
	}
	for _, row := range rows {
		// Measured once for the padding and the move to the border's
		// column both, as boxes are drawn on every frame.
		lo, hi := tea.CellRange(row)
		uneven := lo != hi || tea.JoinsNext(row)
		row = lead + left(at) + side + row + strings.Repeat(" ", room-hi) + side
		if bx.from > 0 && uneven {
			row += ansi.CursorHorizontalAbsolute(bx.from + bx.margin + width + 1)
		}
		b.WriteString("\n" + row + right(at))
		at++
	}
	for range bx.padY {
		b.WriteString(blank())
	}
	b.WriteString("\n" + lead + bottom())
	return b.String()
}

// boxRows is body as rows of at most room cells: tabs become four spaces,
// and a row wider than room is wrapped by boxWrap.
func boxRows(body string, room int) []string {
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\t", "    ")
	var out []string
	for _, row := range strings.Split(body, "\n") {
		if cells(row) <= room {
			out = append(out, row)
			continue
		}
		for _, r := range boxWrap(row, room) {
			out = append(out, cutTo(r, room, ""))
		}
	}
	return out
}

// boxWrap breaks a row wider than w cells into rows of at most w as
// lipgloss wraps the rows of a box, but by cells: at a space, or after a
// hyphen. The spaces where it breaks go and every
// other run of spaces stays, so the columns of a table and the gaps between
// words keep their width whatever the window. A space drawn in reverse, on
// a background or underlined belongs to the word it is in. A word longer
// than w is broken where it reaches the edge. A style that runs over a
// break is closed at the end of the row and opened again on the next.
func boxWrap(s string, w int) []string {
	var rows []string
	var line, word, space strings.Builder
	lineW, wordW, spaceW := 0, 0, 0
	active := "" // the styles in force where line starts
	var p pen
	addSpace := func() {
		line.WriteString(space.String())
		lineW += spaceW
		space.Reset()
		spaceW = 0
	}
	addWord := func() {
		if word.Len() == 0 {
			return
		}
		addSpace()
		line.WriteString(word.String())
		lineW += wordW
		word.Reset()
		wordW = 0
	}
	endRow := func() {
		body := line.String()
		next := sgrAfter(active, body)
		row := active + body
		if next != "" {
			row += "\x1b[0m"
		}
		rows = append(rows, row)
		active = next
		line.Reset()
		lineW = 0
		space.Reset() // the spaces where the row breaks go
		spaceW = 0
	}
	var state byte
	for s != "" {
		seq, _, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			break
		}
		s = s[n:]
		c := cells(seq)
		switch {
		case c == 0:
			p.read(seq)
			word.WriteString(seq) // a style goes with the word after it
			continue
		case seq == " " && !p.shows():
			addWord()
			space.WriteByte(' ')
			spaceW++
			continue
		case seq == "-":
			addSpace()
			if lineW+wordW+1 <= w {
				addWord()
				line.WriteByte('-')
				lineW++
				continue
			}
		}
		if wordW+c > w {
			addWord() // longer than a row: broken where it reaches the edge
		}
		word.WriteString(seq)
		wordW += c
		if lineW+spaceW+wordW > w {
			if lineW == 0 {
				space.Reset() // spaces before a word that fills the row go, not a row of their own
				spaceW = 0
			} else {
				endRow()
			}
		}
	}
	if wordW == 0 {
		if lineW+spaceW > w {
			space.Reset()
			spaceW = 0
		} else {
			addSpace()
		}
	}
	addWord()
	endRow()
	return rows
}

// pen is what a row's styles do to a space drawn now: show it in reverse,
// on a background or underlined.
type pen struct{ reverse, bg, under bool }

func (p pen) shows() bool { return p.reverse || p.bg || p.under }

// read follows one escape sequence of a row: an SGR changes the pen.
func (p *pen) read(seq string) {
	if len(seq) < 3 || seq[1] != '[' || seq[len(seq)-1] != 'm' {
		return
	}
	params := strings.Split(seq[2:len(seq)-1], ";")
	for i := 0; i < len(params); i++ {
		f, sub, _ := strings.Cut(params[i], ":")
		switch f {
		case "", "0":
			*p = pen{}
		case "7":
			p.reverse = true
		case "27":
			p.reverse = false
		case "4":
			p.under = sub != "0"
		case "21":
			p.under = true
		case "24":
			p.under = false
		case "49":
			p.bg = false
		case "38", "48", "58":
			p.bg = p.bg || f == "48"
			if sub == "" && i+1 < len(params) { // the colour's own parameters follow
				switch params[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		default:
			if n, err := strconv.Atoi(f); err == nil && (n >= 40 && n <= 47 || n >= 100 && n <= 107) {
				p.bg = true
			}
		}
	}
}

// textRowsIn is the rows of a text field's view wrapped again to w cells by
// the screen's measure. A field wraps by a measure of its own, which counts
// a joined emoji, a skin tone or a flag narrower than terminals draw them,
// so a row it fills can be wider than its box: such a row loses the spaces
// that pad it and is broken where it reaches w, so what was typed is
// wrapped, never cut. shown, when not empty, is the same view with the
// cursor showing: a row keeps as many cells as it has there, so a hidden
// cursor, drawn as a plain space, is not taken for padding.
func textRowsIn(view, shown string, w int) string {
	rows := strings.Split(view, "\n")
	var held []string
	if shown != "" {
		held = strings.Split(shown, "\n")
	}
	out := make([]string, 0, len(rows))
	for i, r := range rows {
		if cells(r) > w {
			cut := strings.TrimRight(r, " ")
			if i < len(held) {
				if keep, n := cells(strings.TrimRight(held[i], " ")), cells(cut); keep > n {
					cut += strings.Repeat(" ", keep-n)
				}
			}
			r = cut
		}
		if cells(r) <= w {
			out = append(out, r)
			continue
		}
		out = append(out, hardCells(r, w)...)
	}
	return strings.Join(out, "\n")
}

// inputText is the input's text as its box shows it, wrapped to w cells by
// the screen's measure. The cursor is a cell drawn in reverse while it
// shows and a plain space while it is hidden, so a row broken again keeps
// the rows it has while the cursor shows: the box is as tall in both
// halves of a blink, and the rows above it stay where they are.
func (m *model) inputText(w int) string {
	view := m.taView()
	if !m.ta.Cursor.Blink || cellWidth(view) <= w {
		return textRowsIn(view, "", w)
	}
	shown := m.ta
	shown.Cursor.Blink = false
	return textRowsIn(view, shown.View(), w)
}

// placeKey is what the empty message box's view is drawn from: the
// placeholder, the box's size, the cursor and the terminal's colours.
type placeKey struct {
	text         string
	w, h         int
	blink, focus bool
	mode         cursor.Mode
	profile      termenv.Profile
	dark         bool
}

// taView is the message's text as the textarea draws it. While the message
// is empty the textarea lays its placeholder out afresh on every call,
// wrapping it with a parser of its own: a frame comes with every piece the
// model writes, so that view is kept and drawn again only when something
// it is drawn from changed.
func (m *model) taView() string {
	if m.ta.Value() != "" || m.ta.Placeholder == "" {
		return m.ta.View()
	}
	key := placeKey{text: m.ta.Placeholder, w: m.ta.Width(), h: m.ta.Height(), blink: m.ta.Cursor.Blink, focus: m.ta.Focused(), mode: m.ta.Cursor.Mode(), profile: lipgloss.ColorProfile(), dark: lipgloss.HasDarkBackground()}
	if m.bx.place == "" || m.bx.placeKey != key {
		m.bx.placeKey, m.bx.place = key, m.ta.View()
	}
	return m.bx.place
}

// msgKey is what the message box is drawn from: its body, its look and, in
// Bypass, the border's palette and how far it has flowed, with the
// terminal's colours.
type msgKey struct {
	body    string
	look    boxLook // with flow left out
	pal     *flowPalette
	phase   int
	profile termenv.Profile
	dark    bool
}

// drawMessage is the message box with body in it, drawn again only when
// something it is drawn from changed: the frame comes with every piece the
// model writes, and the box changes with a key, a blink of the cursor and
// a step of its border.
func (m *model) drawMessage(box boxLook, body string) string {
	key := msgKey{body: body, look: box, profile: lipgloss.ColorProfile(), dark: lipgloss.HasDarkBackground()}
	key.look.flow = nil
	if f := box.flow; f != nil {
		key.pal, key.phase = f.pal, f.phase
	}
	if m.bx.box == "" || m.bx.msgKey != key {
		m.bx.msgKey, m.bx.box = key, box.draw(body)
	}
	return m.bx.box
}

// leftBar draws a bar in colour c down the left of each line of body, with
// a space after it, as a document shown before a question is marked.
func leftBar(body string, c lipgloss.TerminalColor) string {
	bar := lipgloss.NewStyle().Foreground(c).Render("┃") + " "
	rows := strings.Split(strings.ReplaceAll(body, "\t", "    "), "\n")
	for i, r := range rows {
		rows[i] = bar + r
	}
	return strings.Join(rows, "\n")
}
