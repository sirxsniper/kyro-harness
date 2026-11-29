package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// In a window too short for three rows of the preview, the full view's keys
// row keeps the way back to fewer lines and what Esc does at every width
// from 44 columns, for a short command and a very long one: which lines
// show is cut first.
func TestCompactFullViewKeepsFewerAtNarrowWidths(t *testing.T) {
	compact, shown := 0, 0
	for _, n := range []int{40, 100, 1000} {
		for w := 44; w < 60; w++ {
			for h := 10; h <= 20; h++ {
				m := fullModel(t, w, h)
				for i := range 60 {
					m.emit(static(fmt.Sprintf("  conversation line %d", i)))
				}
				askPerm(m, shellReq(longScript(n, 0, "")))
				if !strings.Contains(ansi.Strip(m.View()), "… ctrl+o shows the change") {
					continue // the usual shape: its own test
				}
				compact++
				m.Update(boxKey("ctrl+o"))
				v := m.View()
				if rows := strings.Split(v, "\n"); len(rows) != h {
					t.Fatalf("%d lines at %dx%d: %d rows", n, w, h, len(rows))
				}
				full := ansi.Strip(v)
				keys := ""
				for _, row := range strings.Split(full, "\n") {
					if r := strings.Trim(row, " │"); strings.HasSuffix(r, "esc decline") {
						keys = r
					}
				}
				if !strings.HasSuffix(keys, "ctrl+o fewer · esc decline") || strings.Contains(keys, "…") {
					t.Fatalf("%d lines at %dx%d: the keys row is %q:\n%s", n, w, h, keys, full)
				}
				// Which lines show, when it has room, in full or short.
				if pos := strings.TrimSuffix(keys, "ctrl+o fewer · esc decline"); pos != "" {
					var a, b, of int
					short := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSuffix(pos, " · "), "lines "), "line ")
					if _, err := fmt.Sscanf(short, "%d-%d of %d", &a, &b, &of); err != nil {
						if _, err := fmt.Sscanf(short, "%d of %d", &a, &of); err != nil || of != n {
							t.Fatalf("%d lines at %dx%d: %q says which lines show", n, w, h, pos)
						}
					} else if of != n {
						t.Fatalf("%d lines at %dx%d: %q says which lines show", n, w, h, pos)
					}
					shown++
				}
			}
		}
	}
	if compact == 0 || shown == 0 {
		t.Fatalf("%d windows drew the compact box, %d said which lines show", compact, shown)
	}
}

// The sessions picker has keys of its own: in a narrow window they wrap at
// the joins rather than being cut, and the last row ends with what Esc
// does.
func TestNarrowPickerKeepsEveryKey(t *testing.T) {
	for _, w := range []int{40, 50, 60, 80} {
		m := fullModel(t, w, 30)
		m.pick = &picker{title: "Open an earlier session", items: []pickItem{{Label: "tags feature", Detail: "Mon 2 Jan 15:04", Value: "a"}}, filter: true,
			keys: []pickKey{{key: "ctrl+r", label: "rename"}, {key: "ctrl+d", label: "delete"}}}
		v := ansi.Strip(m.viewPicker())
		var rows []string
		for _, row := range strings.Split(v, "\n") {
			text := strings.TrimSpace(strings.Trim(strings.TrimSpace(row), "│"))
			if strings.HasPrefix(text, "↑↓ choose") || strings.HasPrefix(text, "enter select") || strings.HasPrefix(text, "ctrl+") || strings.HasPrefix(text, "esc close") {
				rows = append(rows, text)
			}
		}
		keys := strings.Join(rows, " · ")
		if len(rows) == 0 || !strings.HasSuffix(rows[len(rows)-1], " · esc close") || strings.Contains(keys, "…") {
			t.Fatalf("%d wide: the keys rows end with what Esc does, nothing cut:\n%s", w, v)
		}
		for _, k := range []string{"enter select", "ctrl+r rename", "ctrl+d delete"} {
			if !strings.Contains(keys, k) {
				t.Fatalf("%d wide: %q is not shown whole:\n%s", w, k, v)
			}
		}
		if n := len(strings.Split(m.View(), "\n")); n != 30 {
			t.Fatalf("%d wide: %d rows", w, n)
		}
	}
}

// In a narrow window the question box's keys row ends with what Esc does,
// whole, for the plan's approval, the checks, a goal's criteria and an
// offer: the number key goes first, then Enter's (an offer's Enter text is
// cut instead).
func TestNarrowQuestionBoxKeepsEveryEsc(t *testing.T) {
	for _, sc := range []struct {
		name, header, esc string
		offer             bool
	}{
		{"plain", "", "esc skip", false},
		{"plan", "Plan", "esc sends it back unanswered", false},
		{"checks", "Checks", "esc keeps them", false},
		{"goal", "Goal", "esc leaves them unagreed", false},
		{"offer", "", "esc closes", true},
	} {
		for w := 40; w <= 80; w++ {
			m := fullModel(t, w, 45)
			m.ask = newAsk(tools.Question{Text: "Approve the plan?", Header: sc.header, Options: []string{"Approve", "Change it"}, Recommended: 0}, make(chan string, 1))
			m.ask.offer = sc.offer
			v := ansi.Strip(m.viewAsk())
			row := ""
			for _, r := range strings.Split(v, "\n") {
				if strings.HasSuffix(strings.TrimRight(r, " │┃"), sc.esc) {
					row = strings.Trim(r, " │")
				}
			}
			if row == "" || strings.Contains(strings.TrimSuffix(row, sc.esc), "esc") || !strings.Contains(row, " · ") && row != sc.esc {
				t.Fatalf("%s at %d: the keys row ends with %q, whole:\n%s", sc.name, w, sc.esc, v)
			}
			if sc.offer && !strings.Contains(row, "enter sends it") {
				t.Fatalf("%s at %d: what Enter does stays, cut if need be: %q", sc.name, w, row)
			}
			if !sc.offer && strings.Contains(row, "…") {
				t.Fatalf("%s at %d: keys go whole or not at all: %q", sc.name, w, row)
			}
			// Typing an answer keeps what Esc does too.
			m.ask.typing = true
			v = ansi.Strip(m.viewAsk())
			if !strings.Contains(v, "esc") || func() bool {
				for _, r := range strings.Split(v, "\n") {
					if r = strings.TrimRight(r, " │┃"); strings.Contains(r, "esc") && !strings.HasSuffix(r, "esc closes") && !strings.HasSuffix(r, "esc back to the choices") {
						return true
					}
				}
				return false
			}() {
				t.Fatalf("%s at %d typing: the keys row ends with what Esc does:\n%s", sc.name, w, v)
			}
		}
	}
}

// A recommended choice whose label leaves no room for the mark has the mark
// on the row under it, never broken across rows.
func TestNarrowQuestionBoxKeepsTheMarkWhole(t *testing.T) {
	for _, w := range []int{40, 46, 80} {
		m := fullModel(t, w, 45)
		m.ask = newAsk(tools.Question{Text: "Which storage should tags use?", Options: []string{"A list on each note", "A separate index"}, Recommended: 0}, make(chan string, 1))
		v := ansi.Strip(m.viewAsk())
		if !strings.Contains(v, "recommended") {
			t.Fatalf("%d wide: the mark is whole:\n%s", w, v)
		}
		for _, row := range strings.Split(v, "\n") {
			if ansi.StringWidth(row) > w {
				t.Fatalf("%d wide: a row is %d wide:\n%s", w, ansi.StringWidth(row), v)
			}
		}
	}
}
