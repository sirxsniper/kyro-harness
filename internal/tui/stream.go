package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// A reply is written to the screen line by line as it streams: every finished
// line is printed for good, and only the line still being written stays in
// the live area. Nothing jumps, overlaps or is printed twice. A whole
// Markdown text (a plan, an agent's report, a reply from history) goes
// through the same steps, so it draws exactly as a live reply does.

type streamState struct {
	active    bool
	started   bool // the first visible line (with ◆) has been printed
	plain     bool // a document drawn on its own: no ◆ at all
	inCode    bool
	lastBlank bool
	buf       strings.Builder
	table     []string // the rows of a table being written, drawn once it ends
	prev      string   // the kind of the last line printed: para, list, head, code, table
	prevTall  bool     // and whether it took more than one row
	prevTop   bool     // a list item at the top level, not nested
	width     int      // the width lines are drawn at, to measure them for spacing
	lang      string   // the open code block's language
	hl        hlState  // what the code so far leaves open for the next line
	blocks    int      // code blocks opened so far
	native    bool     // from a server that never writes its reasoning as text (Anthropic)
}

// lineKind is what a line of a reply is, for the space around it.
func lineKind(t string) string {
	switch {
	case strings.HasPrefix(t, "#") || reBoldLine.MatchString(t):
		return "head"
	case reBullet.MatchString(t) || reNum.MatchString(t):
		return "list"
	case strings.HasPrefix(t, ">"):
		return "quote"
	}
	return "para"
}

// gapBefore says whether a reply line of this kind needs a blank line above
// it, for paragraphs that read apart: a heading; text after a list and a list
// after text; a paragraph after one that ran over several rows; a long top
// level list item after another. The model's own blank lines count too.
func (st *streamState) gapBefore(kind string, top bool) bool {
	if !st.started || st.lastBlank {
		return false
	}
	switch {
	case kind == "head":
		return true
	case st.prev == "head":
		return false
	case st.prev == "code" || st.prev == "table":
		return true
	case kind == "list" && st.prev == "list":
		return st.prevTall && top && st.prevTop
	case kind == "list" || st.prev == "list":
		return true
	case kind == "para" && st.prev == "para":
		return st.prevTall
	}
	return false
}

// open records a visible line: opened says it is the reply's first, and
// mark that it carries the ◆.
func (st *streamState) open() (opened, mark bool) {
	opened = !st.started
	st.started, st.lastBlank = true, false
	return opened, opened && !st.plain
}

// feed takes one finished line and returns what to print for it, in order;
// opened says it holds the reply's first visible line.
func (st *streamState) feed(line string) ([]block, bool) {
	t := strings.TrimSpace(line)
	if !st.inCode && !st.native && (t == "<think>" || t == "</think>") {
		return nil, false // a reasoning marker the server left in the reply
	}
	if !st.inCode && strings.HasPrefix(t, "|") {
		st.table = append(st.table, line)
		return nil, false
	}
	var out []block
	opened := false
	if len(st.table) > 0 {
		out, opened = st.flushTable()
	}
	more, o := st.feedLine(line, t)
	return append(out, more...), opened || o
}

func (st *streamState) feedLine(line, t string) ([]block, bool) {
	if strings.HasPrefix(t, "```") {
		if st.inCode {
			st.inCode, st.lang, st.hl = false, "", hlState{}
			st.prev, st.prevTall = "code", true
			return nil, false
		}
		st.inCode, st.lang, st.hl = true, fenceName(t), hlState{}
		st.blocks++
		var out []block
		if st.started && !st.lastBlank { // a code block stands apart from the text above it
			out = append(out, static(""))
		}
		opened, mark := st.open()
		lang, n := st.lang, st.blocks
		return append(out, func(int) string { return codeLabel(lang, n, mark) }), opened
	}
	if st.inCode {
		before, lang := st.hl, st.lang
		_, st.hl = highlight(untab(line), lang, before)
		opened, _ := st.open()
		return []block{func(w int) string { return renderCode(line, lang, before, w) }}, opened
	}
	if t == "" {
		if !st.started || st.lastBlank {
			return nil, false // no blank lines before the reply or twice in a row
		}
		st.lastBlank = true
		return []block{static("")}, false
	}
	var out []block
	kind, top := lineKind(t), line == strings.TrimLeft(line, " \t")
	if st.gapBefore(kind, top) {
		out = append(out, static(""))
	}
	st.prev, st.prevTop = kind, top
	opened, mark := st.open()
	// Drawn here once, to measure it for the spacing and for its first
	// drawing at this width (the ◆ takes the two cells its indent takes, so
	// the rows are the same with and without it); drawn again at any other
	// width, and after a redraw.
	drawn, width := renderLine(line, mark, false, st.width), st.width
	st.prevTall = strings.IndexByte(drawn, '\n') >= 0
	return append(out, func(w int) string {
		if s := drawn; s != "" && w == width {
			drawn = ""
			return s
		}
		return renderLine(line, mark, false, w)
	}), opened
}

// flushTable draws a table that has been written in full, apart from the
// text above it.
func (st *streamState) flushTable() ([]block, bool) {
	rows := st.table
	st.table = nil
	if len(rows) == 0 {
		return nil, false
	}
	var out []block
	if st.started && !st.lastBlank {
		out = append(out, static(""))
	}
	opened, mark := st.open()
	st.prev, st.prevTall = "table", true
	if len(rows) >= 2 && isTableRule(rows[1]) {
		return append(out, func(w int) string {
			if t := renderTable(rows, w-4); t != "" {
				return markRows(t, mark)
			}
			return rawRows(rows, mark, w)
		}), opened
	}
	return append(out, func(w int) string { return rawRows(rows, mark, w) }), opened
}

// markRows indents a drawn block under the reply mark, the first row
// carrying the ◆ when mark is set.
func markRows(s string, mark bool) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		if i == 0 && mark {
			lines[i] = sAccent.Render(glyphAgent) + " " + lines[i]
		} else {
			lines[i] = "  " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func rawRows(rows []string, mark bool, w int) string {
	var out []string
	for i, r := range rows {
		out = append(out, renderLine(r, mark && i == 0, false, w))
	}
	return strings.Join(out, "\n")
}

// fenceName is the language named on a code fence: ```go gives go.
func fenceName(t string) string {
	if f := strings.Fields(strings.TrimPrefix(t, "```")); len(f) > 0 {
		return strings.Trim(f[0], "{}.")
	}
	return ""
}

// convoWidth is the width the conversation is drawn at: the column beside
// the sidebar in the full window, the terminal's width otherwise.
func (m *model) convoWidth() int {
	if m.full {
		return m.contentWidth()
	}
	return m.width
}

// streamFeed adds text and prints every line that is now complete.
func (m *model) streamFeed(text string) tea.Cmd {
	m.rc.cover++ // the page has these as items of their own
	defer func() { m.rc.cover-- }()
	st := &m.stream
	if !st.active {
		st.native = !m.textCalls()
	}
	st.active = true
	st.buf.WriteString(text)
	s := st.buf.String()
	i := strings.LastIndexByte(s, '\n')
	if i < 0 {
		return nil
	}
	complete, rest := s[:i], s[i+1:]
	st.buf.Reset()
	st.buf.WriteString(rest)
	var cmds []tea.Cmd
	for _, line := range strings.Split(complete, "\n") {
		if c := m.streamLine(line); c != nil {
			cmds = append(cmds, c)
		}
	}
	return tea.Sequence(cmds...)
}

// streamFlush prints whatever is left when the reply ends.
func (m *model) streamFlush() tea.Cmd {
	m.rc.cover++ // the page has these as items of their own
	defer func() { m.rc.cover-- }()
	st := &m.stream
	st.width = m.convoWidth()
	var out []block
	opened := false
	if rest := st.buf.String(); strings.TrimSpace(rest) != "" {
		out, opened = st.feed(rest)
	}
	more, o := st.flushTable()
	c := m.emitReply(append(out, more...), opened || o)
	m.stream = streamState{}
	return c
}

// streamLine prints one finished line of the reply.
func (m *model) streamLine(line string) tea.Cmd {
	m.stream.width = m.convoWidth()
	return m.emitReply(m.stream.feed(line))
}

// emitReply prints the blocks of a reply; the first visible line gets the
// space a turn from work to words needs.
func (m *model) emitReply(out []block, opened bool) tea.Cmd {
	var cmds []tea.Cmd
	if opened {
		if c := m.spaceFor(kindText); c != nil {
			cmds = append(cmds, c)
		}
	}
	for _, b := range out {
		if c := m.emit(b); c != nil {
			cmds = append(cmds, c)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Sequence(cmds...)
}

// renderLine draws one line of a reply: the first gets the ◆ mark, the rest
// are indented to match; long lines wrap inside that indent. Prose wraps at
// 110 columns at most, so it reads well on a very wide terminal.
func renderLine(line string, first, inCode bool, width int) string {
	line = untab(line)
	if inCode {
		return renderCode(line, "", hlState{}, width)
	}
	t := strings.TrimSpace(line)
	prose := min(width-3, 110)
	var body string
	switch {
	case strings.HasPrefix(t, "#"):
		body = heading(t, width)
	case strings.HasPrefix(t, ">"):
		q := strings.TrimSpace(strings.TrimLeft(t, "> "))
		rows := wrapHang(inline(q), max(prose-2, 18), 0)
		for i, r := range rows {
			rows[i] = sDim.Render("│ ") + restyle(r, lipgloss.NewStyle().Italic(true))
		}
		body = strings.Join(rows, "\n")
	case t == "---" || t == "***":
		body = sDim.Render(strings.Repeat("─", min(max(width-6, 10), 40)))
	default:
		// A list item's lines after the first start under its text, not
		// under its marker, so each item reads as one.
		hang := 0
		if reBullet.MatchString(line) {
			hang = 2 // "• "
		} else if m := reNum.FindStringSubmatch(line); m != nil {
			hang = len(m[2]) + 2 // "12. "
		}
		body = strings.Join(wrapHang(inline(line), max(prose, 20), hang), "\n")
	}
	return markRows(body, first)
}

// heading draws a Markdown heading by its level: the first in the accent,
// bold, over a heavy rule as wide as its text; the second in the accent,
// bold; the rest bold in the text colour.
func heading(t string, width int) string {
	level := len(t) - len(strings.TrimLeft(t, "#"))
	st := lipgloss.NewStyle().Foreground(cText).Bold(true)
	if level <= 2 {
		st = sAccent.Bold(true)
	}
	room := max(width-3, 20)
	rows := wrapHang(restyle(inline(strings.TrimSpace(t[level:])), st), room, 0)
	if level == 1 {
		w := 0
		for _, r := range rows {
			w = max(w, cellWidth(r))
		}
		rows = append(rows, sFaint.Render(strings.Repeat("━", min(max(w, 1), room))))
	}
	return strings.Join(rows, "\n")
}

// codeBar is the bar down the left of a code block.
func codeBar() string { return sFaint.Render("▎") }

// codeLabel is the row that opens a code block: its language and, from the
// second block of a reply, its number (what /copy code takes).
func codeLabel(lang string, n int, mark bool) string {
	lead := "  "
	if mark {
		lead = sAccent.Render(glyphAgent) + " "
	}
	if lang == "" {
		lang = "code"
	}
	s := lead + codeBar() + " " + sDim.Render(lang)
	if n > 1 {
		s += sDim.Render(fmt.Sprintf(" · %d", n))
	}
	return s
}

// renderCode draws one line of a code block, coloured for its language;
// a line too long for the width goes on over rows that start with ↳.
func renderCode(line, lang string, st hlState, width int) string {
	rows := codeRows(line, lang, st, max(width-6, 10), max(width-8, 8))
	for i := range rows {
		if i == 0 {
			rows[i] = "  " + codeBar() + " " + rows[i]
		} else {
			rows[i] = "  " + codeBar() + " " + sFaint.Render("↳ ") + rows[i]
		}
	}
	return strings.Join(rows, "\n")
}

// streamLive is the line still being written, for the live area.
func (m *model) streamLive(width int) string {
	st := &m.stream
	rest := st.buf.String()
	t := strings.TrimSpace(rest)
	switch {
	case t == "":
		return ""
	case st.inCode:
		return renderCode(rest, st.lang, st.hl, width)
	case strings.HasPrefix(t, "```"):
		return "" // the block's label is drawn once its fence line ends
	}
	return renderLine(rest, !st.started && !st.plain, false, width)
}

// renderMarkdown draws a whole Markdown text as a finished reply is drawn:
// paragraphs, lists, headings, quotes, tables and code apart, indented under
// the reply mark. With mark the first visible line carries the ◆; without
// it every line has the two-column indent of a reply's later lines.
func renderMarkdown(text string, width int, mark bool) string {
	return drawMarkdown(text, streamState{plain: !mark, width: width})
}

// drawMarkdown draws a whole Markdown text through st, which holds the width
// and how the reply is marked.
func drawMarkdown(text string, st streamState) string {
	width := st.width
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \t\n")
	var blocks []block
	for _, line := range strings.Split(text, "\n") {
		out, _ := st.feed(line)
		blocks = append(blocks, out...)
	}
	out, _ := st.flushTable()
	blocks = append(blocks, out...)
	var rows []string
	for _, b := range blocks {
		if p := b(width); p != hiddenBlock {
			rows = append(rows, p)
		}
	}
	return strings.Join(rows, "\n")
}

// renderReply draws a reply of the model's, with its ◆.
func renderReply(text string, width int) string { return renderMarkdown(text, width, true) }

// renderDoc lays out a document, such as a plan or a report, as a reply is
// laid out, indented under where the reply mark would be.
func renderDoc(text string, width int) string { return renderMarkdown(text, width, false) }
