package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ctxBar draws the context bar: blue, amber from 60 %, red from 85 %, with a
// mark where Kyro compacts.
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
	col := cAccent
	switch {
	case pct >= 0.85:
		col = cBad
	case pct >= 0.60:
		col = cWarn
	}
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
	for _, it := range m.a.Background() {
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
		if lipgloss.Width(next) > w {
			if out == "" { // the first part always shows, cut to fit
				return ansi.Truncate(s, max(w, 1), "…")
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
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if right == "" || gap < 2 {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *model) statusBar() string {
	s := m.stats
	if s.CtxUsed == 0 && m.a != nil && m.a.HasModel() {
		// Nothing measured yet: show what /context estimates (the system
		// prompt and tools), so the two never disagree.
		s.CtxUsed = m.a.Context().Used
	}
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
	model := sWhite.Bold(true).Render(s.Model)
	switch {
	case m.connecting:
		model = sDim.Render("connecting…")
	case !m.a.HasModel():
		model = sWarn.Render("no model connected")
	}
	jobs, agents := m.backgroundCounts()
	sep := sFaint.Render("  ·  ")
	branch := ""
	if br := gitBranch(m.o.Root); br != "" {
		branch = sDim.Render("⎇ " + br)
	}

	// speed: live while writing, else the last reply
	speed := sDim.Render("ready")
	switch {
	case m.perm != nil || m.ask != nil:
		speed = sWarn.Render("waiting for your answer")
	case m.running && s.LiveTPS > 0:
		word := "writing "
		if m.thinking {
			word = "thinking " // the tokens coming are its reasoning
		}
		speed = sDim.Render(word) + sAccent.Bold(true).Render(fmt.Sprintf("%.1f tok/s", s.LiveTPS))
	case m.running:
		speed = sDim.Render("working")
	case s.LastTPS > 0:
		speed = sDim.Render("last reply ") + sWhite.Render(fmt.Sprintf("%.1f tok/s", s.LastTPS))
	}

	if m.width < 100 { // one line on a narrow terminal
		segs := []string{pill + " " + model}
		if s.CtxMax > 0 {
			segs[0] += "  " + ctxBar(s.CtxUsed, s.CtxMax, s.CompactAt, 12) + " " + usedColour(s.CtxUsed, s.CtxMax).Render(fmt.Sprintf("%d%%", s.CtxUsed*100/s.CtxMax))
		}
		if wk := m.weekText(); wk != "" {
			segs = append(segs, wk)
		}
		if m.running && s.LiveTPS > 0 {
			segs = append(segs, sAccent.Bold(true).Render(fmt.Sprintf("%.1f", s.LiveTPS))+sDim.Render(" tok/s"))
		}
		if jobs+agents > 0 {
			bg := ""
			if jobs > 0 {
				bg += sWarn.Render(fmt.Sprintf("↻ %d", jobs))
			}
			if agents > 0 {
				bg += " " + sLight.Render(fmt.Sprintf("◇ %d", agents))
			}
			segs = append(segs, strings.TrimSpace(bg))
		}
		if branch != "" {
			segs = append(segs, branch)
		}
		return joinFit(segs, sep, w)
	}

	// line 1: mode, model, context, cache, background work, branch
	l1 := []string{pill + " " + model}
	if s.CtxMax > 0 {
		c := ctxBar(s.CtxUsed, s.CtxMax, s.CompactAt, 24) + " " + usedColour(s.CtxUsed, s.CtxMax).Render(kfmt(s.CtxUsed)) +
			sDim.Render(fmt.Sprintf(" / %s  %d%%", kfmt(s.CtxMax), s.CtxUsed*100/s.CtxMax))
		if s.CompactAt > 0 && s.CtxUsed*10 >= s.CtxMax*6 {
			c += sDim.Render("  · compacts at " + kfmt(s.CompactAt))
		}
		l1[0] += "  " + c
	}
	if s.CachePct > 0 {
		l1 = append(l1, sDim.Render("cache ")+sWhite.Render(fmt.Sprintf("%d%%", s.CachePct)))
	}
	if wk := m.weekText(); wk != "" {
		l1 = append(l1, wk)
	}
	var chips []string
	if jobs > 0 {
		chips = append(chips, chip("↻ "+plural1(jobs, "job", "jobs"), cWarn, cWarnBG))
	}
	if agents > 0 {
		chips = append(chips, chip("◇ "+plural1(agents, "agent", "agents"), cLight, cInfoBG))
	}
	if s.Unverified && !s.NoChecks {
		chips = append(chips, chip("checks failing", cWarn, cWarnBG))
	}
	if len(chips) > 0 {
		l1 = append(l1, strings.Join(chips, " "))
	}
	line1 := spread(" "+joinFit(l1, sep, w-lipgloss.Width(branch)-3), branch, w)

	// line 2: speeds, reasoning, what is loaded
	l2 := []string{speed}
	if s.PrefillTPS > 0 {
		l2 = append(l2, sDim.Render("prefill ")+sWhite.Render(commas(int(s.PrefillTPS))+" tok/s"))
	}
	if s.TTFT > 0 {
		l2 = append(l2, sDim.Render("first token ")+sWhite.Render(fmt.Sprintf("%.1f s", s.TTFT)))
	}
	if e := m.a.EffortActive(); e != "" {
		l2 = append(l2, sDim.Render("reasoning "+e))
	} else if d := m.a.DefaultEffort(); m.a.HasModel() && d != "" {
		l2 = append(l2, sDim.Render("reasoning "+d))
	}
	l2 = append(l2, sDim.Render(fmt.Sprintf("MCP %d", m.mcpCount())), sDim.Render(fmt.Sprintf("skills %d", m.skillCount())), sDim.Render(fmt.Sprintf("memory %d", m.o.MemoryCount)))
	if m.o.NotesName != "" {
		l2 = append(l2, sDim.Render(m.o.NotesName))
	}
	if ls := m.a.LanguageServers(); len(ls) > 0 {
		l2 = append(l2, sDim.Render(strings.Join(ls, " ")))
	}
	if n := m.a.Subagents(); n != config.DefaultSubagents {
		l2 = append(l2, sDim.Render(fmt.Sprintf("subagents %d", n)))
	}
	hint := sFaint.Render("shift+tab mode · / commands")
	if jobs+agents > 0 || m.workOpen() {
		hint = sFaint.Render("tab: the work · / commands")
	}
	if v := strings.TrimSpace(m.ta.Value()); m.running && v != "" && !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "!") {
		hint = sFaint.Render("enter: at its next step · tab: after this turn")
	} else if m.running && (len(m.queued) > 0 || m.a.InboxLen() > 0) {
		hint = sFaint.Render("alt+↑ takes back what it has not read")
	}
	if m.statusText != "" {
		hint = sDim.Render(ansi.Truncate(m.statusText, max(w/2, 12), "…"))
	}
	line2 := spread(" "+joinFit(l2, sep, w-lipgloss.Width(hint)-3), hint, w)
	return line1 + "\n" + line2
}

// workOpen reports whether a task list or workflow is open.
func (m *model) workOpen() bool {
	todos, wf := m.a.State().Snapshot()
	if wf != nil && wf.Phase != "done" {
		return true
	}
	for _, t := range todos {
		if t.Status != "completed" {
			return true
		}
	}
	return false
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
