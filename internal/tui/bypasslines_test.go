package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The start screen says nothing of Bypass: the mode shows in the header,
// the status bar and the message box.
func TestWelcomeHasNoBypassLine(t *testing.T) {
	m := memoryModel(t)
	m.a.SetMode(permission.Full)
	for w := 40; w <= 120; w++ {
		if s := ansi.Strip(m.welcome(w, 12)); strings.Contains(s, "Bypass") {
			t.Fatalf("width %d: %q", w, s)
		}
	}
}

// The Bypass choice of /mode says what Bypass is now, whole at 80
// columns (on a second row under itself where one is too short), with any
// mode in use.
func TestBypassChoiceIsWholeAt80Columns(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(80, 30))
	inner := func(l string) string { return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│")) }
	for _, mode := range []permission.Mode{permission.Ask, permission.Auto, permission.Full} {
		m.a.SetMode(mode)
		m.cmdMode("")
		lines := strings.Split(ansi.Strip(m.viewPicker()), "\n")
		found := false
		for i, l := range lines {
			if !strings.Contains(l, "Bypass") {
				continue
			}
			found = true
			text := inner(l)
			if i+1 < len(lines) && inner(lines[i+1]) != "" {
				text += " " + inner(lines[i+1])
			}
			if text = strings.Join(strings.Fields(text), " "); !strings.Contains(text, "tools and commands run unasked; its questions and plans still come to you; this session only") || strings.Contains(text, "…") {
				t.Errorf("%v: the Bypass row is cut: %q", mode, text)
			}
			for _, r := range lines[i : i+2] {
				if n := cellWidth(r); n > 80 {
					t.Errorf("%d columns: %q", n, r)
				}
			}
			break
		}
		if !found {
			t.Errorf("%v: no Bypass row", mode)
		}
	}
}
