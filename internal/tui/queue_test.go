package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func typeLine(m *model, s string) {
	m.ta.SetValue(s)
	m.ta.CursorEnd()
}

// While Kyro works: Enter tells it at its next step, Tab keeps a message
// for after the turn, and Alt+↑ takes back whatever it has not read.
func TestSteerQueueAndTakeBack(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	typeLine(m, "also check the README")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")}) // a key, as typing is
	typeLine(m, "also check the README")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "enter: at its next step · tab: after this turn") {
		t.Fatalf("the keys are shown while typing during a turn:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if len(m.queued) != 1 || m.queued[0] != "also check the README" || m.ta.Value() != "" {
		t.Fatalf("tab keeps it for after the turn: %q, input %q", m.queued, m.ta.Value())
	}
	typeLine(m, "use tabs, not spaces")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.a.InboxLen() != 1 {
		t.Fatal("enter tells Kyro at its next step")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	if got := m.ta.Value(); got != "use tabs, not spaces\n\nalso check the README" {
		t.Fatalf("alt+up takes both back: %q", got)
	}
	if m.a.InboxLen() != 0 || len(m.queued) != 0 {
		t.Fatal("taken back, not kept as well")
	}
}

// Stopped with messages waiting: they come back to the input box instead
// of starting the next turn.
func TestStopGivesWaitingMessagesBack(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn, m.stopping = true, true, true
	m.queued = []string{"then commit"}
	m.Update(turnDoneMsg{id: m.turnID})
	if m.running || m.ta.Value() != "then commit" {
		t.Fatalf("running=%v input=%q", m.running, m.ta.Value())
	}
}

// While Kyro works, Up in an empty box brings back what it has not read
// yet, to change or drop: the message leaves the queue, so Kyro never reads
// the wrong one, and Enter sends the changed one. With nothing unread, or
// with text in the box, Up goes to earlier messages as before.
func TestUpTakesBackWhatIsUnread(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"an earlier message"}
	m.running, m.agentTurn = true, true
	typeLine(m, "fix the bug in parser.go")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.a.InboxLen() != 1 || m.ta.Value() != "" {
		t.Fatal("enter tells Kyro at its next step")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := m.ta.Value(); got != "fix the bug in parser.go" {
		t.Fatalf("up brings the unread message back: %q", got)
	}
	if m.a.InboxLen() != 0 || len(m.queued) != 0 {
		t.Fatal("taken back, not kept as well")
	}
	typeLine(m, "fix the bug in lexer.go")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.a.TakeInbox(); !strings.Contains(got, "lexer.go") || strings.Contains(got, "parser.go") {
		t.Fatalf("the changed message is what Kyro reads: %q", got)
	}

	// A message kept for after the turn comes back the same way.
	typeLine(m, "then run the tests")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := m.ta.Value(); got != "then run the tests" || len(m.queued) != 0 {
		t.Fatalf("up takes back what was kept for after the turn: %q, queued %q", got, m.queued)
	}

	// Nothing unread: up shows the earlier message.
	m.clearInput()
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := m.ta.Value(); got != m.history[len(m.history)-1] || m.a.InboxLen() != 0 {
		t.Fatalf("with nothing unread up goes to the newest earlier message: %q", got)
	}

	// Text in the box: up does not take anything back.
	m.histIdx = -1
	typeLine(m, "still typing")
	m.a.Tell("sent earlier")
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.a.InboxLen() != 1 {
		t.Fatal("with text in the box up leaves the unread message where it is")
	}
}
