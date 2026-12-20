package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// connectedMsg ends the background connection started with the screen.
type connectedMsg struct {
	m   agent.Model
	err error
}

// connected takes the model connected in the background: the header is
// redrawn with it, the helper models follow, and a message sent meanwhile
// goes. With no model chosen, the model picker opens to choose one; any
// other failure says why, and on a faint line of its own what to do.
func (m *model) connected(msg connectedMsg) tea.Cmd {
	m.connecting = false
	text := m.afterConnect
	m.afterConnect = ""
	if msg.err != nil {
		if text != "" {
			m.setInput([]rune(text), len([]rune(text)))
		}
		if errors.Is(msg.err, config.ErrNoModel) {
			return m.noModel(msg.err)
		}
		code := "connect_failed"
		if provider.SignInLine(msg.err) != "" {
			code = "signed_out"
		}
		return m.sayHint(msg.err.Error(), "warn", noticeHint{hint: "Send a message to try again, or change the server in /settings → Servers and keys.", code: code})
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
	cmds := []tea.Cmd{tea.Sequence(draw...), m.rcModelsRefresh()}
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

// The words for no model chosen, apart: the line, and what to do. A page
// is told the same in its own words: it chooses from its model menu.
const (
	noModelText = "No model is chosen."
	noModelHint = "Pick one with /model."
	noModelPage = "No model is chosen. Pick one first."
	noModelKept = "No model is chosen. Pick one with /model; your message is kept."
	startTitle  = "Choose a model to start."
)

// noModelAction is what a page offers on the no-model line: its model menu.
var noModelAction = map[string]any{"label": "Choose a model", "control": "model"}

// noModel says that no model is chosen, in err's words (config.NoModel:
// why, and what to do), and opens the model picker to choose one.
func (m *model) noModel(err error) tea.Cmd {
	text, hint := noModelText, noModelHint
	var nm *config.NoModel
	if errors.As(err, &nm) {
		text, hint = nm.Text, nm.Hint
	}
	return tea.Batch(m.sayHint(text, "warn", noticeHint{hint: hint, code: "no_model", action: noModelAction}), m.chooseToStart())
}

// chooseToStart reads the models and opens the picker that chooses the
// conversation's model, "Choose a model to start.". A model picked there
// that is not loaded asks before it loads (useMain). While another box is
// open (the folder's trust at start) it waits, and opens once that box is
// answered (startPickDue).
func (m *model) chooseToStart() tea.Cmd {
	list := m.o.ListModels
	if list == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		choices := list(ctx)
		return funcMsg(func(m *model) tea.Cmd { return m.openStartPicker(choices) })
	}
}

// openStartPicker opens chooseToStart's picker on choices.
func (m *model) openStartPicker(choices []ModelChoice) tea.Cmd {
	if m.a.HasModel() || m.connecting {
		return nil // chosen meanwhile
	}
	if m.pick != nil || m.input != nil || m.perm != nil || m.ask != nil {
		m.bx.startPickDue = true
		return nil
	}
	m.bx.startPickDue = false
	if len(choices) == 0 {
		return m.say("No models found. Check /connect.", "warn")
	}
	p := m.modelPick(startTitle, choices, nil)
	p.onPick = func(it pickItem) tea.Cmd { return m.useMain(it.Value.(ModelChoice), choices) }
	m.pick = p
	return m.rcModelsTake(choices)
}

// startPickLater opens the start's model picker that waited for a box to
// be answered, once the screen has none open.
func (m *model) startPickLater() tea.Cmd {
	if !m.bx.startPickDue || m.pick != nil || m.input != nil || m.perm != nil || m.ask != nil || m.a.HasModel() {
		return nil
	}
	m.bx.startPickDue = false
	return m.chooseToStart()
}
