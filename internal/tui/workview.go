package tui

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// workView is the full-screen view of everything Kyro is working on: a
// sidebar of the workflow or task list, the agents and the background jobs,
// and the chosen one's detail beside it. Tab opens it, Esc goes back.
type workView struct {
	sel     int
	allOpen bool  // every workflow phase unfolded
	confirm int   // the background id waiting for a second s to stop (0: none)
	rows    []int // the item each sidebar line belongs to (-1: none), for clicks
	top     int   // the rows above the sidebar's first line: the head and its rule
	// The detail pane scrolls: scroll is its first line in view, atEnd
	// keeps it at the end (a job's log, as it grows); paneKey is the item
	// it was set for, paneH and paneLen its rows and lines as last drawn.
	scroll, paneH, paneLen int
	atEnd                  bool
	paneKey                string
	note                   string // what the last key did ("Copied …")
	noteOK                 bool   // the note says a copy was made
	// jobText is a job's log as last read, for jobID: the view is drawn
	// ten times a second, and the log file is looked at, at most twice a
	// second (last at jobAt), and read again only when its size or time
	// (jobSize, jobMod) has changed. jobCut says its start was left out,
	// and jobRows is it drawn at width jobRowsW, once per change.
	jobText  string
	jobCut   bool
	jobID    int
	jobAt    time.Time
	jobSize  int64
	jobMod   time.Time
	jobRows  []string
	jobRowsW int
	out      *outView  // the output viewer (ctrl+o), when it is open instead
	diff     *diffView // the review screen (/diff), when it is
	// alt says the renderer is on the alternate screen the view was opened
	// for, on the classic screen (workAltMsg); until then the frames are
	// the conversation's.
	alt bool
}

// workAltMsg comes once the renderer is on the alternate screen the work
// view w was opened for, on the classic screen.
type workAltMsg struct{ w *workView }

type workItem struct {
	kind  string // workflow, tasks, agent, job, bench
	run   agent.Run
	job   tools.BackgroundItem
	bench bench.LiveState
}

func (m *model) workItems() []workItem {
	var items []workItem
	todos, wf := m.a.State().Snapshot()
	todos = drawableTodos(todos)
	if wf != nil {
		items = append(items, workItem{kind: "workflow"})
	} else if len(todos) > 0 {
		items = append(items, workItem{kind: "tasks"})
	}
	runs := m.runs()
	if wf != nil && (wf.Phase != "done" || m.doneKept(wf)) {
		// While a workflow is on, its own agents only: those of earlier
		// workflows and turns stay in /jobs and the session log.
		runs = workflowRuns(runs, wf)
	}
	sort.SliceStable(runs, func(i, j int) bool { // running first, then the newest
		ri, rj := runs[i].Ended.IsZero(), runs[j].Ended.IsZero()
		if ri != rj {
			return ri
		}
		return runs[i].Started.After(runs[j].Started)
	})
	for _, r := range runs {
		items = append(items, workItem{kind: "agent", run: r})
	}
	for _, it := range m.background() {
		if it.Kind == tools.KindShell {
			items = append(items, workItem{kind: "job", job: it})
		}
	}
	if s, ok := m.benchNow(); ok {
		items = append(items, workItem{kind: "bench", bench: s})
	}
	return items
}

// workflowRuns are the runs of the workflow wf: those started in one of its
// phases at or after it began. Its agent count and its list of agents both
// count these.
func workflowRuns(runs []agent.Run, wf *tools.Workflow) []agent.Run {
	var out []agent.Run
	for _, r := range runs {
		if r.Phase != "" && !r.Started.Before(wf.Started) {
			out = append(out, r)
		}
	}
	return out
}

func (m *model) openWork() tea.Cmd {
	w := &workView{}
	m.work = w
	if m.full { // the window is Kyro's already, and the mouse with it
		return m.startTick()
	}
	m.altOn.Store(true)
	// The view is drawn once the renderer is on the alternate screen. The
	// message that takes it there comes back behind whatever is waiting
	// (a reply streaming in), and a frame of the view drawn before it, on
	// the normal screen, would push the conversation into the scrollback
	// and leave the window blank above the input box once the view closed.
	// The mouse only in this view: in the conversation the terminal keeps
	// its own selection and scrolling.
	onAlt := func() tea.Msg { return workAltMsg{w} }
	return tea.Batch(tea.Sequence(tea.EnterAltScreen, tea.EnableMouseCellMotion, onAlt), m.startTick())
}

// workOnAlt draws the work view w from the next frame on, now that the
// renderer is on the alternate screen. A view closed before that, whose
// alternate screen may have been left before it was entered, leaves it.
func (m *model) workOnAlt(w *workView) tea.Cmd {
	switch {
	case w == m.work:
		w.alt = true
	case m.work == nil && !m.full:
		return tea.Sequence(tea.DisableMouse, tea.ExitAltScreen)
	}
	return nil
}

// workShown reports whether the frame is the work view: it is open, no box
// needs the conversation screen, and on the classic screen the renderer is
// on the alternate screen already.
func (m *model) workShown() bool {
	return m.work != nil && m.perm == nil && m.ask == nil && (m.full || m.work.alt)
}

// closeWork goes back to the conversation, redrawn on the classic screen
// when the window changed width or got shorter while the view was open.
// Work that ended while the view was open did not wake Kyro (wake waits for
// the view to close), so closing it checks again.
func (m *model) closeWork() tea.Cmd {
	m.work = nil
	if m.full {
		return m.wakeSoon()
	}
	m.altOn.Store(false)
	cmds := []tea.Cmd{tea.DisableMouse, tea.ExitAltScreen}
	if m.drawnWidth != m.width || m.drawnHeight == 0 {
		cmds = append(cmds, m.reflow())
	} else {
		cmds = append(cmds, m.flushPrints)
	}
	return tea.Batch(tea.Sequence(cmds...), m.wakeSoon())
}

// benchStopID stands for the bench where the work view keeps the id of
// what s stops.
const benchStopID = -1

// stoppable is the background id of the chosen item if it can be stopped
// now (a running agent or job, or benchStopID for the bench), with its
// name.
func stoppable(it workItem) (int, string) {
	switch {
	case it.kind == "bench" && it.bench.Running():
		return benchStopID, "the bench (" + it.bench.Test.Name + ")"
	case it.kind == "agent" && it.run.BgID != 0 && it.run.Ended.IsZero():
		return it.run.BgID, fmt.Sprintf("agent %d (%s)", it.run.BgID, it.run.Role)
	case it.kind == "job" && it.job.Running:
		return it.job.ID, it.job.Name()
	}
	return 0, ""
}

// mouseWork picks an item with a click in the sidebar; a click on the chosen
// one acts like enter, and the wheel moves the choice.
func (m *model) mouseWork(msg tea.MouseMsg) tea.Cmd {
	if m.work.out != nil {
		return m.mouseOutput(msg)
	}
	if m.work.diff != nil {
		return m.mouseDiff(msg)
	}
	items := m.workItems()
	if len(items) == 0 {
		return nil
	}
	lw := min(44, max(m.width-1, 60)/3)
	switch {
	case msg.Button == tea.MouseButtonWheelUp && msg.X > lw:
		m.scrollPane(-3)
	case msg.Button == tea.MouseButtonWheelDown && msg.X > lw:
		m.scrollPane(3)
	case msg.Button == tea.MouseButtonWheelUp:
		m.work.sel = (m.work.sel - 1 + len(items)) % len(items)
	case msg.Button == tea.MouseButtonWheelDown:
		m.work.sel = (m.work.sel + 1) % len(items)
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		line := msg.Y - max(m.work.top, 2) // the head and its rule
		if msg.X > lw+1 || line < 0 || line >= len(m.work.rows) || m.work.rows[line] < 0 {
			return nil
		}
		i := m.work.rows[line]
		if i == m.work.sel && items[i].kind == "workflow" {
			m.work.allOpen = !m.work.allOpen
		}
		m.work.sel, m.work.confirm = i, 0
	}
	return nil
}

// scrollPane moves the detail pane n lines; at its end it follows the end.
func (m *model) scrollPane(n int) {
	w := m.work
	end := max(w.paneLen-w.paneH, 0)
	if w.atEnd {
		w.scroll = end
	}
	w.scroll = max(0, min(w.scroll+n, end))
	w.atEnd = w.scroll >= end && end > 0
}

// copyWork copies the chosen agent's report, job's output or the bench's
// folder.
func (m *model) copyWork(it workItem) {
	var text, what, none string
	m.work.noteOK = false
	switch it.kind {
	case "agent":
		text, what = strings.TrimSpace(it.run.Report), "the report"
		none = "Nothing to copy: this agent ended without a report."
		if it.run.Ended.IsZero() {
			none = "Nothing to copy yet: this agent has not reported."
		}
	case "job":
		log, cut := jobLog(it.job.Log)
		text, what = strings.TrimRight(log, "\n"), "the output"
		if cut {
			what = "the end of the output"
		}
		none = "Nothing to copy: this job printed nothing."
		if it.job.Running {
			none = "Nothing to copy yet: this job has printed nothing so far."
		}
	case "bench":
		text, what = it.bench.Dir, "the folder's path"
		none = "Nothing to copy yet: the bench has no folder so far."
	default:
		m.work.note = "c copies an agent's report or a job's output: choose one in the list."
		if _, ok := m.benchNow(); ok {
			m.work.note = "c copies an agent's report, a job's output or the bench's folder: choose one."
		}
		return
	}
	if strings.TrimSpace(text) == "" {
		m.work.note = none
		return
	}
	m.work.note, m.work.noteOK = copiedNote(what, text, copyText(text))
}

// copyable says whether c has something to copy for it: an agent's
// report, a job's output or the bench's folder.
func copyable(it workItem) bool { return it.kind == "agent" || it.kind == "job" || it.kind == "bench" }

// jobLines is how much of a job's log the work view reads.
const jobLines = 5000

// jobLog is the end of a job's log as the work view shows it and c copies
// it: the last jobLines lines of its last wholeMax bytes, as a terminal
// would leave them, and whether its start was left out.
func jobLog(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	var from int64
	if fi, err := f.Stat(); err == nil && fi.Size() > wholeMax {
		from = fi.Size() - wholeMax
		if _, err := f.Seek(from, io.SeekStart); err != nil {
			return "", false
		}
	}
	b, _ := io.ReadAll(io.LimitReader(f, wholeMax))
	lines := strings.Split(strings.TrimRight(tools.TerminalText(string(b)), "\n"), "\n")
	cut := from > 0
	if cut && len(lines) > 1 {
		lines = lines[1:] // the first line starts before the part read
	}
	if len(lines) > jobLines {
		lines, cut = lines[len(lines)-jobLines:], true
	}
	return strings.Join(lines, "\n"), cut
}

func (m *model) keyWork(msg tea.KeyMsg) tea.Cmd {
	if m.work.out != nil {
		return m.keyOutput(msg)
	}
	if m.work.diff != nil {
		return m.keyDiff(msg)
	}
	items := m.workItems()
	key := msg.String()
	if key != "s" {
		m.work.confirm = 0 // any other key keeps it running
	}
	m.work.note, m.work.noteOK = "", false
	page := max(m.work.paneH-2, 1)
	switch key {
	case "pgup":
		m.scrollPane(-page)
	case "pgdown":
		m.scrollPane(page)
	case "home":
		m.work.scroll, m.work.atEnd = 0, false
	case "end":
		m.work.atEnd = true
	case "c":
		if m.work.sel < len(items) {
			m.copyWork(items[m.work.sel])
		}
	case "esc", "q", "ctrl+c", "left":
		return m.closeWork()
	case "up", "k", "shift+tab":
		m.work.sel = (m.work.sel - 1 + max(len(items), 1)) % max(len(items), 1)
	case "down", "j", "tab":
		m.work.sel = (m.work.sel + 1) % max(len(items), 1)
	case "enter", "right":
		if m.work.sel < len(items) && items[m.work.sel].kind == "workflow" {
			m.work.allOpen = !m.work.allOpen
		}
	case "s":
		if m.work.sel < len(items) {
			id, _ := stoppable(items[m.work.sel])
			switch {
			case id == 0:
				m.work.confirm = 0
			case m.work.confirm == id: // the second s: stop it
				if id == benchStopID {
					m.stopBench()
				} else {
					m.a.StopBackground(id)
				}
				m.work.confirm = 0
			default:
				m.work.confirm = id
			}
		}
	}
	return nil
}

// ---- drawing ------------------------------------------------------------------

// paneKeyOf names an item, so the pane scrolls back to its top when the
// choice changes.
func paneKeyOf(it workItem) string {
	switch it.kind {
	case "agent":
		return fmt.Sprintf("agent %d", it.run.ID)
	case "job":
		return fmt.Sprintf("job %d", it.job.ID)
	case "bench":
		return fmt.Sprintf("bench %d", it.bench.Started.UnixNano())
	}
	return it.kind
}

// workHead is the head of the work view and the review screen at width W:
// in a window of 30 rows the logo beside the title, what is shown and more
// about it, with CODE down its chip from 80 columns and as KYRO alone from
// 60 (the chip is the first to give way, as in the header), else one line
// without more; no row runs past the window. Both move as the header's
// logo does: the band while the turn runs, the wave when it ends.
func (m *model) workHead(W int, title, what, more string) []string {
	ls, lt := m.logoNow()
	var lines []string
	var logo []string
	switch {
	case m.height >= 30 && m.width >= 80:
		logo = logoRows4(ls, lt)
	case m.height >= 30 && m.width >= 60:
		logo = logoRows(ls, lt)
	}
	if logo == nil {
		head := " " + logoLine(ls, lt) + "  " + sDim.Render(title) + sFaint.Render("  ·  ") + what
		return []string{spread(head, sFaint.Render("esc back to the conversation "), W)}
	}
	beside := []string{sDim.Render(title), what, more, ""}
	for i, l := range logo {
		row := " " + l + "    " + beside[i]
		if i == 0 {
			row = spread(row, sFaint.Render("esc back to the conversation "), W)
		}
		lines = append(lines, fit(row, W))
	}
	return lines
}

func (m *model) viewWork() string {
	if m.work.out != nil {
		return m.viewOutput()
	}
	if m.work.diff != nil {
		return m.viewDiff()
	}
	W, H := max(m.width-1, 60), max(m.height, 16) // never the last column: terminals wrap there
	items := m.workItems()
	if m.work.sel >= len(items) {
		m.work.sel = max(len(items)-1, 0)
	}
	running, finished, stopped, failed := 0, 0, 0, 0
	for _, it := range items {
		ended := ""
		if it.kind == "bench" && it.bench.Result != nil {
			ended = it.bench.Result.Outcome
		}
		switch {
		case it.kind == "agent" && it.run.Ended.IsZero(), it.kind == "job" && it.job.Running, it.kind == "bench" && it.bench.Running():
			running++
		case it.kind == "agent" && it.run.State == "stopped", it.kind == "job" && it.job.State == "stopped", ended == bench.Stopped:
			stopped++
		case it.kind == "agent" && it.run.State == "failed", it.kind == "job" && strings.HasPrefix(it.job.State, "exited") && it.job.Exit != 0, ended == bench.Failed:
			failed++
		case it.kind == "agent", it.kind == "job", it.kind == "bench":
			finished++
		}
	}
	counts := []string{fmt.Sprintf("%d running", running)}
	for _, c := range []struct {
		n    int
		word string
	}{{finished, "finished"}, {stopped, "stopped"}, {failed, "failed"}} {
		if c.n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", c.n, c.word))
		}
	}
	lines := m.workHead(W, "WORK", sDim.Render(strings.Join(counts, " · ")), "")
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
	m.work.top = len(lines)

	bodyH := H - 2 - len(lines)
	lw := min(44, W/3)
	rw := W - lw - 3
	pw := rw - 1 // the pane's text, then its scrollbar
	left := m.workSidebar(items, lw, bodyH)
	var right []string
	if len(items) == 0 {
		right = []string{"", sDim.Render("Nothing is running. A workflow, a task list, agents and background jobs show here.")}
		m.work.paneKey = ""
	} else {
		it := items[m.work.sel]
		if k := paneKeyOf(it); k != m.work.paneKey {
			// A new choice starts at its top; a job's log, and the
			// bench's steps, at their end.
			m.work.paneKey, m.work.scroll, m.work.atEnd = k, 0, it.kind == "job" || it.kind == "bench"
		}
		switch it.kind {
		case "workflow":
			right = m.workflowDetail(pw)
		case "tasks":
			right = m.tasksDetail(pw)
		case "agent":
			right = m.agentDetail(it.run, pw)
		case "job":
			right = m.jobDetail(it.job, pw)
		case "bench":
			right = m.benchDetail(it.bench, pw)
		}
	}
	oneLine := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ") // a step's summary can hold a whole script
	for i := range right {
		right[i] = oneLine.Replace(right[i])
	}
	end := max(len(right)-bodyH, 0)
	if m.work.atEnd {
		m.work.scroll = end
	}
	m.work.scroll = max(0, min(m.work.scroll, end))
	m.work.paneH, m.work.paneLen = bodyH, len(right)
	pane := scrollRows(right, m.work.scroll, bodyH, pw+2)
	for i := 0; i < bodyH; i++ {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		lines = append(lines, padTo(oneLine.Replace(l), lw)+sFaint.Render(" │")+pane[i])
	}
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
	keys := sFaint.Render(m.workKeys(items, len(right) > bodyH, W-2))
	if m.work.note != "" {
		keys = noteStyle(m.work.noteOK).Render(truncate(m.work.note, W-2))
	}
	if m.work.confirm != 0 {
		name := fmt.Sprintf("%d", m.work.confirm)
		for _, it := range items {
			if id, n := stoppable(it); id == m.work.confirm {
				name = n
			}
		}
		keys = sWarn.Bold(true).Render("Stop "+name+"?") + sDim.Render("  s again to stop it · any other key keeps it running")
	}
	lines = append(lines, " "+keys)
	return strings.Join(lines, "\n")
}

// workKeys is the work view's row of keys in width cells: enter only on
// the workflow, whose phases it folds, and c only where it has something to
// copy. The short wording is used when the pane scrolls or the long one
// does not fit; then the keys least needed go, and what Esc does stays
// whole.
func (m *model) workKeys(items []workItem, scrolls bool, width int) string {
	var sel *workItem
	if m.work.sel < len(items) {
		sel = &items[m.work.sel]
	}
	fold := sel != nil && sel.kind == "workflow"
	copies := sel != nil && copyable(*sel)
	keys := []string{"click, ↑↓ or tab choose"}
	if fold {
		keys = append(keys, "enter folds the phases")
	}
	if sel != nil && sel.kind == "bench" {
		keys = append(keys, "s stops the bench")
	} else {
		keys = append(keys, "s stops the chosen agent or job")
	}
	if copies {
		keys = append(keys, "c copies")
	}
	keys = append(keys, "esc back")
	if scrolls || cellWidth(strings.Join(keys, " · ")) > width {
		keys = []string{"↑↓ choose"}
		if scrolls {
			keys = append(keys, "pgup/pgdn scroll")
		}
		if copies {
			keys = append(keys, "c copies")
		}
		keys = append(keys, "s stops")
		if fold {
			keys = append(keys, "enter folds")
		}
		keys = append(keys, "esc back")
	}
	return keepLast(dropHints(keys, width, "pgup/pgdn scroll", "enter folds", "s stops"), width)
}

// padLeft right-aligns s in w cells.
func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(w-cellWidth(s), 0)) + s
}

func padTo(s string, w int) string {
	s = fit(s, w)
	return s + strings.Repeat(" ", max(w-cellWidth(s), 0))
}

func caps(s string) string { return sFaint.Render(strings.ToUpper(s)) }

func runMark(r agent.Run, frame int) string {
	switch r.State {
	case "running":
		return sAccent.Render(spinnerFrames[frame%len(spinnerFrames)])
	case "finished":
		return sOK.Render(glyphOK)
	case "stopped":
		return sWarn.Render("■")
	}
	return sBad.Render(glyphFail)
}

func runTime(r agent.Run) string {
	end := r.Ended
	if end.IsZero() {
		end = time.Now()
	}
	return span(end.Sub(r.Started))
}

func (m *model) workSidebar(items []workItem, w, h int) []string {
	var out []string
	m.work.rows = m.work.rows[:0]
	section := ""
	for i, it := range items {
		sec := map[string]string{"workflow": "workflow", "tasks": "tasks", "agent": "agents", "job": "jobs", "bench": "bench"}[it.kind]
		if sec != section {
			if section != "" {
				out = append(out, "")
				m.work.rows = append(m.work.rows, -1)
			}
			out = append(out, " "+caps(sec))
			m.work.rows = append(m.work.rows, -1)
			section = sec
		}
		var rows []string
		switch it.kind {
		case "workflow":
			_, wf := m.a.State().Snapshot()
			rows = append(rows, spread(sWhite.Bold(true).Render(truncate(plainText(wf.Goal), w-12)), sDim.Render(span(wfElapsed(wf))), w-3))
			rows = append(rows, phaseMarks(wf))
		case "tasks":
			todos, _ := m.a.State().Snapshot()
			todos = drawableTodos(todos)
			done := 0
			for _, t := range todos {
				if t.Status == "completed" {
					done++
				}
			}
			rows = append(rows, sWhite.Bold(true).Render("Task list")+"  "+progress(done, len(todos), 10)+sDim.Render(fmt.Sprintf(" %d/%d", done, len(todos))))
		case "agent":
			r := it.run
			what := r.Activity
			if what == "" {
				what = map[string]string{"running": "thinking", "finished": "finished", "failed": "failed", "stopped": "stopped"}[r.State]
			}
			name := r.Role
			if r.Background {
				name += sFaint.Render(" bg")
			}
			rows = append(rows, spread(runMark(r, m.frame)+" "+sWhite.Render(name)+"  "+sDim.Render(truncate(what, w-24)), sDim.Render(runTime(r)), w-3))
		case "job":
			j := it.job
			mark := sWarn.Render("↻")
			if !j.Running {
				mark = sFaint.Render("↻")
			}
			rows = append(rows, spread(mark+" "+sWhite.Render(j.Name())+"  "+sDim.Render(truncate(headLine(j.Command), w-22)), sDim.Render(span(j.Age())), w-3))
		case "bench":
			s := it.bench
			name := truncate(s.Test.Name, max(w-22, 8))
			room := w - 16 - cellWidth(name)
			what := ""
			if room >= 8 {
				what = "  " + sDim.Render(truncate(benchNowLine(s), room))
			}
			rows = append(rows, spread(benchMark(s, m.frame)+" "+sWhite.Render(name)+what, sDim.Render(span(benchAge(s))), w-3))
		}
		for _, r := range rows {
			if i == m.work.sel {
				out = append(out, withBG(sAccent.Bold(true).Render("▌")+" "+r, cInfoBG, w))
			} else {
				out = append(out, "  "+r)
			}
			m.work.rows = append(m.work.rows, i)
		}
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// wfElapsed is how long a workflow has run, or ran when it is over.
func wfElapsed(wf *tools.Workflow) time.Duration {
	if end, ok := wf.PhaseEnd["done"]; ok && wf.Phase == "done" {
		return end.Sub(wf.Started)
	}
	return time.Since(wf.Started)
}

// wfPos is where a workflow is: the index of its phase (the one it was
// stopped in, for a stopped one), whether it finished, and whether it was
// stopped.
func wfPos(wf *tools.Workflow) (cur int, finished, stopped bool) {
	stopped = wf.Stopped != ""
	at := wf.Phase
	if stopped {
		at = wf.StoppedIn
	}
	finished = wf.Phase == "done" && !stopped
	cur = -1
	if finished {
		cur = len(wfSteps) // past the last step
	}
	for i, p := range wfSteps {
		if p == at {
			cur = i
		}
	}
	return cur, finished, stopped
}

// phaseMarks is a workflow's phases as marks: ✓ ✓ ● ○ …, with ■ where a
// stopped one stopped.
func phaseMarks(wf *tools.Workflow) string {
	cur, finished, stopped := wfPos(wf)
	var b strings.Builder
	for i, p := range wfSteps {
		switch {
		case (i < cur || finished) && skipped(wf, p):
			b.WriteString(sFaint.Render("– "))
		case i < cur || finished:
			b.WriteString(sOK.Render("✓ "))
		case i == cur && stopped:
			b.WriteString(sWarn.Bold(true).Render("■ "))
		case i == cur:
			b.WriteString(sAccent.Bold(true).Render("● "))
		default:
			b.WriteString(sFaint.Render("○ "))
		}
	}
	if stopped {
		return b.String() + " " + sWarn.Render("Stopped in "+phaseName[wf.StoppedIn])
	}
	if finished {
		return b.String() + " " + sOK.Render("Done")
	}
	return b.String() + " " + sLight.Render(phaseName[wf.Phase]) + sDim.Render(fmt.Sprintf(" · %d of %d", cur+1, len(wfSteps)))
}

func square(state string) string {
	switch state {
	case "running":
		return sWarn.Render("■")
	case "finished":
		return sDim.Render("■")
	case "failed":
		return sBad.Render("■")
	}
	return sFaint.Render("□")
}

func (m *model) workflowDetail(w int) []string {
	_, wf := m.a.State().Snapshot()
	if wf == nil {
		return nil
	}
	runs := workflowRuns(m.runs(), wf)
	elapsed := wfElapsed(wf)
	cur, finished, stopped := wfPos(wf)
	mark := sAccent.Render("●")
	switch {
	case stopped:
		mark = sWarn.Render("■")
	case finished:
		mark = sOK.Render(glyphOK)
	}
	out := []string{"", mark + " " + sWhite.Bold(true).Render(truncate(plainText(wf.Goal), w-4))}
	stats := sWhite.Render("Workflow") + "  " + sDim.Render(span(elapsed)) + "     " + sWhite.Bold(true).Render(fmt.Sprint(len(runs))) + sDim.Render(map[bool]string{true: " agent", false: " agents"}[len(runs) == 1]) +
		"     " + sWhite.Bold(true).Render(kTokens(int(m.workflowTokens()))) + sDim.Render(" tokens")
	out = append(out, stats)
	if stopped {
		out = append(out, sWarn.Render("Stopped in "+phaseName[wf.StoppedIn])+sDim.Render(" · "+truncate(plainText(wf.Stopped), w-24)))
	}
	if wf.PlanFile != "" {
		out = append(out, sDim.Render("Plan · "+truncate(wf.PlanFile, w-9)))
	}
	out = append(out, "", sWhite.Bold(true).Render("Steps"))
	live := !finished && !stopped
	// Each step's heading first, so its time and its count each have a
	// column of their own: the times line up whatever the counts say. A
	// count too long for its column goes after the step's name.
	type stepHead struct {
		in          []agent.Run
		name, note  string // note: what the step came to, after its name
		took, count string // count: in its column, styled
		open, skip  bool
		before      bool // the step is behind the current one, or the workflow ended
	}
	heads := make([]stepHead, len(wfSteps))
	tookW, countW := 0, 0
	for i, p := range wfSteps {
		h := &heads[i]
		for _, r := range runs {
			if r.Phase == p {
				h.in = append(h.in, r)
			}
		}
		in := h.in
		done := 0
		for _, r := range in {
			if r.State != "running" {
				done++
			}
		}
		name := phaseName[p]
		h.before = i < cur || finished
		h.skip = h.before && skipped(wf, p)
		switch {
		case h.skip:
			h.name = sDim.Render(name)
		case i == cur && stopped:
			h.name = sWarn.Bold(true).Render(name)
		case i == cur && live:
			h.name = sLight.Bold(true).Render(name)
		case h.before:
			h.name = sWhite.Render(name)
		default:
			h.name = sDim.Render(name)
		}
		h.open = m.work.allOpen || (i == cur && !finished) || (len(in) > 0 && in[len(in)-1].State == "running")
		switch {
		case i == cur && stopped:
			h.note = "stopped"
			if len(in) > 0 {
				h.count = sDim.Render(fmt.Sprintf("%d/%d", done, len(in)))
			}
		case len(in) > 0:
			h.count = sDim.Render(fmt.Sprintf("%d/%d", done, len(in)))
		case h.skip:
			h.note = "nothing to fix"
		case h.before:
			h.count = sDim.Render("✓")
		case i == cur && live: // the main agent is on it
			h.count = sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
		}
		if st, ok := wf.PhaseStart[p]; ok {
			if e, ok := wf.PhaseEnd[p]; ok {
				h.took = span(e.Sub(st))
			} else if i == cur && live {
				h.took = span(time.Since(st))
			}
		}
		tookW, countW = max(tookW, cellWidth(h.took)), max(countW, cellWidth(h.count))
	}
	for i, p := range wfSteps {
		h := heads[i]
		in, open, skip := h.in, h.open, h.skip
		chev := "›"
		if open {
			chev = "⌄"
		}
		right := ""
		if tookW > 0 {
			right = sDim.Render(padLeft(h.took, tookW))
		}
		if countW > 0 {
			if right != "" {
				right += "   "
			}
			right += padLeft(h.count, countW)
		}
		right += "  " + sDim.Render(chev)
		left := h.name
		if room := w - cellWidth(left+right) - 5; h.note != "" && room >= 8 {
			left += sDim.Render(" · " + truncate(h.note, room))
		}
		out = append(out, sFaint.Render(strings.Repeat("─", w)))
		out = append(out, spread(left, right, w))
		if !open {
			continue
		}
		var sq strings.Builder
		for _, r := range in {
			sq.WriteString(square(r.State) + " ")
		}
		if len(in) == 0 && (i < cur || finished) && !skip {
			sq.WriteString(square("finished"))
		}
		if sq.Len() > 0 {
			out = append(out, sq.String())
		}
		if len(in) == 0 {
			if res := strings.TrimSpace(wf.Results[p]); res != "" {
				out = append(out, sDim.Render("main · ")+truncate(headLine(res), w-10))
			} else if i == cur && live {
				out = append(out, sDim.Render("main · working on it"))
			} else if i == cur && stopped {
				out = append(out, sDim.Render("main · stopped here"))
			}
			continue
		}
		out = append(out, spread(sFaint.Render("Agent"), sFaint.Render(fmt.Sprintf("%8s  %8s", "Tokens", "Time")), w))
		for _, r := range in {
			label := runMark(r, m.frame) + " " + sWhite.Render(r.Role) + sDim.Render(" · "+truncate(headLine(r.Task), w-40))
			if r.Activity != "" {
				label = runMark(r, m.frame) + " " + sLight.Render(r.Role) + sDim.Render(" · "+truncate(r.Activity, w-40))
			}
			out = append(out, spread(label, sWhite.Render(fmt.Sprintf("%8s  %8s", kTokens(int(r.Tokens)), runTime(r))), w))
		}
	}
	return out
}

func (m *model) tasksDetail(w int) []string {
	todos, _ := m.a.State().Snapshot()
	todos = drawableTodos(todos)
	box := m.tasksPanelLines(todos, w)
	return append([]string{""}, box...)
}

func (m *model) agentDetail(r agent.Run, w int) []string {
	who := "started by the main agent"
	if r.Phase != "" {
		who = "started in the " + phaseName[r.Phase] + " phase"
	}
	if r.Background {
		who += " · in the background"
	}
	if r.BgID != 0 {
		who = fmt.Sprintf("agent %d · %s", r.BgID, who)
	}
	head := sAccent.Bold(true).Render("AGENT") + "  " + sWhite.Bold(true).Render(r.Role) + sDim.Render(fmt.Sprintf("  · %s", who))
	stats := sDim.Render(fmt.Sprintf("%s · %s tokens · %s", toolCount(r.StepCount), kTokens(int(r.Tokens)), runTime(r)))
	out := []string{""}
	if cellWidth(head)+2+cellWidth(stats) <= w {
		out = append(out, spread(head, stats, w))
	} else { // too narrow for both on one line: the figures go under the title
		out = append(out, fit(head, w), stats)
	}
	out = append(out, "", caps("its task"))
	for i, l := range strings.Split(wrap(strings.TrimSpace(r.Task), w-2), "\n") {
		if i == 4 {
			out = append(out, sFaint.Render("…"))
			break
		}
		out = append(out, sDim.Render(l))
	}
	// What it has done, when there is something to show: an agent that made
	// no tool call has its report, or what it is doing, and no heading
	// over nothing.
	steps := m.a.RunSteps(r.ID)
	waiting := r.StepCount == 0 && r.Activity == "" && r.State == "running"
	if len(steps) > 0 || waiting || r.Activity != "" {
		out = append(out, "", caps("what it has done"))
	}
	// Each step's row starts with a column for the ⚑ of a risky call and a
	// space, so flagged and plain rows line up; its chips end the row, or
	// have rows of their own where the window is too narrow.
	for _, s := range steps {
		icon, col := toolLook(s.Tool)
		if s.IsError {
			icon, col = glyphFail, cBad
		}
		st := lipgloss.NewStyle().Foreground(col)
		s = drawableStep(s)
		lead := flagMark(s.Flags, s.Unasked) + " " + st.Render(icon) + " " + st.Bold(true).Render(fmt.Sprintf("%-8s", label(s.Tool))) + " "
		line := lead + truncate(drawableLine(s.Summary), w/2)
		if d := agent.AfterPath(s.Tool, drawableLine(s.Summary), drawableLine(s.Display)); d != "" {
			line += sDim.Render(" · " + d)
		}
		out = append(out, strings.Split(withChips(line, cellWidth(lead), w, s.Flags, s.Unasked), "\n")...)
	}
	if waiting {
		out = append(out, "  "+sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render("thinking…"))
	}
	if r.Activity != "" {
		out = append(out, "  "+sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render(truncate(r.Activity, w-6)))
	}
	if r.Report != "" {
		title := "its report"
		if r.State != "finished" {
			title = r.State
		}
		out = append(out, "", caps(title))
		// Flush under its heading, as the task is: drawn as a document,
		// two cells wider, less the document's margin.
		for _, l := range strings.Split(renderDoc(r.Report, w+2), "\n") {
			out = append(out, strings.TrimPrefix(l, "  "))
		}
	}
	return out
}

func (m *model) jobDetail(j tools.BackgroundItem, w int) []string {
	state := sWarn.Render(j.State)
	switch {
	case j.Running:
		state = sOK.Render("running")
	case j.Exit == 0:
		state = sDim.Render(j.State)
	}
	out := []string{"", spread(sAccent.Bold(true).Render("JOB")+"  "+sWhite.Bold(true).Render(j.Name())+"  "+state, sDim.Render(fmt.Sprintf("pid %d · %s", j.PID, span(j.Age()))), w)}
	out = append(out, "", caps("command"))
	for _, l := range strings.Split(wrap(j.Command, w-2), "\n") {
		out = append(out, sWhite.Render(l))
	}
	// The log's file name is shown whole, on rows of its own, at any width:
	// a cut log sends the reader to it for the lines left out.
	out = append(out, "", caps("output"))
	for _, l := range cutCells(untab(tildify(j.Log)), max(w-2, 8), max(w-2, 8), false) {
		out = append(out, sFaint.Render(l))
	}
	wv := m.work
	fresh := wv.jobID != j.ID || wv.jobAt.IsZero()
	if fresh || time.Since(wv.jobAt) > 500*time.Millisecond {
		// The file says whether the log changed, not the job's state: a
		// server the command left behind writes on after the job has
		// ended. It is looked at before it is read, so a line written
		// in between is read on the next look.
		size, mod := int64(-1), time.Time{}
		if fi, err := os.Stat(j.Log); err == nil {
			size, mod = fi.Size(), fi.ModTime()
		}
		if fresh || size != wv.jobSize || !mod.Equal(wv.jobMod) {
			text, cut := jobLog(j.Log)
			if fresh || text != wv.jobText || cut != wv.jobCut {
				wv.jobText, wv.jobCut, wv.jobRows = text, cut, nil
			}
			wv.jobSize, wv.jobMod = size, mod
		}
		wv.jobID, wv.jobAt = j.ID, time.Now()
	}
	text := wv.jobText
	if strings.TrimSpace(text) == "" {
		word := "no output yet"
		if !j.Running {
			word = "it printed nothing"
		}
		return append(out, sFaint.Render(word))
	}
	if wv.jobCut {
		for _, l := range strings.Split(wrap("… the earlier lines are in the file above", w-2), "\n") {
			out = append(out, sFaint.Render(l))
		}
	}
	// A long log is wrapped once per read and width, not on every frame.
	if wv.jobRows == nil || wv.jobRowsW != w {
		rows := make([]string, 0, strings.Count(text, "\n")+1)
		for _, l := range strings.Split(text, "\n") {
			rows = append(rows, wrapRowIn(untab(ansi.Strip(l)), w, sDim.Render)...)
		}
		wv.jobRows, wv.jobRowsW = rows, w
	}
	return append(out, wv.jobRows...)
}

// headLine is the first line of s, without a continuation mark.
func headLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// startTick starts the screen timer unless it already runs.
func (m *model) startTick() tea.Cmd {
	if m.ticking {
		return nil
	}
	m.ticking = true
	return tick()
}

// bgRunning reports whether background work is running.
func (m *model) bgRunning() bool {
	if _, ok := m.benchShown(); ok {
		return true
	}
	for _, it := range m.background() {
		if it.Running || (!it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second) {
			return true
		}
	}
	return false
}
