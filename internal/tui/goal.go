package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The goal of /goal on the screen: its commands (status, pause, resume,
// clear), its section in the sidebar, its chip on the status bar and the
// lines that say how it goes.

// workingGoal is what is said to a /goal command that waits until Kyro has
// finished.
const workingGoal = "Kyro is working; /goal status, pause and clear work now, the rest once it has finished or you press Esc."

// goalSet is a goal still set: being agreed, active, paused or blocked.
func goalSet(g *tools.Goal) bool {
	return g != nil && (g.Status == "agreeing" || g.Status == "active" || g.Status == "paused" || g.Status == "blocked")
}

// cmdGoal runs /goal's own commands. It returns handled false for a goal's
// words, which go to the /goal command as they are.
func (m *model) cmdGoal(args string) (tea.Cmd, bool) {
	g := m.a.State().GoalSnapshot()
	word, isWord := agent.GoalWord(args)
	if strings.TrimSpace(args) == "" {
		if !goalSet(g) {
			return m.newGoal(g, args) // the command asks what should be true
		}
		word, isWord = "status", true
	}
	if !isWord {
		return m.newGoal(g, args)
	}
	switch word {
	case "status":
		var gap tea.Cmd
		if !m.lastBlank {
			gap = m.emit(static("")) // a block of its own
		}
		return tea.Sequence(gap, m.emit(m.goalStatusBlock(g))), true
	case "pause":
		switch {
		case g == nil:
			return m.say("No goal is set. /goal <what must be true when done> sets one.", "info"), true
		case g.Status == "paused":
			return m.say("The goal is paused already: /goal resume carries it on; /goal clear ends it.", "info"), true
		case !m.a.PauseGoal("you paused it"):
			return m.say("The goal is not running ("+goalStatusWord(g)+"): /goal status shows it.", "info"), true
		}
		// The turn stops first, so what it streamed comes before the notice.
		var stop tea.Cmd
		if m.running && m.agentTurn {
			stop = m.stop()
		}
		// The reports of agents still at work wait for the user's next
		// message, as after Esc, so no turn takes the goal on meanwhile.
		m.noWake = true
		return tea.Batch(stop, m.say("Goal paused: you paused it. /goal resume carries it on; /goal clear ends it.", "info")), true
	case "resume":
		_, wf := m.a.State().Snapshot()
		if no := agent.GoalResumeRefusal(g, wf, m.running); no != "" {
			return m.say(no, "info"), true
		}
		if m.running {
			return m.say(workingGoal, "warn"), true
		}
		return m.startGoalResume(), true
	case "clear":
		if g == nil {
			return m.say("No goal is set.", "info"), true
		}
		var stop tea.Cmd
		if m.running && m.agentTurn {
			stop = m.stop()
		}
		text, flow := m.a.ClearGoal()
		m.sideAt = time.Time{}
		if !flow {
			return tea.Batch(stop, m.say("Goal cleared: "+tools.FullStop(text), "ok")), true
		}
		a := m.a
		return tea.Batch(stop, m.say("Goal cleared: "+tools.FullStop(text)+" Its workflow stopped; the files stay as they are.", "ok"), func() tea.Msg {
			a.StopWorkflow("the user cleared the goal")
			return nil
		}), true
	}
	return nil, false
}

// newGoal checks /goal with a goal's words before the command runs: it
// waits for a turn to end, refuses words too long and a workflow of other
// work, and asks before it replaces a goal active, paused or blocked.
func (m *model) newGoal(g *tools.Goal, args string) (tea.Cmd, bool) {
	if m.running {
		return m.say(workingGoal, "warn"), true
	}
	if no := tools.GoalTooLongRefusal(args); no != "" {
		return m.say(no, "warn"), true
	}
	if _, wf := m.a.State().Snapshot(); tools.OtherWork(g, wf) {
		return m.say(tools.OtherWorkRefusal(wf, "set a goal"), "warn"), true
	}
	c := m.o.Commands["goal"]
	if c == nil || g == nil || g.Status != "active" && g.Status != "paused" && g.Status != "blocked" {
		return nil, false // set, or one that is over replaced, by the command
	}
	if m.a.Mode() == permission.Full {
		return tea.Sequence(m.say("Replaced the goal: "+tools.FullStop(g.Words()), "info"), m.startCommand(c, args)), true
	}
	m.pick = &picker{title: "A goal is set already: " + tools.FullStop(truncate(g.Words(), 80)) + " Replace it with this one?", items: []pickItem{
		{Label: "Replace it", Detail: "the current goal and its workflow stop; the files stay as they are", Value: true},
		{Label: "Keep the current goal", Value: false},
	}, onPick: func(it pickItem) tea.Cmd {
		if !it.Value.(bool) {
			return nil
		}
		return m.startCommand(c, args)
	}}
	return nil, true
}

// startGoalResume carries the goal on at once, as /goal resume asks.
func (m *model) startGoalResume() tea.Cmd {
	m.startWork()
	m.running = true
	m.agentTurn = true
	m.noWake = false
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.turnID++
	m.stopping = false
	id := m.turnID
	a, b := m.a, m.bridge
	return tea.Sequence(m.emit(func(w int) string { return renderUser("/goal resume", w) }), tea.Batch(m.startTick(), func() tea.Msg {
		b.done(turnDoneMsg{err: a.ResumeGoal(ctx), id: id})
		return nil
	}))
}

// goalStatusWord is a goal's status as people read it.
func goalStatusWord(g *tools.Goal) string {
	switch g.Status {
	case "agreeing":
		return "agreeing the criteria"
	case "not_met":
		return "not met"
	}
	return g.Status
}

// goalMark is the mark of a criterion as it stands: passed, failed, or not
// run since the last change.
func goalMark(c tools.Criterion) string {
	switch c.Now {
	case "pass":
		return sOK.Render(glyphOK)
	case "fail":
		return sWarn.Render(glyphFail)
	}
	return sFaint.Render("○")
}

// goalWorkflow says where the goal's work stands, for /goal status.
func goalWorkflow(g *tools.Goal, wf *tools.Workflow) string {
	switch {
	case tools.GoalOwns(g, wf) && wf.Phase == "done" && wf.Stopped != "":
		return "stopped in " + phaseName[wf.StoppedIn]
	case tools.GoalOwns(g, wf) && wf.Phase == "done":
		return "done"
	case tools.GoalOwns(g, wf):
		s := phaseName[wf.Phase]
		if wf.Phase == "fix" {
			s += fmt.Sprintf(", fix round %d of 3", wf.Round)
		}
		return s
	case g.BuildNow:
		return "built without a workflow"
	}
	return "none yet"
}

// goalStatusBlock is /goal status: the goal, where it stands, each
// criterion, its workflow and what it used.
func (m *model) goalStatusBlock(g *tools.Goal) block {
	if g == nil {
		return notice("No goal is set. /goal <what must be true when done> sets one.", "info")
	}
	_, wf := m.a.State().Snapshot()
	limit := m.a.GoalTurns()
	// The times are as they were when the user asked: a redraw of the block
	// later shows the same figures.
	now := time.Now()
	took := g.Took()
	return func(w int) string {
		const col = 12 // two spaces, the label, two spaces
		var b strings.Builder
		row := func(label, text string, paint func(string) string) {
			for i, l := range wrapLine(text, max(w-col-1, 10)) {
				lead := strings.Repeat(" ", col)
				if i == 0 && label != "" {
					lead = "  " + sDim.Render(fmt.Sprintf("%-10s", label))
				}
				b.WriteString(lead + paint(l) + "\n")
			}
		}
		white := func(s string) string { return sWhite.Render(s) }
		dim := func(s string) string { return sDim.Render(s) }
		row("Goal", plainText(g.Text), func(s string) string { return sWhite.Bold(true).Render(s) })
		var status string
		switch g.Status {
		case "active":
			auto := fmt.Sprintf("%d of %d automatic", g.AutoTurns, limit)
			if limit == 0 {
				auto = "automatic turns off"
			}
			status = fmt.Sprintf("active · running for %s · %s, %s", span(took), plural1(g.Turns, "turn", "turns"), auto)
		case "paused":
			status = "paused: " + tools.Clause(g.Why)
		case "blocked":
			status = "blocked: " + tools.Clause(g.Why) + ", tried: " + tools.Clause(g.Tried)
		case "met":
			status = "met " + span(now.Sub(g.Ended)) + " ago"
		case "not_met":
			status = "not met: " + tools.Clause(g.Why)
		case "stopped":
			status = "stopped: " + tools.Clause(g.Why)
		default:
			status = goalStatusWord(g)
		}
		row("Status", status, white)
		if len(g.Criteria) == 0 {
			row("Criteria", "none agreed yet", dim)
		} else {
			row("Criteria", fmt.Sprintf("%d of %d pass", g.Passing(), len(g.Criteria)), white)
			for _, c := range g.Criteria {
				when := "not run since the last change"
				switch {
				case c.Now != "" && now.Sub(c.At) < time.Second:
					when = "just now"
				case c.Now != "":
					when = span(now.Sub(c.At)) + " ago"
				}
				for _, l := range goalRow(c, "  ", when, max(w-col-1, 10)) {
					b.WriteString(strings.Repeat(" ", col) + l + "\n")
				}
			}
		}
		row("Workflow", goalWorkflow(g, wf), white)
		row("Tokens", kTokens(int(g.TokensSpent))+" since it was set", white)
		switch g.Status {
		case "active":
			row("", "/goal pause holds it · /goal clear ends it", dim)
		case "paused", "blocked":
			row("", "/goal resume carries it on · /goal clear ends it", dim)
		}
		return strings.TrimRight(b.String(), "\n")
	}
}

// goalShown is the goal the sidebar and the status bar show: one still set,
// or one that ended since the user last wrote.
func (m *model) goalShown() *tools.Goal {
	g := m.a.State().GoalSnapshot()
	switch {
	case goalSet(g):
		return g
	case g.Over() && g.Ended.After(m.sentAt):
		return g
	}
	return nil
}

// sideGoal is the sidebar's GOAL section.
func (m *model) sideGoal(g *tools.Goal, inner int) []string {
	right := span(g.Took())
	if limit := m.a.GoalTurns(); limit > 0 { // none are counted with them off
		right += fmt.Sprintf(" · %d/%d", g.AutoTurns, limit)
	}
	right = sDim.Render(right)
	switch g.Status {
	case "paused", "blocked":
		right = sWarn.Render(g.Status)
	case "agreeing":
		right = sDim.Render("agreeing")
	case "met", "not_met", "stopped":
		right = sDim.Render(span(g.Took()))
	}
	lines := []string{spread(sAccent.Bold(true).Render("GOAL"), right, inner)}
	text := wrapHang(sWhite.Bold(true).Render(plainText(g.Text)), inner, 0)
	if len(text) > 2 { // two lines, the second cut to say there is more
		text = append(text[:1], ansi.Truncate(text[1], inner-1, "")+sWhite.Bold(true).Render("…"))
	}
	lines = append(lines, text...)
	for i, c := range g.Criteria {
		if i == 6 {
			lines = append(lines, sFaint.Render(fmt.Sprintf("and %d more", len(g.Criteria)-i)))
			break
		}
		check := sLight.Render(truncate(c.Check, inner-2))
		if c.Now == "" {
			check = sFaint.Render(truncate(c.Check, inner-2))
		}
		lines = append(lines, goalMark(c)+" "+check)
	}
	why := map[string]string{"paused": "Paused", "blocked": "Blocked", "not_met": "Not met", "stopped": "Stopped"}[g.Status]
	switch {
	case g.Status == "met":
		lines = append(lines, sOK.Render(glyphOK)+" "+sWhite.Render("Met")+sDim.Render(" · "+span(g.Took())))
	case why != "":
		// Why, on two lines at most, under its mark.
		rows := wrapHang("■ "+why+": "+tools.Clause(g.Why), inner, 2)
		if len(rows) > 2 {
			rows = append(rows[:1], ansi.Truncate(rows[1], inner-1, "")+"…")
		}
		for _, r := range rows {
			lines = append(lines, sWarn.Render(r))
		}
	}
	return lines
}

// goalChip is the goal on the status bar ("" for none).
func (m *model) goalChip() string {
	g := m.goalShown()
	if g == nil {
		return ""
	}
	switch g.Status {
	case "active":
		return chip(fmt.Sprintf("◎ goal %d/%d", g.Passing(), len(g.Criteria)), cLight, cInfoBG)
	case "paused", "blocked":
		return chip("◎ goal "+g.Status, cWarn, cWarnBG)
	case "met":
		return chip("◎ goal met", cOK, cInfoBG)
	}
	return ""
}

// goalRow is a criterion's row in w columns: its mark and check, then what
// it proves and when it ran (none for ""), gap apart. A row too wide keeps
// the mark and the check on its first line and puts the rest on the next,
// under the check, still gap apart; only words too long for that line
// wrap.
func goalRow(c tools.Criterion, gap, when string, w int) []string {
	tail := sDim.Render(c.Proves)
	if when != "" {
		tail += gap + sFaint.Render(when)
	}
	if row := goalMark(c) + " " + sWhite.Render(c.Check) + gap + tail; lipgloss.Width(row) <= w {
		return []string{row}
	}
	var lines []string
	for i, l := range wrapHang(c.Check, w-2, 0) {
		lead := "  "
		if i == 0 {
			lead = goalMark(c) + " "
		}
		lines = append(lines, lead+sWhite.Render(l))
	}
	if lipgloss.Width(tail) <= w-2 {
		return append(lines, "  "+tail)
	}
	for _, l := range wrapHang(c.Proves, w-2, 0) {
		lines = append(lines, "  "+sDim.Render(l))
	}
	switch last := len(lines) - 1; {
	case when == "":
	case lipgloss.Width(lines[last]+gap+when) <= w:
		lines[last] += gap + sFaint.Render(when)
	default:
		lines = append(lines, "  "+sFaint.Render(when))
	}
	return lines
}

// goalMetCard is the card of a goal that is met: its figures, its words and
// each criterion, marked as it last ran.
func goalMetCard(g *tools.Goal) block {
	return func(w int) string {
		lines := []string{"  " + sOK.Render(glyphOK+" ") + sOK.Bold(true).Render("Goal met") + sDim.Render(strings.TrimPrefix(agent.GoalMetLine(g), "Goal met"))}
		for _, l := range wrapHang(sWhite.Render(plainText(g.Text)), max(w-6, 10), 0) {
			lines = append(lines, "    "+l)
		}
		for _, c := range g.Criteria {
			for _, l := range goalRow(c, "   ", "", max(w-6, 10)) {
				lines = append(lines, "    "+l)
			}
		}
		return strings.Join(lines, "\n")
	}
}

// onGoal shows how the goal goes: a faint line as Kyro starts an automatic
// turn, a notice for a retry and each change, the card when it is met,
// with an alert when it needs the user.
func (m *model) onGoal(e agent.Event) tea.Cmd {
	m.sideAt, m.statusAt = time.Time{}, time.Time{}
	g := e.Goal
	switch e.Summary {
	case "auto":
		// A turn of its own: its closing lines count from here, and
		// /rewind can go back to before it.
		m.turnStart, m.toolCount = time.Now(), 0
		if m.turnAt == nil {
			m.turnAt = map[int]int{}
		}
		m.turnAt[e.Turn] = m.dropped + len(m.printed)
		gap := m.spaceFor(kindOther)
		m.lastKind = kindWork // the reply that follows stands apart from the line
		text := e.Text
		return tea.Sequence(gap, m.emit(func(w int) string {
			return sDim.Render("  " + strings.Join(wrapLine(text, max(w-4, 10)), "\n  "))
		}))
	case "met":
		var cmds []tea.Cmd
		if !m.lastBlank {
			cmds = append(cmds, m.emit(static("")))
		}
		cmds = append(cmds, m.emit(goalMetCard(g)), m.alert("Goal met · "+m.folderName(), truncate(plainText(g.Text), 120)))
		return tea.Sequence(cmds...)
	}
	cmd := m.emit(func(w int) string { return renderNotice(e, w) })
	switch {
	case e.Summary == "blocked", e.Summary == "not_met", e.Summary == "paused" && e.Level == "warn":
		title := map[string]string{"blocked": "Goal blocked", "not_met": "Goal not met", "paused": "Goal paused"}[e.Summary]
		return tea.Batch(cmd, m.alert(title+" · "+m.folderName(), strings.TrimSpace(strings.TrimPrefix(e.Text, title+":"))))
	}
	return cmd
}
