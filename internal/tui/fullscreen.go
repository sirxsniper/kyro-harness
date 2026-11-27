package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The full window: Kyro owns the whole screen, in three parts. The header
// stays at the top (what Kyro runs, where, and the machine it runs on), the
// conversation scrolls in the middle, and the input with the status bar
// stays at the bottom. The terminal's own scrollback is not used: the
// middle scrolls with the mouse wheel, PgUp and PgDn, Shift+↑ and Shift+↓.

// fullView is the middle part's state.
type fullView struct {
	width   int      // the width lines were rendered at (0: render again)
	blocks  int      // how many printed blocks lines holds
	dropped int      // m.dropped when lines were rendered
	lines   []string // the conversation, rendered
	follow  bool     // the view sits at the end and follows new lines
	top     int      // the first line shown when not following
	shown   int      // lines the middle had room for when last drawn
	total   int      // lines there were when last drawn
	header  string   // the header as last drawn, and when
	headAt  time.Time
	headW   int
}

type hwMsg hwInfo

// hwTick samples the machine every two seconds, off the screen's loop.
func hwTick(after time.Duration) tea.Cmd {
	return tea.Tick(after, func(time.Time) tea.Msg { return hwMsg(hardware.sample()) })
}

// goodbye is the line left in the terminal when the full window closes.
func goodbye(m *model) string {
	if len(m.a.Messages()) == 0 {
		return sAccent.Render("Kyro") + sDim.Render(" · nothing to keep from this session")
	}
	what := "this session is saved"
	if m.sessName != "" {
		what = "“" + m.sessName + "” is saved"
	}
	return sAccent.Render("Kyro") + sDim.Render(" · "+what+" · ") + "kyro -c" + sDim.Render(" opens it again, /resume lists the others")
}

// sessionName is the name /name gave this session ("" for none).
func (m *model) sessionName() string { return m.sessName }

// fullStart is what the full window does when the screen first has a size.
func (m *model) fullStart() []tea.Cmd {
	m.fv.follow = true
	return []tea.Cmd{tea.EnterAltScreen, tea.EnableMouseCellMotion, hwTick(0), gitTick(m.o.Root, m.a, 0)}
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
	return max(m.width-1, 20)
}

// fullLines is the conversation rendered at width w, kept between frames:
// a new block adds its lines, a change of width or a redraw renders all
// again.
func (m *model) fullLines(w int) []string {
	fv := &m.fv
	if fv.width != w || fv.dropped != m.dropped || fv.blocks > len(m.printed) {
		fv.width, fv.blocks, fv.dropped, fv.lines = w, 0, m.dropped, fv.lines[:0]
	}
	for ; fv.blocks < len(m.printed); fv.blocks++ {
		p := m.printed[fv.blocks](w)
		if p == hiddenBlock {
			continue
		}
		fv.lines = append(fv.lines, strings.Split(p, "\n")...)
	}
	return fv.lines
}

// fullRedraw renders the whole conversation again on the next frame.
func (m *model) fullRedraw() { m.fv.width = 0 }

// scroll moves the middle by n lines (up when negative).
func (m *model) scroll(n int) {
	fv := &m.fv
	end := max(fv.total-fv.shown, 0)
	if fv.follow {
		fv.top = end
	}
	fv.top = max(0, min(fv.top+n, end))
	fv.follow = fv.top >= end
}

// scrollEnd goes back to the end of the conversation.
func (m *model) scrollEnd() { m.fv.follow = true }

// fullKey handles the keys that scroll the middle; false when the key is
// not one of them.
func (m *model) fullKey(k string) bool {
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

// fullMouse scrolls the middle with the wheel.
func (m *model) fullMouse(msg tea.MouseMsg) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.scroll(-3)
	case tea.MouseButtonWheelDown:
		m.scroll(3)
	}
}

// viewFull lays out the three parts to fill the window exactly.
func (m *model) viewFull() string {
	w, h := max(m.width, 20), max(m.height, 8)
	footer := strings.TrimRight(m.bottomArea(), "\n")
	fl := strings.Split(footer, "\n")
	for i, l := range fl {
		if ansi.StringWidth(l) > w {
			fl[i] = ansi.Truncate(l, w-1, "…")
		}
	}
	footer = strings.Join(fl, "\n")
	fh := lipgloss.Height(footer)
	if fh > h-1 { // a box taller than the window: its end shows
		ls := strings.Split(footer, "\n")
		footer, fh = strings.Join(ls[len(ls)-(h-1):], "\n"), h-1
	}
	header := m.cachedHeader(w, h-fh)
	hh := 0
	if header != "" {
		hh = lipgloss.Height(header)
	}
	mid := h - hh - fh
	var b strings.Builder
	if header != "" {
		b.WriteString(header + "\n")
	}
	if mid > 0 {
		b.WriteString(m.viewMiddle(w, mid) + "\n")
	}
	b.WriteString(footer)
	return b.String()
}

// viewMiddle is the conversation, rows tall, with what is being written now
// at its end, a scrollbar, and a marker when there is more below.
func (m *model) viewMiddle(w, rows int) string {
	cw := m.contentWidth()
	lines := m.fullLines(cw)
	if live := strings.TrimRight(m.liveArea(), "\n"); live != "" {
		lines = append(lines[:len(lines):len(lines)], strings.Split(live, "\n")...)
	}
	fv := &m.fv
	fv.total, fv.shown = len(lines), rows
	if len(lines) == 0 || len(lines) == 1 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		if sw := m.sideW(); sw > 0 {
			wel := strings.Split(m.welcome(cw, rows), "\n")
			side := m.cachedSidebar(sw, rows)
			rule := lipgloss.NewStyle().Foreground(cLine).Render("│")
			for i := range wel {
				if lw := ansi.StringWidth(wel[i]); lw < cw {
					wel[i] += strings.Repeat(" ", cw-lw)
				}
				wel[i] += " " + rule + side[i]
			}
			return strings.Join(wel, "\n")
		}
		return m.welcome(w, rows)
	}
	end := max(len(lines)-rows, 0)
	if fv.follow || fv.top >= end {
		fv.top, fv.follow = end, true
	}
	fv.top = max(0, min(fv.top, end))
	shown := lines[fv.top:min(fv.top+rows, len(lines))]
	below := len(lines) - (fv.top + len(shown))

	thumb, at := 0, 0
	if len(lines) > rows {
		thumb = max(rows*rows/len(lines), 1)
		at = fv.top * (rows - thumb) / max(end, 1)
	}
	track := lipgloss.NewStyle().Foreground(cTrack).Render("│")
	knob := lipgloss.NewStyle().Foreground(cAccent).Render("┃")
	sideRule := lipgloss.NewStyle().Foreground(cLine).Render("│")
	var side []string
	if sw := m.sideW(); sw > 0 {
		side = m.cachedSidebar(sw, rows)
	}
	var b strings.Builder
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(shown) {
			line = shown[i]
		}
		if i == rows-1 && below > 0 {
			line = moreBelow(below, cw)
		}
		if lw := ansi.StringWidth(line); lw > cw {
			line = ansi.Truncate(line, cw, "")
		} else {
			line += strings.Repeat(" ", cw-lw)
		}
		bar := " "
		if thumb > 0 {
			bar = track
			if i >= at && i < at+thumb {
				bar = knob
			}
		}
		if side != nil {
			// One column between the conversation and the sidebar: the
			// rule, with the scrollbar's thumb on it.
			if bar == " " || bar == track {
				bar = sideRule
			}
			b.WriteString(line + " " + bar + side[i])
		} else {
			b.WriteString(line + bar)
		}
		if i < rows-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// moreBelow is the marker on the middle's last row while it is scrolled up.
func moreBelow(n, w int) string {
	pill := lipgloss.NewStyle().Background(cSelBG).Foreground(cAccent).Bold(true).Render(fmt.Sprintf(" ↓ %s below ", plural1(n, "line", "lines")))
	keys := sDim.Render("  PgDn or the wheel to read on · ctrl+end to follow")
	s := pill + keys
	pad := max((w-lipgloss.Width(s))/2, 0)
	return strings.Repeat(" ", pad) + s
}

// welcome fills an empty conversation: what to type, centred.
func (m *model) welcome(w, rows int) string {
	key := func(k, what string) string { return sAccent.Bold(true).Render(k) + " " + sDim.Render(what) }
	gap := "     "
	body := []string{
		sBold.Render("Ready when you are"),
		sDim.Render("Ask about this project, or ask for a change."),
		"",
		key("/", "commands") + gap + key("@", "attach a file") + gap + key("!", "run a command"),
		key("shift+tab", "mode") + gap + key("tab", "work view") + gap + key("ctrl+r", "your messages"),
	}
	if m.a.Mode() == permission.Full {
		body = append(body, "", sBad.Render("Bypass: nothing asks first in this session"))
	}
	var out []string
	topPad := max((rows-len(body))/2, 0)
	for i := 0; i < topPad; i++ {
		out = append(out, "")
	}
	for _, l := range body {
		out = append(out, fit(strings.Repeat(" ", max((w-lipgloss.Width(l))/2, 0))+l, w))
	}
	for len(out) < rows {
		out = append(out, "")
	}
	return strings.Join(out[:rows], "\n")
}

// cachedHeader is the header for a window w wide with room rows, drawn at
// most every 250 ms: the model's events come hundreds a second.
func (m *model) cachedHeader(w, room int) string {
	fv := &m.fv
	tall := room >= 14 // room for the logo and the middle
	key := w
	if !tall {
		key = -w
	}
	if fv.headW != key || time.Since(fv.headAt) > 250*time.Millisecond {
		fv.header, fv.headAt, fv.headW = m.viewHeader(w, tall), time.Now(), key
	}
	if room < 6 {
		return ""
	}
	return fv.header
}

// viewHeader is the top part: Kyro's logo with what it runs and where on
// the left, the machine on the right, and a rule under them. Short windows
// get one line of it.
func (m *model) viewHeader(w int, tall bool) string {
	roomy := tall && m.height >= 30
	home, _ := os.UserHomeDir()
	folder := m.o.Root
	if home != "" && strings.HasPrefix(folder, home) {
		folder = "~" + strings.TrimPrefix(folder, home)
	}
	modeName := map[permission.Mode]string{permission.Ask: "Ask", permission.Auto: "Auto", permission.Full: "Bypass"}[m.a.Mode()]
	modeStyle := sOK
	switch m.a.Mode() {
	case permission.Full:
		modeStyle = sBad
	case permission.Ask:
		modeStyle = sAccent
	}
	model := sWarn.Render("no model connected")
	switch {
	case m.connecting:
		model = sDim.Render("connecting to " + m.o.ConnectName + "…")
	case m.a.HasModel():
		mm := m.a.Model()
		model = mm.Info.ID
		if mm.Info.Context > 0 {
			model += sDim.Render(" · " + kTokens(min(m.a.Window(), mm.Info.Context)) + " context")
		}
		if e := m.a.EffortActive(); e != "" {
			model += sDim.Render(" · " + e)
		}
	}
	where := folder + sDim.Render(" · ") + modeStyle.Render(modeName)
	if n := m.sessionName(); n != "" {
		where += sDim.Render(" · " + n)
	}
	hw := hwLines(m.hw)

	if !tall || w < 72 {
		left := "  " + sAccent.Bold(true).Render("Kyro") + " " + sDim.Render(m.o.Version) + sDim.Render(" · ") + model + sDim.Render(" · ") + where
		right := hwBrief(m.hw)
		line := left
		if rw := lipgloss.Width(right); right != "" && w-rw-4 >= 30 {
			left = fit(left, w-rw-4) // the folder gives way to the machine
			line = left + strings.Repeat(" ", max(w-lipgloss.Width(left)-rw-2, 2)) + right
		}
		return fit(line, w) + "\n" + headerRule(w, "")
	}
	logo := Logo()
	info := []string{sBold.Render("Kyro Harness") + "  " + sDim.Render(m.o.Version), model, where}
	rightW := 0
	for _, l := range hw {
		rightW = max(rightW, lipgloss.Width(l))
	}
	label := ""
	if m.hw.Host != "" && m.hw.GPU != "" {
		label = m.hw.Host + " · " + m.hw.OS
	}
	var rows []string
	room := w - rightW - 6 // the left side gives way to the machine: first the folder, then the logo
	logoW := lipgloss.Width("  " + logo[0] + "    ")
	withLogo := room >= logoW+24
	if !withLogo && room < 30 {
		return m.viewHeader(w, false)
	}
	for i := 0; i < 3; i++ {
		left := "  " + logo[i] + "    " + info[i]
		if !withLogo {
			left = "  " + info[i]
		}
		left = fit(left, room)
		right := ""
		if i < len(hw) {
			right = hw[i]
		}
		space := w - lipgloss.Width(left) - rightW - 2
		rows = append(rows, left+strings.Repeat(" ", max(space, 1))+right+strings.Repeat(" ", max(rightW-lipgloss.Width(right), 0)))
	}
	if roomy {
		// A blank row above the logo and one before the rule, when the
		// window has rows to spare.
		return "\n" + strings.Join(rows, "\n") + "\n\n" + headerRule(w, label)
	}
	return strings.Join(rows, "\n") + "\n" + headerRule(w, label)
}

// headerRule is the line under the header: the accent colour fading into
// the track, with a label at its right end.
func headerRule(w int, label string) string {
	n := w - 2
	tail := ""
	if label != "" {
		tail = " " + sDim.Render(label) + " "
		n -= lipgloss.Width(tail) + 2
	}
	from, to := shade(cAccent), shade(cTrack)
	var b strings.Builder
	b.WriteString(" ")
	for i := 0; i < max(n, 0); i++ {
		t := float64(i) / float64(max(n-1, 1))
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(blend(from, to, min(t*1.6, 1)))).Render("─"))
	}
	if tail != "" {
		b.WriteString(tail + lipgloss.NewStyle().Foreground(cTrack).Render("──"))
	}
	return b.String()
}

// hwLines are the header's right side: CPU and memory with their load, and
// the GPU, or the machine's name and system when there is none. The meters
// line up at the right.
func hwLines(h hwInfo) []string {
	if h.CPU == "" {
		return []string{sDim.Render("reading this machine…")}
	}
	tag := func(s string) string {
		return lipgloss.NewStyle().Foreground(cDim).Bold(true).Render(fmt.Sprintf("%-4s", s))
	}
	type row struct{ text, meter string }
	rows := []row{{tag("CPU") + shorten(h.CPU, 24) + sDim.Render(fmt.Sprintf(" · %d threads", h.Threads)), meter(h.CPUPct)}}
	if h.MemTotal > 0 {
		rows = append(rows, row{tag("RAM") + gib(h.MemUsed) + sDim.Render(" / "+gib(h.MemTotal)+" GB"), meter(100 * float64(h.MemUsed) / float64(h.MemTotal))})
	}
	switch {
	case h.GPU != "" && h.GPUMemTotal > 0:
		rows = append(rows, row{tag("GPU") + shorten(h.GPU, 18) + sDim.Render(" · "+gib(h.GPUMemUsed)+" / "+gib(h.GPUMemTotal)+" GB"), meter(h.GPUPct)})
	case h.GPU != "":
		rows = append(rows, row{tag("GPU") + shorten(h.GPU, 30), meter(h.GPUPct)})
	default:
		rows = append(rows, row{tag("SYS") + h.Host + sDim.Render(" · "+h.OS), ""})
	}
	width := 0
	for _, r := range rows {
		width = max(width, lipgloss.Width(r.text))
	}
	var out []string
	for _, r := range rows {
		if r.meter == "" {
			out = append(out, r.text)
			continue
		}
		out = append(out, r.text+strings.Repeat(" ", width-lipgloss.Width(r.text)+2)+r.meter)
	}
	return out
}

// hwBrief is the machine in one short line, for a short window.
func hwBrief(h hwInfo) string {
	if h.CPU == "" {
		return ""
	}
	var parts []string
	if h.CPUPct >= 0 {
		parts = append(parts, sDim.Render("CPU ")+loadColour(h.CPUPct).Render(fmt.Sprintf("%.0f%%", h.CPUPct)))
	}
	if h.MemTotal > 0 {
		parts = append(parts, sDim.Render("RAM ")+gib(h.MemUsed)+sDim.Render("/"+gib(h.MemTotal)+" GB"))
	}
	if h.GPU != "" {
		g := sDim.Render("GPU ") + shorten(h.GPU, 14)
		if h.GPUPct >= 0 {
			g += " " + loadColour(h.GPUPct).Render(fmt.Sprintf("%.0f%%", h.GPUPct))
		}
		parts = append(parts, g)
	}
	return strings.Join(parts, sFaint.Render("  ·  "))
}

// meter is a load as eight cells and a number, coloured by how high it is.
func meter(pct float64) string {
	if pct < 0 {
		return sFaint.Render("▱▱▱▱▱▱▱▱    …") // as wide as a meter with its number
	}
	on := int(pct/12.5 + 0.5)
	st := loadColour(pct)
	return st.Render(strings.Repeat("▰", on)) + lipgloss.NewStyle().Foreground(cTrack).Render(strings.Repeat("▱", 8-on)) + st.Render(fmt.Sprintf(" %3.0f%%", pct))
}

func loadColour(pct float64) lipgloss.Style {
	switch {
	case pct >= 85:
		return sBad
	case pct >= 60:
		return sWarn
	}
	return sOK
}

// shorten cuts plain text to n characters with an ellipsis.
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
