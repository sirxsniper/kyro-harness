package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

func menuModel(t *testing.T) *model {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, Commands: commands.Load("", "")})
	m.Update(teaSize(110, 30))
	return m
}

// Typing a command's full name runs that command: /mode is not /model.
func TestSlashMenuTypedNameFirst(t *testing.T) {
	m := menuModel(t)
	for _, name := range []string{"mode", "model", "exit", "review", "plan"} {
		m.ta.SetValue("/" + name)
		items := m.menuItems()
		if len(items) == 0 || items[0].Name != name {
			t.Errorf("/%s: first item %v", name, items)
		}
	}
	// Arrowing down, then typing more, starts from the top again.
	m.ta.SetValue("/mo")
	m.menuItems()
	m.menuSel = 1
	m.ta.SetValue("/mode")
	if items := m.menuItems(); items[clampSel(m.menuSel, len(items))].Name != "mode" {
		t.Fatal("the selection starts again when the text changes")
	}
}

func TestSlashMenuShowsMoreAndUsage(t *testing.T) {
	m := menuModel(t)
	m.ta.SetValue("/")
	v := ansi.Strip(m.viewMenu(m.menuItems()))
	if !strings.Contains(v, "↓ ") || !strings.Contains(v, " more") {
		t.Fatalf("the menu says there are more: %q", v)
	}
	if strings.Contains(v, "$ARGUMENTS") || !strings.Contains(v, "/build [plan name] · empty: the latest plan in .kyro/plans/") {
		t.Fatalf("usage, not the template: %q", v)
	}
	m.ta.SetValue("/re")
	if v := ansi.Strip(m.viewMenu(m.menuItems())); !strings.Contains(v, "a reviewer with a fresh context") {
		t.Fatalf("/review says it runs as a reviewer: %q", v)
	}
	if strings.Count(ansi.Strip(m.helpBlock()(160)), "Quit Kyro") != 1 {
		t.Fatal("quitting is listed once")
	}
}

func TestHelpGroupsSessionAndProject(t *testing.T) {
	h := ansi.Strip(menuModel(t).helpBlock()(160))
	s, p := strings.Index(h, "\n  Session"), strings.Index(h, "\n  Project")
	if s < 0 || p < s || strings.Index(h, "/memory") < p || strings.Index(h, "/undo") > p {
		t.Fatalf("groups:\n%s", h)
	}
}

func TestWrapKeepsPathsWhole(t *testing.T) {
	got := wrap("0 memory notes for this project. They live in ~/kyro-harness/cache/fill/home/memory.", 40)
	for _, l := range strings.Split(got, "\n") {
		if strings.HasSuffix(l, "kyro-") {
			t.Fatalf("a path broken at a hyphen:\n%s", got)
		}
		if ansi.StringWidth(l) > 40 {
			t.Fatalf("too wide: %q", l)
		}
	}
	if !strings.Contains(got, "~/kyro-harness/cache/fill/home/memory.") {
		t.Fatalf("the path is whole:\n%s", got)
	}
	long := strings.Repeat("x", 90)
	for _, l := range strings.Split(wrap(long, 40), "\n") {
		if ansi.StringWidth(l) > 40 {
			t.Fatal("a word longer than the line is cut")
		}
	}
	if wrap("  indented line that goes on and on past the edge of the box", 30) == "" {
		t.Fatal("empty")
	}
}

// Tab fills in the command the menu has selected: the top one, or the one
// chosen with the arrows; the menu then closes.
func TestTabFillsTheSelectedCommand(t *testing.T) {
	typed := func(m *model, s string) {
		m.ta.SetValue("")
		for _, r := range s {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	m := menuModel(t)
	typed(m, "/c")
	top := m.menuItems()[0].Name
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := m.ta.Value(); got != "/"+top+" " {
		t.Fatalf("Tab on /c: %q, want the top item /%s", got, top)
	}
	if len(m.menuItems()) != 0 {
		t.Fatal("the menu closes once a command is filled in")
	}
	typed(m, "/c")
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	chosen := m.menuItems()[m.menuSel].Name
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := m.ta.Value(); got != "/"+chosen+" " || chosen == top {
		t.Fatalf("Tab after two downs: %q, want /%s", got, chosen)
	}
	typed(m, "/e")
	if m.menuItems()[0].Name != "exit" {
		t.Fatalf("/e shows /exit on top: %v", m.menuItems()[0].Name)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := m.ta.Value(); got != "/exit " {
		t.Fatalf("Tab on /e: %q", got)
	}
	typed(m, "/mode")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := m.ta.Value(); got != "/mode " {
		t.Fatalf("the name typed in full: %q", got)
	}
}
