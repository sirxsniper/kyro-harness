package tui

import (
	"errors"
	"os"
	"path/filepath"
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
// window and the work view turn it on again, on every way back.
func TestEditorGivesTheMouseBack(t *testing.T) {
	saved := func(t *testing.T) string {
		p := filepath.Join(t.TempDir(), "msg.md")
		os.WriteFile(p, []byte("hello\n"), 0o600)
		return p
	}
	for _, full := range []bool{true, false} {
		m := memoryModel(t)
		m.full = full
		if got := turnsMouseOn(t, m.editorDone(editorDoneMsg{path: saved(t)})); got != full {
			t.Errorf("full %v: editorDone turns the mouse on: %v", full, got)
		}
		if got := turnsMouseOn(t, m.editorDone(editorDoneMsg{path: saved(t), err: errors.New("exit status 1")})); got != full {
			t.Errorf("full %v: an editor error turns the mouse on: %v", full, got)
		}
		if got := turnsMouseOn(t, m.instrEdited(instrEditedMsg{path: saved(t)})); got != full {
			t.Errorf("full %v: instrEdited turns the mouse on: %v", full, got)
		}
		if got := turnsMouseOn(t, m.instrEdited(instrEditedMsg{path: saved(t), err: errors.New("exit status 1")})); got != full {
			t.Errorf("full %v: an instructions editor error turns the mouse on: %v", full, got)
		}
	}
	m := memoryModel(t)
	m.work = &workView{}
	if !turnsMouseOn(t, m.editorDone(editorDoneMsg{path: saved(t)})) {
		t.Error("the work view gets the mouse back too")
	}
}
