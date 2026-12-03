package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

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
