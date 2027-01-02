package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/checklist"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The sidebar: on the right of the conversation in a wide full window. It
// holds the work in progress (the workflow and its steps, the task list,
// the agents and jobs running) and, under it or when there is none, the
// session: how full the context is, the turns, the files this session
// changed, the git branch with what is not committed yet, and a tip.

// frameExtra is more state for the frame: the header, the sidebar and the
// status bar.
type frameExtra struct {
	branch   string    // the branch for the status bar where gitTick does not run
	branchAt time.Time // when it was read
	// runs, bgItems, wfTokens and sessTokens stand in for the agent's runs,
	// background work, workflow tokens and session tokens when set, so a
	// test can draw agents at work.
	runs       func() []agent.Run
	bgItems    func() []tools.BackgroundItem
	wfTokens   func() int64
	sessTokens func() int64
	// The looks at git and the samples of the machine (gitLater, hwLater):
	// gitGen numbers the look armed now, due when gitDue says (a gitDueMsg
	// with another number is one that was put off); gitAsking says git is
	// being asked now, off the loop, and gitAgain that it must be asked
	// again as soon as it answers; gitWanted says a tool changed files, so
	// the next look is taken during the turn too; hwArmed says a sample of
	// the machine is on its way.
	gitGen    int
	gitDue    time.Time
	gitAsking bool
	gitAgain  bool
	gitWanted bool
	hwArmed   bool
	// checklist stands in for the session's checklist when set (a test's
	// list with statuses of its own); clDoneAt is when the list shown was
	// first seen done (checklist.go).
	checklist func() *checklist.List
	clDoneAt  time.Time
}

// The sidebar's git section and the header's machine are refreshed off the
// screen's loop, each by a process of its own (git status, nvidia-smi):
// git is asked when something may have changed it (a tool that writes, the
// end of a turn, the window getting the focus back) and otherwise every
// gitIdle; the machine every hwEvery, its GPU every gpuEvery. Neither is
// asked while the window has lost the focus (the machine still is while
// remote control's page shows it), and git is not asked while a turn runs
// unless a tool changed files, gitAfterTool after the last.
const (
	gitIdle      = 60 * time.Second
	gitAfterTool = 3 * time.Second
	hwEvery      = 2 * time.Second
)

// gitDueMsg says a look at git armed by gitLater is due.
type gitDueMsg struct{ gen int }

// gitLater arms a look at git in after, unless one is due sooner: the look
// that was armed later is put off.
func (m *model) gitLater(after time.Duration) tea.Cmd {
	due := time.Now().Add(after)
	if !m.fr.gitDue.IsZero() && !m.fr.gitDue.After(due) {
		return nil
	}
	m.fr.gitGen++
	m.fr.gitDue = due
	gen := m.fr.gitGen
	return tea.Tick(after, func(time.Time) tea.Msg { return gitDueMsg{gen} })
}

// gitNow asks git at once, off the screen's loop, unless it is being asked:
// then it is asked again as soon as that answer is in. A look armed for
// later is put off: the answer arms the next idle one.
func (m *model) gitNow() tea.Cmd {
	if m.fr.gitAsking {
		m.fr.gitAgain = true
		return nil
	}
	m.fr.gitGen++
	m.fr.gitDue = time.Time{}
	m.fr.gitAsking, m.fr.gitWanted = true, false
	return gitTick(m.o.Root, m.a, 0)
}

// gitDue takes a look at git that is due: put off to the next idle look
// while the window has lost the focus (the next focus asks) and while a
// turn runs with no file changed (its end asks).
func (m *model) gitDue(msg gitDueMsg) tea.Cmd {
	if msg.gen != m.fr.gitGen {
		return nil
	}
	m.fr.gitDue = time.Time{}
	if m.away() || m.running && !m.fr.gitWanted {
		return m.gitLater(gitIdle)
	}
	return m.gitNow()
}

// gitAnswered takes git's answer, and arms the next idle look.
func (m *model) gitAnswered(g gitState) tea.Cmd {
	m.git = g
	m.fr.gitAsking = false
	if g.known {
		m.setChanges(g.changes)
	}
	if m.fr.gitAgain {
		m.fr.gitAgain = false
		return m.gitNow()
	}
	return m.gitLater(gitIdle)
}

// gitChanged notes that a tool may have changed files: the sidebar's
// changed files and git state are looked at shortly, once for a run of
// changes.
func (m *model) gitChanged() tea.Cmd {
	if !m.full && !m.o.Desktop {
		return nil
	}
	m.fr.gitWanted = true
	return m.gitLater(gitAfterTool)
}

// readOnlyTools are the tools that never change the project's files: a
// call of one of them is no reason to look at git again.
var readOnlyTools = map[string]bool{"read_file": true, "glob": true, "grep_search": true, "repo_map": true, "session_search": true, "web_search": true, "web_fetch": true,
	"lsp": true, "ask_user": true, "approve_plan": true, "todo_write": true, "memory": true, "save_memory": true, "screenshot": true, "jobs": true, "browser": true}

// hwLater arms a sample of the machine in after, unless one is on its way.
func (m *model) hwLater(after time.Duration) tea.Cmd {
	if m.fr.hwArmed {
		return nil
	}
	m.fr.hwArmed = true
	return hwTick(after, m.gpuShown())
}

// hwSampled takes a sample of the machine, and arms the next one unless
// the window has lost the focus (the next focus arms it). Remote control's
// page shows the machine wherever the user is, so while it is on the
// machine is sampled whatever the window's focus.
func (m *model) hwSampled(h hwInfo) tea.Cmd {
	m.hw = h
	m.fr.hwArmed = false
	if m.away() && !m.rcLinked() {
		return nil
	}
	return m.hwLater(hwEvery)
}

// gpuShown reports whether the GPU's figures are shown anywhere: in the
// header, drawn when the window leaves it the rows, or on remote control's
// page. nvidia-smi is asked only then.
func (m *model) gpuShown() bool {
	return m.full && max(m.height, fullMinH)-m.fv.footRows >= 6 || m.rcOn()
}

// away reports whether the user is known to be looking elsewhere: the
// terminal reports its focus, and has lost it.
func (m *model) away() bool { return m.focusKnown && !m.focused }

// focusBack takes the focus coming back to the window: the sidebar and
// the header are refreshed at once, and sampled again from now on.
func (m *model) focusBack() tea.Cmd {
	if !m.full && !m.o.Desktop {
		return nil
	}
	return tea.Batch(m.gitNow(), m.hwLater(0))
}

// runs is the session's subagent runs, oldest first, their words ready to
// draw (drawable).
func (m *model) runs() []agent.Run {
	var rs []agent.Run
	if m.fr.runs != nil {
		rs = m.fr.runs()
	} else {
		rs = m.a.Runs()
	}
	out := make([]agent.Run, len(rs))
	for i, r := range rs {
		r.Task, r.Report, r.Activity, r.State = drawable(r.Task), drawable(r.Report), drawableLine(r.Activity), drawableLine(r.State)
		r.Last = drawableStep(r.Last)
		if r.Steps != nil {
			steps := make([]agent.Step, len(r.Steps))
			for j, st := range r.Steps {
				steps[j] = drawableStep(st)
			}
			r.Steps = steps
		}
		out[i] = r
	}
	return out
}

// drawableStep is a subagent's step ready to draw.
func drawableStep(st agent.Step) agent.Step {
	st.Summary, st.Display = drawable(st.Summary), drawable(st.Display)
	return st
}

// background is the jobs and agents running beside the conversation, their
// words ready to draw (drawable).
func (m *model) background() []tools.BackgroundItem {
	var items []tools.BackgroundItem
	if m.fr.bgItems != nil {
		items = m.fr.bgItems()
	} else {
		items = m.a.Background()
	}
	out := make([]tools.BackgroundItem, len(items))
	for i, it := range items {
		it.Label, it.Activity, it.ActivityShown, it.State = drawableLine(it.Label), drawableLine(it.Activity), drawableLine(it.ActivityShown), drawableLine(it.State)
		it.Command, it.Report = drawable(it.Command), drawable(it.Report)
		it.Recent, it.Tail = drawableLines(it.Recent), drawableLines(it.Tail)
		out[i] = it
	}
	return out
}

// drawableLines is each of lines ready to draw on a line of its own.
func drawableLines(lines []string) []string {
	if lines == nil {
		return nil
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = drawableLine(l)
	}
	return out
}

// workflowTokens is what the session has used since the workflow started.
func (m *model) workflowTokens() int64 {
	if m.fr.wfTokens != nil {
		return m.fr.wfTokens()
	}
	return m.a.WorkflowTokens()
}

// sessionTokens is what the whole session has used, subagents included, so
// it is never less than what the workflow used.
func (m *model) sessionTokens() int64 {
	if m.fr.sessTokens != nil {
		return m.fr.sessTokens()
	}
	return m.a.SessionTokens()
}

// statusBranch is the git branch for the status bar: what gitTick last
// read, else (in the Classic layout, where it does not run, or before its
// first answer) read here at most every five seconds.
func (m *model) statusBranch() string {
	if m.git.read {
		return m.git.branch
	}
	if m.fr.branchAt.IsZero() || time.Since(m.fr.branchAt) > 5*time.Second {
		m.fr.branch, m.fr.branchAt = gitBranch(m.o.Root), time.Now()
	}
	return m.fr.branch
}

// sideW is the sidebar's width, its border included; 0 when there is none.
func (m *model) sideW() int {
	if !m.full || m.width < 118 {
		return 0
	}
	return min(max(m.width*27/100, 36), 48)
}

// gitState is what git says about the project, sampled every few seconds.
type gitState struct {
	branch  string
	dirty   int               // files not committed, -1 when unknown
	changes []snapshot.Change // the files this conversation changed, by anyone
	known   bool              // changes is known (snapshots are on)
	read    bool              // gitTick has answered at least once
}

type gitMsg gitState

// gitTick asks git about the project, and the snapshots what this
// conversation changed, off the screen's loop.
func gitTick(root string, a *agent.Agent, after time.Duration) tea.Cmd {
	return tea.Tick(after, func(time.Time) tea.Msg {
		g := gitState{branch: gitBranch(root), dirty: -1, read: true}
		if a != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			g.changes = a.SessionChanges(ctx)
			g.known = g.changes != nil
			cancel()
		}
		if g.branch == "" {
			return gitMsg(g)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		// Untracked files count whatever status.showUntrackedFiles says.
		cmd := exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain", "--untracked-files=normal")
		cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0") // never take the index lock from the user
		hideWindow(cmd)
		if out, err := cmd.Output(); err == nil {
			g.dirty = 0
			for _, l := range strings.Split(string(out), "\n") {
				if strings.TrimSpace(l) != "" {
					g.dirty++
				}
			}
		}
		return gitMsg(g)
	})
}

// setChanges takes the conversation's changed files as the snapshots see
// them: every change, whoever made it (a subagent's included).
func (m *model) setChanges(ch []snapshot.Change) {
	m.sessChanges, m.sessOrder = map[string]*snapshot.Change{}, nil
	for _, c := range ch {
		cc := c
		m.sessChanges[c.Path] = &cc
		m.sessOrder = append(m.sessOrder, c.Path)
	}
	m.sideAt = time.Time{}
}

// addChanges keeps a turn's changed files for the session's list, where
// there are no snapshots to ask.
func (m *model) addChanges(ch []snapshot.Change) {
	if m.sessChanges == nil {
		m.sessChanges = map[string]*snapshot.Change{}
	}
	for _, c := range ch {
		if p, ok := m.sessChanges[c.Path]; ok {
			p.Added += c.Added
			p.Removed += c.Removed
			p.Binary = p.Binary || c.Binary
		} else {
			cc := c
			m.sessChanges[c.Path] = &cc
			m.sessOrder = append(m.sessOrder, c.Path)
		}
	}
}

// cachedSidebar is the sidebar rows tall, drawn at most every 150 ms.
func (m *model) cachedSidebar(sw, rows int) []string {
	key := sw*10000 + rows
	if m.sideKey != key || time.Since(m.sideAt) > 150*time.Millisecond {
		m.sideRows, m.sideAt, m.sideKey = m.viewSidebar(sw, rows), time.Now(), key
	}
	return m.sideRows
}

// viewSidebar is the sidebar: rows lines, each sw-1 wide; the column on its
// left is the rule between it and the conversation, which carries the
// conversation's scrollbar (see viewMiddle).
func (m *model) viewSidebar(sw, rows int) []string {
	inner := sw - 2 // a space either side; the rule is drawn by viewMiddle
	var body []string
	// A section goes in only when its title and its first row fit: a short
	// window never ends on a bare title.
	add := func(sec []string) bool {
		if len(sec) == 0 {
			return false
		}
		gap := 0
		if len(body) > 0 {
			gap = 1
		}
		if len(body)+gap+min(len(sec), 2) > rows {
			return false
		}
		if gap > 0 {
			body = append(body, "")
		}
		body = append(body, sec...)
		return true
	}
	todos, wf := m.a.State().Snapshot()
	todos = drawableTodos(todos)
	working := wf != nil && wf.Phase != "done"
	if g := m.goalShown(); g != nil {
		add(m.sideGoal(g, inner))
	}
	if l := m.clShown(); l != nil {
		add(m.sideChecklist(l, inner))
	}
	if working || m.doneKept(wf) {
		add(m.sideWorkflow(wf, inner))
	}
	add(m.sideTasks(todos, inner))
	add(m.sideRunning(working, inner))
	// The session's first row is the context: the status bar leaves its
	// gauge out unless the work in progress leaves the session no room.
	m.sideNoCtx = !add(m.sideSession(inner)) && m.stats.CtxMax > 0
	add(m.sideChanges(inner))
	add(m.sideGit(inner))
	if len(body)+4 <= rows {
		add(sideTip(inner))
	}
	out := make([]string, rows)
	for i := range out {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		if strings.IndexByte(line, '\n') >= 0 { // a row is one row
			line = strings.ReplaceAll(line, "\n", " ")
		}
		if lw := cells(line); lw > inner {
			line = cutTo(line, inner, "…")
		} else {
			line += strings.Repeat(" ", inner-lw)
		}
		out[i] = " " + line + " "
	}
	return out
}

// sideTitle is a section's title with its figure on the right.
func sideTitle(title, right string, inner int) string {
	return spread(sAccent.Bold(true).Render(title), sDim.Render(right), inner)
}

// doneKept reports a finished workflow whose panel stays in the sidebar:
// until the user sends the next message.
func (m *model) doneKept(wf *tools.Workflow) bool {
	if wf == nil || wf.Phase != "done" {
		return false
	}
	end, ok := wf.PhaseEnd["done"]
	return ok && end.After(m.sentAt)
}

func (m *model) sideWorkflow(wf *tools.Workflow, inner int) []string {
	right := span(wfElapsed(wf))
	if t := m.workflowTokens(); t > 0 {
		right += " · " + kTokens(int(t))
	}
	lines := []string{sideTitle("WORKFLOW", right, inner)}
	goal := wrapHang(sWhite.Bold(true).Render(plainText(wf.Goal)), inner, 0)
	if len(goal) > 2 {
		goal = append(goal[:1], cutTo(goal[1], inner-1, "…"))
	}
	lines = append(lines, goal...)
	cur, _, stopped := wfPos(wf)
	ended := wf.Phase == "done"
	for i, p := range wfSteps {
		var mark, name, took string
		start, ran := wf.PhaseStart[p]
		end, closed := wf.PhaseEnd[p]
		switch {
		case i < cur && skipped(wf, p):
			mark, name = sFaint.Render("–"), sFaint.Render(phaseName[p])
		case i < cur:
			mark, name = sOK.Render(glyphOK), sWhite.Render(phaseName[p])
			if closed && ran && end.Sub(start) >= time.Second {
				took = sDim.Render(span(end.Sub(start)))
			}
		case i == cur && stopped:
			mark, name = sWarn.Render("■"), sWhite.Render(phaseName[p])
			if closed && ran && end.Sub(start) >= time.Second {
				took = sDim.Render(span(end.Sub(start)))
			}
		case i == cur && !ended:
			mark, name = sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), sLight.Bold(true).Render(phaseName[p])
			if ran {
				took = sLight.Render(span(time.Since(start)))
			}
		default:
			mark, name = sFaint.Render("○"), sFaint.Render(phaseName[p])
		}
		lines = append(lines, spread(mark+" "+name, took, inner))
		if i == cur && !ended {
			lines = append(lines, m.stepNowLines(wf, p, inner)...)
		}
	}
	switch {
	case stopped && wf.Stopped == tools.FinalChecksFailed:
		lines = append(lines, sWarn.Render("■ Stopped in "+phaseName[wf.StoppedIn])+sDim.Render(" · checks failed"))
	case stopped:
		lines = append(lines, sWarn.Render("■ Stopped in "+phaseName[wf.StoppedIn]))
	case ended:
		lines = append(lines, sOK.Render(glyphOK)+" "+sWhite.Render("Done")+sDim.Render(" · "+span(wfElapsed(wf))))
	}
	return lines
}

func (m *model) sideTasks(todos []tools.Todo, inner int) []string {
	if len(todos) == 0 {
		return nil
	}
	done := 0
	for _, t := range todos {
		if t.Status == "completed" {
			done++
		}
	}
	lines := []string{sideTitle("TASKS", fmt.Sprintf("%d of %d", done, len(todos)), inner), progress(done, len(todos), inner)}
	for i, t := range todos {
		if i == 12 {
			lines = append(lines, sFaint.Render(fmt.Sprintf("… %d more", len(todos)-i)))
			break
		}
		switch t.Status {
		case "completed":
			lines = append(lines, sOK.Render(glyphOK)+" "+sDim.Render(truncate(t.Content, inner-2)))
		case "in_progress":
			lines = append(lines, sAccent.Bold(true).Render("◐")+" "+sWhite.Bold(true).Render(truncate(t.Content, inner-2)))
		default:
			lines = append(lines, sFaint.Render("○")+" "+sDim.Render(truncate(t.Content, inner-2)))
		}
	}
	return lines
}

func (m *model) sideRunning(inWorkflow bool, inner int) []string {
	var rows []string
	jobs, agents := 0, 0
	for _, it := range m.background() {
		recent := !it.Running && !it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second
		if !it.Running && !recent || it.Inline || inWorkflow && it.Running && it.Kind != tools.KindShell {
			continue
		}
		mark, what, now := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), it.Label, it.ScreenActivity()
		if it.Kind == tools.KindShell {
			mark, what, now = sWarn.Render("↻"), headLine(it.Command), "running"
			if len(it.Tail) > 0 {
				now = it.Tail[len(it.Tail)-1]
			}
			if it.Running {
				jobs++
			}
		} else if it.Running {
			agents++
		}
		if now == "" {
			now = toolCount(it.Tools)
		}
		if !it.Running {
			mark, now = sOK.Render(glyphOK), it.State
			if it.State == "failed" || strings.HasPrefix(it.State, "exited") && it.Exit != 0 {
				mark = sBad.Render(glyphFail)
			}
		}
		rows = append(rows, spread(mark+" "+sWhite.Render(it.Name())+" "+sDim.Render(truncate(what, inner-16)), sFaint.Render(span(it.Age())), inner))
		rows = append(rows, "  "+sDim.Render(truncate(untab(ansi.Strip(tools.TerminalText(now))), inner-2)))
		if addr := m.jobAddr(it); addr != "" {
			// The address a server said it answers at, to open with a click.
			rows = append(rows, "  "+hyperlink(addr, restyle(truncate(addr, inner-4), sLinkTxt))+sDim.Render(" ↗"))
		}
	}
	benches := 0
	if s, ok := m.benchShown(); ok {
		if s.Running() {
			benches++
		}
		rows = append(rows, spread(benchMark(s, m.frame)+" "+sWhite.Render("bench")+sDim.Render(" · "+truncate(s.Test.Name, inner-18)), sFaint.Render(span(benchAge(s))), inner))
		rows = append(rows, "  "+sDim.Render(truncate(benchNowLine(s), inner-2)))
	}
	if len(rows) == 0 {
		return nil
	}
	var sum []string
	if benches > 0 {
		sum = append(sum, "bench")
	}
	if agents > 0 {
		sum = append(sum, plural1(agents, "agent", "agents"))
	}
	if jobs > 0 {
		sum = append(sum, plural1(jobs, "job", "jobs"))
	}
	return append([]string{sideTitle("RUNNING", strings.Join(sum, " · "), inner)}, rows...)
}

func (m *model) sideSession(inner int) []string {
	st := m.stats
	used := m.ctxUsed()
	lines := []string{sideTitle("SESSION", span(time.Since(m.sessStart)), inner)}
	label := func(s string) string { return sDim.Render(fmt.Sprintf("%-9s", s)) }
	if st.CtxMax > 0 {
		// What is used, the meter with the compaction point on it, and the
		// room left until compaction.
		// A blank row either side of the meter and after the room left, so
		// the blocks, which fill their rows, never touch the text.
		lines = append(lines, spread(sDim.Render("Context"), sWhite.Render(kTokens(used))+sDim.Render(" / "+kTokens(st.CtxMax)), inner))
		lines = append(lines, "", ctxMeter(used, st.CtxMax, st.CompactAt, inner), "")
		lines = append(lines, ctxLeftText(used, st.CtxMax, st.CompactAt), "")
	}
	if h := m.a.Host(); h != nil {
		lines = append(lines, label("Host")+sWarn.Render(h.Label()))
	}
	turns := len(m.a.Turns())
	lines = append(lines, label("Turns")+sWhite.Render(fmt.Sprint(turns))+sDim.Render(" · "+kTokens(int(m.sessionTokens()))+" tokens"))
	// Speed: writing and reading, and how much the server's cache gave,
	// on a row of its own when the three do not fit on one.
	var speed []string
	if st.LastTPS > 0 {
		speed = append(speed, fmt.Sprintf("%.0f tok/s", st.LastTPS))
	}
	if st.PrefillTPS > 0 {
		speed = append(speed, "read "+kTokens(int(st.PrefillTPS))+"/s")
	}
	cache := ""
	if st.CachePct > 0 {
		cache = fmt.Sprintf("cache %d%%", st.CachePct)
	}
	if cache != "" && (len(speed) == 0 || 9+cellWidth(strings.Join(append(speed, cache), " · ")) <= inner) {
		speed, cache = append(speed, cache), ""
	}
	if len(speed) > 0 {
		lines = append(lines, label("Speed")+sWhite.Render(strings.Join(speed, " · ")))
	}
	if cache != "" {
		lines = append(lines, label("Cache")+sWhite.Render(strings.TrimPrefix(cache, "cache ")+" of the last prompt"))
	}
	rows := func(name, line string) {
		lw := max(9, len(name)+1) // a label as long as Subagents keeps a space after it
		for i, row := range sidePlanRows(line, inner-lw) {
			if i == 0 {
				lines = append(lines, sDim.Render(fmt.Sprintf("%-*s", lw, name))+sWhite.Render(row))
			} else {
				lines = append(lines, strings.Repeat(" ", lw)+sWhite.Render(row))
			}
		}
	}
	rows("Server", m.a.PlanLine())
	if m.a.HasModel() {
		// How many subagents run at once and where: the Kyro console's
		// number, else the main model's server or another.
		rows("Subagents", m.subagentsLine(true))
	}
	if loaded := m.loaded(); len(loaded) > 0 {
		lines = append(lines, label("Loaded")+sWhite.Render(strings.Join(loaded, " · ")))
	}
	return lines
}

// sidePlanRows is the server's plan line (Agent.PlanLine) on rows of at
// most w cells: its parts, split at " · ", go on one row while they fit,
// so a part is cut only when it is longer than a row on its own.
func sidePlanRows(line string, w int) []string {
	if line == "" || w <= 0 {
		return nil
	}
	var rows []string
	for _, part := range strings.Split(line, " · ") {
		if n := len(rows); n > 0 && cellWidth(rows[n-1])+3+cellWidth(part) <= w {
			rows[n-1] += " · " + part
			continue
		}
		rows = append(rows, part)
	}
	return rows
}

// loaded is what the session has loaded, only what there is: "MCP 1",
// "skills 3", "memory 2", the notes file and the language servers.
func (m *model) loaded() []string {
	var out []string
	if n := m.mcpCount(); n > 0 {
		out = append(out, fmt.Sprintf("MCP %d", n))
	}
	if n := m.skillCount(); n > 0 {
		out = append(out, fmt.Sprintf("skills %d", n))
	}
	if n := m.o.MemoryCount; n > 0 {
		out = append(out, fmt.Sprintf("memory %d", n))
	}
	if m.o.NotesName != "" {
		out = append(out, m.o.NotesName)
	}
	return append(out, m.a.LanguageServers()...)
}

func (m *model) sideChanges(inner int) []string {
	if len(m.sessOrder) == 0 {
		return nil
	}
	paths := m.sessOrder // in the order they first changed
	lines := []string{sideTitle("CHANGED", plural1(len(paths), "file", "files"), inner)}
	for i, p := range paths {
		if i == 8 {
			lines = append(lines, sFaint.Render(fmt.Sprintf("… %d more", len(paths)-i)))
			break
		}
		c := m.sessChanges[p]
		var parts []string
		if c.Added > 0 {
			parts = append(parts, sOK.Render(fmt.Sprintf("+%d", c.Added)))
		}
		if c.Removed > 0 {
			parts = append(parts, sBad.Render(fmt.Sprintf("−%d", c.Removed)))
		}
		counts := strings.Join(parts, " ")
		if c.Binary {
			counts = sDim.Render("binary")
		}
		room := inner - cellWidth(counts) - 2
		shown := drawableLine(p)
		if cells(shown) > room {
			shown = "…" + lastCells(shown, room-1)
		}
		lines = append(lines, spread(fileLink(m.o.Root, p, sWhite.Render(shown)), counts, inner))
	}
	return lines
}

func (m *model) sideGit(inner int) []string {
	if m.git.branch == "" {
		return nil
	}
	state := sDim.Render("reading…")
	switch {
	case m.git.dirty == 0:
		state = sOK.Render("clean")
	case m.git.dirty > 0:
		state = sWarn.Render(plural1(m.git.dirty, "file", "files") + " not committed")
	}
	return []string{sideTitle("GIT", "", inner), sAccent.Render("⎇ ") + sWhite.Render(truncate(m.git.branch, inner-4)), state}
}

var sideTips = []string{
	"/plan writes a plan you approve before anything changes",
	"@file#20-45 attaches just those lines",
	"!! runs a command for you alone: Kyro does not see it",
	"/btw asks a side question without touching the work",
	"ctrl+r searches every message you sent here",
	"/fork tries another direction from this point",
	"esc esc goes back to before an earlier message",
	"/name names this session, so /resume finds it",
	"shift+tab moves between Ask, Auto and Bypass",
	"/compact makes room in the context, keeping a summary",
	"/instructions adds a line Kyro follows in every project",
	"tab opens the work: every agent and job, step by step",
}

// sideTip is one tip, a new one every 20 seconds.
func sideTip(inner int) []string {
	t := sideTips[int(time.Now().Unix()/20)%len(sideTips)]
	return append([]string{sideTitle("TIP", "", inner)}, wrapHang(sDim.Render(t), inner, 0)...)
}
