package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The full view of a box with room for three rows of the preview always
// says how to go back to fewer lines, on every page: when the row that
// says which lines show has no room for "ctrl+o fewer", the keys row says
// it before what Esc does. That holds while a reason is typed, and the
// keys that page stay in sight too unless the window is very narrow.
func TestPermissionFullViewSaysHowToGoBack(t *testing.T) {
	type size struct{ w, h, lines int }
	var sizes []size
	for _, w := range []int{44, 50, 56, 60, 61, 62, 63, 64, 70, 80, 100, 160} {
		for _, h := range []int{18, 20, 24, 29, 30, 40} {
			for _, lines := range []int{30, 150, 1200} {
				sizes = append(sizes, size{w, h, lines})
			}
		}
	}
	checked := 0
	for _, sc := range sizes {
		for _, typing := range []bool{false, true} {
			name := fmt.Sprintf("%dx%d, %d lines", sc.w, sc.h, sc.lines)
			esc := "esc decline"
			if typing {
				name += ", typing"
				esc = "esc back"
			}
			m := fullModel(t, sc.w, sc.h)
			for i := range 60 {
				m.emit(static(fmt.Sprintf("  conversation line %d", i)))
			}
			askPerm(m, shellReq(longScript(sc.lines, 0, "")))
			if typing {
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("use ruff")})
			}
			if strings.Contains(ansi.Strip(m.View()), "… ctrl+o shows the change") {
				continue // the compact box: one row holds every key
			}
			checked++
			m.Update(boxKey("ctrl+o"))
			// The first page, the next, and the last.
			for _, k := range []string{"", "pgdown", "end"} {
				if k != "" {
					m.Update(boxKey(k))
				}
				v := ansi.Strip(m.View())
				if n := len(strings.Split(v, "\n")); n != sc.h {
					t.Fatalf("%s after %q: %d rows", name, k, n)
				}
				if _, _, _, ok := shownLines(keysRow(v)); !ok {
					t.Fatalf("%s after %q: the full view says which lines show:\n%s", name, k, v)
				}
				if !strings.Contains(v, "ctrl+o fewer") {
					t.Fatalf("%s after %q: the full view says how to go back to fewer lines:\n%s", name, k, v)
				}
				if sc.w >= 50 && !strings.Contains(v, "pgup/pgdn") {
					t.Fatalf("%s after %q: the full view says how to page:\n%s", name, k, v)
				}
				if !endsARow(v, " · "+esc) {
					t.Fatalf("%s after %q: a row of keys ends with what Esc does:\n%s", name, k, v)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no window drew the box's usual shape")
	}

	// At 60x30 a command of 150 lines makes the row that says which lines
	// show too narrow for "ctrl+o fewer": the keys row has it on every page.
	m := fullModel(t, 60, 30)
	for i := range 60 {
		m.emit(static(fmt.Sprintf("  conversation line %d", i)))
	}
	askPerm(m, shellReq(longScript(150, 0, "")))
	m.View()
	m.Update(boxKey("ctrl+o"))
	pages := 0
	for {
		v := ansi.Strip(m.View())
		from, to, of, ok := shownLines(keysRow(v))
		if !ok {
			t.Fatalf("60x30: the full view says which lines show:\n%s", v)
		}
		if !strings.HasPrefix(keysRow(v), fmt.Sprintf("lines %d-%d of 150 · pgup/pgdn", from, to)) || !endsARow(v, "enter confirm · ctrl+o fewer · esc decline") {
			t.Fatalf("60x30, lines %d-%d: the keys row says how to go back to fewer lines:\n%s", from, to, v)
		}
		if to == of {
			break
		}
		if pages++; pages > of {
			t.Fatalf("60x30: pgdn never reaches the end:\n%s", v)
		}
		m.Update(boxKey("pgdown"))
	}
	if pages < 10 {
		t.Fatalf("60x30: %d pages, too few for 150 lines", pages)
	}
}

// endsARow reports whether a row of the box ends with s, leaving out the
// border and the padding.
func endsARow(v, s string) bool {
	for _, row := range strings.Split(v, "\n") {
		if strings.HasSuffix(strings.TrimRight(row, " │┃"), s) {
			return true
		}
	}
	return false
}
