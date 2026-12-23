package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The full window: Kyro owns the whole screen, in three parts. The header
// stays at the top (what Kyro runs, where, and the machine it runs on), the
// conversation scrolls in the middle, and the input with the status bar
// stays at the bottom. The terminal's own scrollback is not used: the
// middle scrolls with the mouse wheel, PgUp and PgDn, Shift+↑ and Shift+↓.

// fullView is the middle part's state.
type fullView struct {
	width    int        // the width lines were rendered at (0: render again)
	blocks   int        // how many printed blocks lines holds
	dropped  int        // m.dropped when lines were rendered
	lines    []string   // the conversation, rendered
	spans    []cellSpan // each line's cells, measured as it was rendered
	heights  []int      // the lines each of those blocks took (0: hidden)
	last     string     // the last block rendered, as rendered (hiddenBlock for none shown)
	marks    []int      // the lines where the user's messages start
	follow   bool       // the view sits at the end and follows new lines
	top      int        // the first line shown when not following
	shown    int        // lines the middle had room for when last drawn
	total    int        // lines there were when last drawn
	footRows int        // rows the bottom area took when last drawn
	header   string     // the header as last drawn, and when
	headAt   time.Time
	headW    int
	headLogo logoKey   // the logo's frame in that header
	headSays headParts // what that header shows whole
	says     headParts // what the header in the window now shows whole
	keep     keepTop   // a block shown from its top while it is the last
	headFit  fitted    // the header's rows and the bottom area's, fitted
	footFit  fitted

	// Where the middle was last drawn, for the mouse (selection.go): the
	// lines it showed from (the conversation and what is being written),
	// its first row on the screen, its width, the scrollbar's column and
	// its thumb.
	view           viewLines
	midTop, cw     int
	barX           int
	thumb, thumbAt int
	sel            selection // what the mouse is selecting or dragging
	glyphs         midGlyphs // the scrollbar's and the rule's cells, drawn once

	// Where the message box's text was last drawn (bottomArea): its first
	// row, as rows up from the window's end, and how many rows it has (0
	// while something stands in its place), the column its rows start at
	// and their width.
	msgUp, msgRows int
	msgX, msgW     int
}

// cellSpan is the fewest and the most cells terminals draw a line in
// (tea.CellRange), measured once when the line is rendered: a frame reads
// it for every row it shows, instead of measuring the row again.
type cellSpan struct{ lo, hi int }

// viewLines is the middle's lines as last drawn: the conversation and,
// after it, what is being written now. The two are kept apart, so a frame
// never copies the conversation to put the live lines after it.
type viewLines struct{ conv, live []string }

func (v viewLines) len() int { return len(v.conv) + len(v.live) }

// at is line i of the two parts together.
func (v viewLines) at(i int) string {
	if i < len(v.conv) {
		return v.conv[i]
	}
	return v.live[i-len(v.conv)]
}

// midGlyphs are the middle's scrollbar track and thumb and the rule before
// the sidebar, drawn once for the theme and the terminal's colours rather
// than on every frame.
type midGlyphs struct {
	key               midGlyphKey
	track, knob, rule string
}

type midGlyphKey struct {
	track, accent, line lipgloss.CompleteAdaptiveColor
	profile             termenv.Profile
	dark                bool
}

// glyphsNow is the middle's glyphs for the colours in use now.
func (fv *fullView) glyphsNow() *midGlyphs {
	key := midGlyphKey{track: cTrack, accent: cAccent, line: cLine, profile: lipgloss.ColorProfile(), dark: lipgloss.HasDarkBackground()}
	if g := &fv.glyphs; g.track == "" || g.key != key {
		g.key = key
		g.track = lipgloss.NewStyle().Foreground(cTrack).Render("│")
		g.knob = lipgloss.NewStyle().Foreground(cAccent).Render("┃")
		g.rule = lipgloss.NewStyle().Foreground(cLine).Render("│")
	}
	return &fv.glyphs
}

// fitted is rows fitted to the window by fitRow, kept from the frame
// before: a row as it was then is not measured again. The header and most
// of the bottom area (the input box's border, the status bar) stay the same
// from one frame to the next.
type fitted struct {
	w        int
	src, out []string
}

// rows is each of rows fitted to w cells.
func (f *fitted) rows(rows []string, w int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		if f.w == w && i < len(f.src) && f.src[i] == r {
			out[i] = f.out[i]
		} else {
			out[i] = fitRow(r, w)
		}
	}
	f.w, f.src, f.out = w, rows, out
	return out
}

// keepTop is a block the middle shows from its first line, not its end,
// while it is the last thing in the conversation and taller than the
// middle: a bench's result card as it lands. The block notes where it was
// drawn; on goes off once the view is moved.
type keepTop struct {
	id               int // the block's own, counted up
	on               bool
	pass, line, rows int // where it was drawn, in which rendering
}

type hwMsg hwInfo

// hwTick samples the machine in after, off the screen's loop; with gpu it
// asks the GPU too, when that is due.
func hwTick(after time.Duration, gpu bool) tea.Cmd {
	return tea.Tick(after, func(time.Time) tea.Msg { return hwMsg(hardware.sample(gpu)) })
}

// goodbye is the line left in the terminal when Kyro closes: the session,
// how long it ran, what it changed, and the commands that open it again.
// Too long for the window, the figures go first, then the title shortens
// or goes: from 52 columns the two commands always fit.
func goodbye(m *model) string {
	if len(m.a.Messages()) == 0 {
		return sAccent.Render("Kyro") + sDim.Render(" · nothing to keep from this session")
	}
	title := m.sessName
	if title == "" {
		title = sessionTitle(m)
	}
	var stats []string
	if !m.sessStart.IsZero() {
		stats = append(stats, sDim.Render(tools.Took(time.Since(m.sessStart))))
	}
	if n := len(m.sessOrder); n > 0 {
		added, removed := 0, 0
		for _, p := range m.sessOrder {
			if c := m.sessChanges[p]; c != nil {
				added, removed = added+c.Added, removed+c.Removed
			}
		}
		f := sDim.Render(countWord(n, "file", "files"))
		if added > 0 {
			f += " " + sOK.Render(fmt.Sprintf("+%d", added))
		}
		if removed > 0 {
			f += " " + sBad.Render(fmt.Sprintf("−%d", removed))
		}
		stats = append(stats, f)
	}
	sep := sDim.Render(" · ")
	cmds := "kyro -c" + sDim.Render(" continues") + sep + "kyro --resume" + sDim.Render(" for others")
	if t, ok := m.worktreeOf(); ok {
		cmds = "kyro -w " + t.Name + " -c" + sDim.Render(" continues")
	}
	line := func(title string, stats []string) string {
		s := sAccent.Render("Kyro")
		if title != "" {
			s += sep + "“" + title + "”"
		}
		for _, st := range stats {
			s += sep + st
		}
		return s + sep + cmds
	}
	out := line(title, stats)
	if m.width <= 0 {
		return out
	}
	for len(stats) > 0 && cellWidth(out) > m.width-1 {
		stats = stats[:len(stats)-1]
		out = line(title, stats)
	}
	if over := cellWidth(out) - (m.width - 1); over > 0 && title != "" {
		room := cellWidth(title) - over
		if room < 8 { // too short to read
			title = ""
		} else {
			title = cutOnWord(title, room)
		}
		out = line(title, stats)
	}
	return fit(out, m.width)
}

// sessionTitle is what /resume calls this session when it has no name:
// the first line of its first message, cut at 60 on a word.
func sessionTitle(m *model) string {
	first := ""
	if turns := m.a.Turns(); len(turns) > 0 {
		first = turns[0].Text
	} else {
		for _, t := range exportTurns(m.a.Messages()) {
			if t.role == "user" {
				first = t.text
				break
			}
		}
	}
	first = strings.TrimSpace(first)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	return cutOnWord(first, 61)
}

// cutOnWord cuts s to w cells at most, after its last whole word that fits,
// with "…" after it; a first word longer than that is cut where it must be.
func cutOnWord(s string, w int) string {
	if cellWidth(s) <= w {
		return s
	}
	cut := cutTo(s, max(w-1, 1), "")
	if i := strings.LastIndexByte(cut, ' '); i > 0 && strings.TrimRight(cut[:i], " ,;:") != "" {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}

// sessionName is the name /name gave this session ("" for none).
func (m *model) sessionName() string { return m.sessName }

// fullStart is what the full window does when the screen first has a size.
func (m *model) fullStart() []tea.Cmd {
	m.fv.follow = true
	m.picturesAgain()
	return []tea.Cmd{tea.EnterAltScreen, tea.EnableMouseCellMotion, m.hwLater(0), m.gitNow()}
}

// setLayout switches between the full window and the classic screen.
func (m *model) setLayout(full bool) tea.Cmd {
	if full == m.full {
		return nil
	}
	m.full = full
	if full {
		m.fullRedraw()
		return tea.Sequence(append(m.fullStart(), tea.ClearScreen)...)
	}
	return tea.Sequence(tea.DisableMouse, tea.ExitAltScreen, tea.FillWindow, m.reflow())
}

// contentWidth is the width the conversation is drawn at: one column is
// the scrollbar's.
func (m *model) contentWidth() int {
	if sw := m.sideW(); sw > 0 {
		return max(m.width-sw-2, 20) // a space, then the rule, then the sidebar
	}
	return max(m.width-1, fullMinW-1)
}

// fullMinW and fullMinH are the smallest window the full screen is laid
// out for; a smaller one shows the end of that layout, cut to the window.
const fullMinW, fullMinH = 20, 8

// fullLines is the conversation rendered at width w, kept between frames:
// a new block adds its lines, blocks dropped from the front take theirs
// away (cutFront), and a change of width or a redraw renders all again.
func (m *model) fullLines(w int) []string {
	fv := &m.fv
	if n := m.dropped - fv.dropped; n > 0 && n <= fv.blocks && fv.width == w {
		m.cutFront(n)
	}
	if fv.width != w || fv.dropped != m.dropped || fv.blocks > len(m.printed) {
		fv.width, fv.blocks, fv.dropped, fv.lines = w, 0, m.dropped, fv.lines[:0]
		fv.spans, fv.heights, fv.marks = fv.spans[:0], fv.heights[:0], fv.marks[:0]
		m.cv.pass++
	}
	m.cv.drawing = true
	for ; fv.blocks < len(m.printed); fv.blocks++ {
		m.cv.drawAt = len(fv.lines)
		p := m.printed[fv.blocks](w)
		fv.last = p
		if p == hiddenBlock {
			fv.heights = append(fv.heights, 0)
			continue
		}
		p = balanceLinks(p)
		rows := strings.Split(p, "\n")
		for _, l := range rows {
			if strings.Contains(l, promptMark) {
				fv.marks = append(fv.marks, len(fv.lines))
			}
			lo, hi := tea.CellRange(l)
			fv.lines, fv.spans = append(fv.lines, l), append(fv.spans, cellSpan{lo, hi})
		}
		fv.heights = append(fv.heights, len(rows))
	}
	m.cv.drawing = false
	return fv.lines
}

// cutFront takes the lines of the first n rendered blocks off the front of
// the view, as those blocks were dropped from the conversation, and moves
// everything that names a line of it up by as many: the marks, the top, the
// kept block, the band /search left, the tool blocks ctrl+o looks for and
// the selection. The slices are cut, not moved: a block's lines are
// dropped every time one is printed once the conversation holds as many as
// it keeps, and the next growth frees what went before them. A line a
// record named that is gone leaves the record at the first line, or ends
// it.
func (m *model) cutFront(n int) {
	fv := &m.fv
	cut := 0
	for _, h := range fv.heights[:n] {
		cut += h
	}
	fv.heights, fv.blocks, fv.dropped = fv.heights[n:], fv.blocks-n, fv.dropped+n
	fv.lines, fv.spans = fv.lines[cut:], fv.spans[cut:]
	gone := 0
	for gone < len(fv.marks) && fv.marks[gone] < cut {
		gone++
	}
	fv.marks = fv.marks[gone:]
	for i := range fv.marks {
		fv.marks[i] -= cut
	}
	fv.top = max(fv.top-cut, 0)
	if fv.keep.pass == m.cv.pass {
		fv.keep.line -= cut
		if fv.keep.line < 0 {
			fv.keep.on = false
		}
	}
	if m.cv.flashLine -= cut; m.cv.flashLine < 0 {
		m.cv.flashUntil = time.Time{}
	}
	for _, e := range m.cv.toolHist {
		if e.pass == m.cv.pass {
			e.line -= cut
		}
	}
	if s := &fv.sel; s.pass == m.cv.pass {
		for _, p := range []*selPoint{&s.from, &s.to} {
			if p.line -= cut; p.line < 0 {
				*p = selPoint{}
			}
		}
	}
}

// fullRedraw renders the whole conversation again on the next frame.
func (m *model) fullRedraw() { m.fv.width = 0 }

// scroll moves the middle by n lines (up when negative).
func (m *model) scroll(n int) {
	fv := &m.fv
	end := max(fv.total-fv.shown, 0)
	if fv.follow && !m.keeping() {
		fv.top = end
	}
	fv.keep.on = false
	fv.top = max(0, min(fv.top+n, end))
	fv.follow = fv.top >= end
}

// scrollEnd goes back to the end of the conversation.
func (m *model) scrollEnd() { m.fv.follow, m.fv.keep.on = true, false }

// keeping reports whether the middle, as last drawn, showed a kept block
// from its top.
func (m *model) keeping() bool {
	fv := &m.fv
	return fv.follow && fv.keep.on && fv.top < max(fv.total-fv.shown, 0)
}

// keptTop is the first line of the kept block when the middle shows it
// from there: it is on, drawn in this rendering, the last of lines, and
// starts above end, the top that would show the end.
func (m *model) keptTop(lines, end int) (int, bool) {
	k := m.fv.keep
	if !k.on || k.pass != m.cv.pass || k.line+k.rows != lines || k.line >= end {
		return 0, false
	}
	return k.line, true
}

// jumpMessage scrolls the middle to the start of the user's message
// before the top line (dir < 0) or after it (dir > 0); past the last one
// it follows the end again.
func (m *model) jumpMessage(dir int) {
	m.fullLines(m.contentWidth())
	fv := &m.fv
	end := max(fv.total-fv.shown, 0)
	top := fv.top
	if fv.follow && !m.keeping() {
		top = end
	}
	if dir < 0 {
		for i := len(fv.marks) - 1; i >= 0; i-- {
			if fv.marks[i] < top {
				fv.top, fv.follow, fv.keep.on = fv.marks[i], false, false
				return
			}
		}
		return // the first message is in view already
	}
	for _, l := range fv.marks {
		if l > top && l < end {
			fv.top, fv.follow, fv.keep.on = l, false, false
			return
		}
	}
	m.scrollEnd()
}

// fullKey handles the keys that scroll the middle; false when the key is
// not one of them.
func (m *model) fullKey(k string) bool {
	switch m.keys.resolve(k) {
	case "ctrl+up":
		m.jumpMessage(-1)
		return true
	case "ctrl+down":
		m.jumpMessage(1)
		return true
	}
	page := max(m.fv.shown-2, 1)
	switch k {
	case "pgup":
		m.scroll(-page)
	case "pgdown":
		m.scroll(page)
	case "shift+up":
		m.scroll(-1)
	case "shift+down":
		m.scroll(1)
	case "ctrl+home":
		m.scroll(-m.fv.total)
	case "ctrl+end":
		m.scrollEnd()
	default:
		return false
	}
	return true
}

// viewFull lays out the three parts to fill the window exactly.
func (m *model) viewFull() string {
	w, h := max(m.width, fullMinW), max(m.height, fullMinH)
	bottom := func() (string, int) {
		footer := strings.TrimRight(m.bottomArea(), "\n")
		fl := m.fv.footFit.rows(strings.Split(footer, "\n"), w)
		footer = strings.Join(fl, "\n")
		fh := len(fl)
		if fh > h-1 { // a box taller than the window: its end shows
			ls := strings.Split(footer, "\n")
			footer, fh = strings.Join(ls[len(ls)-(h-1):], "\n"), h-1
		}
		return footer, fh
	}
	footer, fh := bottom()
	header := m.cachedHeader(w, h-fh)
	if m.statusSays != m.barSays() {
		// The status bar was drawn for another header: it leaves out what
		// this one shows.
		footer, fh = bottom()
		header = m.cachedHeader(w, h-fh)
	}
	m.fv.footRows = fh
	var head []string
	if header != "" {
		head = strings.Split(header, "\n")
	}
	if len(head) > h-fh { // never: the header is drawn for the rows left
		head = head[len(head)-(h-fh):]
	}
	var b strings.Builder
	for _, l := range m.fv.headFit.rows(head, w) {
		b.WriteString(l + "\n")
	}
	if mid := h - len(head) - fh; mid > 0 {
		// A window smaller than the layout shows its end (fitFrame).
		m.fv.midTop = len(head) - max(h-m.height, 0)
		b.WriteString(m.viewMiddle(w, mid) + "\n")
	}
	b.WriteString(footer)
	return b.String() + m.pics.take() // the pictures it shows, sent ahead of it
}

// rowsOf is a block as exactly n rows: cut at the end, or blank rows
// added.
func rowsOf(block string, n int) []string {
	ls := strings.Split(block, "\n")
	if len(ls) > n {
		return ls[:n]
	}
	for len(ls) < n {
		ls = append(ls, "")
	}
	return ls
}

// fitRow is a row of the frame cut to the window by the terminal's
// measure, with nothing in it that starts another row.
func fitRow(l string, w int) string {
	if strings.IndexByte(l, '\n') >= 0 {
		l = strings.ReplaceAll(l, "\n", " ")
	}
	if cells(l) > w {
		l = cutTo(l, w-1, "…")
	}
	return l
}

// atColumn puts the cursor on column col (from 1) of its row when the
// line before it is one terminals draw at different widths, or ends in a
// mark that joins what follows into its cluster (tea.JoinsNext), so what
// follows starts where it was measured to in all of them.
func atColumn(line string, col int) string {
	if !tea.Uneven(line) && !tea.JoinsNext(line) {
		return line
	}
	return line + ansi.CursorHorizontalAbsolute(col)
}

// viewMiddle is the conversation, rows tall, with what is being written now
// at its end, a scrollbar, and a marker when there is more below.
func (m *model) viewMiddle(w, rows int) string {
	cw := m.contentWidth()
	conv := m.fullLines(cw)
	var live []string
	if l := strings.TrimRight(balanceLinks(m.liveArea(cw)), "\n"); l != "" {
		live = strings.Split(l, "\n")
	}
	fv := &m.fv
	total := len(conv) + len(live)
	fv.total, fv.shown = total, rows
	fv.view, fv.cw, fv.barX, fv.thumb = viewLines{conv, live}, cw, cw, 0
	if m.sideW() > 0 {
		fv.barX = cw + 1 // after the space before the rule
	}
	g := fv.glyphsNow()
	if total == 0 || total == 1 && strings.TrimSpace(ansi.Strip(fv.view.at(0))) == "" {
		fv.view = viewLines{} // the welcome: nothing to select
		if sw := m.sideW(); sw > 0 {
			wel := rowsOf(m.welcome(cw, rows), rows)
			side := m.cachedSidebar(sw, rows)
			for i := range wel {
				wel[i] = fitRow(wel[i], cw)
				if lw := cells(wel[i]); lw < cw {
					wel[i] += strings.Repeat(" ", cw-lw)
				}
				wel[i] = atColumn(wel[i], cw+1) + " " + g.rule + side[i]
			}
			return strings.Join(wel, "\n")
		}
		wel := rowsOf(m.welcome(w, rows), rows)
		for i := range wel {
			wel[i] = fitRow(wel[i], w)
		}
		return strings.Join(wel, "\n")
	}
	end := max(total-rows, 0)
	if !fv.follow {
		fv.keep.on = false // the view was moved: the end is followed again
	}
	if fv.follow || fv.top >= end {
		fv.top, fv.follow = end, true
		if top, ok := m.keptTop(total, end); ok {
			fv.top = top
		}
	}
	fv.top = max(0, min(fv.top, end))
	shown := min(rows, total-fv.top) // rows with a line on them
	below := total - (fv.top + shown)

	thumb, at := 0, 0
	if total > rows {
		thumb = max(rows*rows/total, 1)
		at = fv.top * (rows - thumb) / max(end, 1)
	}
	fv.thumb, fv.thumbAt = thumb, at
	selFrom, selTo, selOn := m.selRange()
	flashing := !m.cv.flashUntil.IsZero() && time.Now().Before(m.cv.flashUntil)
	var side []string
	if sw := m.sideW(); sw > 0 {
		side = m.cachedSidebar(sw, rows)
	}
	// The frame is built in one piece: room for every row at the column's
	// width, with the scrollbar, the sidebar's row and the end of the line,
	// is taken once, and each row's parts are written straight into it.
	var b strings.Builder
	size := rows * (cw + 24)
	for i := 0; i < shown; i++ {
		size += len(fv.view.at(fv.top + i))
	}
	for _, s := range side {
		size += len(s)
	}
	b.Grow(size)
	for i := 0; i < rows; i++ {
		// A row of the conversation was measured when it was rendered; the
		// live lines, the rows drawn on a band and the marker are measured
		// here, and a row again when it is cut.
		line, lo, hi := "", 0, 0
		measured := false
		if i < shown {
			li := fv.top + i
			if li < len(conv) {
				line, lo, hi, measured = conv[li], fv.spans[li].lo, fv.spans[li].hi, true
			} else {
				line = live[li-len(conv)]
			}
			if flashing && li == m.cv.flashLine {
				line, measured = flashed(line, cw), false
			}
			if selOn {
				if a, z, ok := selCols(selFrom, selTo, li, cw); ok {
					line, measured = selected(line, a, z), false
				}
			}
		}
		if i == rows-1 && below > 0 {
			line, measured = moreBelow(below, cw), false
		}
		if !measured {
			lo, hi = tea.CellRange(line)
		}
		if hi > cw {
			line = cutTo(line, cw, "…") // the … counts in the width
			lo, hi = tea.CellRange(line)
		}
		// A wide character cut in two leaves a cell short: every row fills
		// the column, so the rule beside it stays straight; in a terminal
		// that draws the row narrower, the rule still starts on its column
		// (atColumn, without measuring the row again), as it does after a
		// row ending in a mark that joins the padding into its cluster.
		uneven := lo != hi || tea.JoinsNext(line)
		b.WriteString(line)
		writeSpaces(&b, cw-hi)
		if uneven {
			b.WriteString(ansi.CursorHorizontalAbsolute(cw + 1))
		}
		bar := " "
		if thumb > 0 {
			bar = g.track
			if i >= at && i < at+thumb {
				bar = g.knob
			}
		}
		if side != nil {
			// One column between the conversation and the sidebar: the
			// rule, with the scrollbar's thumb on it.
			if bar == " " || bar == g.track {
				bar = g.rule
			}
			b.WriteByte(' ')
			b.WriteString(bar)
			b.WriteString(side[i])
		} else {
			b.WriteString(bar)
		}
		if i < rows-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// blanks is a run of spaces writeSpaces takes from.
const blanks = "                                                                                                                                "

// writeSpaces writes n spaces into b (none for n <= 0) without making a
// string of them first.
func writeSpaces(b *strings.Builder, n int) {
	for n > 0 {
		k := min(n, len(blanks))
		b.WriteString(blanks[:k])
		n -= k
	}
}

// flashed draws a line on a band, keeping its own colours: where the view
// was taken to. A message of the user's has a band of its own already, so
// it goes on the info band with an accent bar in place of the space before
// its ›; any other line goes on the selection band.
func flashed(line string, w int) string {
	if !strings.Contains(line, promptMark) {
		return onBand(line, cSelBG, w)
	}
	rest := ansi.TruncateLeft(strings.Replace(line, promptMark, "", 1), 1, "")
	return promptMark + onBand(sAccent.Bold(true).Render("▌")+rest, cInfoBG, w)
}

// reSGR is a sequence that sets the colours or the weight of what follows.
var reSGR = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// onBand draws line on the background bg, w cells wide. The band is set
// again after each of the line's own sequences, which may give it another
// background or reset it, so its colours and weight stay.
func onBand(line string, bg lipgloss.TerminalColor, w int) string {
	probe := lipgloss.NewStyle().Background(bg).Render("\x00")
	i := strings.Index(probe, "\x00")
	if i <= 0 { // no colours on this terminal
		return line
	}
	on := probe[:i]
	pad := max(w-cells(line), 0)
	return on + reSGR.ReplaceAllStringFunc(line, func(seq string) string { return seq + on }) + strings.Repeat(" ", pad) + "\x1b[0m"
}

// moreBelow is the marker on the middle's last row while it is scrolled up.
func moreBelow(n, w int) string {
	pill := lipgloss.NewStyle().Background(cSelBG).Foreground(cAccent).Bold(true).Render(fmt.Sprintf(" ↓ %s below ", plural1(n, "line", "lines")))
	keys := sDim.Render("  PgDn or the wheel to read on · ctrl+end to follow")
	s := pill + keys
	pad := max((w-cellWidth(s))/2, 0)
	return strings.Repeat(" ", pad) + s
}
