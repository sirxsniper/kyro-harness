package tui

import (
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// newlineRow is the newline entry /hotkeys lists: its row, and the rows
// under it that go on with it (a wide key's meaning, the Mac note).
func newlineRow(t *testing.T, m *model) string {
	t.Helper()
	before := len(m.printed)
	m.slash("/hotkeys")
	if len(m.printed) == before {
		t.Fatal("nothing listed")
	}
	rows := strings.Split(ansi.Strip(m.printed[len(m.printed)-1](160)), "\n")
	for i, r := range rows {
		if !strings.HasPrefix(strings.TrimSpace(r), "newline ") {
			continue
		}
		for _, more := range rows[i+1:] {
			if !strings.HasPrefix(more, "    ") {
				break
			}
			r += "\n" + more
		}
		return r
	}
	t.Fatal("no newline row")
	return ""
}

// /hotkeys names the new-line keys of this system and what they do there,
// as /help does, not one key for every system.
func TestHotkeysNameThisSystemsNewLineKeys(t *testing.T) {
	m := memoryModel(t)
	keys, what, _ := newlineKeys(runtime.GOOS)
	row := newlineRow(t, m)
	if !strings.Contains(row, keys) || !strings.Contains(row, what) || !strings.Contains(row, `\ then enter`) {
		t.Fatalf("the newline row %q, want %q and %q", row, keys, what)
	}
	for goos, want := range map[string]string{"windows": "shift+enter", "darwin": "ctrl+j", "linux": "ctrl+j, alt+enter"} {
		k, w, _ := newlineKeys(goos)
		if !strings.HasPrefix(k, want) || !strings.Contains(w, `\ then enter`) {
			t.Errorf("%s: %q, %q", goos, k, w)
		}
	}

	// A key of the user's own comes first, then this system's keys.
	m.userKeys = map[string]string{"newline": "ctrl+n"}
	if row := newlineRow(t, m); !strings.Contains(row, "ctrl+n (and "+keys+")") || !strings.Contains(row, what) {
		t.Fatalf("with a key of the user's own: %q, want ctrl+n (and %s)", row, keys)
	}
}
