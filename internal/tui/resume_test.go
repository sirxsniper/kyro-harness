package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestResumeSearchRenameDelete(t *testing.T) {
	m := memoryModel(t)
	dir := t.TempDir()
	m.o.SessionsDir = dir
	for _, text := range []string{"fix the login form", "add a ship target to the Makefile"} {
		l, _ := session.New(dir)
		l.Message(provider.Message{Role: "user", Content: text})
		l.Message(provider.Message{Role: "assistant", Content: "Done with: " + text})
		l.Close()
	}
	m.cmdResume()
	if m.pick == nil || len(m.pick.items) != 2 {
		t.Fatal("two sessions listed")
	}
	for _, r := range "makefile" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if len(m.pick.items) != 1 || !strings.Contains(m.pick.items[0].Label, "ship target") {
		t.Fatalf("typing searches: %+v", m.pick.items)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "search: makefile") || !strings.Contains(v, "ctrl+r rename") {
		t.Fatalf("the search and the keys show:\n%s", v)
	}
	path := m.pick.items[0].Value.(string)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	if m.input == nil {
		t.Fatal("ctrl+r asks for the name")
	}
	m.input.text = "Ship target"
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	found := false
	for _, s := range session.List(dir) {
		if s.Path == path && s.Title == "Ship target" && s.Named {
			found = true
		}
	}
	if !found {
		t.Fatalf("renamed: %+v", session.List(dir))
	}
	// Delete asks, then removes the file.
	m.cmdResume()
	m.pick.sel = 0
	victim := m.pick.items[0].Value.(string)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.pick == nil || !strings.Contains(m.pick.title, "Delete") {
		t.Fatal("delete asks first")
	}
	m.pick.sel = 1 // Delete it
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, err := os.Stat(victim); err == nil {
		t.Fatal("the file must be removed")
	}
}
