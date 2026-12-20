package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"strings"
)

// connectedMsg ends the background connection started with the screen.
type connectedMsg struct {
	m   agent.Model
	err error
}

// connected takes the model connected in the background: the header is
// redrawn with it, the helper models follow, and a message sent meanwhile goes.
func (m *model) connected(msg connectedMsg) tea.Cmd {
	m.connecting = false
	text := m.afterConnect
	m.afterConnect = ""
	if msg.err != nil {
		if text != "" {
			m.setInput([]rune(text), len([]rune(text)))
		}
		return m.say(msg.err.Error()+" Send a message to try again, or change it in /settings → Servers and keys.", "warn")
	}
	m.a.SetModel(msg.m)
	m.stats = m.a.Stats()
	draw := []tea.Cmd{m.reflow(), m.weekRefresh(true)}
	switch {
	case strings.HasPrefix(text, "/"):
		draw = append(draw, m.slashTyped(text))
	case text != "":
		draw = append(draw, m.startTurn(text))
	}
	cmds := []tea.Cmd{tea.Sequence(draw...)}
	if h := m.o.Helpers; h != nil {
		mm := msg.m
		cmds = append(cmds, func() tea.Msg { h(mm); return nil }) // may take seconds; nothing waits for it
	}
	if _, why, ok := m.consoleAgents(); ok && m.o.AgentsFlag && !m.bx.agentsFlagSaid {
		m.bx.agentsFlagSaid = true
		cmds = append(cmds, m.say("--agents does not apply on the Kyro console: "+why+".", "info"))
	}
	return tea.Batch(cmds...)
}
