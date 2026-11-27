package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// In a window too short for three rows of the preview, whatever of the
// box's top the cut view shows, the full view shows too, and both fill the
// window exactly. A box that fits in the rows the frame gives it, once the
// blank row above the keys has gone, keeps its top border in both views;
// one a row taller keeps its title. The full view's keys row says which
// lines show and the way back to fewer lines, and ends with what Esc does:
// when it has no room for the keys that page as well, as at 60 columns,
// those go first.
func TestPermissionCompactFullViewKeepsItsTop(t *testing.T) {
	critic := shellReq(longScript(30, 0, ""))
	critic.Sub = "critic"
	critic.Args["directory"] = "sub/dir"
	checks := agent.PermissionRequest{Tool: "try_checks", Summary: "checks given",
		Args:    map[string]any{"checks": []any{"python3 -m unittest -q", "sh .kyro/checks/tags.sh", "ruff check ."}},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatShell, Reason: "runs a command"}}
	folder := shellReq(longScript(30, 0, ""))
	folder.Args["directory"] = "sub/dir"
	scenes := []struct {
		name, title string
		req         agent.PermissionRequest
	}{
		{"plain", "Kyro wants to run this command", shellReq(longScript(30, 0, ""))},
		{"folder", "Kyro wants to run this command", folder},
		{"critic", "Kyro wants to run this command (for the critic)", critic},
		{"checks", "Kyro wants to run these checks", checks},
	}
	// What each view must keep: "top" the border above the title, "title"
	// at least the title. The status bar takes one row at 80 columns and at
	// 160 (beside the sidebar), and two at 100, and the frame keeps one row
	// of the conversation.
	keeps := map[string]string{
		"plain 100x10": "title", "plain 100x11": "top", "plain 160x10": "top", "plain 80x10": "top",
		"checks 100x10": "title", "checks 100x11": "top", "checks 160x10": "top", "checks 80x10": "top",
		"folder 100x11": "title", "folder 100x12": "top", "folder 160x10": "title", "folder 160x11": "top", "folder 80x10": "title", "folder 80x11": "top",
		"critic 100x11": "title", "critic 100x12": "top", "critic 160x10": "title", "critic 160x11": "top", "critic 80x10": "title", "critic 80x11": "top",
	}
	tops := 0
	for _, sc := range scenes {
		for _, sz := range [][2]int{{100, 10}, {100, 11}, {100, 12}, {100, 13}, {160, 10}, {160, 11}, {160, 12}, {80, 10}, {80, 11}, {80, 12}, {80, 13}, {60, 10}, {60, 12}, {60, 14}} {
			key := fmt.Sprintf("%s %dx%d", sc.name, sz[0], sz[1])
			m := fullModel(t, sz[0], sz[1])
			for i := range 60 {
				m.emit(static(fmt.Sprintf("  conversation line %d", i)))
			}
			askPerm(m, sc.req)
			frame := func(what string) string {
				lines := strings.Split(m.View(), "\n")
				if len(lines) != sz[1] {
					t.Fatalf("%s %dx%d %s: %d rows", sc.name, sz[0], sz[1], what, len(lines))
				}
				return ansi.Strip(strings.Join(lines, "\n"))
			}
			cut := frame("cut")
			if !strings.Contains(cut, "… ctrl+o shows the change") {
				if keeps[key] != "" {
					t.Fatalf("%s: the box is the short one:\n%s", key, cut)
				}
				continue // room for the preview: the full view has its own test
			}
			m.Update(boxKey("ctrl+o"))
			full := frame("full")
			for view, v := range map[string]string{"cut": cut, "full": full} {
				switch keeps[key] {
				case "top":
					if !boxTopShows(v, sc.title) {
						t.Fatalf("%s: the %s view keeps the box's top border:\n%s", key, view, v)
					}
				case "title":
					if !strings.Contains(v, sc.title) {
						t.Fatalf("%s: the %s view keeps the title:\n%s", key, view, v)
					}
				}
			}
			if keeps[key] == "top" {
				for _, row := range strings.Split(cut, "\n") {
					if strings.Contains(row, "│") && strings.Trim(row, " │┃") == "" {
						t.Fatalf("%s: the blank row above the keys goes when the box needs its row:\n%s", key, cut)
					}
				}
			}
			keys := keysRow(full)
			if _, _, _, ok := shownLines(keys); !ok || !strings.Contains(keys, " · ctrl+o fewer · ") || !strings.HasSuffix(keys, " · esc decline") {
				t.Fatalf("%s %dx%d: the full view says which lines show on the keys row, which says the way back to fewer lines and ends with what Esc does:\n%s", sc.name, sz[0], sz[1], full)
			}
			if sz[0] >= 80 && !strings.Contains(keys, " · pgup/pgdn · ctrl+o fewer") {
				t.Fatalf("%s %dx%d: the full view says how to page:\n%s", sc.name, sz[0], sz[1], full)
			}
			if strings.Contains(cut, sc.title) && !strings.Contains(full, sc.title) {
				t.Fatalf("%s %dx%d: the title shows in the full view as in the cut one:\ncut:\n%s\nfull:\n%s", sc.name, sz[0], sz[1], cut, full)
			}
			if boxTopShows(cut, sc.title) {
				tops++
				if !boxTopShows(full, sc.title) {
					t.Fatalf("%s %dx%d: the top border shows in the full view as in the cut one:\ncut:\n%s\nfull:\n%s", sc.name, sz[0], sz[1], cut, full)
				}
			}
			from, to, of, ok := shownLines(keysRow(full))
			if !ok || from != 1 {
				t.Fatalf("%s: the full view starts at the first line:\n%s", key, full)
			}
			if to == of {
				continue // the whole preview shows: nothing to page to
			}
			m.Update(boxKey("pgdown"))
			if full = frame("full, pgdown"); func() bool { from, _, _, ok := shownLines(keysRow(full)); return !ok || from == 1 }() {
				t.Fatalf("%s %dx%d: pgdn moves the full view on:\n%s", sc.name, sz[0], sz[1], full)
			}
		}
	}
	if tops == 0 {
		t.Fatal("no scene drew a compact box whole")
	}
}

// keysRow is the box's row that says which lines its full view shows,
// without the border and the padding.
func keysRow(v string) string {
	for _, row := range strings.Split(v, "\n") {
		if r := strings.TrimLeft(row, " │"); strings.HasPrefix(r, "line ") || strings.HasPrefix(r, "lines ") {
			return strings.TrimRight(r, " │")
		}
	}
	return ""
}

// shownLines reads which lines a row says show, "line 4 of 30" or "lines
// 4-9 of 30", at its start.
func shownLines(row string) (from, to, of int, ok bool) {
	if _, err := fmt.Sscanf(row, "lines %d-%d of %d", &from, &to, &of); err == nil {
		return from, to, of, true
	}
	if _, err := fmt.Sscanf(row, "line %d of %d", &from, &of); err == nil {
		return from, from, of, true
	}
	return 0, 0, 0, false
}

// Each row more of a short window gives the full view a line more of the
// preview, and while lines are left to page to, the frame keeps one row of
// the conversation and no more. Where the window first has room for three
// rows of the preview in the cut view, the full view keeps the box's usual
// shape and shows fewer lines only by the rows that shape adds: the reason
// and Undo rows, the border round the command and, when the keys row has no
// room for it, the row that says which lines show. It keeps no blank rows.
func TestPermissionFullViewGrowsWithAShortWindow(t *testing.T) {
	folder := shellReq(longScript(30, 0, ""))
	folder.Args["directory"] = "sub/dir"
	critic := shellReq(longScript(30, 0, ""))
	critic.Sub = "critic"
	critic.Args["directory"] = "sub/dir"
	del := shellReq(longScript(30, 0, ""))
	del.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files"}
	scenes := []struct {
		name string
		req  agent.PermissionRequest
	}{{"plain", shellReq(longScript(30, 0, ""))}, {"folder", folder}, {"critic", critic}, {"delete", del}}
	compact, crossed := 0, 0
	for _, sc := range scenes {
		for _, w := range []int{60, 80, 100, 160} {
			// lastLeft: the window one row shorter had lines left to page
			// to and room for the whole box.
			last, lastH, lastCompact, lastLeft := 0, 0, false, false
			for h := 10; h < 30; h++ {
				m := fullModel(t, w, h)
				for i := range 60 {
					m.emit(static(fmt.Sprintf("  conversation line %d", i)))
				}
				askPerm(m, sc.req)
				isCompact := strings.Contains(ansi.Strip(m.View()), "… ctrl+o shows the change")
				if isCompact {
					compact++
				}
				m.Update(boxKey("ctrl+o"))
				full := ansi.Strip(m.View())
				from, to, of, ok := shownLines(keysRow(full))
				if !ok {
					t.Fatalf("%s %dx%d: the full view says which lines show:\n%s", sc.name, w, h, full)
				}
				n := to - from + 1
				want := last // the fewest lines this window may show
				if lastLeft {
					want = last + 1
				}
				if lastCompact && !isCompact {
					// The rows the box's usual shape adds to the compact one.
					crossed++
					added := 0
					if innerTop(full) != "" {
						added += 2
					}
					if !strings.HasSuffix(keysRow(full), "esc decline") {
						added++ // which lines show has a row of its own
					}
					added += rowIndex(full, "1  Yes") - rowIndex(full, "Why it asks")
					want = last + 1 - added
				}
				if last > 0 && n < want {
					t.Fatalf("%s %dx%d: the full view shows %d lines, %d at %dx%d, so at least %d here:\n%s", sc.name, w, h, n, last, w, lastH, want, full)
				}
				rows := strings.Count(full, "conversation line")
				last, lastH, lastCompact, lastLeft = n, h, isCompact, to < of && rows == 1 && boxTopShows(full, "Kyro wants to run")
				if to < of && rows != 1 && !isCompact {
					t.Fatalf("%s %dx%d: the full view leaves %d rows of the conversation, not one:\n%s", sc.name, w, h, rows, full)
				}
				for _, row := range strings.Split(full, "\n") {
					if strings.Contains(row, "│") && strings.Trim(row, " │") == "" {
						t.Fatalf("%s %dx%d: a short window's full view keeps no blank rows:\n%s", sc.name, w, h, full)
					}
				}
			}
			if last < 12 {
				t.Fatalf("%s at %d columns: the full view never got past %d lines", sc.name, w, last)
			}
		}
	}
	if compact == 0 || crossed == 0 {
		t.Fatalf("%d windows drew the compact box and %d crossed to the usual one", compact, crossed)
	}
}

// rowIndex is the first row of v that holds s, -1 when none does.
func rowIndex(v, s string) int {
	for i, row := range strings.Split(v, "\n") {
		if strings.Contains(row, s) {
			return i
		}
	}
	return -1
}

// In a narrow window the full view's keys row still ends with the way back
// to fewer lines and what Esc does, while choosing and while a reason is
// typed: Enter's key and the keys that page go first, and which lines show
// is cut before Esc's key is.
func TestPermissionCompactFullViewKeepsEsc(t *testing.T) {
	for _, h := range []int{9, 10, 11, 12, 13, 14} {
		m := fullModel(t, 60, h)
		for i := range 60 {
			m.emit(static(fmt.Sprintf("  conversation line %d", i)))
		}
		askPerm(m, shellReq(longScript(30, 0, "")))
		m.View()
		m.Update(boxKey("ctrl+o"))
		full := ansi.Strip(m.View())
		if keys := keysRow(full); !strings.HasPrefix(keys, "line") || !strings.HasSuffix(keys, " · ctrl+o fewer · esc decline") {
			t.Fatalf("60x%d: the keys row ends with the way back to fewer lines and what Esc does:\n%s", h, full)
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("use ruff")})
		full = ansi.Strip(m.View())
		if n := len(strings.Split(full, "\n")); n != h {
			t.Fatalf("60x%d: %d rows while a reason is typed", h, n)
		}
		if keys := keysRow(full); !strings.Contains(full, "› use ruff") || !strings.HasPrefix(keys, "line") || !strings.HasSuffix(keys, " · ctrl+o fewer · esc back") {
			t.Fatalf("60x%d: while a reason is typed the keys row ends with what Esc does:\n%s", h, full)
		}
	}
	for _, sz := range [][2]int{{36, 3}, {40, 30}, {52, 1000}} {
		if got := fitLead([]string{fmt.Sprintf("lines %d-%d of %d", sz[1], sz[1], sz[1]*3), "pgup/pgdn", "ctrl+o fewer", "↑↓ choose", "enter confirm", "esc decline"}, sz[0], "", "enter confirm", "pgup/pgdn", "ctrl+o fewer"); lipgloss.Width(got) > sz[0] || !strings.HasSuffix(got, " · esc decline") {
			t.Fatalf("%d cells: %q", sz[0], got)
		}
	}
	if got := fitLead([]string{"lines 1000-1010 of 3000", "pgup/pgdn", "esc decline"}, 30, "", "pgup/pgdn"); got != "lines 1000-1010… · esc decline" {
		t.Fatalf("which lines show is cut to the room the keys leave: %q", got)
	}
}
