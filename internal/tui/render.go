package tui

import (
	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
)

var (
	reBold   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic = regexp.MustCompile(`(^|[^*\w])\*([^*\s][^*]*)\*`)
	reCode   = regexp.MustCompile("`([^`]+)`")
	reLink   = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	reNum    = regexp.MustCompile(`^(\s*)(\d+)\.\s+`)
	reBullet = regexp.MustCompile(`^(\s*)[-*+]\s+`)
	// a line that is only bold text, maybe ending in a colon: a heading
	reBoldLine = regexp.MustCompile(`^\*\*[^*]+\*\*:?$`)
)

// wrap folds text to width, keeping existing line breaks.
func wrap(s string, width int) string {
	if width < 20 {
		width = 20
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		out = append(out, wrapLine(para, width)...)
	}
	return strings.Join(out, "\n")
}

// wrapLine breaks a line at spaces only (a path such as ~/kyro-harness stays
// whole); a word longer than the width is cut where it must be.
func wrapLine(s string, width int) []string { return wrapHang(s, width, 0) }

// wrapHang is wrapLine with the lines after the first indented hang more
// columns, so a list item's text lines up under its first word. A style
// (an inline code chip, bold) that runs over a line break is closed at the
// end of the line and opened again on the next, so it never bleeds into
// what is drawn around the line and never goes missing on the next one.
func wrapHang(s string, width, hang int) []string {
	indent := s[:len(s)-len(strings.TrimLeft(s, " "))]
	cont := indent + strings.Repeat(" ", hang)
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	active := "" // the styles in force at the end of cur
	push := func(line string) {
		if active != "" {
			line += "\x1b[0m"
		}
		lines = append(lines, line)
	}
	lead := indent // what the line being filled starts with
	cur, curW := lead, len(lead)
	empty := func() bool { return curW == len(lead) }
	for _, w := range words {
		ww := ansi.StringWidth(w)
		if ww > width-len(cont) {
			if !empty() {
				push(cur)
			}
			for _, piece := range strings.Split(ansi.Hardwrap(w, width-len(cont), false), "\n") {
				line := cont + active + piece
				active = sgrAfter(active, piece)
				push(line)
			}
			lead = cont
			cur, curW = lead+active, len(lead)
			continue
		}
		switch {
		case empty():
			cur, curW = cur+w, curW+ww
		case curW+1+ww <= width:
			cur, curW = cur+" "+w, curW+1+ww
		default:
			push(cur)
			lead = cont
			cur, curW = lead+active+w, len(lead)+ww
		}
		active = sgrAfter(active, w)
	}
	if !empty() {
		push(cur)
	}
	return lines
}

// sgrAfter is the styles still in force after s, given those in force
// before it: each SGR sequence adds to them and a reset clears them.
func sgrAfter(active, s string) string {
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return active
		}
		j := i + 2
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
			j++
		}
		if j >= len(s) {
			return active
		}
		if s[j] == 'm' {
			if p := s[i+2 : j]; p == "" || p == "0" {
				active = ""
			} else {
				active += s[i : j+1]
			}
		}
		s = s[j+1:]
	}
}

func inline(s string) string {
	// The list marker is taken off first and put back last, so nothing below
	// ever sees its colour codes.
	marker := ""
	if m := reBullet.FindStringSubmatch(s); m != nil {
		marker = m[1] + sAccent.Render("•") + " "
		s = s[len(m[0]):]
	} else if m := reNum.FindStringSubmatch(s); m != nil {
		marker = m[1] + sAccent.Bold(true).Render(m[2]+".") + " "
		s = s[len(m[0]):]
	}
	var codes []string
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		codes = append(codes, sCode.Render(" "+strings.Trim(m, "`")+" "))
		return fmt.Sprintf("\x00%d\x00", len(codes)-1)
	})
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		p := reLink.FindStringSubmatch(m)
		return sLinkTxt.Render(p[1]) + sDim.Render(" ("+p[2]+")")
	})
	s = reBold.ReplaceAllStringFunc(s, func(m string) string { return sBold.Render(strings.Trim(m, "*")) })
	s = reItalic.ReplaceAllStringFunc(s, func(m string) string {
		sub := reItalic.FindStringSubmatch(m)
		return sub[1] + lipgloss.NewStyle().Italic(true).Render(sub[2])
	})
	for i, c := range codes {
		s = strings.Replace(s, fmt.Sprintf("\x00%d\x00", i), c, 1)
	}
	return marker + s
}

// styledWrap wraps text in one style with its `code` drawn as chips, as
// replies draw it, without splitting a chip across lines.
func styledWrap(text string, st lipgloss.Style, width, hang int) string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		var b strings.Builder
		rest := para
		for {
			loc := reCode.FindStringIndex(rest)
			if loc == nil {
				break
			}
			if loc[0] > 0 {
				b.WriteString(styleWords(rest[:loc[0]], st))
			}
			b.WriteString(sCode.Render(" " + strings.Trim(rest[loc[0]:loc[1]], "`") + " "))
			rest = rest[loc[1]:]
		}
		b.WriteString(styleWords(rest, st))
		out = append(out, wrapHang(b.String(), width, hang)...)
	}
	return strings.Join(out, "\n")
}

// styleWords styles each word on its own, so wrapping between them never
// cuts a style in half; the spaces stay plain.
func styleWords(s string, st lipgloss.Style) string {
	var b, word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			b.WriteString(st.Render(word.String()))
			word.Reset()
		}
	}
	for _, r := range s {
		if r == ' ' {
			flush()
			b.WriteRune(r)
			continue
		}
		word.WriteRune(r)
	}
	flush()
	return b.String()
}

// plainCode drops the backticks of `code` in a short label.
func plainCode(s string) string {
	return reCode.ReplaceAllStringFunc(s, func(m string) string { return strings.Trim(m, "`") })
}

// renderReply turns the model's Markdown into terminal text.
func renderReply(text string, width int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	var out []string
	inCode := false
	all := strings.Split(text, "\n")
	for i := 0; i < len(all); i++ {
		line := all[i]
		t := strings.TrimSpace(line)
		if !inCode && strings.HasPrefix(t, "|") && i+1 < len(all) && isTableRule(all[i+1]) {
			j := i + 2
			for j < len(all) && strings.HasPrefix(strings.TrimSpace(all[j]), "|") {
				j++
			}
			if tbl := renderTable(all[i:j], width-4); tbl != "" {
				out = append(out, tbl)
				i = j - 1
				continue
			}
		}
		if strings.HasPrefix(t, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			out = append(out, sLight.Render("  "+line))
			continue
		}
		switch {
		case strings.HasPrefix(t, "#"):
			out = append(out, sBold.Render(strings.TrimSpace(strings.TrimLeft(t, "#"))))
		case t == "---" || t == "***":
			out = append(out, sDim.Render(strings.Repeat("─", max(min(width-4, 40), 0))))
		default:
			hang := 0 // a list item's text lines up under its first word
			if m := reBullet.FindStringSubmatch(line); m != nil {
				hang = 2
			} else if m := reNum.FindStringSubmatch(line); m != nil {
				hang = len(m[2]) + 2
			}
			out = append(out, strings.Join(wrapHang(inline(line), width-2, hang), "\n"))
		}
	}
	body := strings.Join(out, "\n")
	lines := strings.Split(body, "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = sAccent.Render(glyphAgent) + " " + lines[i]
		} else {
			lines[i] = "  " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func renderUser(text string, width int) string { return renderUserWith(text, "", width) }

// renderUserWith draws the user's message on its band; extra (the attached
// files) follows in a fainter colour, on the last line when it fits.
func renderUserWith(text, extra string, width int) string {
	mark := lipgloss.NewStyle().Background(cUserBG).Foreground(cAccent).Bold(true)
	faint := lipgloss.NewStyle().Background(cUserBG).Foreground(cDim)
	lines := strings.Split(wrap(text, width-4), "\n")
	var out []string
	for i, l := range lines {
		l = strings.TrimRight(l, " ")
		line := sUser.Render(" ") + mark.Render("›") + sUser.Render(" "+l)
		if i > 0 {
			line = sUser.Render("   " + l)
		}
		used := 3 + lipgloss.Width(l)
		if i == len(lines)-1 && extra != "" && used+2+lipgloss.Width(extra) <= width {
			line += faint.Render("  " + extra)
			used += 2 + lipgloss.Width(extra)
			extra = ""
		}
		out = append(out, line+sUser.Render(strings.Repeat(" ", max(width-used, 0))))
	}
	if extra != "" {
		for _, l := range strings.Split(wrap(extra, width-4), "\n") {
			l = strings.TrimRight(l, " ")
			out = append(out, faint.Render("   "+l+strings.Repeat(" ", max(width-3-lipgloss.Width(l), 0))))
		}
	}
	return promptMark + strings.Join(out, "\n")
}

// promptMark marks where each of the user's messages starts (OSC 133, the
// terminals' shell integration): Windows Terminal, iTerm2, WezTerm, kitty
// and others jump between them with their own keys. It takes no room.
const promptMark = "\x1b]133;A\x07"

var toolLabel = map[string]string{
	"read_file": "Read", "write_file": "Write", "edit": "Edit", "glob": "Find", "grep_search": "Search",
	"run_shell_command": "Shell", "todo_write": "Tasks", "workflow": "Workflow", "ask_user": "Ask", "approve_plan": "Approve",
	"web_search": "Web", "web_fetch": "Fetch", "screenshot": "Screenshot",
	"verify": "Checks", "try_checks": "Try", "save_memory": "Memory", "agent": "Agent", "lsp": "Code", "skill": "Skill", "jobs": "Jobs",
	"session_search": "Recall",
}

func label(tool string) string {
	if l, ok := toolLabel[tool]; ok {
		return l
	}
	if i := strings.Index(tool, "__"); i > 0 { // MCP tools: server__tool
		return tool[i+2:]
	}
	return tool
}

// toolLook gives each kind of tool its own mark and colour.
func toolLook(tool string) (string, lipgloss.TerminalColor) {
	switch tool {
	case "read_file", "glob", "grep_search":
		return "◇", cAccent
	case "write_file", "edit":
		return "✎", cOrange
	case "run_shell_command":
		return "$", cOK
	case "web_search", "web_fetch":
		return "⌁", cCyan
	case "screenshot":
		return "▣", cPurple
	case "verify":
		return "✓", cOK
	case "try_checks":
		return "▷", cLight
	case "agent":
		return "◈", cPurple
	case "todo_write", "workflow":
		return "☰", cAccent
	case "jobs":
		return "↻", cWarn
	case "ask_user", "approve_plan":
		return "?", cWarn
	case "save_memory":
		return "✦", cLight
	case "lsp":
		return "⊙", cLight
	case "skill":
		return "✧", cLight
	}
	return "◆", cCyan // MCP and other tools
}

// untab turns tabs into spaces: terminals widen a tab to the next tab stop,
// which the screen cannot measure, so tabs would break the layout.
func untab(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// notFailure is a result the model must act on that is not a failure: a
// plan review's findings or a review still running, and the user's own
// choice to keep the checks or the workflow.
func notFailure(display string) bool {
	return strings.HasPrefix(display, "plan review") || display == "checks kept" || display == "workflow kept" || display == "verify paused for your message"
}

// renderToolEnd prints a finished tool call with a short preview.
func renderToolEnd(e agent.Event, width int, expanded bool) string {
	clean := func(s string) string { return untab(tools.TerminalText(s)) }
	e.Diff, e.Output, e.Display, e.Summary = clean(e.Diff), clean(e.Output), clean(e.Display), clean(e.Summary)
	indent := "  "
	if e.Sub != "" {
		indent = "  " + sDim.Render(glyphPipe+" "+e.Sub) + " "
	}
	icon, col := toolLook(e.Tool)
	switch {
	case e.IsError && notFailure(e.Display):
		icon, col = "?", cWarn
	case e.IsError:
		icon, col = glyphFail, cBad
	}
	st := lipgloss.NewStyle().Foreground(col)
	lbl := st.Bold(true).Render(fmt.Sprintf("%-11s", label(e.Tool)))
	if e.Tool == "workflow" && !e.IsError {
		if d := phaseDivider(e.Display, width); d != "" {
			return d
		}
	}
	head := fit(indent+st.Render(icon)+" "+lbl+" "+toolSummaryLine(e, width-lipgloss.Width(indent)-16), width-1)
	var b strings.Builder
	b.WriteString(head)
	pipe := sDim.Render("  " + glyphPipe + " ")
	if e.Sub != "" {
		return b.String()
	}
	switch {
	case e.Diff != "":
		lines := strings.Split(tools.TerminalText(e.Diff), "\n")
		max := 14
		if expanded {
			max = 400
		}
		for i, l := range lines {
			if i == max {
				b.WriteString("\n" + pipe + sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-max+e.DiffMore)))
				break
			}
			b.WriteString("\n" + diffLine(l, width))
		}
		if len(lines) <= max && e.DiffMore > 0 {
			b.WriteString("\n" + pipe + sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", e.DiffMore)))
		}
		b.WriteString("\n")
	case e.Tool == "run_shell_command" && strings.HasPrefix(e.Output, "Started background job"):
		// the line says it all; the running list shows the rest
	case e.Tool == "run_shell_command" || e.Tool == "verify":
		prev := outputPreview(e.Output, e.IsError, expanded, e.OutMore)
		if e.IsError && len(prev) > 0 && len(e.Display) > 20 && strings.Contains(e.Display, strings.TrimSpace(prev[0])[:min(40, len(strings.TrimSpace(prev[0])))]) {
			prev = prev[1:] // the line above already says it
		}
		for _, l := range prev {
			b.WriteString("\n" + pipe + truncate(l, width-6))
		}
	case e.IsError && e.Output != "":
		first := strings.SplitN(strings.TrimSpace(e.Output), "\n", 2)[0]
		said := strings.TrimSpace(first)
		if len(said) > 40 {
			said = said[:40]
		}
		if !strings.Contains(e.Display, said) { // not when the line above says it
			st := sBad
			if notFailure(e.Display) {
				st = sDim // work to do, not a failure
			}
			b.WriteString("\n" + pipe + st.Render(truncate(first, width-6)))
		}
	case e.Tool == "todo_write" || (e.Tool == "workflow" && expanded):
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n")[1:] {
			b.WriteString("\n" + pipe + taskLine(l))
		}
	case expanded && e.Output != "":
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n") {
			b.WriteString("\n" + pipe + truncate(l, width-6))
		}
	}
	return b.String()
}

func toolSummaryLine(e agent.Event, width int) string {
	s := e.Summary
	d := e.Display
	switch e.Tool {
	case "ask_user", "approve_plan", "web_search", "web_fetch", "save_memory":
		// words from a person or a page: "exit 0" there is not an exit code
	default:
		d = colourCounts(d)
	}
	if d != "" && d != s {
		if s != "" && strings.HasPrefix(d, s) {
			d = strings.TrimPrefix(d, s)
			d = strings.TrimLeft(d, " ·")
		}
		if d != "" {
			col := sDim
			switch {
			case e.IsError && notFailure(e.Display):
				col = sWarn
			case e.IsError:
				col = sBad
			}
			if s == "" {
				return truncate(col.Render(d), width)
			}
			return truncate(s, width*2/3) + " " + col.Render("· "+d)
		}
	}
	return truncate(s, width)
}

var (
	reCounts = regexp.MustCompile(`\+(\d+) -(\d+)`)
	reExit   = regexp.MustCompile(`exit (-?\d+)`)
)

// colourCounts colours "+3 -1" green and red, and "exit 0" green or red.
func colourCounts(d string) string {
	d = reCounts.ReplaceAllStringFunc(d, func(m string) string {
		p := reCounts.FindStringSubmatch(m)
		return sOK.Render("+"+p[1]) + " " + sBad.Render("−"+p[2])
	})
	d = reExit.ReplaceAllStringFunc(d, func(m string) string {
		code := reExit.FindStringSubmatch(m)[1]
		if code == "0" {
			return sOK.Render("✓ exit 0")
		}
		return sBad.Render("✗ exit " + code)
	})
	return d
}

func taskLine(l string) string {
	switch {
	case strings.HasPrefix(l, "[x] "):
		return sOK.Render(glyphOK) + " " + sDim.Strikethrough(true).Render(l[4:])
	case strings.HasPrefix(l, "[>] "):
		return sAccent.Render("■") + " " + sBold.Render(l[4:])
	case strings.HasPrefix(l, "[ ] "):
		return sDim.Render("□ " + l[4:])
	}
	return l
}

func diffLine(l string, width int) string {
	pipe := sDim.Render("  " + glyphPipe + " ")
	if l == "" {
		return pipe
	}
	band := func(st lipgloss.Style, text string) string {
		text = truncate(text, width-6)
		pad := max(width-6-lipgloss.Width(text), 0)
		return pipe + st.Render(text+strings.Repeat(" ", pad))
	}
	switch l[0] {
	case '-':
		n, rest := splitNum(l[1:])
		return band(sDel, fmt.Sprintf("%4s − %s", n, rest))
	case '+':
		n, rest := splitNum(l[1:])
		return band(sAdd, fmt.Sprintf("%4s + %s", n, rest))
	default:
		n, rest := splitNum(strings.TrimPrefix(l, " "))
		return pipe + sDim.Render(fmt.Sprintf("%4s   ", n)) + truncate(rest, width-14)
	}
}

func splitNum(s string) (string, string) {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// outputPreview picks a few lines of command output to show.
func outputPreview(out string, isErr bool, expanded bool, more int) []string {
	var lines []string
	section := ""
	for _, l := range strings.Split(tools.TerminalText(out), "\n") {
		switch {
		case strings.HasPrefix(l, "exit_code:"):
			continue
		case l == "stdout:" || l == "stderr:":
			section = l
			continue
		case strings.HasPrefix(l, "The command failed.") || strings.HasPrefix(l, "[output was long"):
			continue
		}
		if strings.TrimSpace(l) == "" {
			continue
		}
		if section == "stderr:" && isErr {
			l = sBad.Render(l)
		}
		lines = append(lines, l)
	}
	if expanded || len(lines)+more <= 4 {
		return lines
	}
	if isErr {
		return append(lines[len(lines)-3:], sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-3+more)))
	}
	return append(lines[:3], sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-3+more)))
}

func truncate(s string, w int) string {
	if w < 8 {
		w = 8
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	// Linear in the length of s, whatever it holds: a long line (minified
	// output, a big tool argument) must not take seconds to cut.
	return ansi.Truncate(s, w-1, "") + "…"
}

// renderGuide is the quiet line for a guidance note the model was given.
func renderGuide(e agent.Event, width int) string {
	prefix := "  "
	if e.Sub != "" {
		prefix = "  " + glyphPipe + " " + e.Sub + " "
	}
	return sDim.Render(truncate(prefix+"✦ guidance · "+e.Text, width-2))
}

func renderNotice(e agent.Event, width int) string {
	st := sDim
	mark := "·"
	switch e.Level {
	case "warn":
		st, mark = sWarn, "!"
	case "error":
		st, mark = sBad, glyphFail
	case "ok":
		st, mark = sOK, glyphOK
	case "limit": // the weekly limit: news, said calmly
		st, mark = sLight, "◷"
	}
	prefix := "  "
	if e.Sub != "" {
		prefix = "  " + sDim.Render(glyphPipe+" "+e.Sub) + " "
	}
	indent := strings.Repeat(" ", lipgloss.Width(prefix)+2)
	lines := strings.Split(wrap(e.Text, width-lipgloss.Width(indent)-1), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, " ")
		if i == 0 {
			lines[i] = prefix + st.Render(mark+" "+l)
		} else {
			lines[i] = indent + st.Render(l)
		}
	}
	return strings.Join(lines, "\n")
}

// gitBranch reads the current branch without running git.
func gitBranch(root string) string {
	b, err := os.ReadFile(filepath.Join(root, ".git", "HEAD"))
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, "ref: refs/heads/") {
		return strings.TrimPrefix(s, "ref: refs/heads/")
	}
	if len(s) >= 7 {
		return s[:7]
	}
	return s
}

func kfmt(n int) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprint(n)
}

// glyphs draw [K]YRO in a 6-pixel-high block font. Two pixel rows share one
// terminal row (▀ ▄ █), so the logo is three lines tall and renders cleanly
// in any font.
var glyphs = []struct {
	rows   [6]string
	accent bool // in the theme's accent colour; the K is bold in the text colour
}{
	{[6]string{"###", "#..", "#..", "#..", "#..", "###"}, true},
	{[6]string{"#...#", "#..#.", "###..", "#.#..", "#..#.", "#...#"}, false},
	{[6]string{"###", "..#", "..#", "..#", "..#", "###"}, true},
	{[6]string{"#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."}, true},
	{[6]string{"####.", "#...#", "####.", "#.#..", "#..#.", "#...#"}, true},
	{[6]string{".###.", "#...#", "#...#", "#...#", "#...#", ".###."}, true},
}

// Logo returns the three lines of the [K]YRO logo.
func Logo() []string {
	lines := make([]string, 3)
	for gi, g := range glyphs {
		for r := 0; r < 3; r++ {
			top, bot := g.rows[r*2], g.rows[r*2+1]
			var b strings.Builder
			for c := 0; c < len(top); c++ {
				t, u := top[c] == '#', bot[c] == '#'
				switch {
				case t && u:
					b.WriteString("█")
				case t:
					b.WriteString("▀")
				case u:
					b.WriteString("▄")
				default:
					b.WriteString(" ")
				}
			}
			sep := " "
			if gi == len(glyphs)-1 {
				sep = ""
			}
			style := sBold
			if g.accent {
				style = sAccent
			}
			lines[r] += style.Render(b.String()) + sep
		}
	}
	return lines
}

// Banner puts the logo beside up to three lines of details.
func Banner(info []string, width int) string {
	logo := Logo()
	var rows []string
	for i := 0; i < 3; i++ {
		line := "  " + logo[i] + "    "
		if i < len(info) {
			line += info[i]
		}
		rows = append(rows, line)
	}
	return strings.Join(rows, "\n")
}

// phaseDivider turns a workflow step into a divider across the screen:
// "── ● Plan ── the goal ───" when it starts, "── ✓ Build ── ● Verify ───"
// as it moves on.
func phaseDivider(display string, width int) string {
	rule := func(left string) string {
		return left + " " + sFaint.Render(strings.Repeat("─", max(width-lipgloss.Width(left)-3, 3)))
	}
	if from, to, ok := strings.Cut(display, " → "); ok {
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if phaseName[from] == "" || phaseName[to] == "" {
			return ""
		}
		left := sFaint.Render("──") + " " + sOK.Render(glyphOK+" "+phaseName[from]) + " " + sFaint.Render("──") + " "
		if to == "done" {
			return rule(left + sOK.Bold(true).Render(glyphOK+" Done"))
		}
		return rule(left + sAccent.Bold(true).Render("● "+phaseName[to]))
	}
	if rest, ok := strings.CutPrefix(display, "stopped · "); ok {
		phase, extra, _ := strings.Cut(rest, " · ")
		if phaseName[phase] == "" {
			return ""
		}
		left := sFaint.Render("──") + " " + sWarn.Bold(true).Render("■ Workflow stopped in "+phaseName[phase])
		if extra != "" {
			left += " " + sFaint.Render("──") + " " + sDim.Render(extra)
		}
		return rule(left)
	}
	if goal, ok := strings.CutPrefix(display, "plan · "); ok {
		left := sFaint.Render("──") + " " + sAccent.Bold(true).Render("● Plan") + " " + sFaint.Render("──") + " " + sWhite.Render(truncate(goal, width/2))
		return rule(left)
	}
	return ""
}

var reTableRule = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`)

func isTableRule(l string) bool { return reTableRule.MatchString(l) }

func tableCells(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(strings.TrimSuffix(l, "|"), "|")
	var out []string
	for _, c := range strings.Split(l, "|") {
		out = append(out, inline(strings.TrimSpace(c)))
	}
	return out
}

// renderTable draws a Markdown table with aligned columns, the header in
// bold; "" when it would not fit in width, so the raw lines are shown.
func renderTable(lines []string, width int) string {
	head := tableCells(lines[0])
	var rows [][]string
	for _, l := range lines[2:] {
		rows = append(rows, tableCells(l))
	}
	n := len(head)
	w := make([]int, n)
	for i, c := range head {
		w[i] = lipgloss.Width(c)
	}
	for _, r := range rows {
		for i := 0; i < n && i < len(r); i++ {
			w[i] = max(w[i], lipgloss.Width(r[i]))
		}
	}
	total := 0
	for _, x := range w {
		total += x + 3
	}
	if total > width || n == 0 {
		return ""
	}
	cell := func(s string, i int) string { return s + strings.Repeat(" ", max(w[i]-lipgloss.Width(s), 0)) }
	sep := sFaint.Render(" │ ")
	var b strings.Builder
	var hs []string
	for i, c := range head {
		hs = append(hs, sBold.Render(cell(c, i)))
	}
	b.WriteString(strings.Join(hs, sep))
	var rule []string
	for _, x := range w {
		rule = append(rule, strings.Repeat("─", x))
	}
	b.WriteString("\n" + sFaint.Render(strings.Join(rule, "─┼─")))
	for _, r := range rows {
		var cs []string
		for i := 0; i < n; i++ {
			c := ""
			if i < len(r) {
				c = r[i]
			}
			cs = append(cs, cell(c, i))
		}
		b.WriteString("\n" + strings.Join(cs, sep))
	}
	return b.String()
}
