package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/commands"
)

// reviewCommand is a work command that runs in the main conversation.
func reviewCommand() map[string]*commands.Command {
	return map[string]*commands.Command{"review": {Name: "review", Body: "Review this: $ARGUMENTS"}}
}

// bandOf is the printed block that holds want, as text, and its rows.
func bandOf(t *testing.T, m *model, want string) (string, int) {
	t.Helper()
	for _, b := range m.printed {
		if p := ansi.Strip(b(m.width)); strings.Contains(p, want) {
			return p, len(strings.Split(strings.TrimRight(p, "\n"), "\n"))
		}
	}
	t.Fatalf("no line holds %q", want)
	return "", 0
}

// A work command with a long paste shows it on its line as one chip, as a
// message does, while the command gets the paste whole.
func TestCommandLineShowsItsPasteAsAToken(t *testing.T) {
	m, a := answeringModel(t)
	m.o.Commands = reviewCommand()
	typeIn(m, "/review ")
	m.Update(pasted(strings.Repeat("\tat retry (client.go:12)\n", 60)))
	box := m.ta.Value()
	if !strings.HasPrefix(box, "/review [pasted text 1 · 60 lines · ") {
		t.Fatalf("the box holds %q", box)
	}
	_, cmd := m.Update(press1(tea.KeyEnter))
	line, rows := bandOf(t, m, "› /review")
	if !strings.Contains(line, "/review ▸ pasted text · 60 lines · ") || strings.Contains(line, "[pasted text") || strings.Contains(line, "client.go") || rows > 2 {
		t.Fatalf("the command's line is %d rows:\n%s", rows, line)
	}
	cmdMsgs(t, cmd)
	turns := a.Turns()
	if len(turns) != 1 || turns[0].Text != "/review "+strings.TrimSpace(strings.Repeat("\tat retry (client.go:12)\n", 60)) {
		t.Fatalf("the command ran with %+v", turns)
	}
}

// A work command without a paste shows on its line as before.
func TestCommandLineWithoutPaste(t *testing.T) {
	m := memoryModel(t)
	m.o.Commands = reviewCommand()
	typeIn(m, "/review the retry loop")
	m.Update(press1(tea.KeyEnter))
	if line, _ := bandOf(t, m, "› /review"); !strings.Contains(line, "/review the retry loop") {
		t.Fatalf("the command's line is %q", line)
	}
	if m.slashShown != "" {
		t.Fatalf("what the box held is kept after the command started: %q", m.slashShown)
	}
}

// A work command with a paste, sent while Kyro connects, comes back as the
// box held it when the server never answers, and runs with its tab when
// sent again.
func TestCommandKeptForTheConnectionKeepsItsPaste(t *testing.T) {
	m, a := answeringModel(t)
	m.o.Commands = reviewCommand()
	m.connecting = true
	typeIn(m, "/review ")
	m.Update(pasted("build:\n\tgo build ./...\n"))
	box := m.ta.Value()
	if box != "/review [pasted text 1 · 2 lines · 23 B]" {
		t.Fatalf("the box holds %q", box)
	}
	m.Update(press1(tea.KeyEnter))
	if m.running || m.ta.Value() != "" {
		t.Fatalf("the command did not wait: running %v, box %q", m.running, m.ta.Value())
	}
	m.connected(connectedMsg{err: errors.New("The model server does not answer.")})
	if v := m.ta.Value(); v != box {
		t.Fatalf("back in the box as %q, want %q", v, box)
	}
	_, cmd := m.Update(press1(tea.KeyEnter))
	if !m.running {
		t.Fatal("the command did not start")
	}
	cmdMsgs(t, cmd)
	if turns := a.Turns(); len(turns) != 1 || turns[0].Text != "/review build:\n\tgo build ./..." {
		t.Fatalf("the command ran with %+v", turns)
	}
}

// Once connected, the command kept for it runs with its paste whole, and
// its line shows the paste's chip.
func TestCommandKeptForTheConnectionRunsWhole(t *testing.T) {
	m, a := answeringModel(t)
	m.o.Commands = reviewCommand()
	m.connecting = true
	typeIn(m, "/review ")
	m.Update(pasted("build:\n\tgo build ./...\n"))
	m.Update(press1(tea.KeyEnter))
	m.full = true // the redraw on connecting then writes nothing to the test's output
	cmd := m.connected(connectedMsg{m: a.Model()})
	if !m.running {
		t.Fatal("the command did not start once connected")
	}
	if line, _ := bandOf(t, m, "› /review"); !strings.Contains(line, "/review ▸ pasted text · 2 lines · 23 B") || strings.Contains(line, "go build") {
		t.Fatalf("the command's line is %q", line)
	}
	cmdMsgs(t, cmd)
	if turns := a.Turns(); len(turns) != 1 || turns[0].Text != "/review build:\n\tgo build ./..." {
		t.Fatalf("the command ran with %+v", turns)
	}
}
