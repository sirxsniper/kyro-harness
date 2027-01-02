package tui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

var (
	// Bold text may hold italic text, never more bold: "**a** and **b**"
	// stays two spans. Italic text neither starts nor ends with a space, so
	// the stars of a glob such as "*.go and *.py" are not taken for it.
	reBold   = regexp.MustCompile(`\*\*((?:[^*]|\*[^*\s](?:[^*]*[^*\s])?\*)+)\*\*`)
	reItalic = regexp.MustCompile(`(^|[^*\w])\*([^*\s](?:[^*]*[^*\s])?)\*`)
	reCode   = regexp.MustCompile("`([^`]+)`")
	reLink   = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	reNum    = regexp.MustCompile(`^(\s*)(\d+)\.\s+`)
	reBullet = regexp.MustCompile(`^(\s*)[-*+]\s+`)
	// a line that is only bold text, maybe ending in a colon: a heading.
	// Its bold text may hold italic text, as reBold's does.
	reBoldLine = regexp.MustCompile(`^\*\*(?:[^*]|\*[^*\s](?:[^*]*[^*\s])?\*)+\*\*:?$`)
	reStrike   = regexp.MustCompile(`~~([^~\s][^~]*)~~`)
	reTask     = regexp.MustCompile(`^\[([ xX])\]\s+`)
	reURL      = regexp.MustCompile("https?://[^\\s<>\"'`\\x00]+")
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
		ww := cells(w)
		if ww > width-len(cont) {
			if !empty() {
				push(cur)
			}
			for _, piece := range hardCells(w, width-len(cont)) {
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

// inline draws a line's Markdown spans: code, links and bare addresses,
// bold, italic and struck text, and a list item's marker (a task item's box
// in place of its bullet). No __bold__ or _italic_: those would break
// names such as __init__ written outside backticks.
func inline(s string) string {
	// The list marker is taken off first and put back last, so nothing below
	// ever sees its colour codes.
	marker := ""
	if m := reBullet.FindStringSubmatch(s); m != nil {
		s = s[len(m[0]):]
		if t := reTask.FindStringSubmatch(s); t != nil {
			box := sDim.Render("□")
			if t[1] != " " {
				box = sOK.Render("✓")
			}
			marker = m[1] + box + " "
			s = s[len(t[0]):]
		} else {
			marker = m[1] + sAccent.Render("•") + " "
		}
	} else if m := reNum.FindStringSubmatch(s); m != nil {
		marker = m[1] + sAccent.Bold(true).Render(m[2]+".") + " "
		s = s[len(m[0]):]
	}
	// Code, links and addresses are held aside while the rest is styled, so
	// a * or ~ inside them is never read as Markdown. lipgloss draws
	// underlined and struck text rune by rune, which would break the mark of
	// what is held inside them, so a link's text and struck text put it back
	// before they are styled. What is put back ends in a reset, so the
	// styles around it are turned on again after it.
	var held []string
	hold := func(x string) string {
		held = append(held, x)
		return fmt.Sprintf("\x00%d\x00", len(held)-1)
	}
	unhold := func(x string) string {
		for i := len(held) - 1; i >= 0; i-- { // a link's text may hold code
			ph := fmt.Sprintf("\x00%d\x00", i)
			if j := strings.Index(x, ph); j >= 0 {
				x = x[:j] + keepAround(held[i], sgrAfter("", x[:j])) + x[j+len(ph):]
			}
		}
		return x
	}
	s = reCode.ReplaceAllStringFunc(s, func(m string) string { return hold(sCode.Render(strings.Trim(m, "`"))) })
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		p := reLink.FindStringSubmatch(m)
		return hold(hyperlink(p[2], restyle(unhold(p[1]), sLinkTxt)+sDim.Render(" ("+p[2]+")")))
	})
	s = reURL.ReplaceAllStringFunc(s, func(m string) string {
		// The closing marks of bold, italic or struck text around an
		// address stay outside it, so the text around it is still drawn.
		u := strings.TrimRight(m, ".,;:!?)*~")
		return hold(hyperlink(u, restyle(u, sLinkTxt))) + m[len(u):] // in one run, so bold or italic around it holds
	})
	// Bold, struck and italic text may sit inside one another in any order:
	// each holds over the styles already drawn inside it, and the styles
	// already drawn around it are turned on again after it.
	italic := func(m string) string {
		sub := reItalic.FindStringSubmatch(m)
		return sub[1] + restyle(sub[2], lipgloss.NewStyle().Italic(true))
	}
	// Italic text inside bold is drawn before the bold around it, so its
	// stars are read where they stand and not after a colour code.
	s = replaceKeeping(s, reBold, func(m string) string {
		return restyle(replaceKeeping(m[2:len(m)-2], reItalic, italic), sBold)
	})
	s = replaceKeeping(s, reStrike, func(m string) string {
		return restyle(unhold(strings.Trim(m, "~")), sDim.Strikethrough(true))
	})
	s = replaceKeeping(s, reItalic, italic)
	return marker + unhold(s)
}

// keepAround is styled text r put where the styles on are in force: they
// are turned on again after each of its resets, so the text after it is
// still drawn in them.
func keepAround(r, on string) string {
	if on == "" {
		return r
	}
	return strings.ReplaceAll(r, "\x1b[0m", "\x1b[0m"+on)
}

// replaceKeeping is re.ReplaceAllStringFunc for styled text: the styles in
// force where a match starts stay in force after what replaces it.
func replaceKeeping(s string, re *regexp.Regexp, f func(string) string) string {
	var b strings.Builder
	active, last := "", 0
	for _, loc := range re.FindAllStringIndex(s, -1) {
		active = sgrAfter(active, s[last:loc[0]])
		b.WriteString(s[last:loc[0]])
		r := keepAround(f(s[loc[0]:loc[1]]), active)
		active = sgrAfter(active, r)
		b.WriteString(r)
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// sgrOf is the escape sequence that turns a style on; "" on a terminal
// without colours.
func sgrOf(st lipgloss.Style) string {
	probe := st.Render("\x00")
	if i := strings.Index(probe, "\x00"); i > 0 {
		return probe[:i]
	}
	return ""
}

// restyle puts s in a style that stays in force over the styles inside it:
// it is turned on again after each of their resets.
func restyle(s string, st lipgloss.Style) string {
	on := sgrOf(st)
	if on == "" || s == "" {
		return s
	}
	return on + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on) + "\x1b[0m"
}

// styledWrap wraps text in one style with its `code` drawn as chips, as
// replies draw it, without splitting a chip across lines.
func styledWrap(text string, st lipgloss.Style, width, hang int) string {
	return styledWrapWith(text, st, sCode, width, hang)
}

// styledWrapWith is styledWrap with the chips drawn in chip.
func styledWrapWith(text string, st, chip lipgloss.Style, width, hang int) string {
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
			b.WriteString(chip.Render(strings.Trim(rest[loc[0]:loc[1]], "`")))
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

func renderUser(text string, width int) string { return renderUserWith(text, "", width) }

// rePasteToken is the token a long paste leaves in the input box; the band
// draws it as a chip, and the model gets the pasted text in its place.
var rePasteToken = regexp.MustCompile(`\[pasted text \d+ · ([\d,]+ lines?) · ([\d.]+ (?:B|KB|MB))\]`)

// userFold is how many wrapped rows a message may take before the band
// shows only its start and its end.
const userFold = 12

// renderUserWith draws the user's message on its band, its `code` as chips
// and a long paste as one chip; extra (the attached files, or a note such
// as the question it answers) follows in a fainter colour, on the last line
// when it fits. A long message shows its first rows and its last, with how
// many lines are left out between them. One empty row follows, so what
// comes next does not touch the band.
func renderUserWith(text, extra string, width int) string {
	// The attached files stand apart from the message; a note that starts
	// "· " reads on from it.
	gap := "  "
	if strings.HasPrefix(extra, "· ") {
		gap = " "
	}
	mark := lipgloss.NewStyle().Background(cUserBG).Foreground(cAccent).Bold(true)
	faint := lipgloss.NewStyle().Background(cUserBG).Foreground(cDim)
	chip := lipgloss.NewStyle().Background(cUserBG).Foreground(cCyan)
	fold := lipgloss.NewStyle().Background(cUserBG).Foreground(cFaint)
	room := max(width-4, 16)
	// Each source line is wrapped on its own, so a row knows which line it
	// came from and the fold can count the lines it leaves out.
	type row struct {
		text string
		src  int
	}
	var rows []row
	for i, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		para, chips := pasteChips(untab(para))
		for _, r := range strings.Split(styledWrapWith(para, sUser, chip, room, 0), "\n") {
			rows = append(rows, row{fillChips(strings.TrimRight(r, " "), &chips), i})
		}
	}
	if len(rows) > userFold {
		head, tail := rows[:8], rows[len(rows)-2:]
		shown := map[int]bool{}
		for _, r := range append(append([]row(nil), head...), tail...) {
			shown[r.src] = true
		}
		left := map[int]bool{}
		for _, r := range rows[8 : len(rows)-2] {
			if !shown[r.src] {
				left[r.src] = true
			}
		}
		note := row{text: fold.Render("… " + plural1(len(left), "more line", "more lines")), src: -1}
		if len(left) == 0 { // one long line: its middle rows are left out
			note.text = fold.Render("… " + plural1(len(rows)-10, "more row", "more rows"))
		}
		rows = append(append(append([]row(nil), head...), note), tail...)
	}
	var out []string
	for i, r := range rows {
		line := sUser.Render(" ") + mark.Render("›") + sUser.Render(" ") + r.text
		if i > 0 {
			line = sUser.Render("   ") + r.text
		}
		if i == len(rows)-1 && extra != "" && cellWidth(line)+len(gap)+cellWidth(extra) <= width {
			line += faint.Render(gap + extra)
			extra = ""
		}
		line += sUser.Render(strings.Repeat(" ", max(width-cellWidth(line), 0)))
		out = append(out, withBG(line, cUserBG, width))
	}
	if extra != "" {
		for _, l := range strings.Split(wrap(extra, width-4), "\n") {
			l = strings.TrimRight(l, " ")
			out = append(out, faint.Render("   "+l+strings.Repeat(" ", max(width-3-cellWidth(l), 0))))
		}
	}
	return promptMark + strings.Join(out, "\n") + "\n"
}

// pasteChips puts a stand-in of the chip's own width in place of each
// paste token, so wrapping counts the chip's cells and never breaks it.
func pasteChips(s string) (string, []string) {
	var chips []string
	s = rePasteToken.ReplaceAllStringFunc(s, func(m string) string {
		p := rePasteToken.FindStringSubmatch(m)
		c := "▸ pasted text · " + p[1] + " · " + p[2]
		chips = append(chips, c)
		return strings.Repeat("\ue000", cells(c))
	})
	return s, chips
}

// fillChips draws the chips back over their stand-ins, in order, taking
// what it uses from chips; a chip that had to be cut across rows is drawn
// in its pieces.
func fillChips(s string, chips *[]string) string {
	if len(*chips) == 0 || !strings.ContainsRune(s, '\ue000') {
		return s
	}
	st := lipgloss.NewStyle().Background(cUserBG).Foreground(cDim)
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if rs[i] != '\ue000' {
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i
		for j < len(rs) && rs[j] == '\ue000' {
			j++
		}
		n := j - i
		var piece []rune
		for n > 0 && len(*chips) > 0 {
			c := []rune((*chips)[0])
			take := min(n, len(c))
			piece = append(piece, c[:take]...)
			if take == len(c) {
				*chips = (*chips)[1:]
			} else {
				(*chips)[0] = string(c[take:])
			}
			n -= take
		}
		b.WriteString(st.Render(string(piece)))
		i = j
	}
	return b.String()
}

// promptMark marks where each of the user's messages starts (OSC 133, the
// terminals' shell integration): Windows Terminal, iTerm2, WezTerm, kitty
// and others jump between them with their own keys. It takes no room.
const promptMark = "\x1b]133;A\x07"

var toolLabel = map[string]string{
	"read_file": "Read", "write_file": "Write", "edit": "Edit", "glob": "Find", "grep_search": "Search", "repo_map": "Map",
	"run_shell_command": "Shell", "todo_write": "Tasks", "workflow": "Workflow", "ask_user": "Ask", "approve_plan": "Approve",
	"web_search": "Web", "web_fetch": "Fetch", "screenshot": "Screenshot", "browser": "Browser",
	"verify": "Checks", "try_checks": "Try", "memory": "Memory", "save_memory": "Memory", "agent": "Agent", "lsp": "Code", "skill": "Skill", "jobs": "Jobs",
	"session_search": "Recall", "codemode": "Script",
	"make_picture": "Picture", "retouch_picture": "Retouch", "make_song": "Song", // Kyro Cloud's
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
	case "read_file", "glob", "grep_search", "repo_map":
		return "◇", cAccent
	case "write_file", "edit":
		return "✎", cOrange
	case "run_shell_command":
		return "$", cOK
	case "web_search", "web_fetch":
		return "⌁", cCyan
	case "screenshot", "browser":
		return "▣", cPurple
	case "verify":
		return "✓", cOK
	case "try_checks":
		return "▷", cLight
	case "agent":
		return "◈", cPurple
	case "todo_write", "workflow":
		return "≣", cAccent
	case "jobs":
		return "↻", cWarn
	case "ask_user", "approve_plan":
		return "?", cWarn
	case "memory", "save_memory": // save_memory: the tool's name before, in a conversation reopened
		return "✦", cLight
	case "lsp":
		return "⊙", cLight
	case "skill":
		return "✧", cLight
	case "make_picture", "retouch_picture":
		return "▣", cPurple
	case "make_song":
		return "♪", cPurple
	}
	return "◆", cCyan // MCP and other tools
}

// untab makes text from outside Kyro safe to draw (drawable): tabs become
// spaces, as terminals widen a tab to the next tab stop, which the screen
// cannot measure, and nothing that moves the cursor or colours what follows
// is left.
func untab(s string) string { return drawable(s) }

// notFailure is a result the model must act on that is not a failure: a
// plan review's findings or a review still running, a workflow that waits
// for its plan, and the user's own choice to keep the checks or the
// workflow.
func notFailure(display string) bool {
	return strings.HasPrefix(display, "plan review") || display == "plan it first" || display == "checks kept" || display == "workflow kept" || display == "verify paused for your message"
}

// renderToolEnd prints a finished tool call with a short preview.
func renderToolEnd(e agent.Event, width int, expanded bool) string {
	e.Diff, e.Output, e.Display, e.Summary = drawable(e.Diff), drawable(e.Output), drawable(e.Display), drawable(e.Summary)
	// The row's first column holds a ⚑ for a risky call, a space after it,
	// so the icon stays in the third column whether it has one or not.
	mark := flagMark(e.Flags, e.Unasked)
	indent := mark + " "
	if e.Sub != "" {
		indent = mark + " " + sDim.Render(glyphPipe+" "+e.Sub) + " "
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
	// The chips (UNASKED, then the danger flags) end the line: the summary
	// gives way to them first; where even the icon and the label leave them
	// no room, they go on rows of their own under it (withChips).
	chips, chipsW := toolChips(e.Flags, e.Unasked)
	headFor := func(e agent.Event) string {
		lead := indent + st.Render(icon) + " " + lbl + " "
		keep := cellWidth(lead)
		if room := width - 1 - chipsW - 2; chips != "" && room >= keep {
			return withChips(lead+toolSummaryLine(e, room-keep), keep, width-1, e.Flags, e.Unasked)
		}
		return withChips(fit(lead+toolSummaryLine(e, width-cellWidth(indent)-16), width-1), keep, width-1, e.Flags, e.Unasked)
	}
	head := headFor(e)
	// Whether the line was cut is read before its chips, which end it whole
	// or have rows of their own.
	cutHead := func(h string) bool {
		if chips != "" {
			h, _, _ = strings.Cut(ansi.Strip(h), "\n")
			h = strings.TrimSuffix(strings.TrimSpace(h), strings.TrimSpace(ansi.Strip(chips)))
		}
		return headCut(h)
	}
	// A change's line too narrow for where it happened and its counts
	// keeps the counts and the report: the place goes first.
	if (e.Tool == "edit" || e.Tool == "write_file") && cutHead(head) {
		if d := tools.WithoutPlace(e.Display); d != e.Display {
			shown := e
			shown.Display = d
			head = headFor(shown)
		}
	}
	var b strings.Builder
	b.WriteString(head)
	pipe := sDim.Render("  " + glyphPipe + " ")
	if e.Sub != "" {
		return b.String()
	}
	var checkRows []string
	if e.Tool == "verify" && !expanded {
		checkRows = verifyRows(e.Output, width, e.OutMore)
	}
	switch {
	case e.Diff != "":
		lines := strings.Split(tools.TerminalText(e.Diff), "\n")
		look := diffLookFor(e.Summary, lines)
		max := diffFold
		switch {
		case expanded:
			max = 400
		case look.newFile:
			max = newFileFold
		}
		for i := range lines {
			if i == max {
				b.WriteString("\n" + pipe + sDim.Render(moreLines(len(lines)-max+e.DiffMore)))
				break
			}
			b.WriteString("\n" + look.row(i, width))
		}
		if len(lines) <= max && e.DiffMore > 0 {
			b.WriteString("\n" + pipe + sDim.Render(moreLines(e.DiffMore)))
		}
		b.WriteString("\n")
	case e.Tool == "run_shell_command" && strings.HasPrefix(e.Output, "Started background job"):
		// the line says it all; the running list shows the rest
	case e.Tool == "verify" && !expanded && len(checkRows) > 0:
		for _, l := range checkRows {
			b.WriteString("\n" + pipe + l)
		}
	case e.Tool == "run_shell_command" || e.Tool == "verify":
		out := e.Output
		if e.Tool == "verify" {
			out = verifyBody(out)
		}
		prev := outputPreview(out, e.IsError, expanded, e.OutMore)
		if e.IsError && len(prev) > 0 && len(e.Display) > 20 && strings.Contains(e.Display, strings.TrimSpace(prev[0])[:min(40, len(strings.TrimSpace(prev[0])))]) {
			prev = prev[1:] // the line above already says it
		}
		for _, l := range prev {
			b.WriteString("\n" + pipe + truncate(linkURLs(l), width-6))
		}
	case e.IsError && (e.Output != "" || cutHead(head)):
		first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(e.Output), "\n", 2)[0])
		if first == "" {
			first = e.Display
		}
		said := first
		if len(said) > 40 {
			said = said[:40]
		}
		// Shown when the line above does not say it, or was cut before it
		// could: the whole reason, over two rows at most. A line above that
		// only starts it then leaves it out, so it is read once, in full.
		if first != "" && (cutHead(head) || !strings.Contains(e.Display, said)) {
			if repeatsReason(e.Display, first) {
				shown := e
				shown.Display = ""
				b.Reset()
				b.WriteString(headFor(shown))
			}
			// A reason that starts with the file the line above names goes
			// on from it, so the path is read once. So does one the line
			// above starts to name, when the path is too long for the rows
			// under it to hold it and the reason as well.
			above := ansi.Strip(b.String())
			if p, rest, ok := agent.LeadPath(e.Tool, e.Summary, first); ok && (strings.Contains(above, p) || cutHead(above) && len(wrapHang(first, max(width-6, 20), 0)) > 2) {
				first = rest
			} else if s := strings.TrimSpace(e.Summary); s != "" && strings.Contains(ansi.Strip(b.String()), s) {
				if rest, ok := strings.CutPrefix(first, s); ok && (strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, ": ")) {
					first = strings.TrimLeft(rest, ": ")
				}
			}
			st := sBad
			if notFailure(e.Display) {
				st = sDim // work to do, not a failure
			}
			rows := wrapHang(first, max(width-6, 20), 0)
			if len(rows) > 2 {
				rows = []string{rows[0], truncate(strings.Join(rows[1:], " "), width-6)}
			}
			for _, r := range rows {
				b.WriteString("\n" + pipe + st.Render(r))
			}
		}
	case e.Tool == "todo_write" || (e.Tool == "workflow" && expanded):
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n")[1:] {
			b.WriteString("\n" + pipe + taskLine(l))
		}
	case expanded && e.Output != "":
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n") {
			b.WriteString("\n" + pipe + truncate(linkURLs(l), width-6))
		}
	}
	return b.String()
}

// repeatsReason reports whether a tool's display is the start of the reason
// it failed (the agent shows the reason's first line, cut, when the tool
// gives no display of its own), or all of it.
func repeatsReason(display, reason string) bool {
	d := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(display), "…"))
	return d != "" && strings.HasPrefix(reason, d)
}

// headCut says the tool's line was cut at the edge of the screen.
func headCut(head string) bool {
	return strings.HasSuffix(strings.TrimSpace(ansi.Strip(head)), "…")
}

func toolSummaryLine(e agent.Event, width int) string {
	s := e.Summary
	d := e.Display
	if _, rest, ok := agent.LeadPath(e.Tool, s, d); ok {
		d = rest // the summary names the path already
	}
	switch e.Tool {
	case "ask_user", "approve_plan":
		// a person's words: "exit 0" there is not an exit code, and their
		// `code` reads as code
		s = codeSpans(s)
	case "web_search", "web_fetch", "memory", "save_memory":
		// words from a page: "exit 0" there is not an exit code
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
			// What the call saved (a screenshot's picture) is a link on
			// its line, as is a web address in it.
			if e.Link != "" {
				d = hyperlink(linkTarget(e.Link), d)
			} else {
				d = linkURLs(d)
			}
			// restyle, not Render: the display's own colours (an exit code,
			// the counts) end with a reset, and the rest of it keeps col.
			if s == "" {
				return truncate(restyle(d, col), width)
			}
			// The summary takes the room the display leaves, and two thirds
			// of the line when the display is longer than a third of it, so
			// a short display is never cut to give the summary a few cells.
			room := width - cellWidth(d) - 3
			if cellWidth(d) > width/3 {
				room = width * 2 / 3
			}
			return cutSummary(linkURLs(s), room) + " " + restyle("· "+d, col)
		}
	}
	return truncate(linkURLs(s), width)
}

// cutSummary is truncate for a summary beside its display: a cut that
// lands after a space leaves no gap before the "…".
func cutSummary(s string, w int) string {
	t := truncate(s, w)
	if t == s {
		return s
	}
	return strings.TrimRight(strings.TrimSuffix(t, "…"), " ") + "…"
}

// codeSpans draws the `code` in a line of words as code, without its
// backticks.
func codeSpans(s string) string {
	return reCode.ReplaceAllStringFunc(s, func(m string) string { return sCode.Render(strings.Trim(m, "`")) })
}

// codeSpansIn is codeSpans for a line drawn in a style of its own: the
// words in text, the code in code, each part styled apart, so the line's
// style holds after the code as well as before it.
func codeSpansIn(s string, text, code lipgloss.Style) string {
	var b strings.Builder
	last := 0
	for _, loc := range reCode.FindAllStringIndex(s, -1) {
		if loc[0] > last {
			b.WriteString(text.Render(s[last:loc[0]]))
		}
		b.WriteString(code.Render(s[loc[0]+1 : loc[1]-1]))
		last = loc[1]
	}
	if last < len(s) {
		b.WriteString(text.Render(s[last:]))
	}
	return b.String()
}

var (
	reCounts = regexp.MustCompile(`\+(\d+) -(\d+)`)
	// a new file's lines, all added: "new, +12 lines"
	reNewLines = regexp.MustCompile(`\+\d+ lines?\b`)
	reExit     = regexp.MustCompile(`exit (-?\d+)`)
)

// colourCounts colours "+3 -1" green and red, and "exit 0" green or red;
// the line's own mark says whether it worked.
func colourCounts(d string) string {
	d = reCounts.ReplaceAllStringFunc(d, func(m string) string {
		p := reCounts.FindStringSubmatch(m)
		return sOK.Render("+"+p[1]) + " " + sBad.Render("−"+p[2])
	})
	d = reNewLines.ReplaceAllStringFunc(d, func(m string) string { return sOK.Render(m) })
	d = reExit.ReplaceAllStringFunc(d, func(m string) string {
		code := reExit.FindStringSubmatch(m)[1]
		if code == "0" {
			return sOK.Render("exit 0")
		}
		return sBad.Render("exit " + code)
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

// A change's block in the conversation is folded after diffFold lines of
// its diff, a new file's after newFileFold of its lines: the row under it
// says how many more there are, and ctrl+o (or a click on that row in the
// full window) shows them all. A new file's lines are all additions, so a
// few of them say what it is; a change's lines are the change itself, so
// more of them are worth the room.
const (
	diffFold    = 20
	newFileFold = 8
)

// diffLook is how a diff's lines are drawn: changed lines on green and red
// bands, with their code's colours and the words that changed lit; a new
// file as its code, numbered, with no band; prose files with a long changed
// line going on to a second row.
type diffLook struct {
	newFile bool
	lang    string
	prose   bool
	lines   []string    // the diff's lines, as diffLookFor was given them
	paint   []diffPaint // how each of them is coloured (diffpaint.go)
}

// diffLookFor picks the look for the diff of path: a new file when every
// line that is not empty adds one. The diff's own " … " marks, between
// parts and for the changed lines left out, are not lines of the file.
func diffLookFor(path string, lines []string) diffLook {
	d := diffLook{lang: extLang(path), lines: lines}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".txt", ".markdown":
		d.prose = true
	}
	d.newFile = true
	any := false
	for _, l := range lines {
		if l == "" || strings.HasPrefix(strings.TrimSpace(l), "…") {
			continue
		}
		any = true
		if l[0] != '+' {
			d.newFile = false
			break
		}
	}
	d.newFile = d.newFile && any
	d.paint = paintDiff(lines, d.lang)
	return d
}

// row draws line i of the diff the look was made for.
func (d diffLook) row(i, width int) string { return d.draw(d.lines[i], d.paint[i], width) }

// draw draws one line of a diff: "+12 text" added, "-12 text" removed,
// " 12 text" unchanged, coloured with p.
func (d diffLook) draw(l string, p diffPaint, width int) string {
	pipe := sDim.Render("  " + glyphPipe + " ")
	if l == "" {
		return pipe
	}
	if d.newFile && l[0] == '+' {
		n, rest := splitNum(l[1:])
		lead := pipe + sDim.Render(fmt.Sprintf("%4s", n)) + " " + sOK.Render("▎") + " "
		room := max(width-2-cellWidth(lead), 8)
		if d.prose {
			rows := wrapHang(rest, room, 0)
			if len(rows) > 1 {
				return lead + sLight.Render(rows[0]) + "\n" + pipe + "    " + " " + sOK.Render("▎") + " " +
					sLight.Render(truncate(strings.Join(rows[1:], " "), room))
			}
		}
		spans := p.spans
		if spans == nil {
			spans = []hlSpan{{rest, hlPlain}}
		}
		rows := spanRows(spans, room, room)
		row := rows[0]
		if len(rows) > 1 {
			row = cutTo(row, room-1, "") + sDim.Render("…")
		}
		return lead + row
	}
	band := func(bg, hot, mark lipgloss.TerminalColor, sign, n, text string) string {
		num := lipgloss.NewStyle().Background(bg).Foreground(mark)
		body := lipgloss.NewStyle().Background(bg).Foreground(cText)
		if lipgloss.ColorProfile() == termenv.ANSI {
			// 16 colours have no band: the whole line is drawn in its
			// sign's colour, as git draws a diff, instead of its code's.
			body = body.Foreground(mark)
			p.spans = nil
		}
		head := fmt.Sprintf("%4s %s ", n, sign)
		room := max(width-6-cellWidth(head), 8)
		row := func(lead, t string, p diffPaint) string {
			if p.empty() {
				t = truncate(t, room)
				return pipe + lead + body.Render(t+strings.Repeat(" ", max(room-cellWidth(t), 0)))
			}
			return pipe + lead + p.fit(t, room, true, body, bg, hot)
		}
		if d.prose && cellWidth(text) > room {
			rows := wrapHang(text, room, 0)
			if len(rows) > 1 {
				// The marks go with the words onto the two rows.
				shown := []string{rows[0], truncate(strings.Join(rows[1:], " "), room)}
				ps := p.onto(text, shown)
				return row(num.Render(head), shown[0], ps[0]) + "\n" + row(body.Render(strings.Repeat(" ", cellWidth(head))), shown[1], ps[1])
			}
		}
		return row(num.Render(head), text, p)
	}
	switch l[0] {
	case '-':
		n, rest := splitNum(l[1:])
		return band(cDelBG, cDelWordBG, cBad, "−", n, rest)
	case '+':
		n, rest := splitNum(l[1:])
		return band(cAddBG, cAddWordBG, cOK, "+", n, rest)
	default:
		n, rest := splitNum(strings.TrimPrefix(l, " "))
		lead := pipe + sDim.Render(fmt.Sprintf("%4s   ", n))
		if p.empty() {
			return lead + truncate(rest, width-14)
		}
		return lead + p.fit(rest, width-14, false, lipgloss.NewStyle(), nil, nil)
	}
}

func splitNum(s string) (string, string) {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

var (
	// a line that is only a rule: ===, ---, ___
	reRuleOnly = regexp.MustCompile(`^\s*[=\-_*~#]{5,}\s*$`)
	// lines that say what failed: a test's name, an error, a file:line
	reFailName = regexp.MustCompile(`^(--- FAIL|FAIL:|ERROR:|FAILED |panic:)`)
	reFailErr  = regexp.MustCompile(`^\s*[\w.]*(Error|Exception)\b|(?i:\berror\b)[:\[]`)
	reFailAt   = regexp.MustCompile(`\.\w+:\d+(:\d+)?:\s`)
)

// kyroLine is a line Kyro adds to a result for the model, not the
// command's own output. A command that worked may print words like Kyro's
// own ("All checks passed!"), so only the two notes that never come from
// a command are dropped there; failed is the longer list, for a failure.
func kyroLine(l string, failed bool) bool {
	if strings.HasPrefix(l, "The command failed.") || strings.HasPrefix(l, "[output was long") {
		return true
	}
	if !failed {
		return false
	}
	for _, p := range []string{"The command timed out", "The command was stopped because", "Verify failed.", "All checks passed", "Verify stopped to read"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return strings.Contains(l, "is not held any more")
}

// outputLines is a command's output as the lines worth reading: no blank
// lines, no section markers, nothing Kyro added for the model. stderr
// tells which came from the error stream; failed says the command failed.
func outputLines(out string, failed bool) (lines []string, stderr []bool) {
	section := ""
	for _, l := range strings.Split(tools.TerminalText(out), "\n") {
		switch {
		case strings.HasPrefix(l, "exit_code:"):
			continue
		case l == "stdout:" || l == "stderr:":
			section = l
			continue
		case kyroLine(l, failed):
			continue
		}
		if strings.TrimSpace(l) == "" {
			continue
		}
		lines = append(lines, l)
		stderr = append(stderr, section == "stderr:")
	}
	return lines, stderr
}

// failLines picks, from a failed command's output, the lines that say what
// failed, in their order: the failing test, the first error and the first
// file:line, then the last line. nil when none says it.
func failLines(lines []string) (pick []int) {
	var keep []int
	name, errLine, at := -1, -1, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if reRuleOnly.MatchString(l) || strings.HasPrefix(t, "Traceback (most recent call last):") || strings.HasPrefix(t, "File \"") && l != t {
			continue
		}
		keep = append(keep, i)
		if strings.HasPrefix(l, "PASS  ") {
			continue
		}
		switch {
		case reFailName.MatchString(l):
			if name < 0 {
				name = i
			}
		case reFailErr.MatchString(l):
			if errLine < 0 {
				errLine = i
			}
		case reFailAt.MatchString(l):
			if at < 0 {
				at = i
			}
		}
	}
	if name < 0 && errLine < 0 && at < 0 {
		return nil
	}
	for _, i := range keep {
		if i == name || i == errLine || i == at {
			pick = append(pick, i)
		}
	}
	if last := keep[len(keep)-1]; pick[len(pick)-1] != last {
		pick = append(pick, last)
	}
	return pick
}

// outputPreview picks a few lines of command output to show: the start of
// what worked, and of what failed the lines that say why.
func outputPreview(out string, isErr bool, expanded bool, more int) []string {
	lines, stderr := outputLines(out, isErr)
	if isErr {
		for i := range lines {
			if stderr[i] {
				lines[i] = sBad.Render(lines[i])
			}
		}
	}
	if expanded || len(lines)+more <= 4 {
		return lines
	}
	if isErr {
		plain, _ := outputLines(out, true)
		if pick := failLines(plain); pick != nil {
			if more == 0 && len(lines)-len(pick) <= 1 {
				return lines // the row that says one is left out would take its place
			}
			var shown []string
			for _, i := range pick {
				shown = append(shown, lines[i])
			}
			return append(shown, sFaint.Render(moreLines(len(lines)-len(pick)+more)))
		}
		k := min(3, len(lines))
		return append(lines[len(lines)-k:], sDim.Render(moreLines(len(lines)-k+more)))
	}
	k := min(3, len(lines))
	return append(lines[:k], sDim.Render(moreLines(len(lines)-k+more)))
}

// moreLines is the row under cut output: how many of its lines are not
// shown, and the key that shows them.
func moreLines(n int) string {
	return "… " + plural1(n, "more line", "more lines") + " · ctrl+o"
}

// reCheck reads one check's line in verify's result: PASS, FAIL or STOPPED,
// the check, its time (or, for one that ran out of time, when it was
// stopped) and, for a pass, what it printed last; reCheckBare the line
// with no time for a check script changed since it was agreed.
var (
	reCheck     = regexp.MustCompile(`^(PASS|FAIL|STOPPED)  (.*)  (\((?:[0-9][0-9a-zµ. ]*|stopped after [^)]*)\))(?: · (.*))?$`)
	reCheckBare = regexp.MustCompile(`^(FAIL)  (.+? changed since the checks were agreed with the plan)()()`)
)

// verifyEnd is where verify's own closing words start. They are matched
// whole, so a check's own output ("All checks passed!") is not taken for
// them.
var verifyEnd = regexp.MustCompile(`^(Verify failed\. Fix the failures|Verify stopped to read the user's message|All checks passed(?:\.$|, but a changed file draws)|A changed file draws a screen|\d+ checks? could not run: )`)

// verifyCheck reads one check's line in verify's result; nil for any other.
func verifyCheck(l string) []string {
	if m := reCheck.FindStringSubmatch(l); m != nil {
		return m
	}
	return reCheckBare.FindStringSubmatch(l)
}

// failKeep is how many lines of a failed check's output the conversation
// keeps, besides the lines that say why it failed.
const failKeep = 10

// slimVerify is verify's result as its printed rows need it: every check's
// line, the first lines of each failure's output with the lines that say
// why it failed, and the closing words. A long result cut anywhere else
// would lose the line of a failed check, or put one check's output under
// another. more counts the lines left out; ok is false when the result is
// not in verify's form.
func slimVerify(out string) (slim string, more int, ok bool) {
	var kept, block []string
	inFail := false
	flush := func() {
		var lines []string
		for _, l := range block {
			if strings.TrimSpace(l) != "" {
				lines = append(lines, l)
			}
		}
		keep := map[int]bool{}
		for i := 0; i < len(lines) && i < failKeep; i++ {
			keep[i] = true
		}
		for _, i := range failLines(lines) {
			keep[i] = true
		}
		for i, l := range lines {
			if keep[i] {
				kept = append(kept, l)
			}
		}
		if len(lines) > 0 {
			kept = append(kept, "")
		}
		more += len(lines) - len(keep)
		block = nil
	}
	lines := strings.Split(tools.TerminalText(out), "\n")
	for i, l := range lines {
		if m := verifyCheck(l); m != nil {
			flush()
			kept = append(kept, l)
			inFail, ok = m[1] == "FAIL", true
			continue
		}
		if verifyEnd.MatchString(l) {
			flush()
			kept = append(kept, lines[i:]...)
			inFail = false
			break
		}
		if inFail {
			block = append(block, l)
			continue
		}
		kept = append(kept, l)
	}
	flush()
	return strings.Join(kept, "\n"), more, ok
}

// verifyBody is verify's result without its closing words, which are for
// the model.
func verifyBody(out string) string {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if verifyEnd.MatchString(l) {
			return strings.Join(lines[:i], "\n")
		}
	}
	return out
}

type checkRun struct {
	state, check, took, tail string
	out                      []string
}

// verifyRows draws verify's result check by check: when all pass, the first
// three and how many more; when any fails, each failure with the lines of
// its output that say why, then how many passed and how many lines of the
// failures are not drawn. more is how many lines of output the
// conversation does not hold. nil when the result is not in verify's form.
func verifyRows(out string, width, more int) []string {
	var runs []checkRun
	for _, l := range strings.Split(tools.TerminalText(out), "\n") {
		if m := verifyCheck(l); m != nil {
			runs = append(runs, checkRun{state: m[1], check: m[2], took: m[3], tail: m[4]})
			continue
		}
		if verifyEnd.MatchString(l) {
			break
		}
		if n := len(runs); n > 0 && runs[n-1].state == "FAIL" && strings.TrimSpace(l) != "" {
			runs[n-1].out = append(runs[n-1].out, l)
		}
	}
	if len(runs) == 0 {
		return nil
	}
	room := max(width-6, 20)
	took := func(r checkRun) string {
		if r.took == "" {
			return ""
		}
		return sDim.Render(" " + r.took)
	}
	var rows, failed []string
	passed, hidden := 0, more // hidden: the lines of failures not drawn
	for _, r := range runs {
		switch r.state {
		case "PASS":
			passed++
		case "STOPPED":
			failed = append(failed, truncate(sWarn.Render("■")+" "+r.check+took(r)+sDim.Render(" · stopped"), room))
		case "FAIL":
			failed = append(failed, truncate(sBad.Render(glyphFail)+" "+r.check+took(r), room))
			var why []string
			if pick := failLines(r.out); pick != nil {
				for _, i := range pick {
					why = append(why, r.out[i])
				}
			} else if len(r.out) > 0 {
				why = []string{r.out[0]}
			}
			why = why[:min(len(why), 2)]
			for _, l := range why {
				failed = append(failed, "    "+truncate(strings.TrimSpace(l), room-4))
			}
			hidden += len(r.out) - len(why)
		}
	}
	if len(failed) > 0 {
		rows = failed
		if passed > 0 {
			rows = append(rows, sDim.Render(fmt.Sprintf("%s %d passed", glyphOK, passed)))
		}
		if hidden > 0 {
			rows = append(rows, sDim.Render(moreLines(hidden)))
		}
		return rows
	}
	for i, r := range runs {
		if i == 3 {
			rows = append(rows, sDim.Render(fmt.Sprintf("… and %d more passed", len(runs)-3)))
			break
		}
		tail := ""
		if r.tail != "" {
			tail = sDim.Render(" · " + r.tail)
		}
		rows = append(rows, truncate(sOK.Render(glyphOK)+" "+r.check+took(r)+tail, room))
	}
	return rows
}

func truncate(s string, w int) string {
	if w < 8 {
		w = 8
	}
	if cellWidth(s) <= w {
		return s
	}
	// Linear in the length of s, whatever it holds: a long line (minified
	// output, a big tool argument) must not take seconds to cut.
	return cutTo(s, w-1, "") + "…"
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
	indent := strings.Repeat(" ", cellWidth(prefix)+2)
	// A notice of Kyro's own can carry words from outside: an error, a
	// file's name, the goal.
	lines := strings.Split(wrap(drawable(e.Text), width-cellWidth(indent)-1), "\n")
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

// Banner puts the still logo beside up to three lines of details.
func Banner(info []string, width int) string { return BannerAt(info, width, logoIdle, 0) }

// BannerAt is Banner with the logo in state s, t ms after it began: the
// logo with CODE down its chip from 72 columns, KYRO alone from 56, and
// below that KYRO in one line with the first detail, the others under it.
func BannerAt(info []string, width int, s logoState, t int) string {
	var logo []string
	switch {
	case width >= 72:
		logo = logoRows4(s, t)
	case width >= 56:
		logo = logoRows(s, t)
	default:
		first := ""
		if len(info) > 0 {
			first = info[0]
		}
		rows := []string{"  " + logoLine(s, t) + "  " + first}
		for _, l := range info[min(len(info), 1):] {
			rows = append(rows, "  "+l)
		}
		return strings.Join(rows, "\n")
	}
	var rows []string
	for i := range logo {
		line := "  " + logo[i]
		if i < len(info) {
			line += "    " + info[i]
		}
		rows = append(rows, line)
	}
	return strings.Join(rows, "\n")
}

// phaseDivider turns a workflow step into a divider across the screen:
// "── ● Build ── its plan ───" when it starts, "── ✓ Build ── ● Review ───"
// as it moves on.
func phaseDivider(display string, width int) string {
	rule := func(left string) string {
		return left + " " + sFaint.Render(strings.Repeat("─", max(width-cellWidth(left)-3, 3)))
	}
	if from, to, ok := strings.Cut(display, " → "); ok {
		to, tail, _ := strings.Cut(to, " · ") // the whole run's time, at done
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if phaseName[from] == "" || phaseName[to] == "" {
			return ""
		}
		left := sFaint.Render("──") + " " + sOK.Render(glyphOK+" "+phaseName[from]) + " " + sFaint.Render("──") + " "
		if tail = strings.TrimSpace(tail); tail != "" {
			tail = sDim.Render(" · " + tail)
		}
		if to == "done" {
			return rule(left + sOK.Bold(true).Render(glyphOK+" Done") + tail)
		}
		return rule(left + sAccent.Bold(true).Render("● "+phaseName[to]) + tail)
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
	if plan, ok := strings.CutPrefix(display, "build · "); ok {
		left := sFaint.Render("──") + " " + sAccent.Bold(true).Render("● Build") + " " + sFaint.Render("──") + " " + sWhite.Render(truncate(plan, width/2))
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

// tableAlign reads a table's rule row: "---:" right-aligns its column,
// ":---:" centres it, anything else keeps it to the left.
func tableAlign(rule string, n int) []byte {
	al := make([]byte, n)
	rule = strings.TrimSpace(rule)
	rule = strings.TrimPrefix(strings.TrimSuffix(rule, "|"), "|")
	for i, c := range strings.Split(rule, "|") {
		if i >= n {
			break
		}
		c = strings.TrimSpace(c)
		switch {
		case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":"):
			al[i] = 'c'
		case strings.HasSuffix(c, ":"):
			al[i] = 'r'
		default:
			al[i] = 'l'
		}
	}
	return al
}

// renderTable draws a Markdown table with aligned columns, the header in
// bold, in at most width cells. A table too wide gives up cells from its
// widest column, one at a time, down to each column's floor (its longest
// word, between 8 and 20 cells), and wraps the cells; when even the floors
// do not fit, each row is drawn as "Header: value · Header: value".
func renderTable(lines []string, width int) string {
	head := tableCells(lines[0])
	n := len(head)
	if n == 0 {
		return ""
	}
	al := tableAlign(lines[1], n)
	var rows [][]string
	for _, l := range lines[2:] {
		r := tableCells(l)
		for len(r) < n {
			r = append(r, "")
		}
		rows = append(rows, r[:n])
	}
	w := make([]int, n)
	floor := make([]int, n)
	for i := 0; i < n; i++ {
		long := 0
		for j := -1; j < len(rows); j++ {
			c := head[i]
			if j >= 0 {
				c = rows[j][i]
			}
			w[i] = max(w[i], cellWidth(c))
			for _, word := range strings.Fields(ansi.Strip(c)) {
				long = max(long, cells(word))
			}
		}
		floor[i] = min(max(8, min(long, 20)), w[i])
	}
	total := func() int {
		t := 3 * (n - 1)
		for _, x := range w {
			t += x
		}
		return t
	}
	for total() > width {
		j := -1
		for i := range w {
			if w[i] > floor[i] && (j < 0 || w[i] > w[j]) {
				j = i
			}
		}
		if j < 0 {
			return stackedTable(head, rows, width)
		}
		w[j]--
	}
	cell := func(s string, i int) string {
		pad := max(w[i]-cellWidth(s), 0)
		switch al[i] {
		case 'r':
			return strings.Repeat(" ", pad) + s
		case 'c':
			return strings.Repeat(" ", pad/2) + s + strings.Repeat(" ", pad-pad/2)
		}
		return s + strings.Repeat(" ", pad)
	}
	sep := sFaint.Render(" │ ")
	// draw lays out one row of cells, each wrapped in its column, as many
	// lines as its tallest cell. A link a cell wraps over is closed at the
	// end of each of its pieces, so the separators and the cells beside it
	// are never part of it.
	draw := func(r []string, st *lipgloss.Style) []string {
		wrapped := make([][]string, n)
		tall := 1
		for i := range r {
			wrapped[i] = strings.Split(balanceLinks(strings.Join(wrapHang(r[i], max(w[i], 1), 0), "\n")), "\n")
			tall = max(tall, len(wrapped[i]))
		}
		var out []string
		for k := 0; k < tall; k++ {
			cs := make([]string, n)
			for i := range r {
				c := ""
				if k < len(wrapped[i]) {
					c = wrapped[i][k]
				}
				c = cell(c, i)
				if st != nil {
					c = restyle(c, *st)
				}
				cs[i] = c
			}
			out = append(out, strings.Join(cs, sep))
		}
		return out
	}
	rule := make([]string, n)
	for i, x := range w {
		rule[i] = strings.Repeat("─", x)
	}
	ruleRow := sFaint.Render(strings.Join(rule, "─┼─"))
	out := draw(head, &sBold)
	out = append(out, ruleRow)
	var body [][]string
	tall := false
	for _, r := range rows {
		d := draw(r, nil)
		tall = tall || len(d) > 1
		body = append(body, d)
	}
	for i, d := range body {
		if i > 0 && tall { // rows over several lines read apart
			out = append(out, ruleRow)
		}
		out = append(out, d...)
	}
	return strings.Join(out, "\n")
}

// stackedTable draws each row of a table too wide for any columns as its
// cells one after another, each named by its header.
func stackedTable(head []string, rows [][]string, width int) string {
	var out []string
	for i, r := range rows {
		if i > 0 {
			out = append(out, sFaint.Render(strings.Repeat("─", max(width, 8))))
		}
		// Each "Header: value" stays on one line when it fits there.
		line := ""
		for j, c := range r {
			if strings.TrimSpace(ansi.Strip(c)) == "" {
				continue
			}
			part := restyle(head[j]+":", sBold) + " " + c
			switch {
			case line == "":
				line = part
			case cellWidth(line)+3+cellWidth(part) <= width:
				line += sDim.Render(" · ") + part
			default:
				out = append(out, wrapHang(line, max(width, 20), 0)...)
				line = part
			}
		}
		if line != "" {
			out = append(out, wrapHang(line, max(width, 20), 0)...)
		}
	}
	if len(rows) == 0 {
		out = wrapHang(restyle(strings.Join(head, " · "), sBold), max(width, 20), 0)
	}
	return strings.Join(out, "\n")
}

// renderShown is a document printed before a question, such as a plan.
// A plain one (an import's preview) is drawn as written: its lines and
// their indents kept, a long one wrapped, nothing in it read as Markdown,
// so a hook's * or [x](y) shows as the command runs it.
func renderShown(title, text string, w int, plain bool) string {
	if title == "" {
		title = "Plan"
	}
	body := renderDoc(text, max(w-4, 30))
	if plain {
		body = wrap(strings.TrimRight(text, "\n"), max(w-4, 30))
	} else if cl, ok := renderShownChecklist(title, text, max(w-4, 30)); ok {
		body = cl // a plan with its checklist, or a proposal to change one (checklist.go)
	}
	return leftBar(sAccent.Bold(true).Render(strings.ToUpper(title))+"\n"+body, cAccent)
}
