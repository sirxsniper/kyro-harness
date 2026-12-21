package tui

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/review"
)

// /diff shows what changed on its own screen, laid out as the work view is:
// the files on the left, the chosen one's changes on the right. It only
// looks. It takes the work view's place, so keys, the mouse and the
// alternate screen reach it the same way. A page of the console gets the
// same as text instead (diffToPage).

// diffTime is how long reading the changes may take.
const diffTime = 30 * time.Second

// diffView is the review screen's state.
type diffView struct {
	what    string // review.OneTurn, review.WholeSession or review.Uncommitted
	turn    int    // which turn of hist, for one turn
	hist    review.History
	reading int    // counts the readings: an answer to an older one is dropped
	stop    func() // ends the one under way
	loading bool
	read    diffRead

	sel  int // the file shown
	hunk int // the part of it the keys are at
	top  int // its first row in view
	from int // the first file (or turn) listed
	list bool
	pick int // with list, the turn chosen, counted from the newest
	note string

	// rows is the chosen file drawn at width rowsW, for file rowsAt;
	// hunkRow is where each of its parts begins in it.
	rows          []string
	hunkRow       []int
	rowsAt, rowsW int

	// How it was last drawn, for the keys and the mouse: the rows above the
	// list, how many it has, which item each belongs to (-1: none), its
	// width (0: it is above the changes, not beside them) and the rows of
	// the changes.
	listTop, listW, paneH int
	items                 []int
}

// diffRead is a change read for the screen, or why there is none.
type diffRead struct {
	review.Result
	notes []string
	err   string
}

// cmdDiff opens the review screen, or answers a page of the console.
func (m *model) cmdDiff(args string) tea.Cmd {
	what, earlier := review.OneTurn, false
	switch word := strings.ToLower(args); word {
	case "", "turn", "latest":
	case "earlier":
		earlier = true
	case review.WholeSession, review.Uncommitted:
		what = word
	default:
		return m.say("/diff does not know “"+args+"”. Use /diff for this turn, /diff earlier, /diff session or /diff uncommitted.", "warn")
	}
	h := m.a.Files()
	if m.rc.cmd.res != nil {
		if earlier {
			return m.pickTurn(h)
		}
		return m.diffToPage(what, len(h.Turns)-1, h)
	}
	if earlier && len(h.Turns) == 0 {
		return m.say("No turn of this session has a snapshot yet.", "info")
	}
	open := m.openWork()
	m.work.diff = &diffView{rowsAt: -1, stop: func() {}}
	load := m.showDiff(what, len(h.Turns)-1)
	if earlier {
		m.work.diff.listTurns()
	}
	return tea.Batch(open, load)
}

// diffProject is what review needs to find a change.
func (m *model) diffProject(h review.History) review.Project {
	return review.Project{Root: m.o.Root, Store: m.a.Snapshots(), History: h, Busy: m.running || m.bgRunning()}
}

// showDiff reads a change in the background and shows it once it is there.
func (m *model) showDiff(what string, turn int) tea.Cmd {
	d := m.work.diff
	d.stop()
	again, path, top := d.what == what && d.turn == turn, "", d.top
	if again && d.sel < len(d.read.Files) {
		path = d.read.Files[d.sel].Path // read again: stay where it was
	}
	h := m.a.Files()
	*d = diffView{what: what, turn: turn, hist: h, reading: d.reading + 1, loading: true, rowsAt: -1}
	var ctx context.Context
	ctx, d.stop = context.WithTimeout(context.Background(), diffTime)
	n, stop, p, host := d.reading, d.stop, m.diffProject(h), m.hostNote()
	return func() tea.Msg {
		defer stop()
		res := readDiff(ctx, what, turn, p, nil)
		return funcMsg(func(m *model) tea.Cmd {
			if d.reading != n {
				return nil
			}
			d.loading, d.read = false, res
			if host != "" {
				d.read.notes = append(d.read.notes, host)
			}
			for i, f := range res.Files {
				if path != "" && f.Path == path {
					d.sel, d.top = i, top
				}
			}
			return nil
		})
	}
}

// hostNote says that the files of another machine are not in the
// snapshots.
func (m *model) hostNote() string {
	if h := m.a.Host(); h != nil {
		return "Host mode is on: files changed on " + drawableLine(h.Label()) + " are not shown, only those on this machine."
	}
	return ""
}

// readDiff reads a change, and into patch, unless it is nil, the change as
// a patch.
func readDiff(ctx context.Context, what string, turn int, p review.Project, patch *cappedText) diffRead {
	src, err := review.Open(ctx, what, turn, p)
	if err != nil {
		return diffRead{err: err.Error()}
	}
	defer src.Close()
	res, err := src.Files(ctx)
	if err != nil {
		return diffRead{err: err.Error()}
	}
	r := diffRead{Result: res, notes: src.Notes}
	if len(res.Files) > 0 {
		r.notes = append(r.notes, src.Known...)
	}
	if res.More > 0 {
		r.notes = append(r.notes, fmt.Sprintf("Only the first %d files are listed; %s changed.", len(res.Files), plural1(res.More, "more file", "more files")))
	}
	if patch != nil && len(res.Files) > 0 {
		if _, err := src.Patch(ctx, patch); err != nil {
			r.notes = append(r.notes, "The whole patch could not be read: "+err.Error())
		}
	}
	return r
}

// cappedText keeps the first wholeMax bytes written to it.
type cappedText struct {
	bytes.Buffer
	over int
}

func (c *cappedText) Write(b []byte) (int, error) {
	keep := min(len(b), wholeMax-c.Len())
	c.over += len(b) - keep
	c.Buffer.Write(b[:keep])
	return len(b), nil
}

// diffName names what is shown, for the head and for a page.
func diffName(what string, turn int, h review.History) string {
	switch {
	case what == review.WholeSession:
		return "this session"
	case what == review.Uncommitted:
		return "not committed yet"
	case turn < len(h.Turns)-1:
		return "an earlier turn"
	}
	return "this turn"
}

// turnLine is a turn's message and when it was sent ("" when what is shown
// is no turn).
func turnLine(what string, turn int, h review.History, w int) string {
	if what != review.OneTurn || turn < 0 || turn >= len(h.Turns) {
		return ""
	}
	t := h.Turns[turn]
	when := " · " + whenText(t.When)
	return "“" + truncate(drawableLine(firstLineOf(t.Text)), max(w-cellWidth(when)-2, 8)) + "”" + when
}

// noDiff says that nothing changed.
func noDiff(what string, turn int, h review.History) string {
	switch diffName(what, turn, h) {
	case "this session":
		return "This session changed no files."
	case "not committed yet":
		return "Nothing is waiting to be committed: the files are as the last commit has them."
	case "an earlier turn":
		return "That turn changed no files."
	}
	return "This turn changed no files."
}

// lineCounts is "+12 −4", coloured.
func lineCounts(added, removed int) string {
	var parts []string
	if added > 0 {
		parts = append(parts, sOK.Render(fmt.Sprintf("+%d", added)))
	}
	if removed > 0 {
		parts = append(parts, sBad.Render(fmt.Sprintf("−%d", removed)))
	}
	return strings.Join(parts, " ")
}

// fileCounts is a changed file's line counts, or that it has none.
func fileCounts(f review.File) string {
	if f.Binary {
		return sDim.Render("binary")
	}
	return lineCounts(f.Added, f.Removed)
}

// fileWhat says what happened to a file.
func fileWhat(f review.File) string {
	switch f.Status {
	case 'A':
		return "new file"
	case 'D':
		return "deleted"
	case 'R':
		return "moved from " + drawableLine(f.Old)
	case 'C':
		return "copied from " + drawableLine(f.Old)
	}
	return "changed"
}

// ---- a page of the console ------------------------------------------------------

// pickTurn lets a page choose the turn; it is shown there as text, and here
// on the screen when it is chosen here.
func (m *model) pickTurn(h review.History) tea.Cmd {
	if len(h.Turns) == 0 {
		return m.say("No turn of this session has a snapshot yet.", "info")
	}
	labelMax := min(max(m.width-40, 20), 70)
	var items []pickItem
	for i := len(h.Turns) - 1; i >= 0 && len(items) < 30; i-- {
		t := h.Turns[i]
		items = append(items, pickItem{Label: truncate(drawableLine(firstLineOf(t.Text)), labelMax), Detail: whenText(t.When) + " · " + turnFiles(t), Value: i})
	}
	m.pick = &picker{title: "Which turn's changes?", items: items, labelMax: labelMax, onPick: func(it pickItem) tea.Cmd {
		i := it.Value.(int)
		if m.rc.cmd.res != nil {
			return m.diffToPage(review.OneTurn, i, h)
		}
		open := m.openWork()
		m.work.diff = &diffView{rowsAt: -1, stop: func() {}}
		return tea.Batch(open, m.showDiff(review.OneTurn, i))
	}}
	return nil
}

// diffToPage answers a page's /diff: the change is read in the background
// and comes as a command's output there, the files first and then the
// patch. No screen opens here, only a line that says so.
func (m *model) diffToPage(what string, turn int, h review.History) tea.Cmd {
	p, host := m.diffProject(h), m.hostNote()
	name := diffName(what, turn, h)
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(context.Background(), diffTime)
		defer stop()
		var patch cappedText
		res := readDiff(ctx, what, turn, p, &patch)
		if host != "" && res.err == "" {
			res.notes = append(res.notes, host)
		}
		text := diffText(what, turn, h, res, &patch)
		return funcMsg(func(m *model) tea.Cmd {
			if res.err != "" {
				return m.say(res.err, "warn")
			}
			m.mirror().Add("o", "command_output", "", remote.Fields{"text": remote.Text(text, "changes.txt")})
			m.rc.cover++ // the page has the change itself
			defer func() { m.rc.cover-- }()
			return m.emit(func(w int) string {
				return renderNotice(agent.Event{Text: "The console asked what changed (" + name + "); it is shown there.", Level: "info"}, w)
			})
		})
	}
}

// diffText is a change as plain text.
func diffText(what string, turn int, h review.History, r diffRead, patch *cappedText) string {
	var b strings.Builder
	plain := func(added, removed int) string {
		s := ""
		if added > 0 {
			s += fmt.Sprintf(" +%d", added)
		}
		if removed > 0 {
			s += fmt.Sprintf(" -%d", removed)
		}
		return s
	}
	name := diffName(what, turn, h)
	b.WriteString("Changes: " + name)
	if len(r.Files) > 0 {
		b.WriteString(" · " + plural1(len(r.Files)+r.More, "file", "files") + plain(r.Added, r.Removed))
	}
	b.WriteString("\n")
	if l := turnLine(what, turn, h, 200); l != "" {
		b.WriteString(l + "\n")
	}
	if len(r.Files) == 0 {
		b.WriteString("\n" + noDiff(what, turn, h) + "\n")
	}
	for i, f := range r.Files {
		if i == 0 {
			b.WriteString("\n")
		}
		b.WriteString(string(f.Status) + " " + drawableLine(f.Path) + plain(f.Added, f.Removed))
		switch {
		case f.Binary:
			b.WriteString(" (binary)")
		case f.Old != "":
			b.WriteString(" (" + fileWhat(f) + ")")
		}
		b.WriteString("\n")
	}
	for i, n := range r.notes {
		if i == 0 {
			b.WriteString("\n")
		}
		b.WriteString(n + "\n")
	}
	if patch.Len() > 0 {
		b.WriteString("\n" + patch.String())
		if patch.over > 0 {
			b.WriteString(fmt.Sprintf("\n… cut here: %d more bytes. kyro diff prints all of it.\n", patch.over))
		}
	}
	return b.String()
}

// turnFiles says how much a turn changed.
func turnFiles(t review.Turn) string {
	s := plural1(t.Files, "file", "files")
	switch {
	case t.Files == 0:
		s = "no files"
	case t.Files < 0 && t.To == "":
		s = "not ended"
	case t.Files < 0:
		s = "files not counted"
	}
	if t.Undone {
		s += ", undone"
	}
	return s
}

// ---- keys and the mouse ----------------------------------------------------------

func (m *model) closeDiff() tea.Cmd {
	m.work.diff.reading++
	m.work.diff.stop()
	return m.closeWork()
}

func (m *model) keyDiff(msg tea.KeyMsg) tea.Cmd {
	d := m.work.diff
	d.note = ""
	k := msg.String()
	page := max(d.paneH-2, 1)
	switch k {
	case "q", "ctrl+c":
		return m.closeDiff()
	case "esc":
		if d.list {
			d.list, d.from = false, 0
			return nil
		}
		return m.closeDiff()
	case "t":
		return m.showDiff(review.OneTurn, len(m.a.Files().Turns)-1)
	case "s":
		return m.showDiff(review.WholeSession, 0)
	case "u":
		return m.showDiff(review.Uncommitted, 0)
	case "e":
		if d.list {
			d.list, d.from = false, 0
			return nil
		}
		d.listTurns()
		return nil
	case "r":
		if !d.loading {
			return m.showDiff(d.what, d.turn)
		}
		return nil
	}
	if d.list {
		switch k {
		case "up", "k", "shift+tab":
			d.pick = max(d.pick-1, 0)
		case "down", "j", "tab":
			d.pick = min(d.pick+1, len(d.hist.Turns)-1)
		case "home", "g":
			d.pick = 0
		case "end", "G":
			d.pick = len(d.hist.Turns) - 1
		case "enter", " ", "right", "l":
			return m.showDiff(review.OneTurn, len(d.hist.Turns)-1-d.pick)
		}
		return nil
	}
	switch k {
	case "right", "l", "tab":
		d.step(1)
	case "left", "h", "shift+tab":
		d.step(-1)
	case "n", "]":
		d.nextHunk(1)
	case "p", "N", "[":
		d.nextHunk(-1)
	case "pgup", "b":
		d.scrollBy(-page)
	case "pgdown", " ":
		d.scrollBy(page)
	case "up", "k", "shift+up":
		d.scrollBy(-1)
	case "down", "j", "shift+down":
		d.scrollBy(1)
	case "home", "g", "ctrl+home":
		d.scrollBy(-len(d.rows))
	case "end", "G", "ctrl+end":
		d.scrollBy(len(d.rows))
	}
	return nil
}

// listTurns lists the session's turns to choose one from, on the one before
// the latest, or the one shown.
func (d *diffView) listTurns() {
	if len(d.hist.Turns) == 0 {
		d.note = "No turn of this session has a snapshot yet."
		return
	}
	d.list, d.from, d.pick = true, 0, min(1, len(d.hist.Turns)-1)
	if d.what == review.OneTurn && d.turn < len(d.hist.Turns)-1 {
		d.pick = len(d.hist.Turns) - 1 - d.turn
	}
}

// step goes to the next file (or, below 0, the one before).
func (d *diffView) step(by int) {
	if to := d.sel + by; to >= 0 && to < len(d.read.Files) {
		d.show(to)
		return
	}
	switch {
	case len(d.read.Files) < 2:
	case by > 0:
		d.note = "That was the last file."
	default:
		d.note = "That was the first file."
	}
}

func (d *diffView) show(file int) { d.sel, d.hunk, d.top = file, 0, 0 }

// nextHunk goes to the next part of the file, and past the last one to the
// next file; below 0 the other way.
func (d *diffView) nextHunk(by int) {
	if d.sel >= len(d.read.Files) {
		return
	}
	to := d.hunk + by
	switch {
	case to >= 0 && to < len(d.hunkRow):
		d.hunk = to
		d.top = max(0, min(d.hunkRow[to], len(d.rows)-d.paneH))
	case to < 0 && d.sel > 0:
		d.show(d.sel - 1)
		if d.rowsW > 0 {
			d.draw(d.rowsW)
			d.hunk = max(len(d.hunkRow)-1, 0)
			if d.hunk > 0 {
				d.top = max(0, min(d.hunkRow[d.hunk], len(d.rows)-d.paneH))
			}
		}
	case to >= 0 && d.sel < len(d.read.Files)-1:
		d.show(d.sel + 1)
	case to < 0:
		d.top, d.note = 0, "That was the first change."
	default:
		d.note = "That was the last change."
	}
}

// scrollBy moves the view n rows, within the file.
func (d *diffView) scrollBy(n int) {
	d.top = max(0, min(d.top+n, len(d.rows)-d.paneH))
	d.hunk = 0
	for i, r := range d.hunkRow {
		if r <= d.top {
			d.hunk = i
		}
	}
}

// mouseDiff picks a file or a turn with a click in the list; the wheel
// scrolls the changes, and over the list it moves the choice.
func (m *model) mouseDiff(msg tea.MouseMsg) tea.Cmd {
	d := m.work.diff
	line := msg.Y - d.listTop
	over := line >= 0 && line < len(d.items) && msg.X <= d.listW+1
	if d.listW == 0 { // the list is above the changes
		over = line >= 0 && line < len(d.items)
	} else if msg.X <= d.listW {
		over = true
	}
	wheel := 0
	switch {
	case msg.Button == tea.MouseButtonWheelUp:
		wheel = -1
	case msg.Button == tea.MouseButtonWheelDown:
		wheel = 1
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		d.note = ""
		if !over {
			return m.openLink(linkAt(m.frameRow(msg.Y), msg.X))
		}
		if line < 0 || line >= len(d.items) || d.items[line] < 0 {
			return nil
		}
		if d.list {
			d.pick = d.items[line]
			return m.showDiff(review.OneTurn, len(d.hist.Turns)-1-d.pick)
		}
		d.show(d.items[line])
		return nil
	default:
		return nil
	}
	d.note = ""
	switch {
	case d.list:
		d.pick = max(0, min(d.pick+wheel, len(d.hist.Turns)-1))
	case over:
		if to := d.sel + wheel; to >= 0 && to < len(d.read.Files) {
			d.show(to)
		}
	default:
		d.scrollBy(3 * wheel)
	}
	return nil
}

// ---- drawing --------------------------------------------------------------------

func (m *model) viewDiff() string {
	d := m.work.diff
	W, H := max(m.width-1, 40), max(m.height, 14) // never the last column: terminals wrap there
	sub := diffName(d.what, d.turn, d.hist)
	if n := len(d.read.Files) + d.read.More; n > 0 {
		sub += " · " + plural1(n, "file", "files")
	}
	sub = sDim.Render(sub)
	if c := lineCounts(d.read.Added, d.read.Removed); c != "" {
		sub += " " + c
	}
	said := turnLine(d.what, d.turn, d.hist, min(W-32, 90))
	lines := m.workHead(W, "DIFF", sub, sFaint.Render(said))
	if len(lines) == 1 && said != "" && H >= 20 {
		lines = append(lines, " "+fit(sFaint.Render(turnLine(d.what, d.turn, d.hist, W-3)), W-2))
	}
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))

	var notes []string
	if !d.list { // they are about what is shown
		for _, n := range d.read.notes {
			notes = append(notes, wrapHang(drawableLine(n), W-2, 0)...)
		}
	}
	if most := max(H/6, 2); len(notes) > most {
		notes = append(notes[:most-1:most-1], fit(notes[most-1]+" …", W-2))
	}
	bodyH := H - 2 - len(lines) - len(notes)

	// The list beside the changes, as in the work view; in a narrow window
	// above them, so a line of code has the whole width.
	d.listTop, d.listW = len(lines), min(44, W/3)
	listH := bodyH
	if W < 79 {
		d.listW = 0
		listH = 1 + min(len(d.read.Files), max(bodyH/5, 1))
		switch {
		case d.list:
			listH = 1 + min(len(d.hist.Turns), max(bodyH/2, 1))
		case len(d.read.Files) == 0:
			listH = 0
		}
	}
	lw := d.listW
	if lw == 0 {
		lw = W - 1
	}
	left := d.sidebar(lw, listH)
	pw := W - lw - 4
	d.paneH = bodyH
	if d.listW == 0 {
		pw, d.paneH = W-2, bodyH
		if listH > 0 {
			d.paneH -= listH + 1
		}
	}
	right := m.diffPane(pw)
	d.top = max(0, min(d.top, len(right)-d.paneH))
	pane := scrollRows(right, d.top, d.paneH, pw+2)
	if d.listW == 0 {
		for i := 0; i < listH; i++ {
			l := ""
			if i < len(left) {
				l = left[i]
			}
			lines = append(lines, l)
		}
		if listH > 0 {
			lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
		}
		lines = append(lines, pane...)
	} else {
		for i := 0; i < bodyH; i++ {
			l := ""
			if i < len(left) {
				l = left[i]
			}
			lines = append(lines, padTo(l, lw)+sFaint.Render(" │")+pane[i])
		}
	}
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
	for _, n := range notes {
		lines = append(lines, " "+sDim.Render(n))
	}
	keys := sFaint.Render(d.keys(W - 2))
	if d.note != "" {
		keys = noteStyle(false).Render(truncate(d.note, W-2))
	}
	return strings.Join(append(lines, " "+keys), "\n")
}

// keys is the row of keys at width w.
func (d *diffView) keys(w int) string {
	if d.list {
		return keepLast(dropHints([]string{"click or enter shows a turn", "↑↓ choose", "t this turn", "s session", "u uncommitted", "esc back"}, w, "t this turn", "s session"), w)
	}
	keys := []string{"←→ file", "n p change", "↑↓ pgup/pgdn scroll", "t this turn", "e earlier", "s session", "u uncommitted", "r read again", "esc back"}
	if cellWidth(strings.Join(keys, " · ")) > w {
		keys = []string{"←→ file", "n p change", "↑↓ scroll", "t turn e earlier s session u uncommitted", "r again", "esc back"}
	}
	if cellWidth(strings.Join(keys, " · ")) > w {
		keys = []string{"←→ file", "n p change", "t e s u what", "↑↓ scroll", "esc back"}
	}
	return keepLast(dropHints(keys, w, "↑↓ scroll"), w)
}

// sidebar lists the files, or the turns to choose from, in h rows of w
// cells, and keeps which item each row is.
func (d *diffView) sidebar(w, h int) []string {
	d.items = d.items[:0]
	title, n, sel := "files", len(d.read.Files), d.sel
	if d.list {
		title, n, sel = "turns", len(d.hist.Turns), d.pick
	}
	if n == 0 {
		return nil
	}
	out := []string{" " + spread(caps(title), sFaint.Render(fmt.Sprintf("%d/%d", sel+1, n)), w-3)}
	d.items = append(d.items, -1)
	h--
	if sel < d.from {
		d.from = sel
	}
	if sel >= d.from+h {
		d.from = sel - h + 1
	}
	d.from = max(0, min(d.from, n-h))
	for i := d.from; i < min(d.from+h, n); i++ {
		name, right := "", ""
		if d.list {
			t := d.hist.Turns[n-1-i]
			right = sDim.Render(turnFiles(t))
			name = truncate(drawableLine(firstLineOf(t.Text)), max(w-6-cellWidth(right), 8))
			if t.Undone {
				name = sDim.Render(name)
			} else {
				name = sWhite.Render(name)
			}
		} else {
			f := d.read.Files[i]
			right = fileCounts(f)
			room := max(w-8-cellWidth(right), 6)
			if name = drawableLine(f.Path); cells(name) > room {
				name = "…" + lastCells(name, room-1)
			}
			name = fileLetter(f) + " " + sWhite.Render(name)
		}
		row := spread(name, right, w-3)
		if i == sel {
			row = withBG(sAccent.Bold(true).Render("▌")+" "+row, cInfoBG, w)
		} else {
			row = "  " + row
		}
		out = append(out, row)
		d.items = append(d.items, i)
	}
	return out
}

// fileLetter is git's letter for what happened to a file, coloured.
func fileLetter(f review.File) string {
	switch f.Status {
	case 'A':
		return sOK.Render("A")
	case 'D':
		return sBad.Render("D")
	case 'R', 'C':
		return sAccent.Render(string(f.Status))
	case 'U':
		return sWarn.Render("U")
	}
	return sDim.Render(string(f.Status))
}

// diffPane is the right side at width w: the chosen file, or what there is
// to say instead.
func (m *model) diffPane(w int) []string {
	d := m.work.diff
	words := func(s string, paint func(...string) string) (rows []string) {
		for _, l := range wrapHang(drawableLine(s), w, 0) {
			rows = append(rows, paint(l))
		}
		return rows
	}
	switch {
	case d.list && d.pick < len(d.hist.Turns):
		t := d.hist.Turns[len(d.hist.Turns)-1-d.pick]
		rows := append([]string{""}, words(t.Text, sWhite.Render)...)
		rows = append(rows, "")
		rows = append(rows, words(whenText(t.When)+" · "+turnFiles(t), sDim.Render)...)
		return append(rows, words("Enter shows what this turn changed.", sFaint.Render)...)
	case d.loading:
		return append([]string{""}, words("Reading the changes…", sDim.Render)...)
	case d.read.err != "" || len(d.read.Files) == 0:
		say := d.read.err
		if say == "" {
			say = noDiff(d.what, d.turn, d.hist)
		}
		rows := append([]string{""}, words(say, sLight.Render)...)
		var other []string
		if d.what != review.OneTurn {
			other = append(other, "t shows this turn")
		}
		if len(d.hist.Turns) > 1 {
			other = append(other, "e an earlier turn")
		}
		if d.what != review.WholeSession {
			other = append(other, "s the whole session")
		}
		if d.what != review.Uncommitted {
			other = append(other, "u what is not committed yet")
		}
		return append(append(rows, ""), words(strings.Join(other, " · "), sFaint.Render)...)
	}
	d.draw(w)
	if d.hunk < len(d.hunkRow) && len(d.hunkRow) > 1 {
		// The part the keys are at is marked, also where the end of the file
		// keeps it from the top of the view.
		rows := append([]string(nil), d.rows...)
		rows[d.hunkRow[d.hunk]] = d.hunkHead(d.hunk, w, true)
		return rows
	}
	return d.rows
}

// draw draws the chosen file at width w, once per file and width.
func (d *diffView) draw(w int) {
	if d.rowsAt == d.sel && d.rowsW == w {
		return
	}
	f := d.read.Files[d.sel]
	d.rowsAt, d.rowsW, d.hunkRow = d.sel, w, nil
	var rows []string
	for _, l := range wrapRow(drawableLine(f.Path), w) {
		rows = append(rows, sWhite.Bold(true).Render(l))
	}
	what := wrapRowIn(fileWhat(f), w-16, sDim.Render)
	if c := fileCounts(f); c != "" {
		what[len(what)-1] += sDim.Render(" · ") + c
	}
	rows = append(rows, what...)
	say := func(s string) {
		for _, l := range wrapHang(s, w, 0) {
			rows = append(rows, sDim.Render(l))
		}
	}
	if f.Binary {
		say("A binary file: what is in it is not shown.")
	}
	if f.Outside {
		say("This file was changed outside Kyro too, between its turns.")
	}
	for _, n := range f.Notes {
		say(strings.ToUpper(n[:1]) + n[1:] + ".")
	}
	if len(f.Lines) == 0 && !f.Binary {
		switch {
		case f.Added+f.Removed > 0: // Cut says it
		case f.Status == 'A' || f.Status == 'D':
			say("The file is empty.")
		case f.Old != "":
			say("Its contents are the same.")
		}
	}
	if f.Cut > 0 {
		say(plural1(f.Cut, "more changed line is", "more changed lines are") + " not shown here; kyro diff prints all of them.")
	}
	lines := make([]string, len(f.Lines))
	for i, l := range f.Lines {
		lines[i] = drawableLine(l)
	}
	// The same colours and lit words as an edit's lines in the conversation.
	look := diffLookFor(f.Path, lines)
	look.newFile, look.prose = false, false
	for i := range lines {
		if n := len(d.hunkRow); n < len(f.Hunks) && f.Hunks[n].At == i {
			rows = append(rows, "")
			d.hunkRow = append(d.hunkRow, len(rows))
			rows = append(rows, d.hunkHead(n, w, false))
			continue
		}
		rows = append(rows, look.wrapped(i, w)...)
	}
	d.rows = rows
}

// hunkHead is the row a part of the change begins with; at says the keys
// are at it.
func (d *diffView) hunkHead(n, w int, at bool) string {
	f := d.read.Files[d.sel]
	h := f.Hunks[n]
	s := fmt.Sprintf("change %d of %d · line %s", n+1, len(f.Hunks), commas(h.Line))
	if len(f.Hunks) == 1 {
		s = "line " + commas(h.Line)
	}
	if in := drawableLine(h.In); in != "" {
		s += " · " + in
	}
	if at {
		return sAccent.Render(truncate("▸ "+s, w))
	}
	return sFaint.Render(truncate("  "+s, w))
}
