package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// A reply is written to the screen line by line as it streams: every finished
// line is printed for good, and only the line still being written stays in
// the live area. Nothing jumps, overlaps or is printed twice.

type streamState struct {
	active    bool
	started   bool // the first visible line (with ◆) has been printed
	inCode    bool
	lastBlank bool
	buf       strings.Builder
	table     []string // the rows of a table being written, drawn once it ends
}

// streamFeed adds text and prints every line that is now complete.
func (m *model) streamFeed(text string) tea.Cmd {
	st := &m.stream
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
	st := &m.stream
	var cmds []tea.Cmd
	if rest := st.buf.String(); strings.TrimSpace(rest) != "" {
		cmds = append(cmds, m.streamLine(rest))
	}
	cmds = append(cmds, m.tableFlush())
	m.stream = streamState{}
	return tea.Sequence(cmds...)
}

// tableFlush draws a table that has been written in full.
func (m *model) tableFlush() tea.Cmd {
	st := &m.stream
	rows := st.table
	st.table = nil
	if len(rows) == 0 {
		return nil
	}
	first := !st.started
	st.started, st.lastBlank = true, false
	if len(rows) >= 2 && isTableRule(rows[1]) {
		return m.emit(func(w int) string {
			mark := "  "
			if first {
				mark = sAccent.Render(glyphAgent) + " "
			}
			if t := renderTable(rows, w-4); t != "" {
				lines := strings.Split(t, "\n")
				for i := range lines {
					if i == 0 {
						lines[i] = mark + lines[i]
					} else {
						lines[i] = "  " + lines[i]
					}
				}
				return strings.Join(lines, "\n")
			}
			var out []string
			for i, r := range rows {
				out = append(out, renderLine(r, first && i == 0, false, w))
			}
			return strings.Join(out, "\n")
		})
	}
	var cmds []tea.Cmd
	for i, r := range rows {
		f := first && i == 0
		r := r
		cmds = append(cmds, m.emit(func(w int) string { return renderLine(r, f, false, w) }))
	}
	return tea.Sequence(cmds...)
}

// streamLine prints one finished line of the reply.
func (m *model) streamLine(line string) tea.Cmd {
	st := &m.stream
	t := strings.TrimSpace(line)
	if !st.inCode && (t == "<think>" || t == "</think>") {
		return nil // a reasoning marker the server left in the reply
	}
	if !st.inCode && strings.HasPrefix(t, "|") {
		st.table = append(st.table, line)
		return nil
	}
	var pre tea.Cmd
	if len(st.table) > 0 {
		pre = m.tableFlush()
	}
	c := m.streamLineAfterTable(line, t)
	if pre != nil {
		return tea.Sequence(pre, c)
	}
	return c
}

func (m *model) streamLineAfterTable(line, t string) tea.Cmd {
	st := &m.stream
	if strings.HasPrefix(t, "```") {
		st.inCode = !st.inCode
		return nil
	}
	if t == "" && !st.inCode {
		if !st.started || st.lastBlank {
			return nil // no blank lines before the reply or twice in a row
		}
		st.lastBlank = true
		return m.emit(static(""))
	}
	st.lastBlank = false
	first := !st.started
	st.started = true
	inCode := st.inCode
	return m.emit(func(w int) string { return renderLine(line, first, inCode, w) })
}

// renderLine draws one line of a reply: the first gets the ◆ mark, the rest
// are indented to match; long lines wrap inside that indent.
func renderLine(line string, first, inCode bool, width int) string {
	line = untab(line)
	t := strings.TrimSpace(line)
	var body string
	switch {
	case inCode:
		return "  " + sAccent.Faint(true).Render("▎") + " " + sLight.Render(line)
	case strings.HasPrefix(t, "#"):
		body = sAccent.Bold(true).Render(strings.TrimSpace(strings.TrimLeft(t, "#")))
	case strings.HasPrefix(t, ">"):
		body = sDim.Render("│ ") + lipgloss.NewStyle().Italic(true).Render(strings.TrimSpace(strings.TrimPrefix(t, ">")))
	case t == "---" || t == "***":
		body = sDim.Render(strings.Repeat("─", min(max(width-6, 10), 40)))
	default:
		body = wrap(inline(line), max(width-3, 20))
	}
	parts := strings.Split(body, "\n")
	for i := range parts {
		if i == 0 && first {
			parts[i] = sAccent.Render(glyphAgent) + " " + parts[i]
		} else {
			parts[i] = "  " + parts[i]
		}
	}
	return strings.Join(parts, "\n")
}

// streamLive is the line still being written, for the live area.
func (m *model) streamLive() string {
	rest := m.stream.buf.String()
	if strings.TrimSpace(rest) == "" {
		return ""
	}
	return renderLine(rest, !m.stream.started, m.stream.inCode, m.width)
}
