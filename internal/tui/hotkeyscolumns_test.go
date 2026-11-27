package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// meaningColumns is the column each action's meaning starts at in the
// /hotkeys rows, by action.
func meaningColumns(t *testing.T, listed string) map[string]int {
	t.Helper()
	rows := strings.Split(ansi.Strip(listed), "\n")
	cols := map[string]int{}
	for _, a := range keyActions {
		what := a.what
		if a.name == "newline" {
			_, what, _ = newlineHere()
		}
		first := strings.Fields(what)[0]
		for i, r := range rows {
			if !strings.HasPrefix(r, "  "+a.name+" ") {
				continue
			}
			from := 2 + len(a.name)
			if at := strings.Index(r[from:], " "+first+" "); at >= 0 {
				cols[a.name] = from + at + 1
			} else if i+1 < len(rows) && strings.HasPrefix(strings.TrimSpace(rows[i+1]), first+" ") { // a wide key: the meaning under it
				cols[a.name] = strings.Index(rows[i+1], first+" ")
			} else {
				t.Fatalf("%s: no meaning in %q or under it", a.name, r)
			}
			break
		}
		if _, ok := cols[a.name]; !ok {
			t.Fatalf("no %s row in:\n%s", a.name, listed)
		}
	}
	return cols
}

// Every /hotkeys row has its key and its meaning in the same columns as
// the others, the longest action name included, at every window size. A
// key of the user's own too wide for its column has its meaning on the row
// under it, still in that column.
func TestHotkeysMeaningsShareOneColumn(t *testing.T) {
	t.Setenv("KYRO_HOME", "/home/sam/.kyro")
	for _, goos := range []string{"linux", "darwin", "windows"} {
		asOn(t, goos)
		for _, user := range []map[string]string{nil, {"newline": "ctrl+n", "copy_reply": "ctrl+y", "thinking": "ctrl+shift+alt+t"}} {
			for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
				m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
				m.userKeys = user
				m.cmdHotkeys()
				listed := m.printed[len(m.printed)-1](m.contentWidth())
				cols := meaningColumns(t, listed)
				want := cols["stop"]
				for name, at := range cols {
					if at != want {
						t.Errorf("%s %dx%d %v: %s's meaning at %d, the others at %d:\n%s", goos, sz[0], sz[1], user, name, at, want, ansi.Strip(listed))
					}
				}
				keyAt := 0
				for _, r := range strings.Split(ansi.Strip(listed), "\n") {
					for _, a := range keyActions {
						if !strings.HasPrefix(r, "  "+a.name+" ") {
							continue
						}
						at := 2 + len(a.name) + len(r[2+len(a.name):]) - len(strings.TrimLeft(r[2+len(a.name):], " "))
						if keyAt == 0 {
							keyAt = at
						}
						if at != keyAt {
							t.Errorf("%s %dx%d: %s's key at %d, the first at %d: %q", goos, sz[0], sz[1], a.name, at, keyAt, r)
						}
					}
				}
			}
		}
	}
}
