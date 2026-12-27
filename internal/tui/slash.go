package tui

import (
	"context"
	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func (m *model) say(text string, level string) tea.Cmd {
	m.rcNotice(text, level, nil)
	if r := m.rc.cmd.res; r != nil && !m.deskQuiet(text) {
		r.said(text, level) // a page's command: the line goes with its result
	}
	m.rc.cover++
	defer func() { m.rc.cover-- }()
	return m.emit(func(w int) string { return renderNotice(agent.Event{Text: text, Level: level}, w) })
}

// noticeHint is what a line with a second sentence carries besides its
// text: the second sentence (what to do), the line's kind as a page reads
// it (code: no_model, connect_failed, signed_out) and what a page offers
// to mend it (action: {label, control} or {label, command, args}; nil
// for none).
type noticeHint struct {
	hint, code string
	action     map[string]any
}

// sayHint is say with a second sentence of what to do on a faint line of
// its own under the first: the two are never glued into one, here or on
// a page, which gets one notice with text and hint apart.
func (m *model) sayHint(text, level string, h noticeHint) tea.Cmd {
	extra := map[string]any{}
	if h.hint != "" {
		extra["hint"] = h.hint
	}
	if h.code != "" {
		extra["code"] = h.code
	}
	if h.action != nil {
		extra["action"] = h.action
	}
	m.rcNotice(text, level, extra)
	if r := m.rc.cmd.res; r != nil {
		r.said(text, level)
		if h.hint != "" {
			r.said(h.hint, "info")
		}
	}
	m.rc.cover++
	defer func() { m.rc.cover-- }()
	return m.emit(func(w int) string {
		s := renderNotice(agent.Event{Text: text, Level: level}, w)
		if h.hint == "" {
			return s
		}
		var lines []string
		for _, l := range strings.Split(wrap(drawable(h.hint), w-5), "\n") {
			lines = append(lines, "    "+sDim.Render(strings.TrimRight(l, " ")))
		}
		return s + "\n" + strings.Join(lines, "\n")
	})
}

func (m *model) slash(text string) tea.Cmd {
	name, args, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	args = strings.TrimSpace(args)
	if name == "goal" {
		if cmd, handled := m.cmdGoal(args); handled {
			return cmd
		}
	}
	if c, ok := m.o.Commands[name]; ok && !hidesScreenCommand(c) {
		if m.running {
			if r := m.rc.cmd.res; r != nil {
				r.refuse("Kyro is working; wait for it to finish or press Esc first.")
			}
			return m.say("Kyro is working; wait for it to finish or press Esc first.", "warn")
		}
		return m.startCommand(c, args)
	}
	if strings.HasPrefix(name, "skill:") {
		return m.startSkill(strings.TrimPrefix(name, "skill:"), args, text)
	}
	switch name {
	case "help", "?":
		return m.emit(m.helpBlock())
	case "exit", "quit":
		return m.quitOrWarn("/exit")
	case "mode":
		return m.cmdMode(args)
	case "effort":
		if args == "" {
			return m.effortPicker(false)
		}
		for _, it := range m.effortItems() {
			if it.Value == args || (args == "off" && it.Value == "none") {
				line := m.setEffort(it.Value.(string))
				return tea.Batch(m.say(line, "ok"), m.waveOn())
			}
		}
		return m.say("Unknown level "+args+". This model takes: "+strings.Join(m.effortNames(), ", ")+".", "warn")
	case "config", "settings":
		return m.cmdConfig()
	case "ultracode", "filter":
		return m.cmdSwitch(name, args)
	case "agents":
		return m.cmdAgents(args)
	case "model":
		return m.cmdModel(args)
	case "connect":
		return tea.Sequence(m.cmdConnect(), m.offerSignIn()) // a Kyro console with neither a key nor a sign-in is offered both
	case "context":
		return m.emit(static(m.contextView()))
	case "compact":
		if m.running {
			return m.say("Wait for Kyro to finish first.", "warn")
		}
		if len(m.a.Messages()) < 4 {
			return m.say("Nothing to compact yet: the conversation is still short.", "info")
		}
		a := m.a
		m.running = true
		m.compacting = true
		m.stopping = false
		m.started = time.Now()
		m.turnStart = time.Now()
		m.turnID++
		id := m.turnID
		ctx, cancel := context.WithCancel(context.Background())
		m.cancel = cancel // Esc stops it; nothing changes then
		b := m.bridge
		return tea.Batch(m.startTick(), func() tea.Msg {
			err := a.Compact(ctx, args)
			if ctx.Err() != nil {
				err = nil
			}
			b.done(turnDoneMsg{err: err, id: id})
			return nil
		})
	case "host":
		return m.cmdHost(args)
	case "undo":
		if m.running {
			return m.say("Wait for Kyro to finish first.", "warn")
		}
		msg, err := m.a.Undo()
		if err != nil {
			if strings.Contains(err.Error(), "nothing to undo") {
				return m.say("Nothing to undo yet.", "info")
			}
			return m.say("Cannot undo: "+err.Error(), "error")
		}
		return m.say(msg, "ok")
	case "redo":
		if m.running {
			return m.say("Wait for Kyro to finish first.", "warn")
		}
		msg, err := m.a.Redo()
		if err != nil {
			return m.say("Cannot redo: "+err.Error(), "info")
		}
		return m.say(msg, "ok")
	case "rewind":
		return m.cmdRewind()
	case "repomap":
		return m.cmdRepoMap(args)
	case "diff":
		return m.cmdDiff(args)
	case "worktree", "worktrees":
		return m.cmdWorktree(args)
	case "fork":
		return m.cmdFork()
	case "reload":
		return m.cmdReload()
	case "new", "clear":
		if m.running {
			return m.say("Wait for Kyro to finish first.", "warn")
		}
		return m.newConversation()
	case "resume":
		return m.cmdResume()
	case "copy":
		return m.cmdCopy(args)
	case "btw":
		return m.cmdAside(args)
	case "hotkeys", "keys":
		return m.cmdHotkeys()
	case "debug":
		return m.cmdDebug()
	case "terminal-setup":
		return m.say(terminalSetup(), "info")
	case "search", "find":
		return m.cmdSearch(args)
	case "name", "rename":
		name := strings.TrimSpace(args)
		if name == "" {
			return m.say("Give it a name: /name fix the login bug", "info")
		}
		m.a.NameSession(name)
		m.sessName = name
		return m.say("This session is called “"+name+"”: /resume finds it by that name.", "ok")
	case "export":
		return m.cmdExport(args)
	case "memory":
		return m.cmdMemory()
	case "instructions":
		return m.cmdInstructions()
	case "mcp":
		return m.cmdMCP(args)
	case "skills", "hooks", "plugins":
		return m.extView(name)
	case "jobs":
		return m.cmdJobs(args)
	case "bench":
		return m.cmdBench(args)
	case "remote-control", "rc":
		return m.cmdRemote(args)
	}
	if r := m.rc.cmd.res; r != nil {
		r.refuse("Unknown command /" + name + ".")
	}
	return m.say("Unknown command /"+name+". Type / to see them all.", "warn")
}

// cmdJobs lists the background jobs and agents, and the bench, or stops
// one.
func (m *model) cmdJobs(args string) tea.Cmd {
	if rest, ok := strings.CutPrefix(args, "stop"); ok {
		switch strings.TrimSpace(rest) {
		case "all":
			stopped := m.a.StopAllBackground()
			var names []string
			for _, it := range stopped {
				names = append(names, it.Name())
			}
			if b := m.stopBench(); b != "" {
				names = append(names, b)
			}
			if len(names) == 0 {
				return m.say("Nothing is running: no job or agent to stop.", "info")
			}
			return m.say("Stopping "+strings.Join(names, ", ")+".", "ok")
		case "bench":
			if b := m.stopBench(); b != "" {
				return m.say("Stopping "+b+". Its result comes here once it has stopped.", "ok")
			}
			return m.say("No bench is running.", "info")
		}
		var id int
		if _, err := fmt.Sscan(strings.TrimLeft(strings.TrimSpace(rest), "jobagent #"), &id); err != nil {
			return m.say("Give the number to stop, as /jobs shows it: /jobs stop 3, /jobs stop bench, or /jobs stop all.", "warn")
		}
		it, err := m.a.StopBackground(id)
		if err != nil {
			return m.say(err.Error()+".", "warn")
		}
		if !it.Running {
			return m.say(fmt.Sprintf("%s had already ended (%s).", it.Name(), it.State), "info")
		}
		return m.say("Stopping "+it.Name()+" ("+it.Label+").", "ok")
	}
	items := m.background()
	bs, hasBench := m.benchNow()
	if len(items) == 0 && !hasBench {
		return m.say("No background jobs or agents.", "info")
	}
	var b strings.Builder
	for _, it := range items {
		b.WriteString("  " + truncate(it.ScreenLine(), m.width-4) + "\n")
		if it.Kind == tools.KindShell {
			b.WriteString("  " + sDim.Render(it.Log) + "\n")
		}
	}
	if hasBench {
		b.WriteString("  " + truncate(benchLine(bs), m.width-4) + "\n")
		if bs.Dir != "" {
			b.WriteString("  " + sDim.Render(tildify(bs.Dir)) + "\n")
		}
	}
	b.WriteString(sDim.Render("  /jobs stop <number> stops one · /jobs stop all stops every one running") + "\n")
	if hasBench && bs.Running() {
		b.WriteString(sDim.Render("  /jobs stop bench stops the bench") + "\n")
	}
	return m.emit(static(b.String()))
}

// setMode switches the permission mode, saves it (Bypass never is: it is
// for one session), and says what it means, so the latest line on screen
// never describes a mode that is gone. Turning Bypass on shows a toast
// above the message box that fades, and keeps one faint line in the
// conversation; turning it off keeps one faint line too.
func (m *model) setMode(md permission.Mode) tea.Cmd {
	was := m.a.Mode()
	m.a.SetMode(md)
	if m.o.SaveMode != nil {
		m.o.SaveMode(md)
	}
	m.statusAt = time.Time{} // the pill changes at once
	switch {
	case md == permission.Full:
		m.bp.toastAt, m.bp.seen = m.bp.clock(), m.a.UnaskedCalls()
		if was == permission.Full {
			return m.startTick() // chosen again: the toast shows again
		}
		return tea.Batch(m.emit(faintLine("Bypass on")), m.startTick())
	case was == permission.Full:
		m.bp.toastAt = time.Time{}
		return m.emit(faintLine("Bypass off"))
	case md == permission.Auto:
		return m.say("Auto: free hand in the project; asks before deleting, pushing, stopping or system changes.", "ok")
	}
	return m.say("Ask: reads freely; asks before every edit and any command that can change something.", "ok")
}

// firstModePicker asks a first start which mode to use and keep as the
// default: Ask or Auto, as kyro setup asks. Bypass is never a default; a
// line says how to use it for a session. A session started in Bypass
// (--mode bypass) keeps it: the pick is saved as the default only.
func (m *model) firstModePicker() tea.Cmd {
	sel := 0
	if m.a.Mode() == permission.Auto {
		sel = 1
	}
	m.pick = &picker{title: "How much should Kyro ask you? (Shift+Tab changes it any time)", sel: sel, wrap: true, items: []pickItem{
		{"Ask", "reads freely; asks before every edit and any command that can change something", permission.Ask},
		{"Auto", "free hand; asks before deleting, pushing, stopping, system changes", permission.Auto},
	}, note: "Bypass is for one session at a time: Shift+Tab or /mode bypass.", onPick: func(it pickItem) tea.Cmd {
		md := it.Value.(permission.Mode)
		if m.a.Mode() == permission.Full {
			if m.o.SaveMode != nil {
				m.o.SaveMode(md)
			}
			return m.say(it.Label+" is your default from the next session; this one stays in Bypass.", "ok")
		}
		return m.cmdMode(md.String())
	}}
	return nil
}

// bypassDetail says what Bypass is, for the mode pickers.
const bypassDetail = "tools and commands run unasked; its questions and plans still come to you; this session only"

func (m *model) cmdMode(args string) tea.Cmd {
	if md, ok := permission.ParseMode(args); ok {
		return m.setMode(md)
	}
	return m.modePicker("Permission mode")
}

// modePicker offers Ask, Auto and Bypass, starting on the mode in use; the
// choice is used now and saved as the default.
func (m *model) modePicker(title string) tea.Cmd {
	sel := map[permission.Mode]int{permission.Ask: 0, permission.Auto: 1, permission.Full: 2}[m.a.Mode()]
	m.pick = &picker{title: title, sel: sel, wrap: true, items: []pickItem{
		{"Ask", "reads freely; asks before every edit and any command that can change something", permission.Ask},
		{"Auto", "free hand; asks before deleting, pushing, stopping, system changes", permission.Auto},
		{"Bypass", bypassDetail, permission.Full},
	}, onPick: func(it pickItem) tea.Cmd {
		return m.cmdMode(it.Value.(permission.Mode).String())
	}}
	return nil
}

// cmdModel is /model as typed: a pick from it never goes back to /settings,
// whatever an earlier visit there left behind.
func (m *model) cmdModel(args string) tea.Cmd {
	m.fromSettings = false
	return tea.Batch(m.modelPicker(args, false), m.rcModelsRefresh())
}

// modelPicker lists the models for /model (args "vision": the vision
// model's list; "subagents": the subagent model's). fromSettings: it was
// opened from the Model or Vision model row of /settings, which is all the
// pick is for, as Settings has rows of its own for the others; /model asks
// what the model picked is for.
func (m *model) modelPicker(args string, fromSettings bool) tea.Cmd {
	switch args {
	case "sub", "subagent", "subagents", "helpers":
		return m.subModelPicker()
	}
	vision := args == "vision"
	o := m.o
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		choices := o.ListModels(ctx)
		if len(choices) == 0 {
			return funcMsg(func(m *model) tea.Cmd { return m.pickRefused(m.say("No models found. Check /connect.", "warn")) })
		}
		cur := m.a.Model()
		title := "Choose a model"
		if vision {
			title = "Choose the vision model (looks at screenshots when the main model cannot)"
		}
		inUse := func(c ModelChoice) bool { return c.Provider == cur.Provider && c.Info.ID == cur.Info.ID }
		if vision {
			s := m.o.Settings
			inUse = func(c ModelChoice) bool {
				return c.Provider == s.VisionModel.Provider && c.Info.ID == s.VisionModel.Model
			}
		}
		p := m.modelPick(title, choices, inUse)
		if vision {
			// The vision model starts no subagents: their column goes.
			for i := range p.cells {
				p.cells[i].Cols[colSubagents] = ""
			}
		}
		p.onPick = func(it pickItem) tea.Cmd {
			c := it.Value.(ModelChoice)
			switch {
			case vision:
				return m.useVision(c, choices)
			case fromSettings:
				return m.useMain(c, choices)
			}
			return m.useFor(c, choices)
		}
		return pickerMsg(p)
	}
}

// notLoadedLine says that a model offered is not loaded, and which models
// of its server are.
func notLoadedLine(c ModelChoice, choices []ModelChoice) string {
	var same []provider.ModelInfo
	for _, o := range choices {
		if o.Provider == c.Provider {
			same = append(same, o.Info)
		}
	}
	return provider.NotLoadedLine(c.Info.ID, provider.LoadedModels(same))
}

// terminalSetup is how to make Shift+Enter a new line in this terminal.
func terminalSetup() string {
	if t := TerminalSetupText(); t != "" {
		return t
	}
	return "Kyro does not know this terminal: ctrl+j, or \\ then Enter, make a new line everywhere."
}

// contextNote is a model's figures after its name: " · 1M context · tools".
func contextNote(i provider.ModelInfo) string {
	return " · " + i.Summary()
}

func (m *model) cmdConnect() tea.Cmd {
	o := m.o
	w := m.width
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows := o.Connections(ctx)
		var b strings.Builder
		b.WriteString(sBold.Render("Connections") + sDim.Render("  checked "+time.Now().Format("15:04")) + "\n\n")
		for _, r := range rows {
			dot := sOK.Render("●")
			if !r.OK {
				dot = sDim.Render("○")
			}
			fmt.Fprintf(&b, "%s %-14s %-20s %-34s %8s   %s\n", dot, r.Name, r.Kind, truncate(r.Address, 34), r.Ping, r.Account)
			if r.Detail != "" {
				b.WriteString("  " + sDim.Render(r.Detail) + "\n")
			}
		}
		b.WriteString("\n" + sDim.Render("Add or change a server or key: /settings → Servers and keys. Keys live in "+config.KeyStore()+"."))
		return printMsg(boxLook{border: cLine, width: max(w-4, 40), padX: 2, padY: 1}.draw(b.String()))
	}
}

// contextWaits is how many of the latest waits /context shows.
const contextWaits = 5

func (m *model) contextView() string {
	r := m.a.Context()
	w := max(m.width-8, 40)
	barW := w
	seg := func(n int, c lipgloss.TerminalColor) string {
		if r.Window == 0 || n <= 0 {
			return ""
		}
		k := n * barW / r.Window
		if k == 0 {
			k = 1
		}
		return lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", k))
	}
	used := seg(r.System, cLight) + seg(r.Summary, cWarn) + seg(r.Conversation, cAccent) + seg(r.ToolOutput, cOrange)
	free := barW - cellWidth(used)
	bar := used + sDim.Render(strings.Repeat("░", max(free, 0)))
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s of %s used %s\n\n", sBold.Render("Context"), kTokens(r.Used), kTokens(r.Window), sDim.Render(fmt.Sprintf("· %s · compacts at %s", map[bool]string{true: "window read from the server", false: "window capped in /settings"}[m.o.Settings.ContextLimit == 0], kTokens(r.CompactAt))))
	b.WriteString(bar + "\n\n")
	row := func(c lipgloss.TerminalColor, name string, n int) {
		fmt.Fprintf(&b, "%s %-28s %8s\n", lipgloss.NewStyle().Foreground(c).Render("■"), name, sDim.Render(kTokens(n)))
	}
	row(cLight, "System prompt, tools, notes", r.System)
	row(cWarn, "Summary of earlier turns", r.Summary)
	row(cAccent, "Conversation", r.Conversation)
	row(cOrange, "Tool output", r.ToolOutput)
	row(cDim, "Free", r.Free)
	if r.CachePct > 0 {
		fmt.Fprintf(&b, "\n%s %d%% of the last prompt came from the server's cache\n", sBold.Render("Prompt cache"), r.CachePct)
	}
	gap := "\n"
	if r.CachePct > 0 {
		gap = ""
	}
	if name := m.notesInUse(); name != "" {
		fmt.Fprintf(&b, "%s%s %s\n", gap, sBold.Render("Instructions"), agent.NotesShown(name))
		gap = ""
	}
	if m.a.HasModel() {
		mm := m.a.Model()
		fmt.Fprintf(&b, "%s%s %s\n", gap, sBold.Render("Model"), drawableLine(mm.Info.Shown())+contextNote(mm.Info))
		gap = ""
	}
	if line := m.a.PlanLine(); line != "" {
		fmt.Fprintf(&b, "%s%s %s\n", gap, sBold.Render("Server"), line)
		gap = ""
	}
	if m.a.HasModel() {
		// How many subagents run at once and where.
		fmt.Fprintf(&b, "%s%s %s\n", gap, sBold.Render("Subagents"), m.subagentsLine(false))
		gap = ""
	}
	if line := m.a.SandboxLine(); line != "" {
		fmt.Fprintf(&b, "%s%s %s\n", gap, sBold.Render("Sandbox"), drawableLine(line))
	}
	if waits := m.a.RecentWaits(contextWaits); len(waits) > 0 {
		// Why agents waited, the latest first, so a wait can be read back.
		b.WriteString(sBold.Render("Waited") + "\n")
		for _, wt := range waits {
			who := "the main conversation"
			if wt.Agent != "main" {
				who = "the " + wt.Agent
			}
			fmt.Fprintf(&b, "  %s  %s, %s: %s\n", sDim.Render(wt.At.Format("15:04:05")), who, span(wt.Took), wt.Why)
		}
	}
	if len(r.Largest) > 0 {
		fmt.Fprintf(&b, "%s %s\n", sBold.Render("Largest items"), strings.Join(r.Largest, "   "))
	}
	b.WriteString(sDim.Render("\n/compact now · /compact keep <what to keep in full>"))
	return lipgloss.NewStyle().Padding(0, 2).Render(b.String())
}

func (m *model) cmdResume() tea.Cmd {
	list := session.List(m.o.SessionsDir)
	if len(list) == 0 {
		return m.say("No earlier sessions in this project.", "info")
	}
	texts := map[string]string{}
	var items []pickItem
	for _, s := range list {
		texts[s.Path] = strings.ToLower(s.Title + "\n" + s.Text)
		items = append(items, pickItem{Label: s.Title, Detail: s.Started.Format("Mon 2 Jan 15:04") + " · " + plural(s.Turns, "turn"), Value: s.Path})
	}
	match := func(it pickItem, q string) bool {
		t := texts[it.Value.(string)]
		for _, w := range strings.Fields(strings.ToLower(q)) {
			if !strings.Contains(t, w) {
				return false
			}
		}
		return true
	}
	m.pick = &picker{title: "Open an earlier session", items: items, filter: true, match: match, labelMax: 60,
		keys: []pickKey{
			{key: "ctrl+r", label: "rename", do: func(it pickItem) tea.Cmd { return m.renameSession(it.Value.(string), it.Label) }},
			{key: "ctrl+d", label: "delete", do: func(it pickItem) tea.Cmd { return m.deleteSession(it.Value.(string), it.Label) }},
		},
		onPick: func(it pickItem) tea.Cmd {
			if m.running {
				return m.say("Wait for Kyro to finish first.", "warn")
			}
			agents := runningAgents(m.a.Background())
			msg, err := m.o.Resume(it.Value.(string))
			if err != nil {
				return m.say("Cannot open it: "+err.Error(), "error")
			}
			// Only the reopened conversation stays on screen.
			git := m.clearConversation()
			m.rcReset("reopened")
			if h := m.reopenedHistory(); h != nil {
				m.printed = append(m.printed, h)
			}
			m.printed = append(m.printed, notice(msg+stoppedNote(agents), "ok"))
			return tea.Batch(m.reflow(), git)
		}}
	return nil
}

// cmdMemory is /memory: what Kyro remembers about this project and its
// user, newest first, to add to, change or delete from.
func (m *model) cmdMemory() tea.Cmd {
	if m.o.MemDir == "" {
		return m.say(memoryNote(m.o.MemoryCount), "info")
	}
	notes := tools.MemoryNotes(m.o.MemDir)
	items := []pickItem{{Label: "+ Add a memory", Detail: "something Kyro should keep in mind here", Value: ""}}
	for i := len(notes) - 1; i >= 0; i-- {
		n := notes[i]
		items = append(items, pickItem{Label: truncate(firstLineOf(n.Text), 70), Detail: n.Saved.Format("2 Jan 15:04"), Value: n.ID})
	}
	title := fmt.Sprintf("Memory · %s for this project · enter to add, change or delete", plural(len(notes), "note"))
	m.pick = &picker{title: title, items: items, labelMax: 72, onPick: func(it pickItem) tea.Cmd {
		id := it.Value.(string)
		if id == "" {
			return m.memoryEdit("", "")
		}
		for _, n := range notes {
			if n.ID == id {
				return m.memoryActions(n)
			}
		}
		return nil
	}}
	return nil
}

// memoryActions asks what to do with one note.
func (m *model) memoryActions(n tools.MemoryNote) tea.Cmd {
	m.pick = &picker{title: "Memory · " + truncate(drawableLine(n.Text), max(m.width-20, 30)), items: []pickItem{
		{Label: "Change it", Detail: "edit the text", Value: "edit"},
		{Label: "Delete it", Detail: "Kyro forgets it", Value: "delete"},
		{Label: "Back", Detail: "to the list", Value: "back"},
	}, onPick: func(it pickItem) tea.Cmd {
		switch it.Value.(string) {
		case "edit":
			return m.memoryEdit(n.ID, n.Text)
		case "delete":
			m.pick = &picker{title: "Delete this memory? " + truncate(drawableLine(n.Text), max(m.width-30, 30)), items: []pickItem{
				{Label: "Delete it", Value: true}, {Label: "Keep it", Value: false},
			}, onPick: func(it pickItem) tea.Cmd {
				if !it.Value.(bool) {
					return m.cmdMemory()
				}
				if _, err := tools.DeleteMemoryNote(m.o.MemDir, n.ID); err != nil {
					return m.say("Cannot delete it: "+err.Error(), "error")
				}
				return m.memoryChanged("Memory deleted: " + truncate(n.Text, 80))
			}}
			return nil
		}
		return m.cmdMemory()
	}}
	return nil
}

// memoryEdit asks for a note's text: a new one, or a change to one.
func (m *model) memoryEdit(id, text string) tea.Cmd {
	label := "New memory"
	if id != "" {
		label = "Change this memory"
	}
	m.input = &inputState{label: label, hint: "one or two sentences · enter saves · esc cancels", text: drawableLine(text), onSubmit: func(v string) tea.Cmd {
		v = strings.TrimSpace(v)
		if v == "" {
			return m.cmdMemory()
		}
		var err error
		if id == "" {
			_, err = tools.SaveMemoryNote(m.o.MemDir, v)
		} else {
			_, err = tools.UpdateMemoryNote(m.o.MemDir, id, v)
		}
		if err != nil {
			return m.say("Cannot save it: "+err.Error(), "error")
		}
		what := "Memory saved: "
		if id != "" {
			what = "Memory changed: "
		}
		return m.memoryChanged(what + truncate(v, 80))
	}}
	return nil
}

// memoryChanged says what changed and has the model see the notes as they
// are now, from its next reply.
func (m *model) memoryChanged(text string) tea.Cmd {
	m.o.MemoryCount = len(tools.MemoryNotes(m.o.MemDir))
	if m.o.Reload != nil && !m.running {
		if res, err := m.o.Reload(); err == nil {
			m.o.Commands, m.o.NotesName, m.o.MemoryCount = res.Commands, res.NotesName, res.MemoryCount
		}
	}
	m.stats = m.a.Stats()
	return m.say(text, "ok")
}

// memoryNote says how many notes there are and where they live, under
// Kyro's home folder ($KYRO_HOME when set).
func memoryNote(n int) string {
	return fmt.Sprintf("%s for this project. Kyro saves new ones with save_memory; they live in %s.", plural(n, "memory note"), tildify(config.Path("memory")))
}

// newlineKeys are the keys that make a new line in the message here, how
// to say it, and a condition to say on a row of its own under that: Windows
// tells Shift+Enter apart, a Mac's Option is Meta only when the terminal is
// set so.
func newlineKeys(goos string) (keys, what, note string) {
	switch goos {
	case "windows":
		return "shift+enter, ctrl+j", "new line (or \\ then enter)", ""
	case "darwin":
		return "ctrl+j", "new line (or \\ then enter)", "option+enter only with Option as Meta"
	}
	return "ctrl+j, alt+enter", "new line (or \\ then enter)", ""
}

// newlineOS is the system /help and /hotkeys name the new-line keys of.
var newlineOS = runtime.GOOS

// newlineHere is the keys that make a new line on this system and what to
// say of them, for /help and /hotkeys.
func newlineHere() (keys, what, note string) { return newlineKeys(newlineOS) }

// pasteKeys is the key that attaches a picture: on Windows also alt+v, as
// the terminals there keep ctrl+v for their own paste.
func pasteKeys(goos string) string {
	if goos == "windows" {
		return "ctrl+v, alt+v"
	}
	return "ctrl+v"
}

// helpBlock is /help: the keys and the commands, each meaning at its
// column. A meaning too long for the window goes on under itself there, so
// every row fits beside the sidebar and on a narrow window.
func (m *model) helpBlock() block {
	nl, nlWhat, nlNote := newlineHere()
	keys := [][2]string{{"enter", "send; while Kyro works, it reads it at its next step"}, {"tab", "while Kyro works: keep the message for after this turn; empty input: the suggestion, or the work"},
		{"↑ (empty box) or alt+↑", "take back what Kyro has not read yet, to change or drop it"}, {nl, nlWhat}}
	if nlNote != "" {
		keys = append(keys, [2]string{"", nlNote})
	}
	keys = append(keys, [][2]string{{"shift+tab", "cycle the mode: Ask, Auto, Bypass"},
		{"@", "attach a file: type part of its name, tab or enter picks it; @file#20-45 for some lines"}, {"!command", "run a shell command yourself; Kyro sees the output (!! keeps it from Kyro)"},
		{"ctrl+g", "write the message in your own editor"}, {pasteKeys(runtime.GOOS), "attach a picture from the clipboard, or paste its text"}, {"drop a picture", "its path becomes an attachment"},
		{"ctrl+z / ctrl+]", "undo / redo a change to the message (ctrl+_ undoes too)"}, {"ctrl+y", "put back the text ctrl+k, ctrl+u or ctrl+w cut"},
		{"esc", "stop Kyro"}, {"esc esc", "go back to before an earlier message (/rewind)"},
		{answerNowKey, "while the reply thinks on a Kyro console: end the thinking and answer now"},
		{"ctrl+o", "tool outputs in full (newest first; ← → for others)"}, {"ctrl+t", "show or hide the thinking"}, {"ctrl+l", "redraw the whole screen at once"},
		{"up / down", "earlier messages"}, {"ctrl+r", "search earlier messages"}, {"ctrl+c twice, ctrl+d", "quit"}}...)
	if m.full {
		keys = append(keys, [2]string{"pgup / pgdn", "scroll the conversation a page"}, [2]string{"shift+↑ / shift+↓", "scroll it a line (the mouse wheel: three, with alt fifteen)"},
			[2]string{"ctrl+home / ctrl+end", "its start / back to its end"}, [2]string{"ctrl+↑ ctrl+↓", "your earlier / later messages (bind your own in keybindings.json)"},
			[2]string{"drag", "select text in the conversation; letting go copies it (past the top or bottom it scrolls)"},
			[2]string{"click", "open a link; on the scrollbar, jump there (drag it to scroll)"},
			[2]string{selectHint(), "the terminal's own selection, sidebar and all"})
	}
	all := m.menuAll() // the work commands and the screen's own, read now and not while drawing
	nameW := menuNameWidth(all)
	type section struct {
		title, note string
		rows        [][2]string
	}
	sections := []section{{title: "Work commands", note: "(instruction files; add your own in .kyro/commands/)"}}
	for _, c := range all {
		if c.Group == "WORK" || c.Group == "YOURS" {
			desc := c.Desc
			if own := m.o.Commands[c.Name]; c.Name == "goal" && own != nil && own.Source == "built-in" {
				desc = "Work until what you agree is true · /goal status, pause, resume, clear"
			}
			sections[0].rows = append(sections[0].rows, [2]string{c.Name, desc})
		}
	}
	for _, group := range []struct{ key, title string }{{"SESSION", "Session"}, {"PROJECT", "Project"}, {"SETTINGS", "Settings"}} {
		sec := section{title: group.title}
		for _, s := range m.screenCommands() {
			if s.Group == group.key {
				sec.rows = append(sec.rows, [2]string{s.Name, s.Desc})
			}
		}
		sections = append(sections, sec)
	}
	return func(w int) string {
		var b strings.Builder
		row := func(lead string, col int, what string) { hangRows(&b, lead, col, what, w, nil) }
		b.WriteString("  " + sBold.Render("Keys") + "\n")
		const keyW = 21 // the longest key and a space: two before its meaning
		for _, k := range keys {
			lead := "    " + sAccent.Render(fmt.Sprintf("%-*s", keyW, k[0])) + " "
			switch {
			case k[0] == "": // more of the meaning above
				lead = strings.Repeat(" ", 4+keyW+1)
			case cellWidth(k[0]) >= keyW: // a long key: its meaning under it
				b.WriteString("    " + sAccent.Render(k[0]) + "\n")
				lead = strings.Repeat(" ", 4+keyW+1)
			}
			row(lead, 4+keyW+1, k[1])
		}
		dim := func(s string) string { return sDim.Render(s) }
		for _, sec := range sections {
			b.WriteString("\n")
			hangRows(&b, "  "+sBold.Render(sec.title)+"  ", 2+cellWidth(sec.title)+2, sec.note, w, dim)
			for _, c := range sec.rows {
				name := menuName(c[0], nameW)
				row("    "+sAccent.Render(name), 4+cellWidth(name), c[1])
			}
		}
		return b.String()
	}
}

// hangRows writes lead, then what at col (where lead ends), what going on
// under itself at col when it is too long for w. paint, when set, draws
// each row's part of what. The rows stop a cell short of w, so their text
// never meets the scrollbar beside the conversation.
func hangRows(b *strings.Builder, lead string, col int, what string, w int, paint func(string) string) {
	for i, l := range wrapLine(what, max(w-col-1, 10)) {
		if i > 0 {
			lead = strings.Repeat(" ", col)
		}
		if paint != nil && l != "" {
			l = paint(l)
		}
		b.WriteString(strings.TrimRight(lead+l, " ") + "\n")
	}
}

func (m *model) menuAll() []menuItem {
	saved := m.ta.Value()
	m.ta.SetValue("/")
	items := m.menuItems()
	m.ta.SetValue(saved)
	return items
}

// newConversation starts again from nothing: the model is sent none of the
// last conversation, which stays saved for /resume, and the screen and its
// scrollback show only the start screen. The project's notes, rules and
// memory still apply; jobs keep running, agents stop.
func (m *model) newConversation() tea.Cmd {
	went := ""
	if g := m.goalNow(); g != nil && (g.Status == "active" || g.Status == "paused" || g.Status == "blocked") {
		went = " The goal went with the conversation: " + tools.FullStop(g.Words())
	}
	stopped := m.a.Reset()
	m.sessStart, m.sessChanges, m.sessOrder, m.sessName = time.Now(), nil, nil, "" // the sidebar's session starts again
	text := "New conversation. The last one is saved: /resume opens it."
	if m.o.NewSession != nil {
		if err := m.o.NewSession(); err != nil {
			text = "New conversation. It cannot be saved: " + err.Error()
		}
	}
	git := m.clearConversation()
	m.rcReset("new")
	m.printed = append(m.printed, notice(text+went+stoppedNote(stopped)+jobsNote(m.a.Background()), "ok"))
	return tea.Batch(m.reflow(), git)
}

// jobsNote says which jobs go on after the conversation that started them.
func jobsNote(items []tools.BackgroundItem) string {
	n := 0
	for _, it := range items {
		if it.Running && it.Kind != tools.KindAgent {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return " 1 job keeps running: /jobs shows it."
	}
	return fmt.Sprintf(" %d jobs keep running: /jobs shows them.", n)
}

// clearConversation forgets what the screen kept of the conversation, down
// to the start screen. In the full window it asks git at once, so the
// sidebar shows the changed files and git state of the conversation that
// takes its place, not the last one's until the next idle look.
func (m *model) clearConversation() tea.Cmd {
	m.o.Resumed = false
	m.printed, m.dropped, m.turnAt = []block{m.header}, 0, nil
	m.lastTool, m.activeTool, m.toolCount = nil, nil, 0
	m.queued, m.waiting, m.noWake, m.stopSaid = nil, nil, false, false
	m.rc.items.told, m.rc.items.queued = nil, nil
	m.setSuggest("") // the last conversation's next message is not this one's
	m.guidesGiven = map[string]int{}
	if m.bn != nil && !m.benchRunning() {
		m.bn = nil // a bench that ended was the last conversation's; one running goes on
	}
	m.reason.last, m.reason.blocks = "", 0
	m.idleGen++ // an idle compaction waiting was for the last one
	m.stats = m.a.Stats()
	// The unasked calls are the conversation's now open (none after /new,
	// those of the reopened or forked one): taken in as they are, so the
	// pill does not brighten for them.
	m.bp.seen = m.a.UnaskedCalls()
	if m.full {
		return m.gitNow() // the sidebar's changed files and git state are this conversation's, at once
	}
	return nil
}

func notice(text, level string) block {
	return func(w int) string { return renderNotice(agent.Event{Text: text, Level: level}, w) }
}

func runningAgents(items []tools.BackgroundItem) []tools.BackgroundItem {
	var out []tools.BackgroundItem
	for _, it := range items {
		if it.Running && it.Kind == tools.KindAgent {
			out = append(out, it)
		}
	}
	return out
}

// stoppedNote says which agents stopped with the last conversation.
func stoppedNote(stopped []tools.BackgroundItem) string {
	if len(stopped) == 0 {
		return ""
	}
	var names []string
	for _, it := range stopped {
		name := it.Label
		if r := []rune(name); len(r) > 48 {
			name = string(r[:47]) + "…"
		}
		names = append(names, name)
	}
	return " Stopped " + plural(len(stopped), "agent") + " that worked for it: " + strings.Join(names, ", ") + "."
}

// renameSession gives a saved session a name, shown in /resume.
func (m *model) renameSession(path, current string) tea.Cmd {
	m.input = &inputState{label: "Name for this session", hint: "enter saves · esc cancels", text: drawableLine(current), onSubmit: func(v string) tea.Cmd {
		if v == "" {
			return m.cmdResume()
		}
		if path == m.a.LogPath() {
			m.a.NameSession(v)
		} else if err := session.AddEvent(path, "name", map[string]any{"name": v}); err != nil {
			return m.say("Cannot rename it: "+err.Error(), "error")
		}
		return tea.Sequence(m.say("Renamed to “"+v+"”.", "ok"), m.cmdResume())
	}}
	return nil
}

// deleteSession removes a saved session after asking; never the one open.
func (m *model) deleteSession(path, title string) tea.Cmd {
	if path == m.a.LogPath() {
		return m.say("That is this session; /new first, then delete it from /resume.", "info")
	}
	m.pick = &picker{title: "Delete “" + truncate(drawableLine(title), 50) + "”? It cannot be opened again.", items: []pickItem{
		{Label: "Keep it", Value: false}, {Label: "Delete it", Detail: "the session file is removed", Value: true},
	}, onPick: func(it pickItem) tea.Cmd {
		if !it.Value.(bool) {
			return m.cmdResume()
		}
		if err := os.Remove(path); err != nil {
			return m.say("Cannot delete it: "+err.Error(), "error")
		}
		return tea.Sequence(m.say("Deleted “"+truncate(title, 60)+"”.", "ok"), m.cmdResume())
	}}
	return nil
}

// startSkill sends a message with a skill the user chose: its instructions
// go before the message, so the model follows them without being asked to
// look the skill up.
func (m *model) startSkill(name, args, typed string) tea.Cmd {
	if m.o.Ext == nil {
		return m.say("No skills are loaded.", "warn")
	}
	sk, ok := m.o.Ext.Skills.Find(name)
	if !ok {
		var names []string
		for _, s := range m.o.Ext.Skills.List() {
			names = append(names, s.Name)
		}
		return m.say(fmt.Sprintf("There is no skill named %q. Skills: %s.", name, strings.Join(names, ", ")), "warn")
	}
	if m.running {
		return m.say("Kyro is working; wait for it to finish or press Esc first.", "warn")
	}
	res := ext.SkillTool{Skills: m.o.Ext.Skills}.Run(context.Background(), nil, map[string]any{"name": sk.Name})
	if res.IsError {
		return m.say(res.Content, "error")
	}
	if args == "" {
		args = "Use this skill as its instructions say."
	}
	m.turnPrefix = "[Kyro] The user chose the skill «" + sk.Name + "» for this message; follow it. Its instructions:\n\n" + res.Content + "\n\n"
	_ = typed
	return m.startTurn("/skill:" + sk.Name + " " + args)
}
