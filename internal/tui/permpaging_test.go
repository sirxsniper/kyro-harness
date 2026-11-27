package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Paging through the permission box's full view to its end changes which
// lines it says show and never the keys after that: the keys that go for
// want of room are judged against the widest the position can be. This
// holds on the compact keys row, on the full view's own position row and
// while a reason is typed, and the box round the command keeps its width.
func TestPermissionFullViewKeysStayWhilePaging(t *testing.T) {
	for _, sc := range []struct {
		w, h, lines int
		typing      bool
	}{
		{80, 18, 40, false}, {80, 17, 40, false}, {80, 12, 40, false}, {100, 13, 40, false},
		{60, 12, 150, false}, {60, 30, 150, false}, {80, 24, 1200, false},
		{80, 12, 40, true}, {60, 13, 150, true},
	} {
		name := fmt.Sprintf("%dx%d, %d lines", sc.w, sc.h, sc.lines)
		if sc.typing {
			name += ", typing"
		}
		m := fullModel(t, sc.w, sc.h)
		for i := range 60 {
			m.emit(static(fmt.Sprintf("  conversation line %d", i)))
		}
		askPerm(m, shellReq(longScript(sc.lines, 0, "")))
		m.View()
		m.Update(boxKey("ctrl+o"))
		if sc.typing {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("use ruff")})
		}
		var first []string
		pages := 0
		for {
			v := ansi.Strip(m.View())
			if n := len(strings.Split(v, "\n")); n != sc.h {
				t.Fatalf("%s: %d rows", name, n)
			}
			from, to, of, ok := shownLines(keysRow(v))
			if !ok {
				t.Fatalf("%s: the full view says which lines show:\n%s", name, v)
			}
			keys := append(afterPosition(v), innerTop(v))
			if first == nil {
				first = keys
			} else if strings.Join(keys, "\n") != strings.Join(first, "\n") {
				t.Fatalf("%s, lines %d-%d: the keys changed while paging:\nfirst page: %q\nthis page:  %q\n%s", name, from, to, first, keys, v)
			}
			if to == of {
				break
			}
			if pages++; pages > of {
				t.Fatalf("%s: pgdn never reaches the end:\n%s", name, v)
			}
			m.Update(boxKey("pgdown"))
		}
		if pages < 2 {
			t.Fatalf("%s: only %d pages, too few to show the keys stay", name, pages)
		}
	}
}

// afterPosition is what follows which lines show on the full view's rows
// of keys: the rest of the row that says it, and the row that ends with
// what Esc does when that is another row.
func afterPosition(v string) []string {
	var out []string
	if _, rest, ok := strings.Cut(keysRow(v), " · "); ok {
		out = append(out, rest)
	}
	for _, row := range strings.Split(v, "\n") {
		r := strings.TrimRight(strings.TrimLeft(row, " │"), " │")
		if (strings.HasSuffix(r, "esc decline") || strings.HasSuffix(r, "esc back")) && !strings.HasPrefix(r, "line") {
			out = append(out, r)
		}
	}
	return out
}

// innerTop is the top border of the box round a command inside the
// permission box, "" when it has none.
func innerTop(v string) string {
	for _, row := range strings.Split(v, "\n") {
		if r := strings.TrimLeft(row, " │"); strings.HasPrefix(r, "╭") && strings.HasPrefix(strings.TrimLeft(row, " "), "│") {
			return strings.TrimRight(r, " │")
		}
	}
	return ""
}

// A full view with room for one line of the preview says "line 4 of 30",
// not "lines 4-4 of 30".
func TestPermissionFullViewNamesALoneLine(t *testing.T) {
	alone := 0
	for _, w := range []int{60, 80, 100, 160} {
		for h := 8; h <= 14; h++ {
			m := fullModel(t, w, h)
			for i := range 60 {
				m.emit(static(fmt.Sprintf("  conversation line %d", i)))
			}
			req := shellReq(longScript(30, 0, ""))
			req.Sub = "critic"
			req.Args["directory"] = "sub/dir"
			askPerm(m, req)
			m.View()
			m.Update(boxKey("ctrl+o"))
			for page := range 3 {
				v := ansi.Strip(m.View())
				from, to, _, ok := shownLines(keysRow(v))
				if !ok {
					t.Fatalf("%dx%d: the full view says which lines show:\n%s", w, h, v)
				}
				if from == to {
					alone++
					if want := fmt.Sprintf("line %d of 30 · ", page+1); !strings.HasPrefix(keysRow(v), want) {
						t.Fatalf("%dx%d page %d: the keys row starts %q:\n%s", w, h, page, want, v)
					}
				}
				if strings.Contains(v, fmt.Sprintf("lines %d-%d ", from, from)) {
					t.Fatalf("%dx%d: one line is named as a range:\n%s", w, h, v)
				}
				m.Update(boxKey("pgdown"))
			}
		}
	}
	if alone == 0 {
		t.Fatal("no window gave the full view a single line")
	}
	for _, c := range []struct {
		first, count, n int
		want            string
	}{{7, 1, 30, "line 7 of 30"}, {7, 6, 30, "lines 7-12 of 30"}, {1, 2, 2, "lines 1-2 of 2"}} {
		if got := linesShown(c.first, c.count, c.n); got != c.want {
			t.Fatalf("linesShown(%d, %d, %d) = %q, want %q", c.first, c.count, c.n, got, c.want)
		}
	}
}
