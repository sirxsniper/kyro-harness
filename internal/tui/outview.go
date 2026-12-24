package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The output viewer (ctrl+o) shows a tool's whole output on its own screen,
// drawn as the work view is: the newest cut block on screen first, the
// others with ← and →. It takes the work view's place, so keys, the mouse
// and the alternate screen reach it the same way.

// outView is the output viewer's state.
type outView struct {
	list  []*toolEntry // the outputs it steps through, oldest first
	at    int          // the one shown
	top   int          // its first row in view
	h     int          // rows the output had room for when last drawn
	total int          // and rows it holds
	note  string       // what the last key did ("Copied …")
	// noteOK says the note is a copy made.
	noteOK bool
	// rows is the shown output drawn, for output rowsAt at width rowsW.
	rows          []string
	rowsAt, rowsW int
}

// wholeMax is how much of a long output's file the viewer reads.
const wholeMax = 2 << 20

// reLongOutput is the line the shell tool adds after a capped output's
// stdout and stderr, naming the file that holds it whole.
var reLongOutput = regexp.MustCompile(`(?m)^\[output was long; the full text is in (.+)\]$`)

// reCheckCut is the line verify and try_checks add under a failing
// check's cut output, naming the file that holds that check's output
// whole; try_checks indents it with the output.
var reCheckCut = regexp.MustCompile(`^( *)\[output cut; the whole output is in (.+)\]$`)

// reOutputFile is the name the shell tool gives that file.
var reOutputFile = regexp.MustCompile(`^output-\d+\.txt$`)

// stderrMark is the line between stdout and stderr in the shell tool's
// file of a long output.
const stderrMark = "\n--- stderr ---\n"

// openOutput opens the output viewer: in the full window on the newest
// block on screen that leaves lines out, otherwise on the newest output.
func (m *model) openOutput() tea.Cmd {
	list := m.cv.outputs(m.lastTool)
	if len(list) == 0 {
		return m.say("No tool output to show yet.", "info")
	}
	at := len(list) - 1
	if m.full {
		if i := m.visibleCut(list); i >= 0 {
			at = i
		}
	}
	cmd := m.openWork()
	m.work.out = &outView{list: list, at: at, rowsAt: -1}
	return cmd
}

// clickFold opens the output viewer on the tool block whose folded row
// ("… 12 more lines · ctrl+o") is at column x of row y of the full
// window, and reports whether there was one there. While a box is open
// (a question, a permission, the settings, a picker) the click does
// nothing, as ctrl+o does nothing then: the box has the keys.
func (m *model) clickFold(x, y int) (tea.Cmd, bool) {
	fv := &m.fv
	row := y - fv.midTop
	if m.work != nil || m.perm != nil || m.ask != nil || m.input != nil || m.pick != nil || fv.view.len() == 0 || row < 0 || row >= fv.shown {
		return nil, false
	}
	line := fv.top + row
	if line >= fv.view.len() || !strings.Contains(ansi.Strip(fv.view.at(line)), "· ctrl+o") {
		return nil, false
	}
	list := m.cv.outputs(m.lastTool)
	for i := len(list) - 1; i >= 0; i-- {
		if e := list[i]; e.pass == m.cv.pass && e.cut && line >= e.line && line < e.line+e.rows {
			cmd := m.openWork()
			m.work.out = &outView{list: list, at: i, rowsAt: -1}
			return cmd, true
		}
	}
	return nil, false
}

// outputs is the tool results the viewer steps through; with no lastTool
// the conversation was cleared, and its outputs with it.
func (c *convoExtra) outputs(last *agent.Event) []*toolEntry {
	if last == nil {
		c.toolHist = nil
		return nil
	}
	return append([]*toolEntry(nil), c.toolHist...)
}

// visibleCut is the newest output whose block, cut short, is in the middle
// of the full window as last drawn (-1: none).
func (m *model) visibleCut(list []*toolEntry) int {
	top, bottom := m.fv.top, m.fv.top+m.fv.shown
	for i := len(list) - 1; i >= 0; i-- {
		e := list[i]
		if e.pass == m.cv.pass && e.cut && e.line < bottom && e.line+e.rows > top {
			return i
		}
	}
	return -1
}

// readWhole is the start of file, up to wholeMax, ending on a whole line,
// and whether there is more of it than that.
func readWhole(path string) (text string, more bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, wholeMax+1))
	if err != nil {
		return "", false, err
	}
	if len(b) > wholeMax {
		b = b[:wholeMax]
		if i := bytes.LastIndexByte(b, '\n'); i > 0 {
			b = b[:i]
		}
		more = true
	}
	return string(b), more, nil
}

// wholeOutput is a shell output with what the tool cut read back from the
// file it named, up to wholeMax, laid out as an output that was not cut:
// its exit code, stdout and stderr. Only the shell tool's own note counts:
// the last line of the output that names a file, and only when that file
// holds this output. A line quoted from somewhere else (a log the command
// printed) leaves the output as it is.
func wholeOutput(out string) string {
	all := reLongOutput.FindAllStringSubmatchIndex(out, -1)
	if len(all) == 0 {
		return out
	}
	loc := all[len(all)-1]
	path := strings.TrimSpace(out[loc[2]:loc[3]])
	text, more, err := readWhole(path)
	if err != nil || !holdsOutput(out[:loc[0]], text, path) {
		return out
	}
	// The file is stdout, the mark and stderr. A command can print the mark
	// itself (cat of an older file): the last one is the shell's.
	stdout, stderr := text, ""
	if i := strings.LastIndex(text, stderrMark); i >= 0 {
		stdout, stderr = text[:i], text[i+len(stderrMark):]
	}
	var b strings.Builder
	if first, _, ok := strings.Cut(out, "\n"); ok && strings.HasPrefix(first, "exit_code:") {
		b.WriteString(first + "\n")
	}
	if strings.TrimSpace(stdout) != "" {
		b.WriteString("stdout:\n" + strings.TrimRight(stdout, "\n") + "\n")
	}
	if strings.TrimSpace(stderr) != "" {
		b.WriteString("stderr:\n" + strings.TrimRight(stderr, "\n") + "\n")
	}
	if more {
		b.WriteString("[the rest is in " + path + "]\n")
	}
	b.WriteString(strings.TrimLeft(out[loc[1]:], "\n"))
	return b.String()
}

// holdsOutput says whether file is the whole of the output shown before
// its note. The shell tool keeps stdout and then stderr after a
// "--- stderr ---" line, and the capped output starts with the first lines
// of each, so the file must start with the stdout shown (or, with no
// stdout, hold the stderr shown). An output with neither must name a file
// the shell tool saved in Kyro's own folder.
func holdsOutput(shown, file, path string) bool {
	_, body, _ := strings.Cut(shown, "\n") // after "exit_code: N"
	if rest, ok := strings.CutPrefix(body, "stdout:\n"); ok {
		// Only stdout's own lines: a short stdout is followed by the
		// stderr shown, which the file keeps after its mark instead.
		if i := strings.Index(rest, "\nstderr:\n"); i >= 0 {
			rest = rest[:i+1]
		}
		if head := firstShown(rest); head != "" {
			return strings.HasPrefix(file, head)
		}
	}
	if i := strings.Index(body, "stderr:\n"); i >= 0 && (i == 0 || body[i-1] == '\n') {
		if head := firstShown(body[i+len("stderr:\n"):]); head != "" {
			return strings.Contains(file, "--- stderr ---\n"+head)
		}
	}
	dir, err := filepath.Rel(config.Path("tmp"), filepath.Dir(path))
	return err == nil && dir != "." && !strings.Contains(dir, "..") && !strings.ContainsRune(dir, filepath.Separator) &&
		reOutputFile.MatchString(filepath.Base(path))
}

// firstShown is the start of a capped section, its first three lines at
// most and never past the mark where the cap left text out.
func firstShown(s string) string {
	if i := strings.Index(s, "\n\n[… "); i >= 0 {
		s = s[:i]
	}
	lines := strings.SplitAfterN(s, "\n", 4)
	if len(lines) > 3 {
		lines = lines[:3]
	}
	head := strings.Join(lines, "")
	if len(head) > 1000 {
		head = head[:1000]
	}
	if strings.TrimSpace(head) == "" {
		return ""
	}
	return head
}

// wholeChecks is verify's or try_checks' result with each failing check's
// cut output read back from the file named under it, up to wholeMax. A
// file counts only when it starts with the output shown above its line,
// and only the lines of that check (after its FAIL line, or indented
// under its exit line) are replaced.
func wholeChecks(out string) string {
	if !strings.Contains(out, "[output cut; the whole output is in ") {
		return out
	}
	lines := strings.Split(out, "\n")
	var res []string
	for k, l := range lines {
		mt := reCheckCut.FindStringSubmatch(l)
		if mt == nil {
			res = append(res, l)
			continue
		}
		ind, path := mt[1], strings.TrimSpace(mt[2])
		// The check's output so far: back to its head line.
		start := len(res)
		for start > 0 {
			p := res[start-1]
			if ind != "" && !strings.HasPrefix(p, ind) || ind == "" && (strings.HasPrefix(p, "FAIL  ") || strings.HasPrefix(p, "STOPPED  ") || reCheckCut.MatchString(p)) {
				break
			}
			start--
		}
		text, more, err := readWhole(path)
		file := strings.TrimSpace(text)
		at := -1
		for j := start; err == nil && j < len(res) && at < 0; j++ {
			// firstShown reads three lines and the cut's mark after them.
			var shown []string
			// The file was saved as a terminal leaves the output, so a
			// line rewritten with \r is matched by its last state.
			for _, s := range res[j:min(j+5, len(res))] {
				shown = append(shown, tools.TerminalText(strings.TrimPrefix(s, ind)))
			}
			if head := firstShown(strings.Join(shown, "\n") + "\n"); head != "" && strings.HasPrefix(file+"\n", head) {
				at = j
			}
		}
		if at < 0 {
			res = append(res, lines[k])
			continue
		}
		res = res[:at]
		for _, f := range strings.Split(file, "\n") {
			res = append(res, ind+f)
		}
		if more {
			res = append(res, ind+"[the rest is in "+path+"]")
		}
	}
	return strings.Join(res, "\n")
}

// shownOutput is a tool's output as the viewer shows it and c copies it:
// read whole where the tool cut it, without the shell's advice to the
// model after it.
func shownOutput(e *agent.Event) string {
	switch e.Tool {
	case "run_shell_command":
		return withoutShellNotes(wholeOutput(e.Output))
	case "verify", "try_checks":
		// Matched with Windows line ends as plain ones, and shown and
		// copied as a terminal leaves it, as the file was saved.
		return tools.TerminalText(wholeChecks(strings.ReplaceAll(e.Output, "\r\n", "\n")))
	}
	return e.Output
}

// withoutShellNotes drops the lines the shell tool writes after a
// command's output for the model: that a secret it names has gone, and
// what to do after a failure, a timeout or a stop (a timeout keeps its
// time). The tool writes at most one of each, last, so only those last
// lines are looked at: the command's own output stays as it printed it.
func withoutShellNotes(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	end := len(lines)
	if end > 1 && strings.Contains(lines[end-1], " is not held any more: Kyro forgets") {
		end--
	}
	note := ""
	if l := lines[end-1]; end > 1 && (strings.HasPrefix(l, "The command failed.") ||
		strings.HasPrefix(l, "The command was stopped because") || strings.HasPrefix(l, "The command timed out after")) {
		note = agent.ShellOutput(l)
		end--
	}
	kept := lines[:end:end]
	if note != "" {
		kept = append(kept, note)
	}
	return strings.Join(kept, "\n") + "\n"
}

// rawOutput is what c copies: the change for a file tool, the whole
// output for the rest.
func rawOutput(e *agent.Event) string {
	if e.Diff != "" {
		return e.Diff
	}
	return strings.TrimRight(shownOutput(e), "\n")
}

// outputRows draws a tool's whole output at width w: a change line by line
// with its numbers, other output with its long lines wrapped.
func outputRows(e *agent.Event, w int) []string {
	var rows []string
	if e.Diff != "" {
		lines := strings.Split(untab(tools.TerminalText(e.Diff)), "\n")
		// The same colours and lit words as the printed line; every line
		// here is on its band and wraps, a new file's and prose too.
		look := diffLookFor(e.Summary, lines)
		look.newFile, look.prose = false, false
		for i := range lines {
			rows = append(rows, look.wrapped(i, w)...)
		}
		return rows
	}
	text := strings.TrimRight(untab(ansi.Strip(tools.TerminalText(shownOutput(e)))), "\n")
	if strings.TrimSpace(text) == "" {
		return []string{sFaint.Render("no output")}
	}
	for _, l := range strings.Split(text, "\n") {
		var paint func(...string) string
		if strings.HasPrefix(l, "exit_code:") || l == "stdout:" || l == "stderr:" {
			paint = sDim.Render
		}
		// A web address is a link, each of its rows when it wraps.
		rows = append(rows, strings.Split(balanceLinks(strings.Join(wrapRowIn(linkURLs(l), w, paint), "\n")), "\n")...)
	}
	return rows
}

// wrapped draws line i of the diff at width w. A changed line too long
// for one row goes on to ↳ rows on its band, with no number, so the whole
// of it can be read; its colours and lit words go with each piece.
func (d diffLook) wrapped(i, w int) []string {
	l, p := d.lines[i], d.paint[i]
	if l == "" {
		return []string{d.draw(l, p, w)}
	}
	var num, text string
	first := w - 14 // a line's number and sign take 7 cells
	switch l[0] {
	case '-', '+':
		num, text = splitNum(l[1:])
		first = min(first, w-9-max(len(num), 4))
	default:
		_, text = splitNum(strings.TrimPrefix(l, " "))
	}
	first, rest := max(first, 8), max(w-16, 6) // ↳ takes 2 more
	if cells(text) <= first {
		return []string{d.draw(l, p, w)}
	}
	parts := splitCells(text, first, rest)
	ps := pieces{p: p}
	rows := []string{d.draw(l[:len(l)-len(text)]+parts[0], ps.next(0, len(parts[0])), w)}
	pipe := sDim.Render("  " + glyphPipe + " ")
	at := len(parts[0])
	for _, part := range parts[1:] {
		q := ps.next(at, at+len(part))
		at += len(part)
		switch l[0] {
		case '-', '+':
			st, bg, hot := sAdd, cAddBG, cAddWordBG
			if l[0] == '-' {
				st, bg, hot = sDel, cDelBG, cDelWordBG
			}
			if lipgloss.ColorProfile() == termenv.ANSI {
				// as its first row: the whole piece in its sign's colour
				st, q.spans = st.Foreground(cOK), nil
				if l[0] == '-' {
					st = st.Foreground(cBad)
				}
			}
			if q.empty() {
				body := "       ↳ " + part
				rows = append(rows, pipe+st.Render(body+strings.Repeat(" ", max(w-6-cells(body), 0))))
				continue
			}
			lead := "       ↳ "
			rows = append(rows, pipe+st.Render(lead)+q.fit(part, w-6-cells(lead), true, st, bg, hot))
		default:
			if q.empty() {
				rows = append(rows, pipe+"       "+sFaint.Render("↳ ")+part)
				continue
			}
			rows = append(rows, pipe+"       "+sFaint.Render("↳ ")+q.render(part, 0, len(part), lipgloss.NewStyle(), nil, nil))
		}
	}
	return rows
}

// splitCells cuts plain text into pieces of at most first cells, then of
// at most rest cells, each ending after a space where one falls in its
// second half, so words stay whole. Joined, the pieces are the text.
func splitCells(s string, first, rest int) []string { return cutCells(s, first, rest, true) }

// cutCells is splitCells, breaking between words only when words is set.
// A character is never split or dropped: one that does not fit in what is
// left of a piece starts the next, and only one wider than a whole piece
// goes on a piece of its own.
func cutCells(s string, first, rest int, words bool) []string {
	var out []string
	for room := first; s != ""; room = rest {
		end, w, space := 0, 0, 0
		for end < len(s) {
			n, cw := nextChar(s[end:])
			if w+cw > room {
				break
			}
			w, end = w+cw, end+n
			if words && s[end-n] == ' ' && w > room/2 {
				space = end
			}
		}
		if end == len(s) {
			return append(out, s)
		}
		if space > 0 {
			end = space
		}
		if end == 0 { // one character wider than the room
			end, _ = nextChar(s)
		}
		out, s = append(out, s[:end]), s[end:]
	}
	return out
}

// nextChar is the length in bytes and the width in cells of the character
// plain text starts with, a whole grapheme cluster, measured as cells
// measures it, so the widths of a line's characters add up to the line's
// width.
func nextChar(s string) (n, w int) {
	seq, _, n, _ := ansi.DecodeSequence(s, 0, nil)
	if n <= 0 {
		return 1, 0
	}
	return n, cells(seq)
}

// wrapRow cuts a plain line into rows of at most w cells; each row after
// the first starts with a faint ↳.
func wrapRow(l string, w int) []string { return wrapRowIn(l, w, nil) }

// wrapRowIn is wrapRow with the text of every row drawn by paint, a
// style's Render (nil: as it is). The ↳ is drawn on its own, so the text
// after it keeps the colour the first row has.
func wrapRowIn(l string, w int, paint func(...string) string) []string {
	if paint == nil {
		paint = func(s ...string) string { return strings.Join(s, "") }
	}
	w = max(w, 8)
	if cells(l) <= w {
		return []string{paint(l)}
	}
	parts := cutCells(l, w, w-2, false)
	out := []string{paint(parts[0])}
	for _, part := range parts[1:] {
		out = append(out, sFaint.Render("↳ ")+paint(part))
	}
	return out
}

// rowsFor is the shown output's rows at width w, drawn once per output and
// width.
func (ov *outView) rowsFor(w int) []string {
	if ov.rowsAt != ov.at || ov.rowsW != w {
		ov.rows, ov.rowsAt, ov.rowsW = outputRows(ov.list[ov.at].ev, w), ov.at, w
	}
	return ov.rows
}

// step moves to an older (d < 0) or newer output, stopping at the ends.
func (ov *outView) step(d int) {
	if at := max(0, min(ov.at+d, len(ov.list)-1)); at != ov.at {
		ov.at, ov.top = at, 0
	}
}

// scrollBy moves the view n rows, within the output.
func (ov *outView) scrollBy(n int) {
	ov.top = max(0, min(ov.top+n, max(ov.total-ov.h, 0)))
}

// outSize is the viewer's width and height, and the rows its output has.
func (m *model) outSize() (W, H, bodyH int) {
	W, H = max(m.width-1, 40), max(m.height, 10) // never the last column: terminals wrap there
	bodyH = H - 4
	if m.work == nil {
		return W, H, bodyH
	}
	if ov := m.work.out; ov != nil && ov.at < len(ov.list) {
		// A call's chips on rows of their own under the first row.
		bodyH -= strings.Count(outputHead(ov.list[ov.at].ev, ov.at, len(ov.list), W), "\n")
	}
	return W, H, bodyH
}

func (m *model) keyOutput(msg tea.KeyMsg) tea.Cmd {
	ov := m.work.out
	W, _, bodyH := m.outSize()
	ov.h, ov.total = bodyH, len(ov.rowsFor(W-3)) // as the next frame draws it
	ov.note, ov.noteOK = "", false
	page := max(ov.h-2, 1)
	switch k := msg.String(); {
	case k == "esc" || k == "q" || k == "ctrl+c":
		return m.closeWork()
	case k == "left" || k == "h":
		ov.step(-1)
	case k == "right" || k == "l":
		ov.step(1)
	case m.keys.resolve(k) == "ctrl+o":
		// Through every output, newest to oldest, then round again.
		if ov.at == 0 {
			ov.at, ov.top = len(ov.list)-1, 0
		} else {
			ov.step(-1)
		}
	case k == "pgup" || k == "b":
		ov.scrollBy(-page)
	case k == "pgdown" || k == " ":
		ov.scrollBy(page)
	case k == "up" || k == "k" || k == "shift+up":
		ov.scrollBy(-1)
	case k == "down" || k == "j" || k == "shift+down":
		ov.scrollBy(1)
	case k == "home" || k == "g" || k == "ctrl+home":
		ov.top = 0
	case k == "end" || k == "G" || k == "ctrl+end":
		ov.top = max(ov.total-ov.h, 0)
	case k == "c":
		text := rawOutput(ov.list[ov.at].ev)
		if strings.TrimSpace(text) == "" {
			ov.note = "Nothing to copy: this tool printed nothing."
			break
		}
		ov.note, ov.noteOK = copiedNote("the output", text, copyText(text))
	}
	return nil
}

// mouseOutput scrolls the viewer with the wheel; a click on a link opens
// it.
func (m *model) mouseOutput(msg tea.MouseMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.work.out.scrollBy(-3)
	case tea.MouseButtonWheelDown:
		m.work.out.scrollBy(3)
	case tea.MouseButtonLeft:
		if msg.Action == tea.MouseActionPress {
			return m.openLink(linkAt(m.frameRow(msg.Y), msg.X))
		}
	}
	return nil
}

func (m *model) viewOutput() string {
	W, _, bodyH := m.outSize()
	ov := m.work.out
	e := ov.list[ov.at].ev
	lines := []string{outputHead(e, ov.at, len(ov.list), W), sFaint.Render(strings.Repeat("─", W))}

	rows := ov.rowsFor(W - 3)
	ov.h, ov.total = bodyH, len(rows)
	ov.top = max(0, min(ov.top, max(len(rows)-bodyH, 0)))
	lines = append(lines, scrollRows(rows, ov.top, bodyH, W-1)...)
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
	last := min(ov.top+bodyH, len(rows))
	if last < len(rows) {
		last-- // the last row says what is below
	}
	foot := fmt.Sprintf("lines %d to %d of %d", min(ov.top+1, len(rows)), last, len(rows))
	if len(rows) > bodyH {
		foot += " · pgup/pgdn, home/end or the wheel scroll"
	}
	keys := sFaint.Render(foot)
	if ov.note != "" {
		keys = noteStyle(ov.noteOK).Render(ov.note) + sFaint.Render(" · "+foot)
	}
	lines = append(lines, " "+fit(keys, W-2))
	return strings.Join(lines, "\n")
}

// outputHead is the viewer's first row at width W: the tool, its summary,
// what it gave (an exit code, a time) and where the output is among the
// others, with the keys. What it gave is never cut: the summary takes the
// room left, the keys' hint gets shorter when even that is too little,
// and only then is the summary left out and what it gave cut.
func outputHead(e *agent.Event, at, n, W int) (out string) {
	// The call is kept as it came, for c to copy; its row draws it made
	// safe to draw.
	d := *e
	d.Summary, d.Display = drawableLine(e.Summary), drawableLine(e.Display)
	name := sAccent.Bold(true).Render(label(d.Tool))
	sum := d.Summary
	// What the conversation's line shows after the summary, coloured as
	// there: the line drawn with room for all of it, less its summary.
	disp := toolSummaryLine(d, 1<<20)
	switch {
	case sum == "":
	case strings.HasPrefix(disp, sum+" "):
		disp = disp[len(sum)+1:]
	default:
		disp = ""
	}
	pos := fmt.Sprintf(" · %d of %d", at+1, n)
	hints := []string{pos + " · ← → other outputs · c copy · esc close", pos + " · ← → · c copy · esc"}
	dispW, sumW := cellWidth(disp), cellWidth(sum)
	need := 0 // what it gave, with a space before it
	if disp != "" {
		need = dispW + 1
	}
	// A risky call's ⚑ takes the row's first column, a space after it, and
	// its chips come after what it gave, as on its line in the
	// conversation. Where even the tool's name and the shortest hint leave
	// the chips no room, they go on rows of their own under the row.
	lead := flagMark(d.Flags, d.Unasked) + " "
	chips, chipsW := toolChips(d.Flags, d.Unasked)
	if chips != "" {
		chips, chipsW = "  "+chips, chipsW+2
	}
	last := sDim.Render(hints[len(hints)-1])
	if chips != "" && W-cellWidth(lead)-cellWidth(name)-cellWidth(last)-chipsW < 0 {
		chips, chipsW = "", 0
		defer func() {
			out += "\n" + strings.Join(chipRows(d.Flags, d.Unasked, W), "\n")
		}()
	}
	for _, h := range hints {
		where := sDim.Render(h)
		room := W - cellWidth(lead) - cellWidth(name) - cellWidth(where) - chipsW // after the ⚑ and the name, before the chips and the hint
		left := room - need - 1                                                   // the summary's, after its space
		switch {
		case sum == "" && need <= room:
			return lead + name + strings.Repeat(" ", min(need, 1)) + disp + chips + where
		case sum != "" && left >= min(sumW, 12):
			head := lead + name + " " + truncate(sum, left)
			if disp != "" {
				head += " " + disp
			}
			return head + chips + where
		}
	}
	head := lead + name
	if room := W - cellWidth(lead) - 1 - cellWidth(name) - cellWidth(last) - chipsW; disp != "" && room >= 8 {
		head += " " + truncate(disp, room)
	}
	return fit(head+chips+last, W)
}

// scrollRows is h rows of lines from top, each a space, the line padded to
// w-2 and a one-column scrollbar; the last row says how many lines are
// below when there are more.
func scrollRows(lines []string, top, h, w int) []string {
	end := max(len(lines)-h, 0)
	top = max(0, min(top, end))
	shown := lines[top:min(top+h, len(lines))]
	below := len(lines) - top - len(shown) + 1 // the marker takes the last row
	thumb, at := 0, 0
	if len(lines) > h && h > 0 {
		thumb = max(h*h/len(lines), 1)
		at = top * (h - thumb) / max(end, 1)
	}
	out := make([]string, 0, h)
	for i := 0; i < h; i++ {
		l := ""
		if i < len(shown) {
			l = shown[i]
		}
		if i == h-1 && below > 1 {
			l = sDim.Render(fmt.Sprintf("↓ %d more lines · pgdn", below))
		}
		bar := " "
		if thumb > 0 && i >= at && i < at+thumb {
			bar = sFaint.Render("┃")
		}
		out = append(out, " "+padTo(l, w-2)+bar)
	}
	return out
}

// copiedNote says what copying text did, and whether it is sure: copied,
// or only sent to the terminal, which may not take it.
func copiedNote(what, text, how string) (string, bool) {
	n := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	if sentToTerminal(how) {
		return fmt.Sprintf("Sent %s (%s) to your terminal's clipboard", what, plural1(n, "line", "lines")), false
	}
	return fmt.Sprintf("Copied %s (%s)", what, plural1(n, "line", "lines")), true
}

// noteStyle is how a key's note is drawn: a copy made as done, anything
// else (nothing to copy, what a key is for, a copy the terminal may not
// take) as information.
func noteStyle(ok bool) lipgloss.Style {
	if ok {
		return sOK
	}
	return sDim
}
