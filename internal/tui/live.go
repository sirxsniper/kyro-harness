package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// charsSoFar is how much of a tool call is written: "14.2k characters so far".
func charsSoFar(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d characters so far", n)
	}
	return fmt.Sprintf("%.1fk characters so far", float64(n)/1000)
}

// liveArea is what is being written now, under the conversation: the
// thinking and the reply as they stream, the tool call being written or run
// with the last lines it printed. Each line ends with a newline; none is
// wider than width, the column the conversation is drawn in.
func (m *model) liveArea(width int) string {
	var b strings.Builder
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if m.running {
		if live := m.reasonLive(width); live != "" && m.live.Len() == 0 {
			b.WriteString(live + "\n")
		}
		if live := m.streamLive(width); live != "" {
			b.WriteString(live + "\n")
		}
		if t := m.argsTool; t != nil && m.activeTool == nil && m.live.Len() == 0 {
			// Nothing of a tool call shows until it is whole: say what is
			// being written and how much, so fast writing never reads as
			// nothing happening. The label is as wide as on the finished
			// rows, so the summary stays in its column when the tool ends.
			_, col := toolLook(t.Tool)
			b.WriteString(fit("  "+spin+" "+lipgloss.NewStyle().Foreground(col).Bold(true).Render(fmt.Sprintf("%-11s", label(t.Tool)))+" "+truncate(t.Summary, width-40)+sDim.Render(" · "+charsSoFar(t.Size)), width-1) + "\n")
		}
		if _, wf := m.a.State().Snapshot(); wf != nil && wf.Phase != "done" {
			// the workflow panel shows the running step
		} else if t := m.activeTool; t != nil {
			who := ""
			if t.Sub != "" {
				who = sDim.Render(t.Sub+" ") + ""
			}
			_, col := toolLook(t.Tool)
			// The ⚑ and the chips of a risky call, as on its finished row:
			// the summary gives way to the chips first.
			lead := flagMark(t.Flags, t.Unasked) + " " + spin + " " + who + lipgloss.NewStyle().Foreground(col).Bold(true).Render(fmt.Sprintf("%-11s", label(t.Tool))) + " "
			took := sDim.Render(fmt.Sprintf("  %ds", int(time.Since(m.toolStart).Seconds())))
			sum := truncate(t.Summary, width-24)
			if _, cw := toolChips(t.Flags, t.Unasked); cw > 0 && width-1-cw-2 >= cellWidth(lead) {
				sum = clip(sum, width-1-cw-2-cellWidth(lead)-cellWidth(took))
			}
			b.WriteString(withChips(lead+sum+took, cellWidth(lead), width-1, t.Flags, t.Unasked) + "\n")
		}
		if m.mainTool != "" {
			// What the running command printed last, under its line (alone
			// while the workflow panel shows the step).
			for _, l := range m.cv.progress {
				b.WriteString(sDim.Render(truncate("  "+glyphPipe+" "+l, width-1)) + "\n")
			}
		}
	}
	return b.String()
}
