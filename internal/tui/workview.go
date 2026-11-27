package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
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
}

type workItem struct {
	kind string // workflow, tasks, agent, job
	run  agent.Run
	job  tools.BackgroundItem
}

func (m *model) workItems() []workItem {
	var items []workItem
	todos, wf := m.a.State().Snapshot()
	if wf != nil {
		items = append(items, workItem{kind: "workflow"})
	} else if len(todos) > 0 {
		items = append(items, workItem{kind: "tasks"})
	}
	runs := m.a.Runs()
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
	for _, it := range m.a.Background() {
		if it.Kind == tools.KindShell {
			items = append(items, workItem{kind: "job", job: it})
		}
	}
	return items
}

func (m *model) openWork() tea.Cmd {
	m.work = &workView{}
	if m.full { // the window is Kyro's already, and the mouse with it
		return m.startTick()
	}
	m.altOn.Store(true)
	// The mouse only in this view: in the conversation the terminal keeps
	// its own selection and scrolling.
	return tea.Batch(tea.EnterAltScreen, tea.EnableMouseCellMotion, m.startTick())
}

func (m *model) closeWork() tea.Cmd {
	m.work = nil
	if m.full {
		return nil
	}
	m.altOn.Store(false)
	cmds := []tea.Cmd{tea.DisableMouse, tea.ExitAltScreen}
	if m.drawnWidth != m.width {
		cmds = append(cmds, m.reflow())
	} else {
		cmds = append(cmds, m.flushPrints)
	}
	return tea.Sequence(cmds...)
}

// stoppable is the background id of the chosen item if it can be stopped
// now (a running agent or job), with its name.
func stoppable(it workItem) (int, string) {
	switch {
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
	items := m.workItems()
	if len(items) == 0 {
		return nil
	}
	switch {
	case msg.Button == tea.MouseButtonWheelUp:
		m.work.sel = (m.work.sel - 1 + len(items)) % len(items)
	case msg.Button == tea.MouseButtonWheelDown:
		m.work.sel = (m.work.sel + 1) % len(items)
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		line := msg.Y - 2 // the header and its rule
		lw := min(44, max(m.width-1, 60)/3)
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

func (m *model) keyWork(msg tea.KeyMsg) tea.Cmd {
	items := m.workItems()
	key := msg.String()
	if key != "s" {
		m.work.confirm = 0 // any other key keeps it running
	}
	switch key {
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
				m.a.StopBackground(id)
				m.work.confirm = 0
			default:
				m.work.confirm = id
			}
		}
	}
	return nil
}

// ---- drawing ------------------------------------------------------------------

func (m *model) viewWork() string {
	W, H := max(m.width-1, 60), max(m.height, 16) // never the last column: terminals wrap there
	items := m.workItems()
	if m.work.sel >= len(items) {
		m.work.sel = max(len(items)-1, 0)
	}
	running, finished, stopped, failed := 0, 0, 0, 0
	for _, it := range items {
		switch {
		case it.kind == "agent" && it.run.Ended.IsZero(), it.kind == "job" && it.job.Running:
			running++
		case it.kind == "agent" && it.run.State == "stopped", it.kind == "job" && it.job.State == "stopped":
			stopped++
		case it.kind == "agent" && it.run.State == "failed", it.kind == "job" && strings.HasPrefix(it.job.State, "exited") && it.job.Exit != 0:
			failed++
		case it.kind == "agent", it.kind == "job":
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
	head := " " + sAccent.Bold(true).Render("[K]") + sWhite.Bold(true).Render("yro") + "  " + sDim.Render("WORK") + sFaint.Render("  ·  ") +
		sDim.Render(strings.Join(counts, " · "))
	lines := []string{spread(head, sFaint.Render("esc back to the conversation "), W), sFaint.Render(strings.Repeat("─", W))}

	bodyH := H - 4
	lw := min(44, W/3)
	rw := W - lw - 3
	left := m.workSidebar(items, lw, bodyH)
	var right []string
	if len(items) == 0 {
		right = []string{"", sDim.Render("Nothing is running. A workflow, a task list, agents and background jobs show here.")}
	} else {
		switch it := items[m.work.sel]; it.kind {
		case "workflow":
			right = m.workflowDetail(rw, bodyH)
		case "tasks":
			right = m.tasksDetail(rw)
		case "agent":
			right = m.agentDetail(it.run, rw, bodyH)
		case "job":
			right = m.jobDetail(it.job, rw, bodyH)
		}
	}
	for i := 0; i < bodyH; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		oneLine := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ") // a step's summary can hold a whole script
		lines = append(lines, padTo(oneLine.Replace(l), lw)+sFaint.Render(" │ ")+fit(oneLine.Replace(r), rw))
	}
	lines = append(lines, sFaint.Render(strings.Repeat("─", W)))
	keys := sFaint.Render(truncate("click, ↑↓ or tab choose · enter folds the phases · s stops the chosen agent or job · esc back", W-2))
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

func padTo(s string, w int) string {
	s = fit(s, w)
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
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
		sec := map[string]string{"workflow": "workflow", "tasks": "tasks", "agent": "agents", "job": "jobs"}[it.kind]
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

func (m *model) workflowDetail(w, h int) []string {
	_, wf := m.a.State().Snapshot()
	if wf == nil {
		return nil
	}
	var runs []agent.Run
	for _, r := range m.a.Runs() {
		if r.Phase != "" && !r.Started.Before(wf.Started) {
			runs = append(runs, r)
		}
	}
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
		"     " + sWhite.Bold(true).Render(kfmt(int(m.a.WorkflowTokens()))) + sDim.Render(" tokens")
	if wf.Round > 0 {
		stats += sDim.Render(fmt.Sprintf("     fix round %d of 3", wf.Round))
	}
	out = append(out, stats)
	if stopped {
		out = append(out, sWarn.Render("Stopped in "+phaseName[wf.StoppedIn])+sDim.Render(" · "+truncate(plainText(wf.Stopped), w-24)))
	}
	if plan := strings.TrimSpace(wf.Results["plan"]); plan != "" {
		for i, l := range strings.Split(wrap(plan, w-2), "\n") {
			if i == 2 {
				break
			}
			out = append(out, sDim.Render(strings.TrimLeft(l, "# ")))
		}
	}
	out = append(out, "", sWhite.Bold(true).Render("Steps"))
	live := !finished && !stopped
	for i, p := range wfSteps {
		var in []agent.Run
		for _, r := range runs {
			if r.Phase == p {
				in = append(in, r)
			}
		}
		done := 0
		for _, r := range in {
			if r.State != "running" {
				done++
			}
		}
		name := phaseName[p]
		var nameS string
		skip := (i < cur || finished) && skipped(wf, p)
		switch {
		case skip:
			nameS = sDim.Render(name)
		case i == cur && stopped:
			nameS = sWarn.Bold(true).Render(name)
		case i == cur && live:
			nameS = sLight.Bold(true).Render(name)
		case i < cur || finished:
			nameS = sWhite.Render(name)
		default:
			nameS = sDim.Render(name)
		}
		open := m.work.allOpen || (i == cur && !finished) || (len(in) > 0 && in[len(in)-1].State == "running")
		count := ""
		switch {
		case i == cur && stopped:
			count = "stopped"
			if len(in) > 0 {
				count = fmt.Sprintf("%d/%d · stopped", done, len(in))
			}
		case len(in) > 0:
			count = fmt.Sprintf("%d/%d", done, len(in))
		case skip:
			count = "nothing to fix"
		case i < cur || finished:
			count = "✓"
		}
		chev := "›"
		if open {
			chev = "⌄"
		}
		fromPlan := p == "plan" && wf.PlanFile != "" && len(in) == 0
		took := ""
		if s, ok := wf.PhaseStart[p]; ok {
			if e, ok := wf.PhaseEnd[p]; ok {
				took = span(e.Sub(s))
			} else if i == cur && live {
				took = span(time.Since(s))
			}
		}
		if fromPlan && (took == "" || took == "0s") {
			took, count = "", "approved plan "+filepath.Base(wf.PlanFile) // planned before the workflow began
		}
		out = append(out, sFaint.Render(strings.Repeat("─", w)))
		out = append(out, spread(nameS, sDim.Render(truncate(strings.TrimSpace(took+"   "+count), w-14))+"  "+sDim.Render(chev), w))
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
			out = append(out, spread(label, sWhite.Render(fmt.Sprintf("%8s  %8s", kfmt(int(r.Tokens)), runTime(r))), w))
		}
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

func (m *model) tasksDetail(w int) []string {
	todos, _ := m.a.State().Snapshot()
	box := m.tasksPanelLines(todos, w)
	return append([]string{""}, box...)
}

func (m *model) agentDetail(r agent.Run, w, h int) []string {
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
	stats := sDim.Render(fmt.Sprintf("%s · %s tokens · %s", toolCount(r.StepCount), kfmt(int(r.Tokens)), runTime(r)))
	out := []string{""}
	if lipgloss.Width(head)+2+lipgloss.Width(stats) <= w {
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
	out = append(out, "", caps("what it has done"))
	room := h - len(out) - 6
	if r.Report != "" {
		room = min(room, (h-len(out))/2)
	}
	steps := m.a.RunSteps(r.ID)
	if room > 0 && len(steps) > room {
		out = append(out, sFaint.Render(fmt.Sprintf("… %d earlier steps", len(steps)-room+1)))
		steps = steps[len(steps)-room+1:]
	}
	for _, s := range steps {
		icon, col := toolLook(s.Tool)
		if s.IsError {
			icon, col = glyphFail, cBad
		}
		st := lipgloss.NewStyle().Foreground(col)
		line := st.Render(icon) + " " + st.Bold(true).Render(fmt.Sprintf("%-8s", label(s.Tool))) + " " + truncate(untab(s.Summary), w/2)
		if d := stepDetail(untab(s.Summary), untab(s.Display)); d != "" {
			line += sDim.Render(" · " + d)
		}
		out = append(out, fit(line, w))
	}
	if r.StepCount == 0 && r.Activity == "" && r.State == "running" {
		out = append(out, sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render("thinking…"))
	}
	if r.Activity != "" {
		out = append(out, sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render(truncate(r.Activity, w-4)))
	}
	if r.Report != "" {
		title := "its report"
		if r.State != "finished" {
			title = r.State
		}
		out = append(out, "", caps(title))
		for _, l := range strings.Split(renderReply(r.Report, w), "\n") {
			out = append(out, l)
		}
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

func (m *model) jobDetail(j tools.BackgroundItem, w, h int) []string {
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
	out = append(out, "", caps("latest output")+sFaint.Render("  "+j.Log))
	text := strings.TrimRight(tools.ShellTail(j, max(h-len(out)-1, 3)), "\n")
	if strings.TrimSpace(text) == "" {
		word := "no output yet"
		if !j.Running {
			word = "it printed nothing"
		}
		out = append(out, sFaint.Render(word))
	}
	for _, l := range strings.Split(text, "\n") {
		if text == "" {
			break
		}
		out = append(out, sDim.Render(truncate(untab(l), w)))
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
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
	for _, it := range m.a.Background() {
		if it.Running || (!it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second) {
			return true
		}
	}
	return false
}

// stepDetail is what a step's display adds to its summary: a display that
// repeats the summary ("calc.go · 16 lines") gives only the rest.
func stepDetail(summary, display string) string {
	if display == "" || display == summary {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(display, summary), " · "))
}
