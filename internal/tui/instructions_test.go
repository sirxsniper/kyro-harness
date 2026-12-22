package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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

// A CLAUDE.md in use is named, and a line added to a new KYRO.md says that
// it takes its place.
func TestInstructionsNameClaudeNotes(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	config.EnsureFiles()
	m := memoryModel(t)
	if err := os.WriteFile(filepath.Join(m.o.Root, "CLAUDE.md"), []byte("Run make lint."), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := ansi.Strip(m.contextView()); !strings.Contains(v, "Instructions CLAUDE.md (there is no KYRO.md or AGENTS.md)") {
		t.Fatalf("/context names it:\n%s", v)
	}
	m.cmdInstructions()
	if d := m.pick.items[1].Detail; !strings.HasPrefix(d, "CLAUDE.md is in use") {
		t.Fatalf("/instructions names it: %q", d)
	}
	m.pick.sel = 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Add a line
	m.input.text = "Use pnpm, never npm."
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if p := printedPlain(m); !strings.Contains(strings.Join(strings.Fields(p), " "), "CLAUDE.md is no longer read, now that there is a KYRO.md") {
		t.Fatalf("what changes is said:\n%s", p)
	}
	if m.o.NotesName != "KYRO.md" || m.claudeInUse() {
		t.Fatalf("KYRO.md is in use now: %q", m.o.NotesName)
	}
	m.o.Untrusted = true
	if v := ansi.Strip(m.contextView()); strings.Contains(v, "Instructions") {
		t.Fatalf("a folder that is not trusted has none in use:\n%s", v)
	}
}
