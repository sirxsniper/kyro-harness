package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestUserKeys(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.MkdirAll(config.Path(), 0o700)
	os.WriteFile(keysFile(), []byte(`{"redraw": "ctrl+r", "copy_reply": "ctrl+y", "nonsense": "ctrl+q", "stop": "enter"}`), 0o600)
	km, user, problems := loadKeys()
	if km.resolve("ctrl+r") != "ctrl+l" || km.resolve("ctrl+y") != "action:copy_reply" || km.resolve("ctrl+o") != "ctrl+o" {
		t.Fatalf("%v", km)
	}
	if user["redraw"] != "ctrl+r" || len(problems) != 2 {
		t.Fatalf("user %v problems %v", user, problems)
	}
	m := memoryModel(t)
	m.keys, m.userKeys = km, user
	m.cmdHotkeys()
	out := ""
	for _, b := range m.printed {
		out += ansi.Strip(b(120))
	}
	if !strings.Contains(out, "redraw") || !strings.Contains(out, "ctrl+r") || !strings.Contains(out, "(and ctrl+l)") {
		t.Fatalf("/hotkeys shows the keys:\n%s", out)
	}
	// The descriptions line up, whatever colour the key is drawn in.
	col := -1
	for _, l := range strings.Split(out, "\n") {
		for _, what := range []string{"copy the last reply", "redraw the screen", "stop Kyro"} {
			if i := strings.Index(l, what); i >= 0 {
				if col >= 0 && i != col {
					t.Fatalf("misaligned at %q:\n%s", what, out)
				}
				col = i
			}
		}
	}
	// ctrl+y copies the last reply: with no reply yet, it says so.
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	out = ""
	for _, b := range m.printed {
		out += ansi.Strip(b(120))
	}
	if !strings.Contains(out, "No reply to copy yet") {
		t.Fatalf("the bound key runs its action:\n%s", out)
	}
}
