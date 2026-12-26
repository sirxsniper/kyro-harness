package tui

import (
	"os"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// /instructions' "Open in" in a session of Kyro Desktop's opens the file in
// the window's editor, beside it (made first when missing), and the row is
// the window's to choose; without the window's editor it stays off.
func TestDesktopOpensInstructionsInTheEditor(t *testing.T) {
	m, _ := deskModel(t)
	var opened string
	m.desk.edit = func(path string, line int) { opened = path }
	m.cmdInstructions()
	m.pick.onPick(m.pick.items[0]) // your instructions
	var edit pickItem
	for _, it := range m.pick.items {
		if it.Value == "edit" {
			edit = it
		}
	}
	if edit.Label != "Open in your editor" {
		t.Fatalf("the row = %+v", edit)
	}
	if why := m.pickOffPage(edit); why != "" {
		t.Fatalf("the window may not open it: %s", why)
	}
	m.pick.onPick(edit)
	if want := config.Path("KYRO.md"); opened != want {
		t.Fatalf("opened %q, want %q", opened, want)
	}
	if _, err := os.Stat(opened); err != nil {
		t.Fatalf("the file was not made: %v", err)
	}
	m.desk.edit = nil
	if m.pickOffPage(edit) == "" {
		t.Fatal("without the window's editor the row is offered")
	}
}
