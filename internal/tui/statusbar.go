package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ctxColour is the colour of a context gauge filled to pct (0 to 1): the
// accent, amber from 60 %, red from 85 %. Every context gauge has it, so
// the sidebar's and the status bar's read as the one measure they are.
func ctxColour(pct float64) lipgloss.TerminalColor {
	switch {
	case pct >= 0.85:
		return cBad
	case pct >= 0.60:
		return cWarn
	}
	return cAccent
}

// ctxBar draws the context bar in its colour (ctxColour), with a mark where
// Kyro compacts.
func ctxBar(used, max, compactAt, cells int) string {
	if max <= 0 || cells <= 0 {
		return ""
	}
	pct := float64(used) / float64(max)
	fill := int(math.Round(pct * float64(cells)))
	if used > 0 && fill == 0 {
		fill = 1
	}
	fill = min(fill, cells)
	col := ctxColour(pct)
	mark := -1
	if compactAt > 0 && compactAt < max && pct >= 0.5 {
		mark = int(math.Round(float64(compactAt) / float64(max) * float64(cells)))
	}
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(col).Render(strings.Repeat("━", fill)))
	for i := fill; i < cells; i++ {
		if i == mark {
			b.WriteString(sDim.Render("┃"))
			continue
		}
		b.WriteString(sTrack.Render("━"))
	}
	return b.String()
}

// usedColour picks the colour of the context figure.
func usedColour(used, max int) lipgloss.Style {
	if max <= 0 {
		return sWhite
	}
	switch p := float64(used) / float64(max); {
	case p >= 0.85:
		return sBad
	case p >= 0.60:
		return sWarn
	}
	return sWhite
}

func chip(text string, fg, bg lipgloss.TerminalColor) string {
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Padding(0, 1).Render(text)
}

// backgroundCounts is how many shell jobs and agents run in the background.
func (m *model) backgroundCounts() (jobs, agents int) {
	for _, it := range m.background() {
		if !it.Running {
			continue
		}
		if it.Kind == tools.KindShell {
			jobs++
		} else {
			agents++
		}
	}
	return jobs, agents
}

// toolCount reads "1 tool" or "n tools".
func toolCount(n int) string { return plural1(n, "tool", "tools") }

func plural1(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// joinFit joins segments with sep, leaving out the later ones that do not
// fit in w.
func joinFit(segs []string, sep string, w int) string {
	out := ""
	for i, s := range segs {
		next := s
		if i > 0 && out != "" {
			next = out + sep + s
		}
		if cellWidth(next) > w {
			if out == "" { // the first part always shows, cut to fit
				return cutTo(s, max(w, 1), "…")
			}
			break
		}
		out = next
	}
	return out
}

// spread puts left and right on one line of width w; right goes when it
// does not fit.
func spread(left, right string, w int) string {
	gap := w - cellWidth(left) - cellWidth(right)
	if right == "" || gap < 2 {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

// ctxUsed is how much of the context the conversation fills: the last
// measure, else what /context estimates (the system prompt and tools) once
// a model is connected. The sidebar and the status bar both show it, so
// they never disagree.
func (m *model) ctxUsed() int {
	if m.stats.CtxUsed > 0 {
		return m.stats.CtxUsed
	}
	if m.a != nil && m.a.HasModel() {
		return m.a.Context().Used
	}
	return 0
}

// checksChip says how the project's checks stand on the files as they are
// now: failing only after a failed run, "not checked yet" after a change
// with no run (once nothing is at work), and "screenshot due" when they
// passed but a changed screen was never pictured.
func (m *model) checksChip(s agent.Stats) string {
	switch s.Checks {
	case "failing":
		if !s.NoChecks {
			return chip("checks failing", cWarn, cWarnBG)
		}
	case "shot":
		return sDim.Render("screenshot due")
	case "unchecked":
		if !s.NoChecks && !m.running && !m.agentAtWork() {
			return sDim.Render("not checked yet")
		}
	}
	return ""
}

// statusHint is the hint at the right of the status bar.
func (m *model) statusHint(w int) string {
	hint := sFaint.Render("shift+tab mode · / commands")
	if jobs, agents := m.backgroundCounts(); jobs+agents > 0 || len(m.workItems()) > 0 {
		hint = sFaint.Render("tab: the work · / commands")
	}
	if m.boxTells() != "" {
		hint = sFaint.Render("enter: at its next step · tab: after this turn")
	} else if m.running && (len(m.queued) > 0 || m.a.InboxLen() > 0) {
		hint = sFaint.Render("alt+↑ takes back what it has not read")
	}
	if m.statusText != "" {
		hint = sDim.Render(cutTo(m.statusText, max(w/2, 12), "…"))
	}
	return hint
}

func (m *model) statusBar() string {
	s := m.stats
	s.CtxUsed = m.ctxUsed()
	w := max(m.width-1, 20)
	var pill string
	switch m.a.Mode() {
	case permission.Full:
		pill = pillFull.Render("BYPASS")
	case permission.Auto:
		pill = pillAuto.Render("AUTO")
	default:
		pill = pillAsk.Render("ASK")
	}
	// The pill, then the model, unless the header above shows it whole; it
	// says when there is none.
	says := m.barSays()
	lead := pill + " " + sWhite.Bold(true).Render(s.Model)
	switch {
	case m.connecting:
		lead = pill + " " + sDim.Render("connecting…")
	case !m.a.HasModel():
		lead = pill + " " + sWarn.Render("no model connected")
	case says.model:
		lead = pill
	}
	gap := "  " // between the model and the gauge; the pill has its own space
	if lead == pill {
		gap = " "
	}
	jobs, agents := m.backgroundCounts()
	sep := sFaint.Render("  ·  ")
	branch := ""
	if br := m.statusBranch(); br != "" {
		branch = sDim.Render("⎇ " + br)
	}
	checks := m.checksChip(s)
	pct := func() string {
		return usedColour(s.CtxUsed, s.CtxMax).Render(fmt.Sprintf("%d%%", s.CtxUsed*100/s.CtxMax))
	}

	// speed: live while writing, else the last reply. Never ready while no
	// model is there: the bar beside the sidebar names no model, so it says
	// so here; the two-line bar says it on its first line.
	side := m.sideW() > 0
	speed := sDim.Render("ready")
	switch {
	case m.perm != nil || m.ask != nil:
		speed = sWarn.Render("waiting for your answer")
	case m.connecting && side:
		speed = sDim.Render("connecting…")
	case !m.a.HasModel() && side:
		speed = sWarn.Render("no model connected")
	case m.connecting || !m.a.HasModel():
		speed = ""
	case m.running && s.LiveTPS > 0:
		word := "writing "
		if m.thinking {
			word = "thinking " // the tokens coming are its reasoning
		}
		speed = sDim.Render(word) + sAccent.Bold(true).Render(fmt.Sprintf("%.1f tok/s", s.LiveTPS))
	case m.running:
		speed = sDim.Render("working")
	case s.LastTPS > 0 && !side: // the sidebar has it otherwise
		speed = sDim.Render("last reply ") + sWhite.Render(fmt.Sprintf("%.1f tok/s", s.LastTPS))
	}

	// The chips of the work at hand; others leaves out the goal's, which
	// the two-line bar keeps apart.
	var chips, others []string
	if jobs > 0 {
		chips = append(chips, chip("↻ "+plural1(jobs, "job", "jobs"), cWarn, cWarnBG))
	}
	if agents > 0 {
		chips = append(chips, chip("◇ "+plural1(agents, "agent", "agents"), cLight, cInfoBG))
	}
	others = append(others, chips...)
	goal := m.goalChip()
	if goal != "" {
		chips = append(chips, goal)
	}
	benching := m.benchRunning()
	if benching {
		b := chip("◷ bench", cLight, cInfoBG)
		chips, others = append(chips, b), append(others, b)
	}
	if checks != "" {
		chips, others = append(chips, checks), append(others, checks)
	}

	// The switches that differ from normal: Ultracode on, the filter off.
	switches := m.switchChips()

	if side {
		// One line beside the sidebar: the model, the cache, the branch, the
		// reasoning, what is loaded and the context are in the header and
		// the sidebar. The switches come before the state, as wide at every
		// frame, so the state stays in its column while the wave moves.
		left := pill + " "
		if s.CtxMax > 0 && m.sideNoCtx {
			// The sidebar had no room for the context: the gauge and its
			// percent (in a field as wide as "100%") stay here.
			p := pct()
			left += ctxBar(s.CtxUsed, s.CtxMax, s.CompactAt, 12) + " " + p + strings.Repeat(" ", max(4-cellWidth(p), 0)) + "  "
		}
		if switches != "" {
			left += switches + "   "
		}
		left += speed
		segs := []string{left}
		if len(chips) > 0 {
			segs = append(segs, strings.Join(chips, " "))
		}
		if wk := m.weekText(); wk != "" {
			segs = append(segs, wk)
		}
		hint := m.statusHint(w)
		return spread(" "+joinFit(segs, sep, w-cellWidth(hint)-3), hint, w)
	}

	if m.width < 100 { // one line on a narrow terminal
		segs := []string{lead}
		if s.CtxMax > 0 {
			segs[0] += gap + ctxBar(s.CtxUsed, s.CtxMax, s.CompactAt, 12) + " " + pct()
		}
		if switches != "" {
			segs = append(segs, switches)
		}
		// No sidebar shows the goal at this width: its chip comes first,
		// so it stays when the line is full.
		if goal != "" {
			segs = append(segs, goal)
		}
		if wk := m.weekText(); wk != "" {
			segs = append(segs, wk)
		}
		if m.running && s.LiveTPS > 0 {
			segs = append(segs, sAccent.Bold(true).Render(fmt.Sprintf("%.1f", s.LiveTPS))+sDim.Render(" tok/s"))
		}
		if jobs+agents > 0 || benching {
			bg := ""
			if jobs > 0 {
				bg += sWarn.Render(fmt.Sprintf("↻ %d", jobs))
			}
			if agents > 0 {
				bg += " " + sLight.Render(fmt.Sprintf("◇ %d", agents))
			}
			if benching {
				bg += " " + sLight.Render("◷ bench")
			}
			segs = append(segs, strings.TrimSpace(bg))
		}
		if checks != "" {
			segs = append(segs, checks)
		}
		if branch != "" {
			segs = append(segs, branch)
		}
		// A plain space first, as on the wider bars, so the pill starts at
		// the frame's left edge.
		return " " + joinFit(segs, sep, w-1)
	}

	// line 1: mode, model, context, cache, background work, branch
	l1 := []string{lead}
	if s.CtxMax > 0 {
		c := ctxBar(s.CtxUsed, s.CtxMax, s.CompactAt, 24) + " " + usedColour(s.CtxUsed, s.CtxMax).Render(kTokens(s.CtxUsed)) +
			sDim.Render(fmt.Sprintf(" / %s  %d%%", kTokens(s.CtxMax), s.CtxUsed*100/s.CtxMax))
		if s.CompactAt > 0 && s.CtxUsed*10 >= s.CtxMax*6 {
			c += sDim.Render("  · compacts at " + kTokens(s.CompactAt))
		}
		l1[0] += gap + c
	}
	// The switches come right after the gauge, then the goal's chip, the
	// only place the goal shows without the sidebar: each a segment of its
	// own, so the cache, the weekly allowance and the other chips go first
	// when the line is full.
	if switches != "" {
		l1 = append(l1, switches)
	}
	if goal != "" {
		l1 = append(l1, goal)
	}
	if s.CachePct > 0 {
		l1 = append(l1, sDim.Render("cache ")+sWhite.Render(fmt.Sprintf("%d%%", s.CachePct)))
	}
	if wk := m.weekText(); wk != "" {
		l1 = append(l1, wk)
	}
	if len(others) > 0 {
		l1 = append(l1, strings.Join(others, " "))
	}
	fitted := joinFit(l1, sep, w-cellWidth(branch)-3)
	line1 := spread(" "+fitted, branch, w)
	if goal != "" && branch != "" && !strings.Contains(fitted, goal) {
		// No room for the goal's chip beside the branch: the chip stays and
		// the branch goes.
		if all := joinFit(l1, sep, w-1); strings.Contains(all, goal) {
			line1 = " " + all
		}
	}

	// line 2: speeds, reasoning, what is loaded (only what there is)
	var l2 []string
	if speed != "" {
		l2 = append(l2, speed)
	}
	if s.PrefillTPS > 0 {
		l2 = append(l2, sDim.Render("prefill ")+sWhite.Render(commas(int(s.PrefillTPS))+" tok/s"))
	}
	if s.TTFT > 0 {
		l2 = append(l2, sDim.Render("first token ")+sWhite.Render(fmt.Sprintf("%.1f s", s.TTFT)))
	}
	switch e, d := m.a.EffortActive(), m.a.DefaultEffort(); {
	case says.effort: // the header shows it
	case e != "":
		l2 = append(l2, sDim.Render("reasoning "+e))
	case m.a.HasModel() && d != "":
		l2 = append(l2, sDim.Render("reasoning "+d))
	}
	for _, l := range m.loaded() {
		l2 = append(l2, sDim.Render(l))
	}
	if n := m.a.Subagents(); n != config.DefaultSubagents {
		if n == 0 {
			l2 = append(l2, sDim.Render("subagents off"))
		} else {
			l2 = append(l2, sDim.Render(fmt.Sprintf("subagents %d", n)))
		}
	}
	hint := m.statusHint(w)
	line2 := spread(" "+joinFit(l2, sep, w-cellWidth(hint)-3), hint, w)
	return line1 + "\n" + line2
}

// weekText is the weekly allowance for the status bar: "Kyro 42% · resets
// Mon 09:00", red from 90%; "Kyro 100% · last turn"; "Kyro limit reached ·
// resets Mon 09:00". Nothing for a server without a weekly limit, or once
// the reset time has passed (the next answer says how the new week stands).
func (m *model) weekText() string {
	w := m.a.Week()
	if w == nil || !w.Limited {
		return ""
	}
	now := time.Now()
	if !w.ResetsAt.IsZero() && !now.Before(w.ResetsAt) {
		return ""
	}
	reset := ""
	if !w.ResetsAt.IsZero() {
		reset = " · resets " + agent.ResetText(w.ResetsAt)
	}
	switch {
	case w.State == "last_turn":
		return sBad.Render("Kyro 100%") + sDim.Render(" · last turn")
	case w.State == "closed":
		return sBad.Render("Kyro limit reached") + sDim.Render(reset)
	case w.UsedPct < 0:
		return ""
	}
	st := sWhite
	if w.UsedPct >= 90 {
		st = sBad
	}
	return sDim.Render("Kyro ") + st.Render(fmt.Sprintf("%d%%", w.UsedPct)) + sDim.Render(reset)
}
