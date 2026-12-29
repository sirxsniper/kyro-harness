package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

type pickItem struct {
	Label, Detail string
	Value         any
}

// pickCells are an item's mark and figure columns, for a picker that draws
// its items as columns (the model rows, modelrows.go).
type pickCells struct {
	Mark string   // a glyph one cell wide, styled by the caller, in a column of two
	Cols []string // plain figure cells, each column as wide as its widest
}

type picker struct {
	title    string
	items    []pickItem
	sel      int
	onPick   func(it pickItem) tea.Cmd
	required bool // esc quits instead of closing (folder trust)
	labelMax int  // widest label column (default 34)
	// wrap lets a detail too long for its row go on under itself, on two
	// rows at most, instead of being cut.
	wrap bool
	// filter: typing narrows the list to items match accepts (search).
	filter bool
	match  func(it pickItem, q string) bool
	query  string
	all    []pickItem
	keys   []pickKey // more keys, shown in the hint (ctrl+r rename)
	cur    int       // the item in use, counted from 1 (0: none)
	// groups are headings drawn before items, by the item's index: the
	// arrows land only on items.
	groups map[int]string
	win    int // items the list had room for when last drawn
	// note is a faint line under the items, before the keys ("" for none).
	note string
	// cells are the items' marks and figure columns, by item (nil: a label
	// and a detail), and allCells those of all while a search narrows the
	// list. colRight right-aligns a column; colDrop is the order the
	// columns go in when the row has no room for them (nil: from the
	// last).
	cells, allCells []pickCells
	colRight        []bool
	colDrop         []int
	// curMark follows the label of the item in use ("" for "  ● current").
	curMark string
	// onClose is called when the list is closed with esc, nothing picked
	// (nil: nothing to do).
	onClose func() tea.Cmd
	// stack puts a detail that does not fit beside the columns on a row of
	// its own under its item.
	stack bool
	// turns: an item's Value is the index of one of the session's turns
	// (/rewind, /fork). A page is told each one's turn, counted from 1 as
	// its user messages say it, so it can choose the message pressed among
	// others with the same words.
	turns bool
}

// markCurrent marks the first item match accepts as the one in use and
// selects it.
func (p *picker) markCurrent(match func(pickItem) bool) {
	for i, it := range p.items {
		if match(it) {
			p.cur, p.sel = i+1, i
			return
		}
	}
}

// pickKey is a key a picker answers besides enter, for the chosen item.
type pickKey struct {
	key, label string
	do         func(it pickItem) tea.Cmd
}

// refilter narrows a filtering picker's list to what matches its query.
// The item in use stays marked when it is still in the list.
func (p *picker) refilter() {
	if p.all == nil {
		p.all, p.allCells = p.items, p.cells
	}
	var was *pickItem
	var wasCells pickCells
	if p.cur > 0 && p.cur <= len(p.items) {
		it := p.items[p.cur-1]
		was, wasCells = &it, p.cell(p.cur-1)
	}
	if p.query == "" {
		p.items, p.cells = p.all, p.allCells
	} else {
		var out []pickItem
		var cells []pickCells
		for i, it := range p.all {
			if p.match != nil && p.match(it, p.query) || p.match == nil && strings.Contains(strings.ToLower(it.Label), strings.ToLower(p.query)) {
				out = append(out, it)
				if i < len(p.allCells) {
					cells = append(cells, p.allCells[i])
				}
			}
		}
		p.items, p.cells = out, cells
	}
	p.cur = 0
	for i, it := range p.items {
		if was != nil && it.Label == was.Label && it.Detail == was.Detail && sameCells(p.cell(i), wasCells) {
			p.cur = i + 1
			break
		}
	}
	p.sel = clampSel(p.sel, len(p.items))
}

// sameCells reports two items' cells alike.
func sameCells(a, b pickCells) bool { return a.Mark == b.Mark && slices.Equal(a.Cols, b.Cols) }

// stopAt keeps a choice in a list of n: moving past either end stops there.
func stopAt(i, n int) int {
	return max(0, min(i, n-1))
}

func clampSel(i, n int) int {
	if n == 0 {
		return 0
	}
	return (i%n + n) % n
}

func (m *model) keyPicker(msg tea.KeyMsg) tea.Cmd {
	p := m.pick
	for _, k := range p.keys {
		if msg.String() == k.key {
			if len(p.items) == 0 {
				return nil
			}
			it := p.items[p.sel]
			m.rcAnsweredPick(p, &it, k.key)
			m.pick = nil
			return k.do(it)
		}
	}
	if p.filter {
		switch {
		case msg.Type == tea.KeyRunes && !msg.Alt:
			p.query += string(msg.Runes)
			p.refilter()
			return nil
		case msg.Type == tea.KeySpace:
			p.query += " "
			p.refilter()
			return nil
		case msg.Type == tea.KeyBackspace:
			if r := []rune(p.query); len(r) > 0 {
				p.query = string(r[:len(r)-1])
				p.refilter()
			}
			return nil
		}
		switch msg.String() {
		case "k", "j", "q":
			return nil // letters are the search here
		}
	}
	page := p.win
	if page <= 0 {
		page = max(m.height-14, 5)
	}
	switch msg.String() {
	case "up", "k":
		p.sel = clampSel(p.sel-1, len(p.items))
	case "down", "j":
		p.sel = clampSel(p.sel+1, len(p.items))
	case "pgup":
		p.sel = stopAt(p.sel-page, len(p.items))
	case "pgdown":
		p.sel = stopAt(p.sel+page, len(p.items))
	case "esc", "ctrl+c", "q":
		if p.required {
			return tea.Quit
		}
		m.rcAnsweredPick(p, nil, "")
		m.pick = nil
		m.fromSettings = false // left without a pick: nothing goes back to /settings
		if p.onClose != nil {
			return p.onClose()
		}
	case "enter":
		m.pick = nil
		if len(p.items) > 0 && p.onPick != nil {
			it := p.items[p.sel]
			m.rcAnsweredPick(p, &it, "")
			return p.onPick(it)
		}
	}
	return nil
}

func (m *model) viewPicker() string {
	p := m.pick
	w := max(m.width-4, 36)
	var b strings.Builder
	// A title is Kyro's words and styles around parts from outside (a
	// folder, a file, a goal, a memory, a server), which each caller makes
	// drawable before styling them.
	b.WriteString(sBold.Render(drawableStyled(p.title)) + "\n\n")
	if p.filter {
		q := p.query
		if q == "" {
			b.WriteString(sFaint.Render("  type to search") + "\n\n")
		} else {
			b.WriteString("  " + sAccent.Render("search: ") + q + sFaint.Render(fmt.Sprintf("  · %d found", len(p.items))) + "\n\n")
		}
	}
	// A heading takes a row of its own before its first item. Headings
	// belong to the whole list, so a search hides them.
	heading := func(i int) string {
		if p.query != "" {
			return ""
		}
		return p.groups[i]
	}
	// draw is an item's row, as it is drawn after the selection glyph and
	// its space, and the rows under it (a detail that goes on), each with
	// the indent it is drawn with after those two cells.
	// The keys keep to one row of the box when they fit once the arrows
	// have gone; a picker with more keys of its own wraps them at the
	// joins, so every key and what Esc does stay whole.
	keys := []string{"↑↓ choose", "enter select"}
	for _, k := range p.keys {
		name := k.key
		if name == " " {
			name = "space"
		}
		keys = append(keys, name+" "+k.label)
	}
	keyRows := wrapKeys(dropHints(append(keys, "esc close"), w-4), w-4)
	room := m.height - 14 - (len(keyRows) - 1)
	fits := func(total int) bool { return m.height <= 0 || total <= max(room, 5) }
	// Details under their rows take two rows each while the whole list
	// still fits the window, else one, cut at a word.
	var draw func(i int) (string, []string)
	rows := func(i int) int {
		_, more := draw(i)
		n := 1 + len(more)
		if heading(i) != "" {
			return n + 1
		}
		return n
	}
	total := 0
	for _, tall := range []bool{true, false} {
		draw, total = p.itemRows(w-4, tall), 0
		for i := range p.items {
			total += rows(i)
		}
		if fits(total) {
			break
		}
	}
	// A list taller than the screen would push its top into the scrollback,
	// where it cannot be cleared: show a window around the choice instead.
	from, to := 0, len(p.items)
	if !fits(total) && len(p.items) > 0 {
		room := max(room, 5)
		from, to = p.sel, p.sel+1
		used := rows(p.sel)
		for grew := true; grew; {
			grew = false
			if from > 0 && used+rows(from-1) <= room && (p.sel-from < room/2 || to == len(p.items)) {
				from--
				used += rows(from)
				grew = true
			}
			if to < len(p.items) && used+rows(to) <= room {
				used += rows(to)
				to++
				grew = true
			}
		}
	}
	p.win = to - from
	if from > 0 {
		b.WriteString(sFaint.Render(fmt.Sprintf("  ↑ %d more", from)) + "\n")
	}
	for i := from; i < to; i++ {
		if h := heading(i); h != "" {
			b.WriteString("  " + sFaint.Render(strings.ToUpper(h)) + "\n")
		}
		line, more := draw(i)
		if i == p.sel {
			b.WriteString(withBG(sAccent.Render(glyphSel)+" "+line, cSelBG, w-4) + "\n")
			for _, d := range more {
				b.WriteString(withBG("  "+d, cSelBG, w-4) + "\n")
			}
		} else {
			b.WriteString("  " + line + "\n")
			for _, d := range more {
				b.WriteString("  " + d + "\n")
			}
		}
	}
	if to < len(p.items) {
		b.WriteString(sFaint.Render(fmt.Sprintf("  ↓ %d more", len(p.items)-to)) + "\n")
	}
	if p.note != "" {
		for _, l := range wrapLine(drawableLine(p.note), w-8) {
			b.WriteString("\n  " + sFaint.Render(l))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n" + sDim.Render(strings.Join(keyRows, "\n")))
	return boxLook{border: cLine, width: w, padX: 2, padY: 1, margin: 1, from: 1}.draw(b.String())
}

// itemRows is how the picker draws each item in room cells (the box's
// inside): its row after the selection glyph's two cells, and the rows
// under it. A picker whose items have figure columns or a mark draws them
// as columns (colRows, its details on two rows when tall); any other draws
// a label column and its detail.
func (p *picker) itemRows(room int, tall bool) func(i int) (string, []string) {
	if p.columns() {
		return p.colRows(room, tall)
	}
	w := room + 4
	current := sAccent.Render(p.currentMark())
	markW := cellWidth(current)
	labelMax := 34
	if p.labelMax > 0 {
		labelMax = p.labelMax
	}
	// A label never runs past its row (the row less the two columns of the
	// selection glyph), and the item in use keeps room for its mark after
	// the label.
	// Labels and details come from sessions, memories, models, themes and
	// other files, and are made safe to draw.
	label := func(i int) string {
		if i == p.cur-1 {
			return truncate(drawableLine(p.items[i].Label), w-6-markW) + current
		}
		return truncate(drawableLine(p.items[i].Label), w-6)
	}
	// The label column is as wide as the widest label up to labelMax, and
	// the mark of the item in use comes on top of that: a long name in use
	// is not cut to make room for it, and the details still line up.
	labelW := 0
	for i := range p.items {
		lw := min(cellWidth(drawableLine(p.items[i].Label)), labelMax)
		if i == p.cur-1 {
			lw += markW
		}
		labelW = max(labelW, lw)
	}
	// A detail too long for what the label leaves of its row is cut, or,
	// in a picker that wraps, goes on under itself, lined up with its first
	// row, on two rows at most.
	details := func(i int) []string {
		it := p.items[i]
		lw := max(labelW, cellWidth(label(i)))
		left := w - 9 - lw
		if it.Detail == "" || left < 8 {
			return nil
		}
		d := drawableLine(it.Detail)
		if cellWidth(d) <= left || !p.wrap {
			return []string{truncate(d, left)}
		}
		lines := wrapLine(d, left)
		if len(lines) > 2 {
			lines = []string{lines[0], truncate(strings.Join(lines[1:], " "), left)}
		}
		return lines
	}
	return func(i int) (string, []string) {
		line := label(i)
		// The detail takes what the label leaves of the row (the box's
		// inside, w-4, less the mark's two cells, the label and a gap of
		// three), measured by the label as drawn (one wider than the column
		// pushes it along), and goes when that is too little to read.
		lw := max(labelW, cellWidth(line))
		more := details(i)
		if len(more) > 0 {
			line += strings.Repeat(" ", lw-cellWidth(line)+3) + sDim.Render(more[0])
			more = more[1:]
		}
		pad := strings.Repeat(" ", lw+3)
		for k, d := range more {
			more[k] = pad + sDim.Render(d)
		}
		return line, more
	}
}

// currentMark is what follows the label of the item in use.
func (p *picker) currentMark() string {
	if p.curMark != "" {
		return p.curMark
	}
	return "  ● current"
}

// columns reports a picker whose items have figure columns or a mark.
func (p *picker) columns() bool { return len(p.cells) > 0 }

// cell is item i's mark and figure columns.
func (p *picker) cell(i int) pickCells {
	if i < len(p.cells) {
		return p.cells[i]
	}
	return pickCells{}
}

// colRows draws items as columns in room cells: the mark (in a column of
// two cells when any item has one), the label, then each figure column as
// wide as its widest cell (right-aligned where colRight says), then the
// detail, dim. Three cells part the label from the figures and the figures
// from the detail, two the figures. When the figures do not fit, whole
// columns go in the order colDrop gives (else from the last). In a picker
// that stacks, where the details go is decided once for the whole list, so
// every row looks alike: beside the figures when each fits whole there (one
// may lose at most a fifth of itself), else each on a row of its own under
// its label, lined up with it, on two rows when tall (the list still fits
// the window). A detail too long for where it goes is cut at a word.
func (p *picker) colRows(room int, tall bool) func(i int) (string, []string) {
	const sel = 2
	markW := 0
	for i := range p.items {
		if p.cell(i).Mark != "" {
			markW = 2
		}
	}
	labelMax := 34
	if p.labelMax > 0 {
		labelMax = p.labelMax
	}
	current := sAccent.Render(p.currentMark())
	curW := cellWidth(current)
	labelW := 0
	for i, it := range p.items {
		lw := cellWidth(drawableLine(it.Label))
		if i == p.cur-1 {
			lw += curW
		}
		labelW = max(labelW, min(lw, labelMax))
	}
	ncols := 0
	for i := range p.items {
		ncols = max(ncols, len(p.cell(i).Cols))
	}
	colW := make([]int, ncols)
	for i := range p.items {
		for c, cell := range p.cell(i).Cols {
			colW[c] = max(colW[c], cellWidth(drawableLine(cell)))
		}
	}
	shown := make([]bool, ncols)
	for c := range shown {
		shown[c] = colW[c] > 0
	}
	width := func() int {
		n, first := sel+markW+labelW, true
		for c := range colW {
			if !shown[c] {
				continue
			}
			if first {
				n += 3
				first = false
			} else {
				n += 2
			}
			n += colW[c]
		}
		return n
	}
	order := p.colDrop
	if len(order) == 0 {
		for c := ncols - 1; c >= 0; c-- {
			order = append(order, c)
		}
	}
	for _, c := range order {
		if width() <= room {
			break
		}
		if c < ncols {
			shown[c] = false
		}
	}
	used := width()
	left := room - used - 3     // a detail's room beside the figures
	under := room - sel - markW // and on a row of its own, under the label
	beside := !p.stack
	if p.stack && left >= 8 {
		beside = true
		cut := 0
		for i := range p.items {
			d := cellWidth(drawableLine(p.items[i].Detail))
			switch {
			case d <= left:
			case cut == 0 && left*5 >= d*4:
				cut++
			default:
				beside = false
			}
		}
	}
	return func(i int) (string, []string) {
		it, cl := p.items[i], p.cell(i)
		var line strings.Builder
		if markW > 0 {
			mark := cl.Mark
			if mark == "" {
				mark = " "
			}
			line.WriteString(mark + " ")
		}
		nameRoom := labelW
		if i == p.cur-1 {
			nameRoom -= curW
		}
		name := truncate(drawableLine(it.Label), nameRoom)
		if i == p.cur-1 {
			name += current
		}
		line.WriteString(name + strings.Repeat(" ", labelW-cellWidth(name)))
		first := true
		for c := range colW {
			if !shown[c] {
				continue
			}
			if first {
				line.WriteString("   ")
				first = false
			} else {
				line.WriteString("  ")
			}
			cell := ""
			if c < len(cl.Cols) {
				cell = drawableLine(cl.Cols[c])
			}
			pad := strings.Repeat(" ", colW[c]-cellWidth(cell))
			if c < len(p.colRight) && p.colRight[c] {
				line.WriteString(pad + sWhite.Render(cell))
			} else {
				line.WriteString(sWhite.Render(cell) + pad)
			}
		}
		d := drawableLine(it.Detail)
		if d == "" {
			return strings.TrimRight(line.String(), " "), nil
		}
		if beside {
			if left < 8 {
				return strings.TrimRight(line.String(), " "), nil
			}
			return line.String() + "   " + sDim.Render(provider.CutWords(d, left)), nil
		}
		// Rows of its own, past the selection and lined up with the label.
		if under < 8 {
			return strings.TrimRight(line.String(), " "), nil
		}
		rows := []string{provider.CutWords(d, under)}
		if tall && cellWidth(d) > under {
			rows = wrapLine(d, under)
			if len(rows) > 2 {
				rows = []string{rows[0], provider.CutWords(strings.Join(rows[1:], " "), under)}
			}
		}
		pad := strings.Repeat(" ", markW)
		for k, r := range rows {
			rows[k] = pad + sDim.Render(r)
		}
		return strings.TrimRight(line.String(), " "), rows
	}
}

// wrapKeys lays key hints out in rows of width, joined by " · " and
// broken only between keys; a key wider than a row is cut. The last key
// (what Esc does) never stands alone on a row of its own.
func wrapKeys(keys []string, width int) []string {
	var rows [][]string
	for _, k := range keys {
		if n := len(rows); n > 0 && cellWidth(strings.Join(append(rows[n-1][:len(rows[n-1]):len(rows[n-1])], k), " · ")) <= width {
			rows[n-1] = append(rows[n-1], k)
			continue
		}
		rows = append(rows, []string{k})
	}
	if n := len(rows); n > 1 && len(rows[n-1]) == 1 && len(rows[n-2]) > 1 {
		prev := rows[n-2]
		if moved := append([]string{prev[len(prev)-1]}, rows[n-1]...); cellWidth(strings.Join(moved, " · ")) <= width {
			rows[n-2], rows[n-1] = prev[:len(prev)-1], moved
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = truncate(strings.Join(r, " · "), width)
	}
	return out
}
