package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// The compaction's progress bar. Every part of it follows what the model
// is doing: the conversation is read (the server's cache answers most of
// it; how long the rest takes comes from the reading speed measured on the
// last call), the model thinks, then it writes the summary, counted as it
// streams. The bar never claims more than is done: it fills to 95% while
// the summary is written and only the compacted conversation fills it.

// compactState is a compaction under way, as the screen follows it.
type compactState struct {
	p       agent.CompactProgress
	started time.Time
	shown   float64 // the bar's fill, eased towards where the work is
}

// onCompactProgress takes the agent's news of a compaction.
func (m *model) onCompactProgress(p *agent.CompactProgress) {
	if p == nil {
		return
	}
	if m.compact == nil {
		m.compact = &compactState{started: time.Now()}
	}
	m.compact.p = *p
}

// compactTarget is how far the compaction has come, 0 to 0.95.
func (m *model) compactTarget() float64 {
	c := m.compact
	switch c.p.Phase {
	case "thinking":
		return 0.30 + 0.15*(1-math.Exp(-float64(c.p.Written)/250))
	case "writing":
		return 0.45 + 0.50*(1-math.Exp(-1.2*float64(c.p.Summary)/float64(max(c.p.Expected, 1))))
	}
	// Reading: the part not in the server's cache, at the speed it read
	// the last prompt.
	fresh := float64(c.p.Tokens)
	if m.stats.CachePct > 0 {
		fresh *= float64(100-m.stats.CachePct) / 100
	}
	rate := m.stats.PrefillTPS
	if rate <= 0 {
		rate = 2500
	}
	expect := max(fresh/rate, 0.8)
	return 0.30 * (1 - math.Exp(-time.Since(c.started).Seconds()/expect))
}

// compactBar draws the compaction: its title and how far it is, the bar,
// and its three steps. It eases the fill one step each time it is drawn.
func (m *model) compactBar(w int) string {
	c := m.compact
	if t := m.compactTarget(); t > c.shown {
		c.shown += max((t-c.shown)*0.35, 0.002)
		c.shown = min(c.shown, t)
	}
	pct := int(c.shown * 100)
	inner := max(w-3, 20) // to the frame's right edge, w-2

	title, write, written := "Compacting the conversation", "Write the summary", "Summary written"
	if m.idleCompact {
		title = "Compacting while nothing is happening"
	}
	if m.noting != nil {
		title, write, written = "Writing a note, then rewinding", "Write the note", "Note written"
	}
	pulse := []string{"◆", "◈", "◇", "◈"}[(m.frame/3)%4]
	left := sAccent.Render(pulse) + " " + sBold.Render(title)
	right := lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render(fmt.Sprintf("%3d%%", pct))
	head := "  " + left + strings.Repeat(" ", max(inner-cellWidth(left)-cellWidth(right), 1)) + right

	bar := "  " + gradientBar(inner, c.shown, m.frame)

	steps := []struct {
		name, done, now string
		phase           string
	}{
		{"Read the conversation", "Read " + kTokens(c.p.Tokens) + " tokens", "Reading " + kTokens(c.p.Tokens) + " tokens", "reading"},
		{"Think", "Thought", "Thinking", "thinking"},
		{write, written, "Writing" + strings.TrimPrefix(write, "Write") + " · " + kTokens(c.p.Summary) + " tokens", "writing"},
	}
	at := map[string]int{"reading": 0, "thinking": 1, "writing": 2}[c.p.Phase]
	var parts []string
	for i, s := range steps {
		switch {
		case i < at:
			parts = append(parts, sOK.Render(glyphOK+" ")+sDim.Render(s.done))
		case i == at:
			parts = append(parts, sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)]+" ")+s.now)
		default:
			parts = append(parts, sFaint.Render("○ "+s.name))
		}
	}
	line := strings.Join(parts, sFaint.Render("   "))
	tail := sDim.Render(span(time.Since(c.started)) + " · esc to stop")
	if cellWidth(line)+cellWidth(tail)+4 > inner {
		// Narrow: the step under way only.
		line = parts[at]
	}
	stepsLine := "  " + line + strings.Repeat(" ", max(inner-cellWidth(line)-cellWidth(tail), 2)) + tail
	return head + "\n" + bar + "\n" + fit(stepsLine, w)
}
