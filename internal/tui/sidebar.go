package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The sidebar: on the right of the conversation in a wide full window. It
// holds the work in progress (the workflow and its steps, the task list,
// the agents and jobs running) and, under it or when there is none, the
// session: how full the context is, the turns, the files this session
// changed, the git branch with what is not committed yet, and a tip.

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
}

type gitMsg gitState

// gitTick asks git about the project, and the snapshots what this
// conversation changed, off the screen's loop.
func gitTick(root string, a *agent.Agent, after time.Duration) tea.Cmd {
	return tea.Tick(after, func(time.Time) tea.Msg {
		g := gitState{branch: gitBranch(root), dirty: -1}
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
		cmd := exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain")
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
	add := func(sec []string) {
		if len(sec) == 0 {
			return
		}
		if len(body) > 0 {
			body = append(body, "")
		}
		body = append(body, sec...)
	}
	todos, wf := m.a.State().Snapshot()
	working := wf != nil && wf.Phase != "done"
	if working {
		add(m.sideWorkflow(wf, inner))
	}
	add(m.sideTasks(todos, inner))
	add(m.sideRunning(working, inner))
	add(m.sideSession(inner))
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
		if lw := ansi.StringWidth(line); lw > inner {
			line = ansi.Truncate(line, inner, "…")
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

func (m *model) sideWorkflow(wf *tools.Workflow, inner int) []string {
	right := span(wfElapsed(wf))
	if t := m.a.WorkflowTokens(); t > 0 {
		right += " · " + kfmt(int(t))
	}
	lines := []string{sideTitle("WORKFLOW", right, inner)}
	goal := wrapHang(sWhite.Bold(true).Render(plainText(wf.Goal)), inner, 0)
	if len(goal) > 2 {
		goal = append(goal[:1], ansi.Truncate(goal[1], inner-1, "…"))
	}
	lines = append(lines, goal...)
	cur, _, _ := wfPos(wf)
	for i, p := range wfSteps {
		var mark, name, took string
		start, ran := wf.PhaseStart[p]
		switch {
		case i < cur && skipped(wf, p):
			mark, name = sFaint.Render("–"), sFaint.Render(phaseName[p])
		case i < cur:
			mark, name = sOK.Render(glyphOK), sWhite.Render(phaseName[p])
			if end, ok := wf.PhaseEnd[p]; ok && ran && end.Sub(start) >= time.Second {
				took = sDim.Render(span(end.Sub(start)))
			}
		case i == cur:
			mark, name = sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), sLight.Bold(true).Render(phaseName[p])
			if ran {
				took = sLight.Render(span(time.Since(start)))
			}
		default:
			mark, name = sFaint.Render("○"), sFaint.Render(phaseName[p])
		}
		lines = append(lines, spread(mark+" "+name, took, inner))
		if i == cur {
			if now := m.stepNow(wf, p, inner-2); strings.TrimSpace(ansi.Strip(now)) != "" {
				lines = append(lines, "  "+now)
			}
		}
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
	for _, it := range m.a.Background() {
		recent := !it.Running && !it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second
		if !it.Running && !recent || it.Inline || inWorkflow && it.Running && it.Kind != tools.KindShell {
			continue
		}
		mark, what, now := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), it.Label, it.Activity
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
	}
	if len(rows) == 0 {
		return nil
	}
	var sum []string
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
	lines := []string{sideTitle("SESSION", span(time.Since(m.sessStart)), inner)}
	label := func(s string) string { return sDim.Render(fmt.Sprintf("%-9s", s)) }
	if st.CtxMax > 0 {
		pct := 100 * float64(st.CtxUsed) / float64(st.CtxMax)
		figure := kTokens(st.CtxUsed) + " / " + kTokens(st.CtxMax)
		cells := max(inner-9-lipgloss.Width(figure)-2, 6)
		on := min(int(pct/100*float64(cells)+0.5), cells)
		if st.CtxUsed > 0 && on == 0 {
			on = 1
		}
		bar := loadColour(pct).Render(strings.Repeat("━", on)) + sTrack.Render(strings.Repeat("━", cells-on))
		lines = append(lines, label("Context")+bar+"  "+sWhite.Render(figure))
	}
	turns := len(m.a.Turns())
	lines = append(lines, label("Turns")+sWhite.Render(fmt.Sprint(turns))+sDim.Render(" · "+kTokens(int(m.a.Tokens()))+" tokens"))
	speed := ""
	if st.LastTPS > 0 {
		speed = fmt.Sprintf("%.0f tok/s", st.LastTPS)
	}
	if st.CachePct > 0 {
		if speed != "" {
			speed += " · "
		}
		speed += fmt.Sprintf("cache %d%%", st.CachePct)
	}
	if speed != "" {
		lines = append(lines, label("Speed")+sWhite.Render(speed))
	}
	return lines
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
		room := inner - lipgloss.Width(counts) - 2
		shown := p
		if r := []rune(p); len(r) > room {
			shown = "…" + string(r[len(r)-room+1:])
		}
		lines = append(lines, spread(sWhite.Render(shown), counts, inner))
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
