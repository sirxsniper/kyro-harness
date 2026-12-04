package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// withBG lays a background colour under a whole line, keeping the colours of
// the words on it (an inner style's reset would otherwise end the background
// part way along), and pads it to width.
func withBG(line string, bg lipgloss.TerminalColor, width int) string {
	probe := lipgloss.NewStyle().Background(bg).Render("\x00")
	i := strings.Index(probe, "\x00")
	if i <= 0 { // no colours on this terminal
		return line
	}
	on := probe[:i]
	pad := max(width-cellWidth(line), 0)
	return on + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+on) + strings.Repeat(" ", pad) + "\x1b[0m"
}

// panel draws a pinned box: a rounded border around the lines, from the
// frame's left edge (column 1) to its right edge (width-2). The lines are
// width-6 wide.
func panel(lines []string, width int) string {
	return boxLook{border: cLine, width: max(width-4, 20), padX: 1, margin: 1, from: 1}.draw(strings.Join(lines, "\n"))
}

// span formats a duration the way every time on the screen is written.
func span(d time.Duration) string { return tools.Took(d) }

// progress draws a thin bar, done parts in green.
func progress(done, total, cells int) string {
	if total <= 0 {
		return ""
	}
	f := done * cells / total
	return sOK.Render(strings.Repeat("━", f)) + sTrack.Render(strings.Repeat("━", cells-f))
}

// flowPanel is the pinned task list or workflow, above the input.
func (m *model) flowPanel() string {
	todos, wf := m.a.State().Snapshot()
	todos = drawableTodos(todos)
	var parts []string
	if wf != nil && wf.Phase != "done" {
		parts = append(parts, m.workflowPanel(wf))
	} else if p := m.tasksPanel(todos); p != "" {
		parts = append(parts, p)
	}
	if p := m.runningPanel(wf != nil && wf.Phase != "done"); p != "" {
		parts = append(parts, p)
	}
	return strings.Join(parts, "\n")
}

// runningPanel lists the background jobs and agents that are running (and
// those that ended in the last few seconds), pinned above the input.
func (m *model) runningPanel(inWorkflow bool) string {
	inner := max(m.width-6, 30)
	var rows []string
	jobs, agents := 0, 0
	for _, it := range m.background() {
		recent := !it.Running && !it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second
		if !it.Running && !recent || it.Inline {
			continue // an agent the main agent waits for shows in the conversation
		}
		var mark, what, now string
		if it.Kind == tools.KindShell {
			if it.Running {
				jobs++
			}
			mark, what = sWarn.Render("↻"), headLine(it.Command)
			now = "running"
			if len(it.Tail) > 0 {
				now = it.Tail[len(it.Tail)-1]
			}
		} else {
			if inWorkflow && it.Running {
				continue // the workflow panel shows its agents
			}
			if it.Running {
				agents++
			}
			mark, what = sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), it.Label
			now = it.ScreenActivity()
			if now == "" {
				now = toolCount(it.Tools)
			}
		}
		if !it.Running {
			mark, now = sOK.Render(glyphOK), it.State
			switch {
			case strings.HasPrefix(it.State, "exited") && it.Exit != 0 || it.State == "failed":
				mark = sBad.Render(glyphFail)
			case it.State == "stopped":
				mark = sWarn.Render("■")
			}
		}
		nowShown := sDim.Render(truncate(untab(ansi.Strip(tools.TerminalText(now))), inner/3))
		if addr := m.jobAddr(it); addr != "" {
			// A server's address says more than its last line, and opens
			// with a click.
			nowShown = hyperlink(addr, restyle(truncate(addr, inner/3), sLinkTxt))
		}
		left := mark + " " + sWhite.Render(fmt.Sprintf("%-8s", it.Name())) + " " + sWhite.Render(truncate(what, inner/3)) + "  " + nowShown
		rows = append(rows, spread(left, sDim.Render(span(it.Age())), inner))
	}
	benches := 0
	if s, ok := m.benchShown(); ok {
		if s.Running() {
			benches++
		}
		left := benchMark(s, m.frame) + " " + sWhite.Render(fmt.Sprintf("%-8s", "bench")) + " " + sWhite.Render(truncate(s.Test.Name, inner/3)) + "  " + sDim.Render(truncate(benchNowLine(s), inner/3))
		rows = append(rows, spread(left, sDim.Render(span(benchAge(s))), inner))
	}
	if len(rows) == 0 {
		return ""
	}
	var sum []string
	if benches > 0 {
		sum = append(sum, "bench")
	}
	if jobs > 0 {
		sum = append(sum, plural1(jobs, "job", "jobs"))
	}
	if agents > 0 {
		sum = append(sum, plural1(agents, "agent", "agents"))
	}
	title := sAccent.Bold(true).Render("RUNNING")
	if jobs+agents+benches == 0 {
		title = sDim.Bold(true).Render("JUST ENDED") // shown a few seconds, then gone
	}
	head := spread(title+"  "+sDim.Render(strings.Join(sum, " · ")), sFaint.Render("tab: the work"), inner)
	return panel(append([]string{head}, rows...), m.width)
}

func (m *model) tasksPanel(todos []tools.Todo) string {
	open := false
	for _, t := range todos {
		if t.Status != "completed" {
			open = true
		}
	}
	if !open {
		return ""
	}
	return panel(m.tasksPanelLines(todos, max(m.width-6, 30)), m.width)
}

// tasksPanelLines is the task list: a head with progress, then one row a step.
func (m *model) tasksPanelLines(todos []tools.Todo, inner int) []string {
	done := 0
	var first time.Time
	for _, t := range todos {
		if t.Status == "completed" {
			done++
		}
		if !t.Started.IsZero() && (first.IsZero() || t.Started.Before(first)) {
			first = t.Started
		}
	}
	head := sAccent.Bold(true).Render("TASKS") + "  " + progress(done, len(todos), 26) + "  " + sWhite.Render(fmt.Sprint(done)) + sDim.Render(fmt.Sprintf(" of %d done", len(todos)))
	elapsed := ""
	if !first.IsZero() {
		elapsed = sDim.Render(span(time.Since(first)))
	}
	lines := []string{spread(head, elapsed, inner)}
	shown := 0
	for _, t := range todos {
		if shown == 8 {
			lines = append(lines, sFaint.Render(fmt.Sprintf("… %d more", len(todos)-shown)))
			break
		}
		shown++
		switch t.Status {
		case "completed":
			right := ""
			if !t.Started.IsZero() && !t.Ended.IsZero() {
				right = sFaint.Render(span(t.Ended.Sub(t.Started)))
			}
			lines = append(lines, spread(sOK.Render(glyphOK)+"  "+sDim.Render(truncate(t.Content, inner-12)), right, inner))
		case "in_progress":
			right := ""
			if at := m.activeTool; at != nil && at.Sub == "" {
				right = truncate(at.Summary, inner/3)
			}
			if !t.Started.IsZero() {
				if right != "" {
					right += " · "
				}
				right += span(time.Since(t.Started))
			}
			row := spread(sAccent.Bold(true).Render("◐")+"  "+sWhite.Bold(true).Render(truncate(t.Content, inner-cellWidth(right)-6)), sLight.Render(right), inner)
			lines = append(lines, withBG(row, cInfoBG, inner))
		default:
			lines = append(lines, sFaint.Render("○")+"  "+sDim.Render(truncate(t.Content, inner-4)))
		}
	}
	return lines
}

var phaseName = map[string]string{"build": "Build", "review": "Review", "critique": "Critique", "fix": "Fix", "final_checks": "Final checks", "done": "Done"}

// wfSteps are the steps a workflow shows: its phases but done, which is
// where it ends.
var wfSteps = func() []string {
	var out []string
	for _, p := range tools.Phases {
		if p != "done" {
			out = append(out, p)
		}
	}
	return out
}()

// plainText is a line of the model's Markdown without its code marks, for a
// title drawn in one style.
func plainText(s string) string {
	return strings.Join(strings.Fields(drawable(strings.ReplaceAll(s, "`", ""))), " ")
}

// skipped reports a phase the workflow passed without running: fix, when the
// review and the critique found nothing.
func skipped(wf *tools.Workflow, p string) bool {
	_, ran := wf.PhaseStart[p]
	return !ran && p != wf.Phase
}

// phaseChips draws the phases in order: done, current, still to come. It
// folds to marks only when the full names do not fit.
func phaseChips(wf *tools.Workflow, width int) string {
	cur, _, _ := wfPos(wf)
	var parts []string
	for i, p := range wfSteps {
		name := phaseName[p]
		switch {
		case i < cur && skipped(wf, p):
			parts = append(parts, sFaint.Render("– "+name))
		case i < cur:
			parts = append(parts, sOK.Render(glyphOK+" "+name))
		case i == cur:
			parts = append(parts, chip("● "+name, cLight, cInfoBG))
		default:
			parts = append(parts, sFaint.Render("○ "+name))
		}
	}
	full := strings.Join(parts, sFaint.Render(" ─ "))
	if cellWidth(full) <= width {
		return full
	}
	var marks strings.Builder
	for i, p := range wfSteps {
		switch {
		case i < cur && skipped(wf, p):
			marks.WriteString(sFaint.Render("–"))
		case i < cur:
			marks.WriteString(sOK.Render("✓"))
		case i == cur:
			marks.WriteString(sAccent.Bold(true).Render("●"))
		default:
			marks.WriteString(sFaint.Render("○"))
		}
	}
	return marks.String() + "  " + sLight.Bold(true).Render(phaseName[wf.Phase]) + sDim.Render(fmt.Sprintf(" · %d of %d", cur+1, len(wfSteps)))
}

func (m *model) workflowPanel(wf *tools.Workflow) string {
	inner := max(m.width-6, 30)
	stats := sDim.Render(span(wfElapsed(wf)))
	if t := m.workflowTokens(); t > 0 {
		stats += sDim.Render(" · ") + sWhite.Render(kTokens(int(t))) + sDim.Render(" tokens")
	}
	hint := sFaint.Render("tab: the work")
	title := sWhite.Bold(true).Render(truncate(plainText(wf.Goal), max(inner-cellWidth(stats)-cellWidth(hint)-6, 20))) + "   " + stats
	lines := []string{spread(title, hint, inner)}
	if m.height > 0 && m.height < 26 { // a short window: the steps on one line
		return panel(append(lines, phaseChips(wf, inner)), m.width)
	}
	cur, _, _ := wfPos(wf)
	for i, p := range wfSteps {
		var mark, name, detail, took string
		start, ran := wf.PhaseStart[p]
		switch {
		case i < cur && skipped(wf, p):
			mark, name, detail = sFaint.Render("–"), sFaint.Render(phaseName[p]), sFaint.Render("nothing to fix")
		case i < cur:
			mark, name = sOK.Render(glyphOK), sWhite.Render(phaseName[p])
			detail = sDim.Render(truncate(stepResult(wf, p), inner/2))
			if end, ok := wf.PhaseEnd[p]; ok && ran && end.Sub(start) >= time.Second {
				took = sDim.Render(span(end.Sub(start)))
			}
		case i == cur:
			mark, name = sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]), sLight.Bold(true).Render(phaseName[p])
			detail = m.stepNow(wf, p, inner/2+inner/6)
			if ran {
				took = sLight.Render(span(time.Since(start)))
			}
		default:
			mark, name = sFaint.Render("○"), sFaint.Render(phaseName[p])
		}
		row := mark + " " + name + strings.Repeat(" ", max(14-cellWidth(name), 1)) + detail
		lines = append(lines, spread(row, took, inner))
	}
	return panel(lines, m.width)
}

// agentAtWork reports whether a background agent is still working.
func (m *model) agentAtWork() bool {
	for _, it := range m.background() {
		if it.Running && it.Kind == tools.KindAgent && !it.Inline {
			return true
		}
	}
	return false
}

// stepResult is a finished step's result in a few words: the first line of
// what the step reported.
func stepResult(wf *tools.Workflow, p string) string {
	return strings.TrimLeft(plainText(headLine(wf.Results[p])), "#*- ")
}

// stepRuns are the agents at work in a workflow's step p.
func (m *model) stepRuns(wf *tools.Workflow, p string) []agent.Run {
	var running []agent.Run
	for _, r := range m.runs() {
		if r.Phase == p && r.State == "running" && !r.Started.Before(wf.PhaseStart[p]) {
			running = append(running, r)
		}
	}
	return running
}

// stepRound is "round 2 of 3 · " in a fix or final checks step after the
// first round.
func stepRound(wf *tools.Workflow, p string) string {
	if wf.Round > 1 && (p == "fix" || p == "final_checks") {
		return fmt.Sprintf("round %d of 3 · ", wf.Round)
	}
	return ""
}

// runDoing is what a run is on: its step, else the last step it took, else
// its thinking.
func runDoing(r agent.Run) string {
	switch {
	case r.Activity != "":
		return r.Activity
	case r.StepCount > 0: // between steps: the last one it took
		return strings.TrimSpace(label(r.Last.Tool) + " " + r.Last.Summary)
	}
	return "thinking"
}

// stepNowLines is what the current step is doing, for the sidebar, inner
// wide: its agent on one row (its role, tokens and time) and what it is on
// under it, each cut once at most; else the main agent's work on one row.
func (m *model) stepNowLines(wf *tools.Workflow, p string, inner int) []string {
	running := m.stepRuns(wf, p)
	if len(running) == 0 {
		now := m.stepNow(wf, p, inner-2)
		if strings.TrimSpace(ansi.Strip(now)) == "" {
			return nil
		}
		return []string{"  " + now}
	}
	r := running[len(running)-1]
	who := r.Role
	if len(running) > 1 {
		who = fmt.Sprintf("%d agents · %s", len(running), r.Role)
	}
	head := []string{sLight.Render(who)}
	if r.Tokens > 0 {
		head = append(head, sDim.Render(kTokens(int(r.Tokens))+" tokens"))
	}
	head = append(head, sDim.Render(span(time.Since(r.Started))))
	doing := sDim.Render(truncate(stepRound(wf, p)+untab(runDoing(r)), inner-2))
	if m.perm != nil && m.perm.req.Sub == r.Role {
		doing = sWarn.Render("waiting for your permission")
	}
	return []string{"  " + joinFit(head, sDim.Render(" · "), inner-2), "  " + doing}
}

// stepNow says what the current step is doing: its agents (what each one
// is on, and its tokens), else the main agent's tool, its thinking or its
// writing.
func (m *model) stepNow(wf *tools.Workflow, p string, width int) string {
	running := m.stepRuns(wf, p)
	round := stepRound(wf, p)
	if len(running) > 0 {
		r := running[len(running)-1]
		what := runDoing(r)
		who := r.Role
		if len(running) > 1 {
			who = fmt.Sprintf("%d agents · %s", len(running), r.Role)
		}
		toks := ""
		if r.Tokens > 0 {
			toks = sDim.Render(" · " + kTokens(int(r.Tokens)) + " tokens")
		}
		return sDim.Render(round) + sLight.Render(who) + sDim.Render(" · "+truncate(untab(what), max(width-cellWidth(who)-12, 10))) + toks
	}
	switch {
	case m.ask != nil:
		return sDim.Render(round) + sWarn.Render("waiting for your answer")
	case m.perm != nil:
		return sDim.Render(round) + sWarn.Render("waiting for your permission")
	case m.activeTool != nil && m.running:
		t := m.activeTool
		return sDim.Render(round+label(t.Tool)+" ") + sLight.Render(truncate(t.Summary, max(width-14, 10)))
	case m.thinking:
		return sDim.Render(round + "thinking")
	case m.live.Len() > 0:
		return sDim.Render(round + "writing")
	case m.running:
		return sDim.Render(round + "working")
	}
	return sDim.Render(strings.TrimSuffix(round, " · "))
}
