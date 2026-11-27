package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestInstructionsAddAndShow(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	config.EnsureFiles()
	m := memoryModel(t)
	m.cmdInstructions()
	if m.pick == nil || len(m.pick.items) != 2 {
		t.Fatalf("yours and the project's: %+v", m.pick)
	}
	m.pick.sel = 1 // the project's
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Add a line
	if m.input == nil {
		t.Fatal("asks for the line")
	}
	m.input.text = "Use pnpm, never npm."
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	b, err := os.ReadFile(filepath.Join(m.o.Root, "KYRO.md"))
	if err != nil || !strings.HasPrefix(string(b), "# Project instructions") || !strings.HasSuffix(string(b), "- Use pnpm, never npm.\n") {
		t.Fatalf("made with its hint, the line at the end: %v %q", err, b)
	}
	if !strings.Contains(m.o.NotesName, "KYRO.md") {
		t.Fatal("the status bar names it")
	}
}
