package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The model's reasoning: shown live while it thinks, then collapsed to one
// line (ctrl+t prints it in full), or streamed in full, or hidden, as set in
// /settings → Thinking.

func (m *model) thinkingMode() string {
	switch m.o.Settings.ShowThinking {
	case "full", "hidden":
		return m.o.Settings.ShowThinking
	}
	return "collapsed"
}

type reasonState struct {
	text  strings.Builder
	buf   strings.Builder // unfinished line, full mode
	start time.Time
	last  string // the last finished reasoning, for ctrl+t
}

// reasonFeed collects reasoning; in full mode it prints finished lines.
func (m *model) reasonFeed(text string) tea.Cmd {
	r := &m.reason
	if r.text.Len() == 0 {
		r.start = time.Now()
	}
	r.text.WriteString(text)
	if m.thinkingMode() != "full" {
		return nil
	}
	r.buf.WriteString(text)
	s := r.buf.String()
	i := strings.LastIndexByte(s, '\n')
	if i < 0 {
		return nil
	}
	r.buf.Reset()
	r.buf.WriteString(s[i+1:])
	var cmds []tea.Cmd
	for _, line := range strings.Split(s[:i], "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		l := line
		cmds = append(cmds, m.emit(func(w int) string { return thinkLine(l, w) }))
	}
	return tea.Sequence(cmds...)
}

// reasonDone closes the reasoning block when the answer or a tool call starts.
func (m *model) reasonDone() tea.Cmd {
	r := &m.reason
	if r.text.Len() == 0 {
		return nil
	}
	took := time.Since(r.start).Round(100 * time.Millisecond)
	r.last = strings.TrimSpace(r.text.String())
	rest := r.buf.String()
	r.text.Reset()
	r.buf.Reset()
	m.thinking = false
	switch m.thinkingMode() {
	case "full":
		if strings.TrimSpace(rest) != "" {
			return m.emit(func(w int) string { return thinkLine(rest, w) })
		}
		return nil
	case "hidden":
		return nil
	}
	if took < time.Second {
		return nil // a moment's thought needs no line; ctrl+t still shows it
	}
	return m.emit(static("  " + sDim.Render(fmt.Sprintf("✻ Thought for %s · ctrl+t to read it", took))))
}

// reasonLive is the latest line of reasoning, for the live area.
func (m *model) reasonLive() string {
	if m.thinkingMode() == "hidden" || m.reason.text.Len() == 0 {
		return ""
	}
	if m.thinkingMode() == "full" {
		if rest := m.reason.buf.String(); strings.TrimSpace(rest) != "" {
			return thinkLine(rest, m.width)
		}
		return ""
	}
	lines := strings.Split(strings.TrimSpace(m.reason.text.String()), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	return "  " + sDim.Italic(true).Render("✻ "+truncateLeft(last, m.width-8))
}

// reasonShow prints the last reasoning in full (ctrl+t).
func (m *model) reasonShow() tea.Cmd {
	text := m.reason.last
	if text == "" {
		return m.say("No reasoning to show yet.", "info")
	}
	return m.emit(func(w int) string {
		var out []string
		for _, l := range strings.Split(text, "\n") {
			if strings.TrimSpace(l) != "" {
				out = append(out, thinkLine(l, w))
			}
		}
		return strings.Join(out, "\n")
	})
}

func thinkLine(line string, width int) string {
	body := wrap(untab(strings.TrimRight(line, " ")), max(width-6, 20))
	parts := strings.Split(body, "\n")
	for i := range parts {
		parts[i] = "  " + sDim.Render("┊ ") + sDim.Italic(true).Render(parts[i])
	}
	return strings.Join(parts, "\n")
}

// truncateLeft keeps the end of a line (the newest words) within w columns.
func truncateLeft(s string, w int) string {
	r := []rune(s)
	if len(r) <= w || w < 4 {
		return s
	}
	return "…" + string(r[len(r)-w+1:])
}
