package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// offerModel shows the choices a turn left.
func offerModel(t *testing.T) *model {
	t.Helper()
	m := memoryModel(t)
	m.offer = &tools.Question{Text: "Which next?", Options: []string{"Tests", "Docs"}, Recommended: -1}
	m.openOffer()
	if m.ask == nil || !m.ask.offer {
		t.Fatal("the choices are not open")
	}
	return m
}

// A paste while the choices offered after a turn are open writes a message
// of one's own, as typing does: the paste goes in as a token, and Enter
// sends it with its tab.
func TestPasteOverChoicesIsAToken(t *testing.T) {
	m := offerModel(t)
	m.Update(pasted("build:\n\tgo build ./...\n"))
	if m.ask != nil {
		t.Fatal("the choices stayed open")
	}
	if v := m.ta.Value(); v != "[pasted text 1 · 2 lines · 23 B]" {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "build:\n\tgo build ./...\n" {
		t.Fatalf("sent as %q", m.sentInput.Text)
	}
}

// A pasted digit is text: it never picks a choice.
func TestPastedDigitPicksNoChoice(t *testing.T) {
	m := offerModel(t)
	m.Update(pasted("1"))
	if m.ask != nil || m.running || m.ta.Value() != "1" {
		t.Fatalf("open %v, running %v, the box holds %q", m.ask != nil, m.running, m.ta.Value())
	}
}

// A picture dropped on the terminal while the choices are open attaches.
func TestPictureDroppedOverChoicesAttaches(t *testing.T) {
	m := offerModel(t)
	shot := write(t, m.o.Root, "shot.png", "\x89PNG\r\n\x1a\nfake", 0)
	m.Update(pasted(shot))
	if v := m.ta.Value(); v != "@shot.png " {
		t.Fatalf("the box holds %q", v)
	}
}

// A paste in the moments after a box appears goes on into the message being
// written as a token, and the box stays for its answer.
func TestPasteAsABoxAppearsIsAToken(t *testing.T) {
	old := boxSettle
	boxSettle = time.Hour // the paste lands while the box is still settling, however slow the machine
	defer func() { boxSettle = old }()
	for _, open := range []string{"question", "permission"} {
		m := memoryModel(t)
		typeIn(m, "see ")
		switch open {
		case "question":
			m.Update(askMsg{q: tools.Question{Text: "Which database?", Options: []string{"SQLite", "Postgres"}, Recommended: 0}, reply: make(chan string, 1)})
		case "permission":
			m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "go test ./..."}, reply: make(chan agent.PermissionAnswer, 1)})
		}
		m.Update(pasted("build:\n\tgo build ./...\n"))
		if v := m.ta.Value(); v != "see [pasted text 1 · 2 lines · 23 B]" {
			t.Fatalf("%s: the box holds %q", open, v)
		}
		if m.ask == nil && m.perm == nil {
			t.Fatalf("%s: the paste closed the box", open)
		}
		boxSettle = 0
		m.Update(press1(tea.KeyEnter)) // answers the box
		if m.ask != nil || m.perm != nil {
			t.Fatalf("%s: Enter did not answer the box", open)
		}
		m.Update(press1(tea.KeyEnter))
		if m.sentInput.Text != "see build:\n\tgo build ./...\n" {
			t.Fatalf("%s: sent as %q", open, m.sentInput.Text)
		}
		boxSettle = time.Hour
	}
}
