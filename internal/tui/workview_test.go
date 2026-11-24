package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestWorkViewFitsTheScreen(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	a.State().Todos = []tools.Todo{{Content: "first step", Status: "completed"}, {Content: "second step", Status: "in_progress"}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	for _, size := range [][2]int{{150, 40}, {100, 30}, {80, 24}} {
		m.width, m.height = size[0], size[1]
		m.work = &workView{}
		v := m.viewWork()
		lines := strings.Split(v, "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w >= size[0] {
				t.Errorf("%dx%d: line %d is %d wide: %q", size[0], size[1], i, w, l)
			}
		}
		if !strings.Contains(v, "WORK") || !strings.Contains(v, "second step") {
			t.Errorf("%dx%d: header or tasks missing:\n%s", size[0], size[1], v)
		}
	}
}

func TestBurstTextKeepsWordsThatAreKeyNames(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 100
	for _, w := range []string{"go", " ", "to", " ", "the", " ", "end", " ", "and", " ", "up"} {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(w)}
		if w == " " {
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		m.Update(k)
	}
	if got := m.ta.Value(); got != "go to the end and up" {
		t.Fatalf("input = %q", got)
	}
}
