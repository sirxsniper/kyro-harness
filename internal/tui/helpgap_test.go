package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// gapAfter is how many spaces follow name at the start of row (after its
// indent); -1 when the row does not start with it.
func gapAfter(row, name string) int {
	r := strings.TrimLeft(row, " ")
	if !strings.HasPrefix(r, name) {
		return -1
	}
	rest := r[len(name):]
	return len(rest) - len(strings.TrimLeft(rest, " "))
}

// In /help and the slash menu every key and every command has two spaces
// at least before its meaning, the longest too; a key that would have
// fewer has its meaning on the row under it.
func TestHelpAndMenuNamesHaveRoomBeforeTheirMeaning(t *testing.T) {
	m := fullModel(t, 160, 45)
	h := ansi.Strip(m.helpBlock()(160))
	rows := strings.Split(h, "\n")
	for _, k := range []string{"ctrl+c twice, ctrl+d", "ctrl+home / ctrl+end", "shift+↑ / shift+↓", "esc esc"} {
		found := false
		for _, r := range rows {
			if g := gapAfter(r, k); g >= 0 && strings.HasPrefix(r, "    "+k) {
				found = true
				if g < 2 && strings.TrimSpace(r) != k {
					t.Errorf("%q: %d spaces: %q", k, g, r)
				}
			}
		}
		if !found {
			t.Errorf("no %q row:\n%s", k, h)
		}
	}
	commands := 0
	for _, r := range rows {
		if !strings.HasPrefix(r, "    /") {
			continue
		}
		commands++
		name := strings.Fields(r)[0]
		if g := gapAfter(r, name); g < 2 {
			t.Errorf("%s: %d spaces: %q", name, g, r)
		}
	}
	if commands == 0 || !strings.Contains(h, "/terminal-setup  How to make") {
		t.Fatalf("the commands:\n%s", h)
	}

	m.ta.SetValue("/")
	items := m.menuItems()
	menu := ansi.Strip(m.viewMenu(items))
	shown := 0
	for _, r := range strings.Split(menu, "\n") {
		if s := strings.TrimSpace(r); strings.HasPrefix(s, "/") {
			shown++
			if name := strings.Fields(s)[0]; gapAfter(s, name) < 2 {
				t.Errorf("menu %s: %q", name, r)
			}
		}
	}
	w := menuNameWidth(items)
	for _, it := range items { // the rows further down the menu too
		if n := menuName(it.Name, w); ansi.StringWidth(n) != w || !strings.HasSuffix(n, "  ") {
			t.Errorf("menu %s: %q", it.Name, n)
		}
	}
	if shown == 0 {
		t.Fatalf("the menu:\n%s", menu)
	}
}

// /help's text stops a cell short of the width it is drawn at, so a row
// that wraps never meets the scrollbar beside the conversation.
func TestHelpRowsLeaveTheScrollbarsColumn(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 45}} {
		m := fullModel(t, sz[0], sz[1])
		w := m.contentWidth()
		for _, r := range strings.Split(ansi.Strip(m.helpBlock()(w)), "\n") {
			if ansi.StringWidth(r) >= w {
				t.Errorf("%dx%d: a row %d wide in %d: %q", sz[0], sz[1], ansi.StringWidth(r), w, r)
			}
		}
	}
}
