package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/tools"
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

// A password typed into the box is kept out of the history file and of
// what Kyro reads: both have its name.
func TestATypedPasswordIsNotKept(t *testing.T) {
	m := memoryModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	m.running, m.agentTurn = true, true // Kyro is working: the message goes to its inbox
	typeIn(m, "it's root@10.0.0.5, password: Hunter2!x")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("the message must be shown")
	}
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "Hunter2") || !strings.Contains(string(b), "$KYRO_SECRET_1") {
		t.Fatalf("history: %s", b)
	}
	if got := m.a.TakeInbox(); got != "it's root@10.0.0.5, password: $KYRO_SECRET_1" {
		t.Fatalf("Kyro reads %q", got)
	}
	if m.keptNote != "" {
		t.Fatal("the notice is said once")
	}
	if n := keptNotice([]tools.Kept{{Name: "KYRO_SECRET_1", Kind: "password"}}); !strings.HasPrefix(n, "1 password kept out of the chat as $KYRO_SECRET_1") || !strings.Contains(n, "the commands that need it get it, the model never sees it") {
		t.Fatal(n)
	}
	// two of them: "them", never "it"
	if n := keptNotice([]tools.Kept{{Name: "KYRO_SECRET_1", Kind: "password"}, {Name: "KYRO_SECRET_2", Kind: "key"}}); n != "2 secrets kept out of the chat as $KYRO_SECRET_1, $KYRO_SECRET_2: the commands that need them get them, the model never sees them, and Kyro forgets them when you close this session." {
		t.Fatal(n)
	}
}
