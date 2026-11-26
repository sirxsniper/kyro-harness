package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func memoryModel(t *testing.T) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	return m
}

func typeIn(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// /memory: add a note, change it, delete it, each from the list.
func TestMemoryScreenAddChangeDelete(t *testing.T) {
	m := memoryModel(t)
	m.slash("/memory")
	if m.pick == nil || m.pick.items[0].Label != "+ Add a memory" {
		t.Fatal("the list opens with a way to add one")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input == nil || m.input.label != "New memory" {
		t.Fatal("adding asks for the text")
	}
	typeIn(m, "Deploys go through make release.")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	notes := tools.MemoryNotes(m.o.MemDir)
	if len(notes) != 1 || notes[0].Text != "Deploys go through make release." || m.o.MemoryCount != 1 {
		t.Fatalf("saved: %+v", notes)
	}
	m.slash("/memory")
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the note
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Change it
	if m.input == nil || m.input.text != "Deploys go through make release." {
		t.Fatal("changing starts from its text")
	}
	m.input.text = "Deploys go through make ship."
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := tools.MemoryNotes(m.o.MemDir)[0].Text; got != "Deploys go through make ship." {
		t.Fatalf("changed: %q", got)
	}
	m.slash("/memory")
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Delete it
	if m.pick == nil || !strings.Contains(m.pick.title, "Delete this memory?") {
		t.Fatal("deleting asks first")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(tools.MemoryNotes(m.o.MemDir)) != 0 || m.o.MemoryCount != 0 {
		t.Fatal("deleted")
	}
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "Memory saved: Deploys") || !strings.Contains(out, "Memory changed:") || !strings.Contains(out, "Memory deleted:") {
		t.Fatalf("each change is said:\n%s", out)
	}
}

func TestGuidesIsNotACommand(t *testing.T) {
	m := memoryModel(t)
	for _, c := range sessionCommands {
		if c.Name == "guides" {
			t.Fatal("/guides is not in the menu")
		}
	}
	m.slash("/guides")
	if out := strings.Join(printedText(m), "\n"); strings.Contains(out, "Your guides") || strings.Contains(out, "known pitfalls") {
		t.Fatalf("/guides shows nothing of the guidance:\n%s", out)
	}
}

// The empty input box offers the reply's suggestion; Tab writes it in.
// While work runs, Tab opens the work and → writes it in.
func TestSuggestionInTheInputBox(t *testing.T) {
	m := memoryModel(t)
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Suggest: "commit the changes"})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "commit the changes   · tab to use it") {
		t.Fatalf("shown greyed in the box:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.ta.Value() != "commit the changes" || m.suggest != "" {
		t.Fatalf("tab writes it in: %q", m.ta.Value())
	}
	m.ta.Reset()
	m.setSuggest("run it on the real data")
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.ta.Value() != "run it on the real data" {
		t.Fatal("→ writes it in too")
	}
}
