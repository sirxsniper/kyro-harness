package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The context meter: full-height blocks, each coloured by where it sits on
// the way to the point where Kyro compacts (Kyro's blue, cyan, amber, then
// red at it), so the fuller the context, the more of that range shows; a
// tick marks the point, blocks past it are a deep red, and the percentage
// and the room left take the colour of the last block filled. With no
// compaction the way runs to the end of the window and there is no tick.

// ctxBlock is one block of the meter.
const ctxBlock = "▊"

// ctxWay is where Kyro compacts, or the window's end where it never does,
// and whether it compacts.
func ctxWay(window, compactAt int) (int, bool) {
	if compactAt > 0 && compactAt < window {
		return compactAt, true
	}
	return window, false
}

// ctxShade is the colour t of the way (0 to 1) to the compaction point. With
// 16 colours each stretch has its stop's own colour.
func ctxShade(t float64) lipgloss.TerminalColor {
	stops := []struct {
		at float64
		c  lipgloss.CompleteAdaptiveColor
	}{{0, cAccent}, {0.45, cCyan}, {0.72, cWarn}, {1, cBad}}
	t = max(0, min(1, t))
	if !manyColours() {
		c := stops[0].c
		for _, st := range stops[1:] {
			if t >= st.at-0.05 {
				c = st.c
			}
		}
		return c
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].at {
			a, b := stops[i-1], stops[i]
			return gradientColour(a.c, b.c, (t-a.at)/(b.at-a.at))
		}
	}
	return cBad
}

// ctxReserve is the colour of an empty block past the compaction point.
func ctxReserve() lipgloss.TerminalColor {
	if !manyColours() {
		return cFullBG
	}
	return profileColour(blend(hexOf(cFullBG), hexOf(cBad), 0.12))
}

// ctxHead is the colour of the last block filled, which the percentage and
// the room left take.
func ctxHead(used, window, compactAt int) lipgloss.TerminalColor {
	way, _ := ctxWay(window, compactAt)
	if used > way {
		return cBad
	}
	return ctxShade(float64(used) / float64(max(way, 1)))
}

// ctxMeter draws the meter in cells cells: the blocks, then the percentage
// in a field of five, so it is as wide whatever it holds.
func ctxMeter(used, window, compactAt, cells int) string {
	if window <= 0 || cells < 8 {
		return ""
	}
	pct := fmt.Sprintf("%d%%", min(used*100/window, 100))
	return ctxBlocks(used, window, compactAt, cells-5) + lipgloss.NewStyle().Foreground(ctxHead(used, window, compactAt)).Bold(true).Render(fmt.Sprintf("%5s", pct))
}

// ctxBlocks draws the meter's n blocks alone, for the status bar, where the
// room left stands beside it instead of the percentage.
func ctxBlocks(used, window, compactAt, n int) string {
	if window <= 0 || n < 3 {
		return ""
	}
	way, compacts := ctxWay(window, compactAt)
	mark := -1
	if compacts {
		// At least one block of reserve after the tick, so a point near the
		// end of a large window still reads as a point, not as the end.
		mark = max(min(int(math.Round(float64(way)/float64(window)*float64(n))), n-2), 0)
	}
	fill := int(math.Round(float64(used) / float64(window) * float64(n)))
	if used > 0 && fill == 0 {
		fill = 1
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		past := mark >= 0 && i > mark
		switch {
		case i == mark:
			b.WriteString(sWhite.Bold(true).Render("┃"))
		case i < fill && past:
			b.WriteString(sBad.Render(ctxBlock))
		case i < fill:
			at := float64(i) / float64(max(n-1, 1))
			if mark > 0 {
				at = float64(i) / float64(mark)
			}
			b.WriteString(lipgloss.NewStyle().Foreground(ctxShade(at)).Render(ctxBlock))
		case past:
			b.WriteString(lipgloss.NewStyle().Foreground(ctxReserve()).Render(ctxBlock))
		default:
			b.WriteString(sTrack.Render(ctxBlock))
		}
	}
	return b.String()
}

// ctxLeftText is the room left in words: "280k left until compaction",
// "compacts at its next step" once past the point, or "900k left of the
// window" where Kyro never compacts.
func ctxLeftText(used, window, compactAt int) string {
	way, compacts := ctxWay(window, compactAt)
	left := way - used
	head := lipgloss.NewStyle().Foreground(ctxHead(used, window, compactAt)).Bold(true)
	switch {
	case compacts && left <= 0:
		return sBad.Bold(true).Render("compacts at its next step")
	case compacts:
		return head.Render(kTokens(left)) + sDim.Render(" left until compaction")
	}
	return head.Render(kTokens(max(left, 0))) + sDim.Render(" left of the window")
}

// ctxShort is the room left in a few words, for the status bar.
func ctxShort(used, window, compactAt int) string {
	way, compacts := ctxWay(window, compactAt)
	if left := way - used; !compacts || left > 0 {
		return lipgloss.NewStyle().Foreground(ctxHead(used, window, compactAt)).Render(kTokens(max(left, 0)) + " left")
	}
	return sBad.Bold(true).Render("compacting")
}

// ctxField is ctxShort in a field as wide as its widest ("1000k left"), so
// what follows it keeps its column as the context grows.
func ctxField(used, window, compactAt int) string {
	c := ctxShort(used, window, compactAt)
	return c + strings.Repeat(" ", max(len("1000k left")-cellWidth(c), 0))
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
	} else if m.running && m.unread() {
		// Up takes it back from an empty box; with text there, Alt+Up does.
		key := "↑"
		if m.ta.Value() != "" {
			key = "alt+↑"
		}
		hint = sFaint.Render(key + " takes back what it has not read")
	}
	if m.statusText != "" {
		hint = sDim.Render(cutTo(m.statusText, max(w/2, 12), "…"))
	}
	if n := m.unaskedNote(); n != "" { // the calls that ran in Bypass where Auto would have asked
		hint = sFaint.Render(n+" · ") + hint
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
		pill = bypassPill(m.pillLift())
	case permission.Auto:
		pill = pillAuto.Render("AUTO")
	default:
		pill = pillAsk.Render("ASK")
	}
	// The pill, then the model, unless the header above shows it whole; it
	// says when there is none.
	says := m.barSays()
	name := s.Model
	if m.a.HasModel() {
		name = drawableLine(m.a.Model().Info.Shown())
	}
	lead := pill + " " + sWhite.Bold(true).Render(name)
	switch {
	case m.connecting:
		lead = pill + " " + sDim.Render("connecting…")
	case !m.a.HasModel():
		lead = pill + " " + sWarn.Render(m.noModelShown())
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
		speed = sWarn.Render(m.noModelShown())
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
	list := m.checklistChip() // none beside the sidebar, which shows the list
	benching := m.benchRunning()
	if benching {
		b := chip("◷ bench", cLight, cInfoBG)
		chips, others = append(chips, b), append(others, b)
	}
	if checks != "" {
		chips, others = append(chips, checks), append(others, checks)
	}
	if rc := m.rcChip(); rc != "" {
		chips, others = append(chips, rc), append(others, rc)
	}
	// A newer Kyro: the last chip, the first to go when the bar is full.
	update := m.updateChip()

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
			left += ctxBlocks(s.CtxUsed, s.CtxMax, s.CompactAt, 12) + " " + ctxField(s.CtxUsed, s.CtxMax, s.CompactAt) + "  "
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
		if update != "" {
			segs = append(segs, update)
		}
		hint := m.statusHint(w)
		return spread(" "+joinFit(segs, sep, w-cellWidth(hint)-3), hint, w)
	}

	if m.width < 100 { // one line on a narrow terminal
		segs := []string{lead}
		if s.CtxMax > 0 {
			segs[0] += gap + ctxBlocks(s.CtxUsed, s.CtxMax, s.CompactAt, 6) + " " + ctxShort(s.CtxUsed, s.CtxMax, s.CompactAt)
		}
		if switches != "" {
			segs = append(segs, switches)
		}
		// No sidebar shows the goal at this width: its chip comes first,
		// so it stays when the line is full.
		if goal != "" {
			segs = append(segs, goal)
		}
		if list != "" {
			segs = append(segs, list)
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
		if update != "" {
			segs = append(segs, update)
		}
		// A plain space first, as on the wider bars, so the pill starts at
		// the frame's left edge.
		return " " + joinFit(segs, sep, w-1)
	}

	// line 1: mode, model, context, cache, background work, branch
	l1 := []string{lead}
	if s.CtxMax > 0 {
		c := ctxBlocks(s.CtxUsed, s.CtxMax, s.CompactAt, 16) + " " + sWhite.Render(kTokens(s.CtxUsed)) + sDim.Render(" / "+kTokens(s.CtxMax)+" · ") + ctxShort(s.CtxUsed, s.CtxMax, s.CompactAt)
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
	if list != "" {
		l1 = append(l1, list)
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
	if update != "" {
		l1 = append(l1, update)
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
	if e := m.effortShown(); !says.effort && m.a.HasModel() && e != "" { // else the header shows it
		l2 = append(l2, sDim.Render("reasoning "+e))
	}
	for _, l := range m.loaded() {
		l2 = append(l2, sDim.Render(l))
	}
	_, _, console := m.consoleAgents() // the console sets the number: no chip
	switch n := m.a.Subagents(); {
	case console:
	case n == 0:
		l2 = append(l2, sDim.Render("subagents off"))
	case n > 0:
		l2 = append(l2, sDim.Render(fmt.Sprintf("subagents at most %d", n)))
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
