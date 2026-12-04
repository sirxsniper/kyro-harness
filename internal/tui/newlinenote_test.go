package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// asOn names the new-line keys of goos in /help and /hotkeys for this test.
func asOn(t *testing.T, goos string) {
	t.Helper()
	saved := newlineOS
	newlineOS = goos
	t.Cleanup(func() { newlineOS = saved })
}

// noteBelow finds the row holding key and what in the frame (what on the
// row under the key when the key is too wide for its column), and says
// whether the next row holds note whole, starting in what's column.
func noteBelow(t *testing.T, view, key, what, note string) {
	t.Helper()
	rows := strings.Split(ansi.Strip(view), "\n")
	for i, r := range rows {
		if !strings.Contains(r, key+" ") {
			continue
		}
		if !strings.Contains(r, what) && i+1 < len(rows) && strings.HasPrefix(strings.TrimSpace(rows[i+1]), what) {
			i, r = i+1, rows[i+1]
		}
		at := strings.Index(r, what)
		if at < 0 {
			continue
		}
		if i+1 == len(rows) {
			t.Fatalf("the note is off the frame:\n%s", view)
		}
		next := rows[i+1]
		n := strings.Index(next, note)
		if n < 0 || ansi.StringWidth(next[:n]) != ansi.StringWidth(r[:at]) {
			t.Fatalf("under %q, want %q in its column, got %q", r, note, next)
		}
		return
	}
	t.Fatalf("no row with %q and %q:\n%s", key, what, ansi.Strip(view))
}

// On a Mac, /hotkeys and /help say on a row of their own that option+enter
// needs Option as Meta, so beside the sidebar and on an 80-column window
// the condition shows whole and never reads as if option+enter just works.
func TestNewLineNoteShowsWholeInTheFrame(t *testing.T) {
	asOn(t, "darwin")
	keys, what, note := newlineKeys("darwin")
	if note == "" || strings.Contains(what, "option") {
		t.Fatalf("darwin: %q, %q", what, note)
	}
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		m.cmdHotkeys()
		m.fv.follow, m.fv.top = false, 0 // the start of /hotkeys: the new-line row
		m.dirty()
		v := m.View()
		noteBelow(t, v, "newline", what, note)
		if !strings.Contains(ansi.Strip(v), "  newline        "+keys+" ") { // after the longest name, history_search
			t.Errorf("%dx%d: the keys:\n%s", sz[0], sz[1], ansi.Strip(v))
		}

		m = frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		m.slash("/help")
		m.fv.follow, m.fv.top = false, 0 // the start of /help: its keys
		m.dirty()
		noteBelow(t, m.View(), keys, what, note)
	}

	// A key of the user's own too wide for its column puts the meaning on
	// the row under it; the note keeps to the meaning's column.
	m := frameScene(t, 120, 40, "/home/sam/code/notes")
	m.userKeys = map[string]string{"newline": "ctrl+shift+alt+n"}
	m.cmdHotkeys()
	m.fv.follow, m.fv.top = false, 0
	m.dirty()
	noteBelow(t, m.View(), "newline", what, note)
}

// Elsewhere the new-line row has no note under it.
func TestNewLineRowHasNoNoteOffAMac(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		asOn(t, goos)
		keys, what, note := newlineKeys(goos)
		if note != "" {
			t.Fatalf("%s: a note %q", goos, note)
		}
		m := frameScene(t, 80, 24, "/home/sam/code/notes")
		m.cmdHotkeys()
		m.fv.follow, m.fv.top = false, 0
		m.dirty()
		v := ansi.Strip(m.View())
		if !strings.Contains(v, keys) || !strings.Contains(v, what) || strings.Contains(v, "Option as Meta") {
			t.Errorf("%s:\n%s", goos, v)
		}
	}
}
