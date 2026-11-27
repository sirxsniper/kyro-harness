package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// welcome fills an empty conversation: what to type, centred.
func (m *model) welcome(w, rows int) string {
	key := func(k, what string) string { return sAccent.Bold(true).Render(k) + " " + sDim.Render(what) }
	gap := "     "
	// Each row of tips holds the whole ones that fit; a narrow window leaves
	// out the last ones rather than cutting one short.
	tips := func(items ...string) string { return joinFit(items, gap, w-2) }
	body := []string{
		sBold.Render("Ready when you are"),
		sDim.Render("Ask about this project, or ask for a change."),
		"",
		tips(key("/", "commands"), key("@", "attach a file"), key("!", "run a command"), key("ctrl+j", "new line")),
		tips(key("shift+tab", "mode"), key("tab", "work view"), key("ctrl+r", "your messages")),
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
		fv.header, fv.headSays = m.viewHeader(w, tall)
		fv.headAt, fv.headW = time.Now(), key
	}
	if room < 6 {
		fv.says = headParts{}
		return ""
	}
	fv.says = fv.headSays
	return fv.header
}

// headParts is what a header shows whole: the model's id and its
// reasoning. The status bar under it leaves those out.
type headParts struct{ model, effort bool }

// viewHeader is the top part: Kyro's logo with what it runs and where on
// the left, the machine on the right, and a rule under them. Short windows
// get one line of it.
func (m *model) viewHeader(w int, tall bool) (string, headParts) {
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
	hw := hwLines(m.hw)

	if !tall || w < 72 {
		line, says := m.headerLine(w, folder, modeStyle.Render(modeName))
		return line + "\n" + headerRule(w, ""), says
	}
	logo := Logo()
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
	lead := logoW
	if !withLogo {
		lead = 2
	}
	// The mode follows the folder, which gives way first, keeping its last
	// part. The session's name comes after them in the room still left,
	// cut or left out, never at the folder's cost.
	where := sDim.Render(" · ") + modeStyle.Render(modeName)
	where = shortPath(folder, room-lead-lipgloss.Width(where)) + where
	if n := m.sessionName(); n != "" {
		switch left := room - lead - lipgloss.Width(where) - 3; {
		case lipgloss.Width(n) <= left:
			where += sDim.Render(" · " + n)
		case left >= 8:
			where += sDim.Render(" · " + ansi.Truncate(n, left, "…"))
		}
	}
	row, says := m.modelRow(room - lead)
	info := []string{sBold.Render("Kyro Harness") + "  " + sDim.Render(m.o.Version), row, where}
	for i := 0; i < 3; i++ {
		left := "  " + logo[i] + "    " + info[i]
		if !withLogo {
			left = "  " + info[i]
		}
		if i == 1 && lipgloss.Width(left) > room {
			says = headParts{} // cut: the status bar keeps them
		}
		left = fit(left, room)
		right := ""
		if i < len(hw) {
			right = hw[i]
		}
		// The rows end at the frame's right edge, width-2.
		space := w - lipgloss.Width(left) - rightW - 1
		rows = append(rows, left+strings.Repeat(" ", max(space, 1))+right+strings.Repeat(" ", max(rightW-lipgloss.Width(right), 0)))
	}
	if roomy {
		// A blank row above the logo and one before the rule, when the
		// window has rows to spare.
		return "\n" + strings.Join(rows, "\n") + "\n\n" + headerRule(w, label), says
	}
	return strings.Join(rows, "\n") + "\n" + headerRule(w, label), says
}

// modelRow is the tall header's model row in room cells: the model and
// its reasoning, and the context size when there is room for it. A model
// id too long for the row is cut, never its reasoning. says is which of
// the model's id and its reasoning the row holds whole.
func (m *model) modelRow(room int) (string, headParts) {
	id, window, effort := m.modelParts()
	named := m.a.HasModel() && !m.connecting // id is the model's, not why there is none
	if window == "" && effort == "" {
		return id, headParts{model: named}
	}
	dot := sDim.Render(" · ")
	if window != "" {
		window = dot + window
	}
	if effort != "" {
		effort = dot + effort
	}
	both := headParts{model: named, effort: effort != ""}
	switch {
	case lipgloss.Width(id+window+effort) <= room:
		return id + window + effort, both
	case lipgloss.Width(id+effort) <= room:
		return id + effort, both
	case room-lipgloss.Width(effort) >= 12:
		return ansi.Truncate(id, room-lipgloss.Width(effort), "…") + effort, headParts{effort: effort != ""}
	}
	return id, headParts{model: named}
}

// modelParts are the model in use (or why there is none), its context size
// and its reasoning: the level set, else the one the server uses.
func (m *model) modelParts() (id, window, effort string) {
	switch {
	case m.connecting:
		return sDim.Render("connecting to " + m.o.ConnectName + "…"), "", ""
	case !m.a.HasModel():
		return sWarn.Render("no model connected"), "", ""
	}
	mm := m.a.Model()
	id = mm.Info.ID
	if mm.Info.Context > 0 {
		window = sDim.Render(kTokens(min(m.a.Window(), mm.Info.Context)) + " context")
	}
	e := m.a.EffortActive()
	if e == "" {
		e = m.a.DefaultEffort()
	}
	if e != "" {
		effort = sDim.Render(e)
	}
	return id, window, effort
}

// headerLine is the header in one line, for a short or narrow window. It
// keeps, in this order, "Kyro", the folder's last part, the mode, the model
// and its reasoning, then the folder's parents. The version and the context
// size go first, then the machine on the right when the rest does not fit
// beside it whole.
func (m *model) headerLine(w int, folder, mode string) (string, headParts) {
	dot := sDim.Render(" · ")
	kyro := "  " + sAccent.Bold(true).Render("Kyro")
	model, window, effort := m.modelParts()
	named := m.a.HasModel() && !m.connecting
	session := ""
	if n := m.sessionName(); n != "" {
		session = sDim.Render(n)
	}
	// The folder never gets shorter than its last part to make room for
	// the parts after it.
	shortest := min(lipgloss.Width(folder), lipgloss.Width(pathEnd(folder)))
	type layout struct {
		line, folder string
		room         int       // the cells the folder had
		all          bool      // the mode, the model, its reasoning and any context size asked for are there
		says         headParts // the model's id and its reasoning, when there
	}
	// build lays the parts out in room cells: the mode always, then the
	// model, the context size and the reasoning while they fit beside the
	// folder's last part, then the folder in the room left, and the
	// session's name when there is still room.
	build := func(room int, version, withWindow bool) layout {
		head := kyro
		if version {
			head += " " + sDim.Render(m.o.Version)
		}
		parts := []string{model, effort}
		if withWindow {
			parts = []string{model, window, effort}
		}
		after := []string{mode}
		for _, p := range parts {
			if p != "" {
				after = append(after, p)
			}
		}
		used, kept := lipgloss.Width(head+dot), 0
		for i, p := range after {
			if i > 0 && used+shortest+lipgloss.Width(dot+p) > room {
				break
			}
			used += lipgloss.Width(dot + p)
			kept++
		}
		f := shortPath(folder, room-used)
		line := head + dot + f
		var says headParts
		for _, p := range after[:kept] {
			line += dot + p
			says.model = says.model || p == model && named
			says.effort = says.effort || p == effort && effort != ""
		}
		if session != "" && lipgloss.Width(line+dot+session) <= room {
			line += dot + session
		}
		return layout{line, f, room - used, kept == len(after), says}
	}
	// full is the longest layout with the whole folder, else the one that
	// keeps the mode, the model and its reasoning with the folder shortened.
	full := func(room int) layout {
		for _, v := range []struct{ version, window bool }{{true, true}, {false, true}} {
			if l := build(room, v.version, v.window); l.all && l.folder == folder {
				return l
			}
		}
		return build(room, false, false)
	}
	right := hwBrief(m.hw)
	rw := lipgloss.Width(right)
	if right != "" && w-rw-4 >= 30 {
		// The machine stays while the mode, the model and its reasoning fit
		// beside it, and the folder keeps 16 columns (or all of itself) and
		// the whole of its last part.
		l := full(w - rw - 4)
		last := strings.TrimPrefix(pathEnd(folder), "…")
		if l.all && (l.folder == folder || l.room >= 16 && strings.HasSuffix(l.folder, last)) {
			if lipgloss.Width(l.line) > w-rw-4 {
				l.says = headParts{} // cut: the status bar keeps them
			}
			left := fit(l.line, w-rw-4)
			// It ends at the frame's right edge, width-2.
			return left + strings.Repeat(" ", max(w-lipgloss.Width(left)-rw-1, 2)) + right, l.says
		}
	}
	l := full(w - 2)
	if lipgloss.Width(l.line) > w {
		l.says = headParts{}
	}
	return fit(l.line, w), l.says
}

// shortPath fits a folder in n cells: its start ("~/", "/" or "C:\") and
// its last part always, then as many of its parents as fit, nearest first,
// with "…" for the ones left out: "~/…/services/billing-api", or
// "…/billing-api". Only when even that is too wide is the last part cut.
func shortPath(p string, n int) string {
	if lipgloss.Width(p) <= n {
		return p
	}
	sep := pathSep(p)
	root, rest := "", p
	switch {
	case strings.HasPrefix(p, "~"+sep):
		root, rest = "~"+sep, p[2:]
	case strings.HasPrefix(p, sep):
		root, rest = sep, p[1:]
	case len(p) > 2 && p[1] == ':' && p[2:3] == sep:
		root, rest = p[:3], p[3:]
	}
	parts := strings.Split(strings.TrimSuffix(rest, sep), sep)
	last := parts[len(parts)-1]
	keep := last
	for i := len(parts) - 2; i >= 0; i-- {
		next := parts[i] + sep + keep
		if lipgloss.Width(root+"…"+sep+next) > n {
			break
		}
		keep = next
	}
	if s := root + "…" + sep + keep; lipgloss.Width(s) <= n {
		return s
	}
	if s := "…" + sep + last; lipgloss.Width(s) <= n {
		return s
	}
	if n >= 4 {
		return "…" + sep + ansi.Truncate(last, n-2, "…")
	}
	return ansi.Truncate(last, max(n, 1), "…")
}

// pathSep is the separator a folder's path uses.
func pathSep(p string) string {
	if !strings.Contains(p, "/") && strings.Contains(p, `\`) {
		return `\`
	}
	return "/"
}

// pathEnd is the shortest form shortPath gives a folder without cutting
// its name: "…/billing-api".
func pathEnd(p string) string {
	sep := pathSep(p)
	parts := strings.Split(strings.TrimSuffix(p, sep), sep)
	return "…" + sep + parts[len(parts)-1]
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
	var b strings.Builder
	b.WriteString(" ")
	for i := 0; i < max(n, 0); i++ {
		t := float64(i) / float64(max(n-1, 1))
		b.WriteString(lipgloss.NewStyle().Foreground(gradientColour(cAccent, cTrack, min(t*1.6, 1))).Render("─"))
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
