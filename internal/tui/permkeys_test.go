package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// permKeys is the permission box's keys row: the row that ends with what
// Esc does, inside the border.
func permKeys(v, esc string) string {
	row := ""
	for _, r := range strings.Split(v, "\n") {
		if t := strings.Trim(r, " │"); strings.Contains(t, esc) {
			row = t
		}
	}
	return row
}

// In the usual and the compact cut views, at every width from 40 to 59
// columns, the keys row ends with what Esc does, whole: the arrows' key,
// the number key and Enter's go first, and what is left is cut before it.
// Typing a reason keeps the way back the same way.
func TestPermissionKeysKeepEscAtNarrowWidths(t *testing.T) {
	cut := 0
	for _, n := range []int{3, 40, 1000} {
		for w := 40; w < 60; w++ {
			for _, h := range []int{12, 16, 20, 24, 30, 45} {
				m := fullModel(t, w, h)
				for i := range 30 {
					m.emit(static(fmt.Sprintf("  conversation line %d", i)))
				}
				askPerm(m, shellReq(longScript(n, 0, "")))
				v := m.View()
				if rows := strings.Split(v, "\n"); len(rows) != h {
					t.Fatalf("%d lines at %dx%d: %d rows", n, w, h, len(rows))
				}
				plain := ansi.Strip(v)
				if m.perm.cut {
					cut++
				}
				keys := permKeys(plain, "esc")
				if keys != "esc decline" && !strings.HasSuffix(keys, " · esc decline") {
					t.Fatalf("%d lines at %dx%d: the keys row is %q:\n%s", n, w, h, keys, plain)
				}
				if m.perm.cut && !strings.Contains(keys, "ctrl+o all lines") && !strings.Contains(plain, "ctrl+o shows") {
					t.Fatalf("%d lines at %dx%d: a cut preview says how to see the rest:\n%s", n, w, h, plain)
				}
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
				plain = ansi.Strip(m.View())
				if keys := permKeys(plain, "esc"); keys != "esc back" && !strings.HasSuffix(keys, " · esc back") {
					t.Fatalf("%d lines at %dx%d typing: the keys row is %q:\n%s", n, w, h, keys, plain)
				}
			}
		}
	}
	if cut == 0 {
		t.Fatal("no window cut the preview")
	}
}

// The number keys answer a permission box, and its keys row says so, as
// the question box's does: "1-3 pick", or "1-2 pick" when there is no
// "don't ask again".
func TestPermissionKeysNameTheNumbers(t *testing.T) {
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		askPerm(m, shellReq("git push"))
		if keys := permKeys(ansi.Strip(m.View()), "esc"); keys != "↑↓ choose · 1-3 pick · enter confirm · esc decline" {
			t.Fatalf("%dx%d: %q", sz[0], sz[1], keys)
		}
		m.perm = nil
		req := shellReq("cat .kyro/plans/a.md")
		req.Verdict.Category = permission.CatKyro
		askPerm(m, req)
		if keys := permKeys(ansi.Strip(m.View()), "esc"); keys != "↑↓ choose · 1-2 pick · enter confirm · esc decline" {
			t.Fatalf("%dx%d, two choices: %q", sz[0], sz[1], keys)
		}
	}
}
