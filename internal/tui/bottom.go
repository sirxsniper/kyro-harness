package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// bottomArea is what stays at the bottom: the pinned panel, what Kyro is
// doing, the input or the question in its place, and the status bar.
func (m *model) bottomArea() string {
	var b strings.Builder
	m.fv.msgRows = 0 // until the message box is drawn: a click finds none
	msgTop := 0
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if panel := m.cachedPanel(); panel != "" && m.sideW() == 0 { // in the sidebar when there is one
		b.WriteString(panel + "\n")
	}
	if m.compact != nil && m.perm == nil && m.ask == nil {
		b.WriteString(m.compactBar(m.width) + "\n")
	} else if m.running && m.perm == nil && m.ask == nil {
		state, lead, hint, now := "Working", "", "", ""
		rv := m.planReviewer()
		switch {
		case rv != nil: // the main agent waits while a reviewer reads the plan
			state, lead = "Reviewing the plan", fmt.Sprintf(" · reviewer (agent %d) · tab to watch", rv.BgID)
		case m.compacting:
			state = "Compacting the conversation"
		case m.noting != nil:
			state = "Writing a note of what was tried"
		case m.loading != nil:
			state = m.loading.line
		case m.stats.Waiting != "":
			state = m.stats.Waiting
		case m.stats.Stage == "snapshot":
			state = "Saving a snapshot"
		case m.stats.Stage == "waiting":
			state = "Waiting for " + m.waitName()
		case strings.HasPrefix(m.stats.Stage, "goal: "): // a wait before the goal's next try
			state = m.stats.Stage
		case m.argsTool != nil && m.activeTool == nil:
			state = "Writing"
		case m.thinking:
			state = "Thinking"
			if m.thinkingMode() == "collapsed" && !m.reason.open {
				hint = "ctrl+t to show"
			}
			now = m.answerNowHint()
		case m.live.Len() > 0:
			state = "Writing"
		case m.activeTool != nil:
			state = "Running " + label(m.activeTool.Tool)
		}
		// From the frame's left edge, as the box under it; a narrow window
		// leaves out the last parts whole rather than cutting one.
		parts := []string{spin + " " + state + sDim.Render(lead), sDim.Render("turn " + span(time.Since(m.started)))}
		if now != "" {
			parts = append(parts, sDim.Render(now))
		}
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
		if strings.HasPrefix(m.ta.Value(), "/") {
			border = cAccent
		}
		// In Bypass a toast stands above the box for a few seconds as it
		// turns on.
		if t := m.toastLine(m.width); t != "" {
			b.WriteString(t + "\n")
		}
		// From the frame's left edge (column 1) to its right edge (width-2),
		// as every box is; the text, after the padding and "› ", is
		// width-8 wide.
		bw := max(m.width-4, 22)
		box := boxLook{border: border, width: bw, padX: 1, margin: 1, from: 1, flow: m.messageBorder()}
		text := m.inputText(bw - 4)
		// Where the text is, for a click in it (clickMessage): from the row
		// under the box's top border, its rows starting after the border
		// and the padding, where "› " stands on the first.
		msgTop = strings.Count(b.String(), "\n") + 1
		m.fv.msgRows, m.fv.msgX, m.fv.msgW = strings.Count(text, "\n")+1, box.margin+1+box.padX, bw-2*box.padX
		b.WriteString(m.drawMessage(box, m.promptMark()+text) + "\n")
		if m.mentionShown() {
			b.WriteString(m.viewMention() + "\n")
		} else if items := m.menuItems(); len(items) > 0 {
			b.WriteString(m.viewMenu(items) + "\n")
		}
	}
	b.WriteString(m.cachedStatus())
	out := b.String()
	if m.fv.msgRows > 0 {
		m.fv.msgUp = strings.Count(strings.TrimRight(out, "\n"), "\n") + 1 - msgTop
	}
	return out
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

// waitName is the model a turn waits for as people say it ("Waiting for
// Kyro"), the name the header and the page's model_name give, never its id
// ("kyro"); the stats' id while no model is connected.
func (m *model) waitName() string {
	if m.a != nil && m.a.HasModel() {
		if n := m.a.Model().Info.Shown(); n != "" {
			return n
		}
	}
	return m.stats.Model
}
