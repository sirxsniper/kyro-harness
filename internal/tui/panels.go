package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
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
	pad := max(width-lipgloss.Width(line), 0)
	return on + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+on) + strings.Repeat(" ", pad) + "\x1b[0m"
}

// panel draws a pinned box: a rounded border around the lines.
func panel(lines []string, width int) string {
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(0, 1).Width(max(width-2, 20))
	return box.Render(strings.Join(lines, "\n"))
}

// clock formats a duration as 0:41, 12:05 or 1:02:03.
func clock(d time.Duration) string {
	d = d.Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// span formats a duration as 41s, 3m 12s or 1h 4m.
func span(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}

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
	for _, it := range m.a.Background() {
		recent := !it.Running && !it.Ended.IsZero() && time.Since(it.Ended) < 8*time.Second
		if !it.Running && !recent || it.Inline {
			continue // an agent the main agent waits for shows in the conversation
		}
		var mark, what, now string
		if it.Kind == tools.KindShell {
			if it.Running {
				jobs++
			}
			mark, what = sWarn.Render("⚙"), headLine(it.Command)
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
			now = it.Activity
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
		left := mark + " " + sWhite.Render(fmt.Sprintf("%-8s", it.Name())) + " " + sWhite.Render(truncate(what, inner/3)) + "  " + sDim.Render(truncate(untab(now), inner/3))
		rows = append(rows, spread(left, sDim.Render(span(it.Age())), inner))
	}
	if len(rows) == 0 {
		return ""
	}
	var sum []string
	if jobs > 0 {
		sum = append(sum, plural1(jobs, "job", "jobs"))
	}
	if agents > 0 {
		sum = append(sum, plural1(agents, "agent", "agents"))
	}
	title := sAccent.Bold(true).Render("RUNNING")
	if jobs+agents == 0 {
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
				right = sFaint.Render(clock(t.Ended.Sub(t.Started)))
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
			row := spread(sAccent.Bold(true).Render("◐")+"  "+sWhite.Bold(true).Render(truncate(t.Content, inner-lipgloss.Width(right)-6)), sLight.Render(right), inner)
			lines = append(lines, withBG(row, cInfoBG, inner))
		default:
			lines = append(lines, sFaint.Render("○")+"  "+sDim.Render(truncate(t.Content, inner-4)))
		}
	}
	return lines
}

var phaseName = map[string]string{"plan": "Plan", "build": "Build", "verify": "Verify", "review": "Review", "critique": "Critique", "fix": "Fix", "test": "Test", "done": "Done"}

// plainText is a line of the model's Markdown without its code marks, for a
// title drawn in one style.
func plainText(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), " ")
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
	cur := -1
	for i, p := range tools.Phases {
		if p == wf.Phase {
			cur = i
		}
	}
	var parts []string
	for i, p := range tools.Phases {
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
	if lipgloss.Width(full) <= width {
		return full
	}
	var marks strings.Builder
	for i, p := range tools.Phases {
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
	return marks.String() + "  " + sLight.Bold(true).Render(phaseName[wf.Phase]) + sDim.Render(fmt.Sprintf(" · %d of %d", cur+1, len(tools.Phases)))
}

func (m *model) workflowPanel(wf *tools.Workflow) string {
	inner := max(m.width-6, 30)
	stats := sWhite.Render("Workflow ") + sDim.Render(span(time.Since(wf.Started)))
	if t := m.a.WorkflowTokens(); t > 0 {
		stats += "   " + sWhite.Bold(true).Render(kfmt(int(t))) + sDim.Render(" tokens")
	}
	if wf.Round > 0 {
		stats += sDim.Render(fmt.Sprintf("   fix round %d of 3", wf.Round))
	}
	title := sAccent.Render("●") + " " + sWhite.Bold(true).Render(truncate(plainText(wf.Goal), max(inner-lipgloss.Width(stats)-24, 20))) + "   " + stats
	lines := []string{spread(title, sFaint.Render("tab: the work"), inner), phaseChips(wf, inner)}
	// the agents of this phase, with their tokens and time
	var rows []string
	for _, r := range m.a.Runs() {
		if r.Phase != wf.Phase || r.Started.Before(wf.Started) {
			continue
		}
		what := headLine(r.Task)
		if r.Activity != "" {
			what = r.Activity
		}
		name := sWhite.Render(r.Role)
		if r.State == "running" {
			name = sLight.Render(r.Role)
		}
		left := runMark(r, m.frame) + " " + name + sDim.Render(" · "+truncate(what, inner/2))
		rows = append(rows, spread(left, sWhite.Render(fmt.Sprintf("%7s  %7s", kfmt(int(r.Tokens)), runTime(r))), inner))
	}
	if len(rows) > 3 {
		rows = rows[len(rows)-3:]
	}
	if len(rows) > 0 {
		lines = append(lines, sFaint.Render(strings.Repeat("─", inner)))
		lines = append(lines, rows...)
	} else if at := m.activeTool; at != nil && m.running {
		who := "main"
		if at.Sub != "" {
			who = at.Sub
		}
		d := ""
		if !m.toolStart.IsZero() {
			d = span(time.Since(m.toolStart))
		}
		row := spread(sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render(who)+sDim.Render(" · "+label(at.Tool)+" ")+truncate(at.Summary, inner/2), sLight.Render(d), inner)
		lines = append(lines, row)
	}
	return panel(lines, m.width)
}

// changePreview shows what an edit or write would change, for the
// permission box: removed lines on red, added lines on green.
func changePreview(tool string, args map[string]any, width int) string {
	str := func(k string) string { s, _ := args[k].(string); return untab(s) }
	var old, nw []string
	switch tool {
	case "edit":
		if o := str("old_string"); o != "" {
			old = strings.Split(strings.TrimRight(o, "\n"), "\n")
		}
		nw = strings.Split(strings.TrimRight(str("new_string"), "\n"), "\n")
	case "write_file":
		nw = strings.Split(strings.TrimRight(str("content"), "\n"), "\n")
	default:
		return ""
	}
	const most = 10
	var out []string
	add := func(lines []string, mark string, st lipgloss.Style, bg lipgloss.TerminalColor) {
		for i, l := range lines {
			if i == most {
				out = append(out, sFaint.Render(fmt.Sprintf("  … %d more lines", len(lines)-most)))
				return
			}
			out = append(out, withBG(st.Render(" "+mark+" "+truncate(l, width-4)), bg, width))
		}
	}
	add(old, "−", sBad, cDelBG)
	add(nw, "+", sOK, cAddBG)
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n")
}
