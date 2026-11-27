package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSentMessagesAreKeptAndSearchable(t *testing.T) {
	dir := t.TempDir()
	sessions := filepath.Join(dir, "sessions", "proj-1234")
	path := historyPath(sessions)
	if path != filepath.Join(dir, "history", "proj-1234.jsonl") {
		t.Fatalf("%q", path)
	}
	var all []string
	for _, msg := range []string{"fix the login form", "run the tests\nand the linter", "deploy to staging"} {
		all = append(all, msg)
		saveHistory(path, msg, all)
	}
	got := loadHistory(path)
	if len(got) != 3 || got[1] != "run the tests\nand the linter" {
		t.Fatalf("kept as sent, oldest first: %q", got)
	}
	m := memoryModel(t)
	m.history = got
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	if m.pick == nil || len(m.pick.items) != 3 || m.pick.items[0].Value != "deploy to staging" {
		t.Fatalf("ctrl+r lists them, newest first: %+v", m.pick)
	}
	for _, r := range "login" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.ta.Value() != "fix the login form" {
		t.Fatalf("the pick goes into the box: %q", m.ta.Value())
	}
}

func TestBackslashEnterIsANewLine(t *testing.T) {
	m := memoryModel(t)
	m.setInput([]rune(`first line\`), 11)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.ta.Value() != "first line\n" || m.running {
		t.Fatalf("%q running=%v", m.ta.Value(), m.running)
	}
}

func TestMenuFindsByWordsAndFamiliarNames(t *testing.T) {
	m := memoryModel(t)
	names := func(q string) string {
		m.setInput([]rune(q), len([]rune(q)))
		var out []string
		for _, it := range m.menuItems() {
			out = append(out, it.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names("/perm"); !strings.Contains(got, "settings") {
		t.Fatalf("/perm: %q", got)
	}
	if got := names("/sessions"); !strings.Contains(got, "resume") {
		t.Fatalf("/sessions: %q", got)
	}
	if got := names("/clear"); !strings.Contains(got, "new") {
		t.Fatalf("/clear: %q", got)
	}
	if got := names("/mod"); !strings.HasPrefix(got, "mode") && !strings.HasPrefix(got, "model") {
		t.Fatalf("names that start with it come first: %q", got)
	}
}
