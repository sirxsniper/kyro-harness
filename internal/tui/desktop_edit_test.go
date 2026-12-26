package tui

import (
	"os"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/remote"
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

// desktop.extensions lists what the session loaded, as data, every list
// present (empty, not missing).
func TestDesktopExtensions(t *testing.T) {
	m, v := deskModel(t)
	r := deskRun(t, m, v, remote.Command{Type: "desktop.extensions", ID: "x1"})
	res, _ := r["result"].(map[string]any)
	for _, k := range []string{"mcp", "skills", "hooks", "guides", "plugins", "commands", "agents"} {
		if _, ok := res[k].([]any); !ok {
			t.Fatalf("%s = %#v", k, res[k])
		}
	}
	if d, _ := res["dirs"].(map[string]any); d["plugins"] != config.PluginsDir() {
		t.Fatalf("dirs = %v", res["dirs"])
	}
}
