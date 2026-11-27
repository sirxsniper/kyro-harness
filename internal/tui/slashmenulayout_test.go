package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// column is the screen column where sub starts in the plain line s.
func column(s, sub string) int {
	i := strings.Index(s, sub)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(s[:i])
}

func frameTrueColour(t *testing.T) {
	t.Helper()
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
}

// With "/" typed, every description starts in one column, each "/" sits
// under the "/" typed in the box, the groups have headings, and the
// selection spans the box's inside.
func TestSlashMenuColumns(t *testing.T) {
	frameTrueColour(t)
	m := menuModel(t)
	m.ta.SetValue("/")
	box := ansi.Strip(strings.Split(m.bottomArea(), "\n")[1]) // the input row
	slash := column(box, "/")
	items := m.menuItems()
	nameW := menuNameWidth(items)
	view := m.viewMenu(items)
	rows := strings.Split(view, "\n")
	rows = rows[:len(rows)-1] // the hint
	descCol := -1
	var heads []string
	for _, r := range rows {
		plain := ansi.Strip(r)
		if strings.HasPrefix(strings.TrimSpace(plain), "/") {
			at := column(plain, "/")
			if at != slash {
				t.Errorf("the name starts in column %d, the typed / in %d: %q", at, slash, plain)
			}
			d := at + nameW
			if strings.TrimSpace(plain[at:d]) == "" || plain[d-1] != ' ' {
				t.Errorf("the description does not start at %d: %q", d, plain)
			}
			if descCol >= 0 && d != descCol {
				t.Errorf("descriptions in columns %d and %d", descCol, d)
			}
			descCol = d
			continue
		}
		if s := strings.TrimSpace(plain); s != "" && !strings.ContainsAny(s, "↑↓") && !strings.Contains(s, "·") {
			heads = append(heads, s)
		}
	}
	if strings.Join(heads, ",") != "Work,Session" {
		t.Errorf("headings in the first twelve rows: %v", heads)
	}
	// The selected row: two columns in, then the band to width-3.
	sel := rows[1]
	if !strings.HasPrefix(sel, "  \x1b[") || ansi.StringWidth(sel) != m.width-2 || !strings.Contains(sel, "/build") {
		t.Errorf("the selection is %d wide (want %d): %q", ansi.StringWidth(sel), m.width-2, sel)
	}
	// A long skill name keeps the column: it is cut, not let run on.
	long := []menuItem{{Name: "skill:a-very-long-skill-name-that-goes-on", Desc: "x", Group: "SKILL"}, {Name: "plan", Desc: "y", Group: "WORK"}}
	if w := menuNameWidth(long); w != 24 || ansi.StringWidth(menuName(long[0].Name, w)) != 24 {
		t.Errorf("name column %d", w)
	}
}

// The screen's own commands end with how to use the menu; a command typed
// part way shows no headings.
func TestSlashMenuHintAndNoHeadingsWhenTyping(t *testing.T) {
	m := menuModel(t)
	m.ta.SetValue("/setti")
	v := ansi.Strip(m.viewMenu(m.menuItems()))
	if !strings.Contains(v, "enter runs · tab completes · ↑↓") {
		t.Errorf("the hint for a built-in command:\n%s", v)
	}
	if strings.Contains(v, "Settings\n") || strings.Contains(v, "Session") {
		t.Errorf("headings while typing:\n%s", v)
	}
}

// Each group is together: /hotkeys and /terminal-setup with the settings.
func TestCommandGroupsAreTogether(t *testing.T) {
	seen := map[string]bool{}
	last := ""
	for _, c := range sessionCommands {
		if c.Group != last {
			if seen[c.Group] {
				t.Fatalf("%s comes back after another group at /%s", c.Group, c.Name)
			}
			seen[c.Group], last = true, c.Group
		}
	}
	group := map[string]string{}
	for _, c := range sessionCommands {
		group[c.Name] = c.Group
	}
	for _, name := range []string{"settings", "model", "mode", "effort", "agents", "connect", "hotkeys", "terminal-setup"} {
		if group[name] != "SETTINGS" {
			t.Errorf("/%s is in %q", name, group[name])
		}
	}
	h := ansi.Strip(menuModel(t).helpBlock()(160))
	set := h[strings.Index(h, "\n  Settings"):]
	if !strings.Contains(set, "/hotkeys") || !strings.Contains(set, "/terminal-setup") || strings.Contains(set, "/search") {
		t.Errorf("the help's Settings:\n%s", set)
	}
}
