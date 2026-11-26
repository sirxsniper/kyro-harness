package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Choices the model leaves at the end of a turn (Bypass) show as a box once
// the turn is over; a pick is sent as the user's message, Esc only closes it.
func TestChoicesAfterATurnAreSentAsYourMessage(t *testing.T) {
	m := thinkingModel(t)
	q := &tools.Question{Text: "The workflow is blocked on a broken check. What now?", Header: "Workflow", Recommended: 0,
		Options: []string{"Fix the check and carry on", "Stop the workflow"}, Details: []string{"verify runs the corrected check", "keep the page as it is"}}
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: q})
	if m.ask != nil {
		t.Fatal("not while the turn is still ending")
	}
	m.Update(turnDoneMsg{id: 1})
	if m.ask == nil || !m.ask.offer {
		t.Fatal("the choices show once the turn is over")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Stop the workflow") || !strings.Contains(v, "enter sends it as your message") {
		t.Fatalf("the box says a pick is sent as a message:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if m.ask != nil || !m.running {
		t.Fatal("the pick starts a turn")
	}
	found := false
	for _, b := range m.printed {
		if strings.Contains(ansi.Strip(b(m.width)), "Stop the workflow") {
			found = true
		}
	}
	if !found {
		t.Fatal("the pick shows as the user's message")
	}
}

func TestEscClosesChoicesWithoutAMessage(t *testing.T) {
	m := thinkingModel(t)
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which?", Options: []string{"A", "B"}, Recommended: -1}})
	m.Update(turnDoneMsg{id: 1})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.ask != nil || m.running {
		t.Fatal("Esc closes the choices and sends nothing")
	}
}
