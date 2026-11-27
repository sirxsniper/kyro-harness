package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The model's reasoning. Collapsed by default: one line while it thinks and
// one line after. Ctrl+T shows it: live while the model thinks, growing up to
// the room the terminal has, and every finished thought in full where it was
// printed. Ctrl+T again hides it all again, the thoughts already on screen
// too. /settings → Thinking can instead stream it in full, or hide it.

func (m *model) thinkingMode() string {
	switch m.o.Settings.ShowThinking {
	case "full", "hidden":
		return m.o.Settings.ShowThinking
	}
	return "collapsed"
}

type reasonState struct {
	text   strings.Builder
	buf    strings.Builder // unfinished line, full mode
	start  time.Time
	last   string // the last finished reasoning
	open   bool   // shown (ctrl+t): live while thinking, and every thought in full, until ctrl+t again
	blocks int    // thoughts printed as blocks that follow open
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
	r.blocks++
	r.last = capThought(r.last)
	var gap tea.Cmd
	if r.open || took >= thoughtShown { // a thought shown goes with the work that follows it
		gap = m.spaceFor(kindWork)
	}
	return tea.Sequence(gap, m.emit(m.thoughtBlock(r.last, took)))
}

// thoughtBlock is a finished thought where it was printed: in full while
// thinking is shown, else one line (none for a moment's thought). Shown or
// hidden later, the screen is redrawn and it follows.
func (m *model) thoughtBlock(text string, took time.Duration) block {
	return func(w int) string {
		if m.reason.open {
			return "  " + sDim.Render(fmt.Sprintf("✻ Thought for %s · ctrl+t to hide", took)) + "\n" + thinkBlock(text, w)
		}
		if took < thoughtShown {
			return hiddenBlock
		}
		return "  " + sDim.Render(fmt.Sprintf("✻ Thought for %s · ctrl+t to read it", took))
	}
}

// capThought keeps a long thought to its first 12 KB and last 4 KB for
// reading back with ctrl+t: every thought of a session stays on screen, and
// the model's reasoning can run to tens of thousands of words.
func capThought(s string) string {
	const head, tail = 12 << 10, 4 << 10
	if len(s) <= head+tail {
		return s
	}
	// a character cut in two at either end is dropped
	h, t := strings.ToValidUTF8(s[:head], ""), strings.ToValidUTF8(s[len(s)-tail:], "")
	return h + "\n\n[… the middle of this thought is left out …]\n\n" + t
}

// hiddenBlock is what a block draws when it shows nothing for now: it takes
// no line (a blank line is "", and does).
const hiddenBlock = "\x00"

// thoughtShown is how long a thought must have taken to get its line while
// thinking is hidden: the short ones between two steps would only break up
// the work; ctrl+t shows them all.
const thoughtShown = 10 * time.Second

// reasonToggle is ctrl+t: it shows or hides the reasoning, live and every
// thought on screen. With thinking streamed in full or hidden, it prints the
// last reasoning in full.
func (m *model) reasonToggle() tea.Cmd {
	if m.thinkingMode() != "collapsed" || (m.reason.blocks == 0 && !(m.thinking && m.reason.text.Len() > 0)) {
		return m.reasonShow()
	}
	m.reason.open = !m.reason.open
	if m.reason.blocks > 0 {
		return m.reflow() // the thoughts already printed open or close where they are
	}
	return nil
}

func thinkBlock(text string, w int) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, thinkLine(l, w))
		}
	}
	return strings.Join(out, "\n")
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
	if !m.reason.open {
		return "" // collapsed: the state line says it is thinking
	}
	// Open: all of it, wrapped, growing up to the room the screen has; the
	// newest lines stay in view.
	// Only the newest lines can show: wrap from the end until the room is
	// full, so a frame costs the same however long the thought has grown.
	text := strings.TrimSpace(m.reason.text.String())
	room := max(m.height-14, 4)
	var all []string
	end := len(text)
	for end > 0 && len(all) < room {
		start := strings.LastIndexByte(text[:end], '\n') + 1
		if l := text[start:end]; strings.TrimSpace(l) != "" {
			all = append(strings.Split(thinkLine(l, m.width), "\n"), all...)
		}
		end = max(start-1, 0)
	}
	earlier := len(all) - min(len(all), room)
	if end > 0 {
		for _, l := range strings.Split(text[:end], "\n") {
			if strings.TrimSpace(l) != "" {
				earlier++ // at least one row each
			}
		}
	}
	head := "  " + sDim.Render("✻ Thinking · ctrl+t to hide")
	if len(all) > room {
		all = all[len(all)-room:]
	}
	if earlier > 0 {
		head += sFaint.Render(fmt.Sprintf(" · %d earlier lines above", earlier))
	}
	return head + "\n" + strings.Join(all, "\n")
}

// reasonShow prints the last reasoning in full (ctrl+t).
func (m *model) reasonShow() tea.Cmd {
	text := m.reason.last
	if text == "" {
		return m.say("No reasoning to show yet.", "info")
	}
	return m.emit(func(w int) string { return thinkBlock(text, w) })
}

func thinkLine(line string, width int) string {
	body := wrap(untab(strings.TrimRight(line, " ")), max(width-6, 20))
	parts := strings.Split(body, "\n")
	for i := range parts {
		parts[i] = "  " + sDim.Render("┊ ") + sDim.Italic(true).Render(parts[i])
	}
	return strings.Join(parts, "\n")
}
