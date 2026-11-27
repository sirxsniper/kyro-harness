package tui

import (
	"fmt"
	"math"
	"strconv"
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
	inner := max(w-4, 20)

	title := "Compacting the conversation"
	if m.idleCompact {
		title = "Compacting while nothing is happening"
	}
	pulse := []string{"◆", "◈", "◇", "◈"}[(m.frame/3)%4]
	left := sAccent.Render(pulse) + " " + sBold.Render(title)
	right := lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render(fmt.Sprintf("%3d%%", pct))
	head := "  " + left + strings.Repeat(" ", max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)) + right

	bar := "  " + gradientBar(inner, c.shown, m.frame)

	steps := []struct {
		name, done, now string
		phase           string
	}{
		{"Read the conversation", "Read " + kTokens(c.p.Tokens) + " tokens", "Reading " + kTokens(c.p.Tokens) + " tokens", "reading"},
		{"Think", "Thought", "Thinking", "thinking"},
		{"Write the summary", "Summary written", "Writing the summary · " + kTokens(c.p.Summary) + " tokens", "writing"},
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
	tail := sDim.Render(time.Since(c.started).Round(time.Second).String() + " · esc to stop")
	if lipgloss.Width(line)+lipgloss.Width(tail)+4 > inner {
		// Narrow: the step under way only.
		line = parts[at]
	}
	stepsLine := "  " + line + strings.Repeat(" ", max(inner-lipgloss.Width(line)-lipgloss.Width(tail), 2)) + tail
	return head + "\n" + bar + "\n" + fit(stepsLine, w)
}

// gradientBar is a bar width cells wide, filled to fill (0 to 1) with a
// gradient from the accent colour to cyan, a bright head at its end, and a
// light band running along the filled part while it works.
func gradientBar(width int, fill float64, frame int) string {
	from, to, track := shade(cAccent), shade(cCyan), shade(cTrack)
	n := fill * float64(width)
	full := int(n)
	band := -100
	if full > 4 {
		band = (frame * 2) % (full + 16)
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		switch {
		case i < full:
			col := blend(from, to, float64(i)/float64(max(width-1, 1)))
			if d := i - band; d >= 0 && d < 6 {
				col = blend(col, "#FFFFFF", 0.45-0.06*float64(d))
			}
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Render("━"))
		case i == full && n-float64(full) >= 0.5:
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(blend(from, to, float64(i)/float64(max(width-1, 1))))).Render("╸"))
		default:
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(track)).Render("━"))
		}
	}
	return b.String()
}

// shade is a theme colour's value on this terminal's background.
func shade(c lipgloss.AdaptiveColor) string {
	if lipgloss.HasDarkBackground() {
		return c.Dark
	}
	return c.Light
}

// blend mixes two #rrggbb colours: t=0 is a, t=1 is b. A colour that is not
// #rrggbb comes back as a.
func blend(a, b string, t float64) string {
	pa, oka := rgb(a)
	pb, okb := rgb(b)
	if !oka || !okb {
		return a
	}
	t = max(0, min(1, t))
	var out [3]int
	for i := range out {
		out[i] = int(math.Round(float64(pa[i]) + (float64(pb[i])-float64(pa[i]))*t))
	}
	return fmt.Sprintf("#%02X%02X%02X", out[0], out[1], out[2])
}

func rgb(s string) ([3]int, bool) {
	var c [3]int
	if len(s) != 7 || s[0] != '#' {
		return c, false
	}
	for i := range c {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return c, false
		}
		c[i] = int(v)
	}
	return c, true
}

// kTokens writes a token count briefly: 950, 12.4k, 1.2M.
func kTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 10_000:
		return strconv.Itoa(n/1000) + "k"
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(n)
}
