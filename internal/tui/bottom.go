package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// bottomArea is what stays at the bottom: the pinned panel, what Kyro is
// doing, the input or the question in its place, and the status bar.
func (m *model) bottomArea() string {
	var b strings.Builder
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if panel := m.cachedPanel(); panel != "" && m.sideW() == 0 { // in the sidebar when there is one
		b.WriteString(panel + "\n")
	}
	if m.compact != nil && m.perm == nil && m.ask == nil {
		b.WriteString(m.compactBar(m.width) + "\n")
	} else if m.running && m.perm == nil && m.ask == nil {
		state, lead, hint := "Working", "", ""
		rv := m.planReviewer()
		switch {
		case rv != nil: // the main agent waits while a reviewer reads the plan
			state, lead = "Reviewing the plan", fmt.Sprintf(" · reviewer (agent %d) · tab to watch", rv.BgID)
		case m.compacting:
			state = "Compacting the conversation"
		case m.stats.Waiting != "":
			state = m.stats.Waiting
		case m.stats.Stage == "snapshot":
			state = "Saving a snapshot"
		case m.stats.Stage == "waiting":
			state = "Waiting for " + m.stats.Model
		case strings.HasPrefix(m.stats.Stage, "goal: "): // a wait before the goal's next try
			state = m.stats.Stage
		case m.argsTool != nil && m.activeTool == nil:
			state = "Writing"
		case m.thinking:
			state = "Thinking"
			if m.thinkingMode() == "collapsed" && !m.reason.open {
				hint = "ctrl+t to show"
			}
		case m.live.Len() > 0:
			state = "Writing"
		case m.activeTool != nil:
			state = "Running " + label(m.activeTool.Tool)
		}
		// From the frame's left edge, as the box under it; a narrow window
		// leaves out the last parts whole rather than cutting one.
		parts := []string{spin + " " + state + sDim.Render(lead), sDim.Render("turn " + span(time.Since(m.started)))}
		if hint != "" {
			parts = append(parts, sDim.Render(hint))
		}
		parts = append(parts, sDim.Render("esc to stop"))
		b.WriteString(" " + joinFit(parts, sDim.Render(" · "), m.width-2) + "\n")
	}
	switch {
	case m.perm != nil:
		b.WriteString(m.viewPermission() + "\n")
	case m.ask != nil:
		b.WriteString(m.viewAsk() + "\n")
	case m.input != nil:
		b.WriteString(m.viewInput() + "\n")
	case m.pick != nil:
		b.WriteString(m.viewPicker() + "\n")
	default:
		border := cLine
		switch {
		case m.a.Mode() == permission.Full:
			border = cBad
		case strings.HasPrefix(m.ta.Value(), "/"):
			border = cAccent
		}
		// From the frame's left edge (column 1) to its right edge (width-2),
		// as every box is; the text, after the padding and "› ", is
		// width-8 wide.
		bw := max(m.width-4, 22)
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(bw).MarginLeft(1)
		b.WriteString(box.Render(sAccent.Bold(true).Render("› ")+fitRows(m.ta.View(), bw-4)) + "\n")
		if m.mentionShown() {
			b.WriteString(m.viewMention() + "\n")
		} else if items := m.menuItems(); len(items) > 0 {
			b.WriteString(m.viewMenu(items) + "\n")
		}
	}
	b.WriteString(m.cachedStatus())
	return b.String()
}

// fitRows cuts each row of a block to w cells, so a block a little wider
// than its box never wraps inside it.
func fitRows(block string, w int) string {
	rows := strings.Split(block, "\n")
	for i, r := range rows {
		if ansi.StringWidth(r) > w {
			rows[i] = ansi.Truncate(r, w, "")
		}
	}
	return strings.Join(rows, "\n")
}

// planReviewer is the reviewer going through a plan while the main agent
// waits for it inside an approve_plan call, outside a workflow.
func (m *model) planReviewer() *agent.Run {
	if m.mainTool != "approve_plan" {
		return nil
	}
	_, wf := m.a.State().Snapshot()
	inFlow := wf != nil && wf.Phase != "done"
	runs := m.runs()
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Role == "reviewer" && r.State == "running" && r.Phase == "" && !inFlow {
			return &r
		}
	}
	return nil
}
