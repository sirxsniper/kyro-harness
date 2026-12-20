package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type pickItem struct {
	Label, Detail string
	Value         any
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
		p.all = p.items
	}
	var was *pickItem
	if p.cur > 0 && p.cur <= len(p.items) {
		it := p.items[p.cur-1]
		was = &it
	}
	if p.query == "" {
		p.items = p.all
	} else {
		var out []pickItem
		for _, it := range p.all {
			if p.match != nil && p.match(it, p.query) || p.match == nil && strings.Contains(strings.ToLower(it.Label), strings.ToLower(p.query)) {
				out = append(out, it)
			}
		}
		p.items = out
	}
	p.cur = 0
	for i, it := range p.items {
		if was != nil && it.Label == was.Label && it.Detail == was.Detail {
			p.cur = i + 1
			break
		}
	}
	p.sel = clampSel(p.sel, len(p.items))
}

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
	current := sAccent.Render("  ● current")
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
	// A heading takes a row of its own before its first item. Headings
	// belong to the whole list, so a search hides them.
	heading := func(i int) string {
		if p.query != "" {
			return ""
		}
		return p.groups[i]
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
	rows := func(i int) int {
		n := max(len(details(i)), 1)
		if heading(i) != "" {
			return n + 1
		}
		return n
	}
	total := 0
	for i := range p.items {
		total += rows(i)
	}
	// The keys keep to one row of the box when they fit once the arrows
	// have gone; a picker with more keys of its own wraps them at the
	// joins, so every key and what Esc does stay whole.
	keys := []string{"↑↓ choose", "enter select"}
	for _, k := range p.keys {
		keys = append(keys, k.key+" "+k.label)
	}
	keyRows := wrapKeys(dropHints(append(keys, "esc close"), w-4), w-4)
	// A list taller than the screen would push its top into the scrollback,
	// where it cannot be cleared: show a window around the choice instead.
	from, to := 0, len(p.items)
	if room := m.height - 14 - (len(keyRows) - 1); m.height > 0 && total > max(room, 5) && len(p.items) > 0 {
		room = max(room, 5)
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
		if i == p.sel {
			b.WriteString(withBG(sAccent.Render(glyphSel)+" "+line, cSelBG, w-4) + "\n")
			for _, d := range more {
				b.WriteString(withBG("  "+pad+sDim.Render(d), cSelBG, w-4) + "\n")
			}
		} else {
			b.WriteString("  " + line + "\n")
			for _, d := range more {
				b.WriteString("  " + pad + sDim.Render(d) + "\n")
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
