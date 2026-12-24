package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The mouse in the full window. Dragging in the conversation selects its
// text, drawn by Kyro on the selection band; the sidebar is never part of
// it. Letting go copies what was selected as plain text, the way /copy
// does. Held past the top or the bottom of the conversation, the drag
// scrolls it. The scrollbar takes a click (the view jumps there) and a
// drag. A click that does not move opens the link under it. A click in the
// message puts its cursor there.

// selPoint is a cell of the conversation: a line of it as rendered and a
// column.
type selPoint struct{ line, col int }

// before reports whether p comes before q.
func (p selPoint) before(q selPoint) bool {
	return p.line < q.line || p.line == q.line && p.col < q.col
}

// selection is what the mouse is doing in the full window.
type selection struct {
	pressed  bool     // the left button is down
	at       [2]int   // where it went down, x and y
	dragging bool     // it went down in the conversation: a drag selects
	from, to selPoint // where the drag started and where it is now
	shown    bool     // the drag moved: from to to is selected and drawn
	pass     int      // the rendering the lines were selected in
	x, y     int      // where the pointer is
	edge     int      // -1 above the conversation, 1 below it, 0 in it
	ticking  bool     // a tick that scrolls at the edge is on its way
	bar      bool     // the scrollbar is being dragged
	grab     int      // the row of its thumb the drag holds
}

// selEdgeMsg scrolls a drag held past the conversation's top or bottom.
type selEdgeMsg struct{}

// edgeEvery is how often a drag held past the edge scrolls a line.
const edgeEvery = 50 * time.Millisecond

// wheelLines is how far one turn of the wheel scrolls; with Alt held, five
// times as far.
const wheelLines = 3

// fullMouse handles the mouse in the full window: the wheel scrolls, a
// drag in the conversation selects and copies, the scrollbar jumps and
// drags, a click on a link opens it, and a click on a chip of the status
// bar turns its option off.
func (m *model) fullMouse(msg tea.MouseMsg) tea.Cmd {
	s := &m.fv.sel
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		n := wheelLines
		if msg.Alt {
			n *= 5
		}
		if msg.Button == tea.MouseButtonWheelUp {
			n = -n
		}
		m.scroll(n)
		if s.dragging {
			m.dragTo(s.x, s.y)
		}
		return nil
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		return m.mouseDown(msg.X, msg.Y)
	case msg.Action == tea.MouseActionMotion:
		// A move with no button held (the Windows console reports those)
		// does nothing.
		if !s.pressed || msg.Button != tea.MouseButtonLeft {
			return nil
		}
		if s.bar {
			m.barTo(msg.Y)
			return nil
		}
		if s.dragging {
			m.dragTo(msg.X, msg.Y)
			return m.edgeTick()
		}
	case msg.Action == tea.MouseActionRelease:
		return m.mouseUp(msg.X, msg.Y)
	}
	return nil
}

// mouseDown starts what a press of the left button starts.
func (m *model) mouseDown(x, y int) tea.Cmd {
	fv := &m.fv
	s := &fv.sel
	*s = selection{pressed: true, at: [2]int{x, y}, x: x, y: y, ticking: s.ticking}
	if c := m.chipAt(x, y); c != "" {
		s.pressed = false
		return m.clickChip(x, y)
	}
	if cmd, ok := m.clickFold(x, y); ok {
		s.pressed = false // the folded output opens; nothing is selected
		return cmd
	}
	if m.clickMessage(x, y) {
		s.pressed = false // a drag from here selects nothing
		return m.refreshMention()
	}
	row := y - fv.midTop
	if fv.view.len() == 0 || row < 0 || row >= fv.shown {
		return nil
	}
	switch {
	case x == fv.barX && fv.thumb > 0:
		s.bar = true
		s.grab = fv.thumb / 2
		if row >= fv.thumbAt && row < fv.thumbAt+fv.thumb {
			s.grab = row - fv.thumbAt // the thumb moves from where it was taken
		}
		m.barTo(y)
	case x < fv.cw:
		s.dragging = true
		s.from = m.cellAt(x, y)
		s.to, s.pass = s.from, m.cv.pass
	}
	return nil
}

// clickMessage puts the message's cursor where x, y is, when that is in
// its text as last drawn, and reports whether it was: on the character
// clicked, at the row's end past it, at its start on the "› ".
func (m *model) clickMessage(x, y int) bool {
	fv := &m.fv
	row := y - (m.height - fv.msgUp)
	if fv.msgRows == 0 || row < 0 || row >= fv.msgRows || x < fv.msgX || x >= fv.msgX+fv.msgW {
		return false
	}
	col := x - fv.msgX
	if row == 0 {
		col -= cells("› ")
	}
	cur := m.viewCursorRow()
	for ; cur < row; cur++ {
		m.ta.CursorDown()
	}
	for ; cur > row; cur-- {
		m.ta.CursorUp()
	}
	// The clicked row of its line: a row the line wraps after ends on the
	// space it wraps at; the line's last row, after its last character.
	li := m.ta.LineInfo()
	line := []rune(strings.Split(m.ta.Value(), "\n")[m.ta.Line()])
	end := min(li.StartColumn+li.Width, len(line))
	if li.RowOffset+1 < li.Height {
		end = li.StartColumn + li.Width - 1
	}
	at, used := li.StartColumn, 0
	for at < end && used+cells(string(line[at])) <= col {
		used += cells(string(line[at]))
		at++
	}
	m.ta.SetCursor(at)
	_ = m.ta.View()
	m.ta, _ = m.ta.Update(nil)
	return true
}

// cursorMark marks the cursor in a copy of the message's view; it takes no
// cell, so the copy wraps and scrolls as the box does.
const cursorMark = "\x1b]kyro-cursor\x07"

// viewCursorRow is the row of the message's view the cursor is on.
func (m *model) viewCursorRow() int {
	c := m.ta
	c.Cursor.Blink = false
	c.Cursor.Style = lipgloss.NewStyle().Transform(func(s string) string { return cursorMark + s })
	for i, r := range strings.Split(c.View(), "\n") {
		if strings.Contains(r, cursorMark) {
			return i
		}
	}
	return 0
}

// mouseUp ends a drag or a click: a selection is copied; a click that did
// not move opens the link under it.
func (m *model) mouseUp(x, y int) tea.Cmd {
	s := &m.fv.sel
	if !s.pressed {
		return nil
	}
	s.pressed, s.edge = false, 0
	if s.bar {
		s.bar = false
		return nil
	}
	if s.dragging {
		s.dragging = false
		if s.shown {
			m.copySelection()
			return nil
		}
	}
	if x == s.at[0] && y == s.at[1] {
		return m.openLink(linkAt(m.frameRow(y), x))
	}
	return nil
}

// frameRow is row y of the screen as last drawn ("" past its end).
func (m *model) frameRow(y int) string {
	f := m.lastFrame
	for i := 0; i < y; i++ {
		j := strings.IndexByte(f, '\n')
		if j < 0 {
			return ""
		}
		f = f[j+1:]
	}
	if j := strings.IndexByte(f, '\n'); j >= 0 {
		f = f[:j]
	}
	return f
}

// cellAt is the conversation's cell under the screen's cell x, y: a row
// above or below the conversation is its first or last row shown, a
// column past it its last.
func (m *model) cellAt(x, y int) selPoint {
	fv := &m.fv
	row := max(0, min(y-fv.midTop, fv.shown-1))
	line := min(fv.top+row, fv.view.len()-1)
	return selPoint{line: max(line, 0), col: max(0, min(x, fv.cw-1))}
}

// dragTo moves the end of the selection to the cell under x, y. Past the
// top or the bottom of the conversation the drag scrolls it (edgeTick).
func (m *model) dragTo(x, y int) {
	fv := &m.fv
	s := &fv.sel
	s.x, s.y = x, y
	switch row := y - fv.midTop; {
	case row < 0:
		s.edge = -1
	case row >= fv.shown:
		s.edge = 1
	default:
		s.edge = 0
	}
	s.to = m.cellAt(x, y)
	if s.edge < 0 {
		s.to.col = 0
	} else if s.edge > 0 {
		s.to.col = fv.cw - 1
	}
	if s.to != s.from {
		s.shown = true
	}
}

// edgeTick sends the tick that scrolls a drag held past the edge, unless
// one is on its way.
func (m *model) edgeTick() tea.Cmd {
	s := &m.fv.sel
	if s.edge == 0 || s.ticking {
		return nil
	}
	s.ticking = true
	return tea.Tick(edgeEvery, func(time.Time) tea.Msg { return selEdgeMsg{} })
}

// edgeScroll scrolls a line towards where the drag is held, and keeps on
// while it is held there.
func (m *model) edgeScroll() tea.Cmd {
	s := &m.fv.sel
	s.ticking = false
	if !s.dragging || s.edge == 0 {
		return nil
	}
	m.scroll(s.edge)
	m.dragTo(s.x, s.y)
	return m.edgeTick()
}

// barTo moves the view so the scrollbar's thumb is held at row y of the
// screen.
func (m *model) barTo(y int) {
	fv := &m.fv
	end := max(fv.total-fv.shown, 0)
	room := fv.shown - fv.thumb
	if end == 0 || room <= 0 {
		return
	}
	at := max(0, min(y-fv.midTop-fv.sel.grab, room))
	fv.keep.on = false
	fv.top = (at*end + room/2) / room
	fv.follow = fv.top >= end
}

// selRange is the selection in order, and whether there is one to draw.
func (m *model) selRange() (selPoint, selPoint, bool) {
	s := &m.fv.sel
	if !s.shown || s.pass != m.cv.pass {
		return selPoint{}, selPoint{}, false
	}
	a, b := s.from, s.to
	if b.before(a) {
		a, b = b, a
	}
	return a, b, true
}

// selCols is the columns of line li that are selected, [lo, hi).
func selCols(a, b selPoint, li, width int) (int, int, bool) {
	if li < a.line || li > b.line {
		return 0, 0, false
	}
	lo, hi := 0, width
	if li == a.line {
		lo = a.col
	}
	if li == b.line {
		hi = b.col + 1
	}
	return lo, hi, hi > lo
}

// copySelection copies the selected text, plain, each line without the
// spaces at its end, and says so in the input box.
func (m *model) copySelection() {
	a, b, ok := m.selRange()
	if !ok {
		return
	}
	view := m.fv.view
	var out []string
	for li := a.line; li <= b.line && li < view.len(); li++ {
		lo, hi, _ := selCols(a, b, li, 1<<20)
		out = append(out, strings.TrimRight(plainCells(view.at(li), lo, hi), " "))
	}
	text := strings.Join(out, "\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	note, _ := copiedNote("the selection", text, copyText(text))
	m.noteInBox(note)
}

// plainCells is the text of a line in its cells lo to hi, without its
// styles or marks. A wide character counts where it starts.
func plainCells(line string, lo, hi int) string {
	var b strings.Builder
	used := 0
	var state byte
	for line != "" && used < hi {
		seq, _, n, st := ansi.DecodeSequence(line, state, nil)
		state = st
		if n <= 0 {
			break
		}
		line = line[n:]
		if seq[0] == ansi.ESC || seq[0] < 0x20 || seq[0] == 0x7f {
			continue
		}
		if used >= lo {
			b.WriteString(seq)
		}
		used += cells(seq)
	}
	return b.String()
}

// selBandOn is the sequence that starts the selection band: its colour,
// or reverse video on a terminal without colours.
func selBandOn() string {
	if on := sgrOf(lipgloss.NewStyle().Background(cSelBG).Foreground(cText)); on != "" {
		return on
	}
	return "\x1b[7m"
}

// selected draws cells lo to hi of a line on the selection band. The
// line's own styles inside are kept under the band, and those in force
// after it are turned on again where it ends. A wide character goes on
// the band when any of its cells is selected.
func selected(line string, lo, hi int) string {
	if hi <= lo {
		return line
	}
	on := selBandOn()
	var b strings.Builder
	used, in, done := 0, false, false
	active := "" // the line's own styles in force
	var state byte
	for rest := line; rest != ""; {
		seq, _, n, st := ansi.DecodeSequence(rest, state, nil)
		state = st
		if n <= 0 {
			b.WriteString(rest)
			break
		}
		rest = rest[n:]
		if seq[0] == ansi.ESC {
			b.WriteString(seq)
			if colourSequence(seq) {
				active = sgrAfter(active, seq)
				if in {
					b.WriteString(on)
				}
			}
			continue
		}
		c := cells(seq)
		if !in && !done && c > 0 && used+c > lo {
			b.WriteString(on)
			in = true
		}
		if in && c > 0 && used >= hi {
			b.WriteString("\x1b[0m" + active)
			in, done = false, true
		}
		b.WriteString(seq)
		used += c
	}
	if in {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
