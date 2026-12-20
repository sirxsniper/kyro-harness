package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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
	m.rc.cover++ // the page has these as items of their own
	defer func() { m.rc.cover-- }()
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
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "```") {
			continue
		}
		l := line
		cmds = append(cmds, m.emit(func(w int) string { return thinkLine(l, w) }))
	}
	return tea.Sequence(cmds...)
}

// reasonDone closes the reasoning block when the answer or a tool call starts.
func (m *model) reasonDone() tea.Cmd {
	m.rc.cover++ // the page has these as items of their own
	defer func() { m.rc.cover-- }()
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
		if t := strings.TrimSpace(rest); t != "" && !strings.HasPrefix(t, "```") {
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

// thinkBlock draws a whole thought: its paragraphs apart, each blank line
// between them one ┊ row, its code fences left out.
func thinkBlock(text string, w int) string {
	var out []string
	gap := false
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			continue
		case t == "":
			gap = len(out) > 0
			continue
		}
		if gap {
			out = append(out, thinkGap())
			gap = false
		}
		out = append(out, thinkLine(l, w))
	}
	return strings.Join(out, "\n")
}

// thinkGap is the row a blank line of a thought becomes.
func thinkGap() string { return "  " + sDim.Render("┊") }

// reasonLive is the latest line of reasoning, for the live area.
func (m *model) reasonLive(width int) string {
	if m.thinkingMode() == "hidden" || m.reason.text.Len() == 0 {
		return ""
	}
	if m.thinkingMode() == "full" {
		if rest := m.reason.buf.String(); strings.TrimSpace(rest) != "" && !strings.HasPrefix(strings.TrimSpace(rest), "```") {
			return thinkLine(rest, width)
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
	blank := false // a blank line seen below the lines taken so far
	for end > 0 && len(all) < room {
		start := strings.LastIndexByte(text[:end], '\n') + 1
		switch l := text[start:end]; {
		case strings.TrimSpace(l) == "":
			blank = len(all) > 0
		case strings.HasPrefix(strings.TrimSpace(l), "```"):
		default:
			if blank {
				all = append([]string{thinkGap()}, all...)
				blank = false
			}
			all = append(strings.Split(thinkLine(l, width), "\n"), all...)
		}
		end = max(start-1, 0)
	}
	earlier := len(all) - min(len(all), room)
	if end > 0 {
		for _, l := range strings.Split(text[:end], "\n") {
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "```") {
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

// thinkLine draws one line of a thought, dim and italic, with its inline
// Markdown drawn: `code` in faint cyan, **bold** dim and bold, *italic*
// dim and upright, a list marker as a dim bullet.
func thinkLine(line string, width int) string {
	body, hang := inlineDim(untab(strings.TrimRight(line, " ")))
	parts := wrapHang(body, max(width-6, 20), hang)
	for i := range parts {
		parts[i] = "  " + sDim.Render("┊ ") + parts[i]
	}
	return strings.Join(parts, "\n")
}

// inlineDim is inline() for a thought: its spans styled inside the dim,
// italic body, each word on its own so a wrap never cuts a style. hang is
// how far a list item's later rows are indented.
func inlineDim(s string) (string, int) {
	body := sDim.Italic(true)
	marker, hang := "", 0
	if m := reBullet.FindStringSubmatch(s); m != nil {
		marker, hang = m[1]+sDim.Render("•")+" ", 2
		s = s[len(m[0]):]
	} else if m := reNum.FindStringSubmatch(s); m != nil {
		marker, hang = m[1]+sDim.Render(m[2]+".")+" ", len(m[2])+2
		s = s[len(m[0]):]
	}
	indent := s[:len(s)-len(strings.TrimLeft(s, " "))]
	if marker == "" {
		marker, s = indent, s[len(indent):]
	}
	code := lipgloss.NewStyle().Foreground(cCyan).Faint(true)
	bold := sDim.Bold(true)
	// Bold and italic text are found on a copy with the inside of each code
	// span blanked, so a star in code (a pointer, a glob, **kwargs) never
	// starts or ends them. The copy keeps every byte where it is, so its
	// indices hold for s, and the code is drawn from s.
	plain := reCode.ReplaceAllStringFunc(s, func(m string) string {
		return "`" + strings.Repeat("x", len(m)-2) + "`"
	})
	// at is where a span starts; the end of the line for none.
	at := func(loc []int, i int) int {
		if loc == nil {
			return len(s)
		}
		return loc[i]
	}
	var b strings.Builder
	for s != "" {
		c, k := reCode.FindStringIndex(s), reBold.FindStringIndex(plain)
		// Italic text is found on a copy with the stars of each bold span
		// blanked, so italic text that holds bold text is still read as
		// italic. An italic match takes the character before its opening
		// star; it[3] is the star.
		it := reItalic.FindStringSubmatchIndex(unbold(plain))
		switch first := min(at(c, 0), at(k, 0), at(it, 3)); {
		case c != nil && first == c[0]:
			b.WriteString(styleWords(s[:c[0]], body))
			b.WriteString(styleWords(strings.Trim(s[c[0]:c[1]], "`"), code))
			s, plain = s[c[1]:], plain[c[1]:]
		case k != nil && first == k[0]:
			b.WriteString(styleWords(s[:k[0]], body))
			b.WriteString(boldDim(s[k[0]+2:k[1]-2], bold, code))
			s, plain = s[k[1]:], plain[k[1]:]
		case it != nil:
			// Italic text in the italic body is drawn upright, so it stands
			// out, without its stars.
			b.WriteString(styleWords(s[:it[3]], body))
			b.WriteString(italicDim(s[it[4]:it[5]], plain[it[4]:it[5]], bold, code))
			s, plain = s[it[1]:], plain[it[1]:]
		default:
			b.WriteString(styleWords(s, body))
			s = ""
		}
	}
	return marker + b.String(), hang
}

// unbold puts a byte that is not a star in place of each star of the bold
// spans in s, theirs and those of italic text inside them, so the spans
// keep their length and indices hold for s.
func unbold(s string) string {
	return reBold.ReplaceAllStringFunc(s, func(m string) string {
		return strings.ReplaceAll(m, "*", "\x01")
	})
}

// italicDim draws the text of a thought's italic span upright: its bold
// text bold and its `code` as code, each without its marks. plain is s with
// the inside of its code blanked, byte for byte.
func italicDim(s, plain string, bold, code lipgloss.Style) string {
	var b strings.Builder
	for {
		loc := reBold.FindStringIndex(plain)
		if loc == nil {
			break
		}
		b.WriteString(codeDim(s[:loc[0]], sDim, code))
		b.WriteString(boldDim(s[loc[0]+2:loc[1]-2], bold, code))
		s, plain = s[loc[1]:], plain[loc[1]:]
	}
	b.WriteString(codeDim(s, sDim, code))
	return b.String()
}

// codeDim draws text in st with its `code` drawn as code, without its
// backticks.
func codeDim(s string, st, code lipgloss.Style) string {
	var b strings.Builder
	for {
		loc := reCode.FindStringIndex(s)
		if loc == nil {
			break
		}
		b.WriteString(styleWords(s[:loc[0]], st))
		b.WriteString(styleWords(strings.Trim(s[loc[0]:loc[1]], "`"), code))
		s = s[loc[1]:]
	}
	b.WriteString(styleWords(s, st))
	return b.String()
}

// boldDim draws the text of a thought's bold span: its `code` as code and
// its italic text bold and italic, each without its marks.
func boldDim(s string, bold, code lipgloss.Style) string {
	var b strings.Builder
	words := func(x string) {
		last := 0
		for _, m := range reItalic.FindAllStringSubmatchIndex(x, -1) {
			b.WriteString(styleWords(x[last:m[3]], bold))
			b.WriteString(styleWords(x[m[4]:m[5]], bold.Italic(true)))
			last = m[1]
		}
		b.WriteString(styleWords(x[last:], bold))
	}
	for {
		loc := reCode.FindStringIndex(s)
		if loc == nil {
			break
		}
		words(s[:loc[0]])
		b.WriteString(styleWords(strings.Trim(s[loc[0]:loc[1]], "`"), code))
		s = s[loc[1]:]
	}
	words(s)
	return b.String()
}
