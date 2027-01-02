package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// convoExtra is more state for the conversation as it is printed.
type convoExtra struct {
	// toolHist is the main agent's last tool results, whole, for the
	// output viewer (ctrl+o), oldest first.
	toolHist []*toolEntry
	// pass counts the full window's renderings of the whole conversation;
	// drawing is set while it renders blocks, drawAt being the line the
	// block being rendered starts on. A tool block notes where it landed.
	pass    int
	drawing bool
	drawAt  int
	// progress is the last lines the running tool printed.
	progress []string
	// lastFoot is the last turn's closing line, plain: "✓ Checked · 3
	// files changed · 10m 4s".
	lastFoot string
	// flashLine is a line of the full window's conversation shown on a
	// band until flashUntil: where /search took the view.
	flashLine  int
	flashUntil time.Time
}

// toolsKept is how many tool results the output viewer keeps.
const toolsKept = 200

// toolEntry is a tool result kept whole, and where its block was last
// drawn in the full window.
type toolEntry struct {
	ev   *agent.Event
	pass int  // the rendering that drew it (0: none)
	line int  // its first line there
	rows int  // and how many lines it took
	cut  bool // its block leaves lines out ("… N more lines · ctrl+o")
}

// addTool keeps a tool result, dropping the oldest past toolsKept.
func (c *convoExtra) addTool(e *agent.Event) *toolEntry {
	ent := &toolEntry{ev: e}
	if len(c.toolHist) >= toolsKept {
		c.toolHist = append(c.toolHist[:0:0], c.toolHist[len(c.toolHist)-toolsKept+1:]...)
	}
	c.toolHist = append(c.toolHist, ent)
	return ent
}

// drew notes where a tool's block landed, when the full window is
// rendering the conversation.
func (c *convoExtra) drew(ent *toolEntry, s string) {
	if !c.drawing {
		return
	}
	ent.pass, ent.line, ent.rows = c.pass, c.drawAt, strings.Count(s, "\n")+1
	ent.cut = strings.Contains(ansi.Strip(s), "· ctrl+o")
}

// slimTool is a tool's event as its printed line needs it: the first lines of
// its diff and output and how many more there were, not a whole file read or
// written, kept for the session in every line on screen. A run of removed
// and added rows that goes past the first lines is kept to its end, so its
// rows pair and light the same words here as in ctrl+o, which has them all.
// A run of one kind only (a new file's lines) has nothing to pair, so it is
// cut as any other.
func slimTool(e agent.Event) agent.Event {
	const keepLines = diffFold
	if lines := strings.Split(e.Diff, "\n"); len(lines) > keepLines {
		keep := keepLines
		if changedRow(lines[keep-1]) && changedRow(lines[keep]) {
			from, to := keep-1, keep+1
			for from > 0 && changedRow(lines[from-1]) {
				from--
			}
			for to < len(lines) && changedRow(lines[to]) {
				to++
			}
			gone, came := false, false
			for _, l := range lines[from:to] {
				gone, came = gone || l[0] == '-', came || l[0] == '+'
			}
			if gone && came {
				keep = to
			}
		}
		if keep < len(lines) {
			e.Diff, e.DiffMore = strings.Join(lines[:keep], "\n"), len(lines)-keep
		}
	}
	if e.Tool == "verify" {
		if out, more, ok := slimVerify(e.Output); ok { // every check's line stays
			e.Output, e.OutMore = out, more
			return e
		}
	}
	switch {
	case e.Tool == "run_shell_command" || e.Tool == "verify" || e.Tool == "todo_write" || e.IsError:
		if lines := strings.Split(e.Output, "\n"); len(lines) > 2*keepLines {
			head, tail := lines[:keepLines], lines[len(lines)-keepLines:]
			e.Output = strings.Join(append(append(append([]string(nil), head...), ""), tail...), "\n")
			e.OutMore = len(lines) - 2*keepLines
		}
	default:
		e.Output = "" // its line shows the summary only
	}
	return e
}

// spaceFor gives a blank line where the conversation turns from the model's
// words to its tool calls or back, and records what comes next: the words
// read as paragraphs and the work as one group of lines.
func (m *model) spaceFor(k spaceKind) tea.Cmd {
	prev := m.lastKind
	m.lastKind = k
	if prev != kindOther && prev != k && !m.lastBlank { // never two blank lines in a row
		return m.emit(static(""))
	}
	return nil
}

func (m *model) onEvent(e agent.Event) tea.Cmd {
	if e.Hidden {
		return nil // for remote control's page only
	}
	e = drawableEvent(e)
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" || m.stopping {
			return nil // after Esc: what was on its way is not drawn
		}
		done := m.reasonDone()
		m.thinking = false
		m.live.WriteString(e.Text)
		return tea.Sequence(done, m.streamFeed(e.Text))
	case agent.EvReasoning:
		if e.Sub != "" || m.stopping {
			return nil
		}
		if m.live.Len() == 0 {
			m.thinking = true
		}
		return m.reasonFeed(e.Text)
	case agent.EvReplyDone:
		if e.Sub != "" {
			return nil
		}
		m.argsTool = nil
		done := m.reasonDone()
		m.live.Reset()
		m.thinking = false
		if e.Refusal != "" {
			// The model declined: what is not drawn yet of the reply is
			// dropped (the line that says why follows).
			m.stream = streamState{}
			return done
		}
		return tea.Sequence(done, m.streamFlush())
	case agent.EvToolArgs:
		if e.Sub != "" {
			return nil
		}
		ev := e
		first := m.argsTool == nil
		m.argsTool = &ev
		if first { // its reasoning, if any, is over: the model is writing the call
			done := m.reasonDone()
			m.thinking = false
			return done
		}
		return nil
	case agent.EvToolStart:
		m.argsTool = nil
		ev := e
		m.activeTool = &ev
		m.toolStart = time.Now()
		if e.Sub == "" {
			m.mainTool = e.Tool
			m.cv.progress = nil
			return m.reasonDone()
		}
	case agent.EvToolEnd:
		m.activeTool = nil
		if e.Tool == "memory" && e.Sub == "" && m.o.Memory != nil {
			m.o.MemoryCount = m.memoryCount() // a note the model saved or forgot counts at once
		}
		if e.Sub == "" {
			m.mainTool = ""
			m.argsTool = nil
			m.cv.progress = nil
			pics := e.Images // shown under the line; the line and ctrl+o keep none
			e.Images = nil
			made := e.Media // a line each under the call, pictures drawn as pics are (cloud.go)
			e.Media = nil
			full := e
			if m.lastTool == nil {
				m.cv.toolHist = nil // the conversation was cleared, and its outputs with it
			}
			m.lastTool = &full
			ent := m.cv.addTool(&full) // ctrl+o shows it whole
			if !e.Auto {
				m.toolCount++ // the model's calls; Kyro's own checks are not counted
			}
			ev := slimTool(e) // the printed line keeps only what it draws
			m.dirty()
			draw := func(w int) string {
				s := renderToolEnd(ev, w, false)
				m.cv.drew(ent, s)
				return s
			}
			var git tea.Cmd
			if !readOnlyTools[e.Tool] {
				git = m.gitChanged() // the sidebar's changed files and git state follow
			}
			if e.Tool == "workflow" && !e.IsError && phaseDivider(e.Display, max(m.width, 20)) != "" {
				// A phase divider stands apart from what is above and below it.
				var cmds []tea.Cmd
				if !m.lastBlank {
					cmds = append(cmds, m.emit(static("")))
				}
				cmds = append(cmds, m.emit(draw), m.emit(static("")))
				m.lastKind = kindOther
				return tea.Batch(tea.Sequence(cmds...), git)
			}
			gap := m.spaceFor(kindWork)
			var again tea.Cmd
			if e.IsError && cloud.IsTool(e.Tool) {
				again = m.cloudRefresh(false) // switched off, signed out: /model and the window follow
			}
			return tea.Batch(tea.Sequence(gap, m.emit(draw), m.emitPictures(pics), m.emitMedia(made)), git, again)
		}
		// A subagent's steps stay with it: the workflow panel shows what it
		// is on, the work view (Tab) every step. The conversation gets its
		// report, as the agent tool's result.
		return nil
	case agent.EvToolProgress:
		if e.Sub != "" {
			return nil
		}
		line := strings.TrimRight(untab(ansi.Strip(tools.TerminalText(e.Text))), " ")
		if strings.TrimSpace(line) == "" {
			return nil
		}
		m.cv.progress = append(m.cv.progress, line)
		if n := len(m.cv.progress); n > 2 {
			m.cv.progress = append(m.cv.progress[:0:0], m.cv.progress[n-2:]...)
		}
		return nil
	case agent.EvStats:
		if e.Sub != "" {
			// A subagent's figures are its own context's, which never fills
			// the conversation's: only how fast it writes is shown.
			m.stats.LiveTPS = e.Stats.LiveTPS
			return nil
		}
		m.stats = e.Stats
	case agent.EvNotice:
		if e.Sub != "" && (e.Level == "info" || e.Level == "ok" || e.Level == "") {
			return nil // a subagent's own news ("started with a clean context") is in the work view
		}
		if e.Sub == "" && isChecklistBlock(e.Text) {
			// Kyro's own count that ends the reply: a card (checklist.go).
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			return m.emit(func(w int) string { return renderChecklistBlock(e.Text, w) })
		}
		return m.emit(func(w int) string { return renderNotice(e, w) })
	case agent.EvGuide:
		m.guidesGiven[e.Summary]++
		return m.emit(func(w int) string { return renderGuide(e, w) })
	case agent.EvBackground:
		// Ends are worth a line; the running list shows the rest. An agent
		// the main agent was waiting for ends as its tool result instead.
		if e.Text != "" && e.Background != nil && !e.Background.Running && !e.Background.Inline {
			return tea.Batch(m.emit(func(w int) string { return renderNotice(e, w) }), m.wakeSoon())
		}
		return m.startTick()
	case agent.EvCompactProgress:
		if !m.running {
			return nil // a stopped call's last news
		}
		m.onCompactProgress(e.Compact)
		return m.startTick()
	case agent.EvGoal:
		return m.onGoal(e)
	case agent.EvCompacted:
		m.compact = nil
		title := compactTitle(m.compacting)
		if m.idleCompact {
			title = "Conversation compacted while nothing was happening"
		}
		// The screen starts again from the summary: everything before it is
		// in it, and the scrollback no longer holds what the model no longer
		// sees.
		blocks := []block{compactedBlock(title, e.Text, e.Output, e.Summary)}
		if kb := keptBlock(m.a.Messages(), m.textCalls()); kb != nil {
			// What the model still reads word for word stays on screen too:
			// after a finished turn, its last reply.
			blocks = append(blocks, func(int) string { return "" }, kb)
		}
		return m.clearScreenTo(blocks...)
	case agent.EvTurnEnd:
		m.argsTool = nil
		m.setSuggest(e.Suggest)
		m.stats = m.a.Stats()
		// What was streamed comes first, then why it stopped, then the
		// turn's closing lines.
		var first []tea.Cmd
		if f := m.streamFlush(); f != nil {
			first = append(first, f)
		}
		if m.stopping && !m.stopSaid {
			m.stopSaid = true
			first = append(first, m.say("Stopped. Tell Kyro what to do differently.", "warn"))
		}
		took := time.Since(m.turnStart) // tools.Took rounds it
		status := ""
		switch {
		case e.Unverified && m.agentAtWork():
			// an agent is still on the work: it is checked when its report comes
		case e.Unverified && e.NoChecks:
			status = "no checks"
		case e.ChecksFailed:
			status = "failing"
		case e.Unverified:
			status = "unchecked"
		case len(e.Evidence) > 0:
			status = "checked"
		}
		if !m.git.known {
			m.addChanges(e.Changed)
		}
		changed, evidence, still, calls, pics := e.Changed, strings.Join(e.Evidence, " · "), m.stillWorking(), m.toolCount, e.Pictures
		if len(e.Unpictured) > 0 && status != "" && status != "checked" {
			evidence = strings.TrimPrefix(evidence+" · not pictured yet: "+strings.Join(e.Unpictured, " and "), " · ")
		}
		root := m.o.Root
		m.cv.lastFoot = plainFoot(status, len(changed), took)
		// The closing lines are laid out when they are drawn, so they fit
		// the column they are drawn in, and again after a resize. The
		// turn's own figures come before the work still going on, so they
		// never read as that work's.
		closing := func(w int) string {
			var lines []string
			if ch := changedLine(changed, root, w-4); ch != "" {
				lines = append(lines, ch)
			}
			if foot := turnFoot(status, evidence, w); foot != "" {
				lines = append(lines, fit(foot, w-2))
			}
			if len(pics) > 0 {
				// The pictures as they were taken, which the reply's claims
				// of pictures go by.
				lines = append(lines, sDim.Render(fit("Pictures: "+strings.Join(pics, " · "), w-2)))
			}
			lines = append(lines, sDim.Render(turnMeta(calls, took)))
			if still != "" {
				lines = append(lines, fit(still, w-2))
			}
			return "  " + strings.Join(lines, "\n  ") + "\n"
		}
		gap := m.spaceFor(kindOther) // the closing lines stand apart from the reply
		var git tea.Cmd
		if m.full || m.o.Desktop {
			git = m.gitNow() // the sidebar's changed files and git state, as the turn left them
		}
		m.deskTurnEnded()
		return tea.Batch(append(first, gap, m.emit(closing), git)...)
	}
	return nil
}

// turnFoot is the turn's line about the checks: status is "checked",
// "failing", "unchecked", "no checks" or "" (none).
func turnFoot(status, evidence string, w int) string {
	// What proved part of the work is shown with a status that is not
	// checked too: the checks that passed, the pictures taken, what is
	// still to picture.
	more := ""
	if evidence != "" {
		more = " · " + evidence
	}
	switch status {
	case "no checks":
		return sDim.Render(truncate("Not checked · Kyro has no checks it can run here"+more, w-4))
	case "failing":
		return sWarn.Render("! Checks failing") + sDim.Render(" · the project's checks did not pass after the last change")
	case "unchecked":
		return sDim.Render(truncate("Not checked since the last change"+more, w-4))
	case "checked":
		return sOK.Render(glyphOK+" Checked") + sDim.Render(" · "+truncate(evidence, w-20))
	}
	return ""
}

// plainFoot is a turn's end in a few plain words, for a notification:
// "✓ Checked · 3 files changed · 10m 4s".
func plainFoot(status string, files int, took time.Duration) string {
	var parts []string
	switch status {
	case "no checks":
		parts = append(parts, "Not checked")
	case "failing":
		parts = append(parts, "! Checks failing")
	case "unchecked":
		parts = append(parts, "Not checked since the last change")
	case "checked":
		parts = append(parts, glyphOK+" Checked")
	}
	if files > 0 {
		parts = append(parts, countWord(files, "file changed", "files changed"))
	}
	return strings.Join(append(parts, tools.Took(took)), " · ")
}

// changedLine lists the files a turn changed with their line counts:
// "Changed 3 files · notes/cli.py +12 −3 · test_notes.py +20 · README.md +1".
// Each file is a link to it; the paths are root's.
func changedLine(cs []snapshot.Change, root string, width int) string {
	if len(cs) == 0 {
		return ""
	}
	head := sWhite.Render("Changed") + sDim.Render(" "+countWord(len(cs), "file", "files"))
	used := cellWidth(head)
	out := head
	for i, c := range cs {
		item := fileLink(root, c.Path, sLight.Render(drawableLine(c.Path)))
		switch {
		case c.Binary:
			item += sDim.Render(" binary")
		default:
			if c.Added > 0 {
				item += " " + sOK.Render(fmt.Sprintf("+%d", c.Added))
			}
			if c.Removed > 0 {
				item += " " + sBad.Render(fmt.Sprintf("−%d", c.Removed))
			}
		}
		sep := sFaint.Render(" · ")
		rest := ""
		if left := len(cs) - i - 1; left > 0 {
			rest = sDim.Render(fmt.Sprintf(" · and %d more", left))
		}
		if used+cellWidth(sep+item)+cellWidth(rest) > width && i > 0 {
			return out + sDim.Render(fmt.Sprintf(" · and %d more", len(cs)-i))
		}
		out += sep + item
		used += cellWidth(sep + item)
	}
	return out
}

func countWord(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// stillWorking says which background work the main agent started is still
// running as the turn ends: Kyro carries on when it ends.
func (m *model) stillWorking() string {
	var names []string
	jobs := false
	for _, it := range m.a.Background() {
		if it.Running && it.Owner == "" {
			switch {
			case it.Kind == "agent":
				names = append(names, fmt.Sprintf("agent %d (%s)", it.ID, it.Role))
			case it.Listens() != "":
				names, jobs = append(names, it.Name()+" ("+it.Listens()+")"), true
			default:
				names, jobs = append(names, it.Name()), true
			}
		}
	}
	if len(names) == 0 {
		return ""
	}
	tail := " · Kyro carries on when it ends · tab to watch"
	if jobs {
		tail += " · /jobs stop <n> ends a job"
	}
	return sAccent.Render("◈ Still working: ") + sLight.Render(strings.Join(names, ", ")) + sDim.Render(tail)
}

// wakeSoon checks shortly whether background work the main agent started has
// ended while no turn runs; several ends at once wake Kyro once.
func (m *model) wakeSoon() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return wakeMsg{} })
}

// wake starts a turn of Kyro's own so the main agent reads how its
// background work ended and carries on with the task it was part of: not
// while a turn, a question or a menu is open, not after the user stopped
// Kyro (until they write again), and only for work it was not told about.
func (m *model) wake() tea.Cmd {
	if m.running || m.noWake || m.connecting || m.ask != nil || m.perm != nil || m.work != nil || !m.a.HasModel() || !m.a.BackgroundEnded() {
		return nil
	}
	m.running = true
	m.agentTurn = true
	m.rcTurnBegin(len(m.a.Turns())) // Kyro's own turn goes on with the last one
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.turnID++
	m.stopping = false
	id := m.turnID
	a, b := m.a, m.bridge
	m.markTurn()
	note := m.emit(static(sDim.Render("  Kyro carries on with what that work was part of.")))
	m.lastKind = kindWork // the reply that follows stands apart from the note
	return tea.Sequence(note, tea.Batch(m.startTick(), func() tea.Msg {
		b.done(turnDoneMsg{err: a.Continue(ctx), id: id})
		return nil
	}))
}

// turnMeta is the line under a finished turn: its tool calls, when there
// were any, and its time.
func turnMeta(calls int, took time.Duration) string {
	if calls == 0 {
		return tools.Took(took)
	}
	return plural1(calls, "tool call", "tool calls") + " · " + tools.Took(took)
}
