package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func turnsMouseOn(t *testing.T, c tea.Cmd) bool {
	t.Helper()
	for _, msg := range cmdMsgs(t, c) {
		if msg == tea.EnableMouseCellMotion() {
			return true
		}
	}
	return false
}

// Handing the terminal back from an editor turns the mouse off; the full
// window and the work view turn it on again, on every way back. The
// classic screen is redrawn instead, as an editor that wrote on the normal
// screen scrolled the window.
func TestEditorGivesTheMouseBack(t *testing.T) {
	saved := func(t *testing.T) string {
		p := filepath.Join(t.TempDir(), "msg.md")
		os.WriteFile(p, []byte("hello\n"), 0o600)
		return p
	}
	cleared := 0
	old := termWrite
	termWrite = func(s string) {
		if strings.Contains(s, "\x1b[3J") {
			cleared++
		}
	}
	t.Cleanup(func() { termWrite = old })
	for _, full := range []bool{true, false} {
		m := memoryModel(t)
		m.full = full
		for _, back := range []struct {
			name string
			cmd  func() tea.Cmd
		}{
			{"editorDone", func() tea.Cmd { return m.editorDone(editorDoneMsg{path: saved(t)}) }},
			{"an editor error", func() tea.Cmd { return m.editorDone(editorDoneMsg{path: saved(t), err: errors.New("exit status 1")}) }},
			{"instrEdited", func() tea.Cmd { return m.instrEdited(instrEditedMsg{path: saved(t)}) }},
			{"an instructions editor error", func() tea.Cmd { return m.instrEdited(instrEditedMsg{path: saved(t), err: errors.New("exit status 1")}) }},
		} {
			was := cleared
			if got := turnsMouseOn(t, back.cmd()); got != full {
				t.Errorf("full %v: %s turns the mouse on: %v", full, back.name, got)
			}
			if redrawn := cleared > was; redrawn == full {
				t.Errorf("full %v: %s redraws the classic screen: %v", full, back.name, redrawn)
			}
		}
	}
	m := memoryModel(t)
	m.work = &workView{}
	if !turnsMouseOn(t, m.editorDone(editorDoneMsg{path: saved(t)})) {
		t.Error("the work view gets the mouse back too")
	}
}
