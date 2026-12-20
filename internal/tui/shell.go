package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A message starting with ! runs the rest as a shell command in the project,
// without the model. The model sees the command and its output next turn.

type shellDoneMsg struct {
	id      int
	command string
	res     tools.Result
	stopped bool
	private bool // !!: its output is not given to Kyro
}

func (m *model) startShell(command string) tea.Cmd { return m.startShellAs(command, false) }

// startShellAs runs a command the user typed; private keeps its output
// from Kyro (!!).
func (m *model) startShellAs(command string, private bool) tea.Cmd {
	m.running = true
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.turnID++
	m.stopping = false
	id := m.turnID
	m.activeTool = &agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: command}
	m.toolStart = time.Now()
	a := m.a
	shown := "!" + command
	render := func(w int) string { return renderUser(shown, w) }
	if private {
		shown = "!!" + command
		render = func(w int) string { return renderUserWith(shown, "· not shown to Kyro", w) }
	}
	m.rcUser(shown, map[bool]string{true: "· not shown to Kyro"}[private], true, private)
	m.rc.cover++
	said := m.emit(render)
	m.rc.cover--
	if m.keptNote != "" {
		said = tea.Sequence(said, m.say(m.keptNote, "info"))
		m.keptNote = ""
	}
	return tea.Sequence(said, tea.Batch(m.startTick(), func() tea.Msg {
		res := a.Shell(ctx, command)
		stopped := ctx.Err() != nil
		cancel()
		return shellDoneMsg{id: id, command: command, res: res, stopped: stopped, private: private}
	}))
}

func (m *model) shellDone(msg shellDoneMsg) tea.Cmd {
	if msg.id != m.turnID {
		return nil // a new turn started after this one was let go
	}
	if m.running {
		m.endRun()
	}
	ev := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: msg.command,
		Display: msg.res.Display, Output: agent.ShellOutput(msg.res.Content), IsError: msg.res.IsError}
	if m.lastTool == nil {
		m.cv.toolHist = nil // the conversation was cleared, and its outputs with it
	}
	ent := m.cv.addTool(&ev) // ctrl+o shows it whole
	m.lastTool = &ev
	if !msg.private {
		m.a.AddNote(agent.ShellNote(msg.command, msg.res, msg.stopped))
	}
	cmds := []tea.Cmd{m.emit(func(w int) string {
		s := renderToolEnd(ev, w, false)
		m.cv.drew(ent, s)
		return s
	})}
	if msg.stopped {
		cmds = append(cmds, m.say("Stopped the command.", "warn"))
	}
	cmds = append(cmds, m.emit(static("")))
	switch {
	case msg.stopped:
		m.giveBack() // stopped: what was waiting goes back, not on
	default:
		if next := m.takeQueued(); next != "" {
			cmds = append(cmds, m.startTurn(next))
		}
	}
	return tea.Sequence(cmds...)
}
