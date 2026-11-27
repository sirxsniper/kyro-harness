package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// On Windows alt+v attaches a picture as ctrl+v does: the terminals there
// keep ctrl+v for their own paste.
func TestAltVPastesAPictureOnWindows(t *testing.T) {
	old := pasteKeyOS
	defer func() { pasteKeyOS = old }()

	pasteKeyOS = "linux"
	if got := (keyMap{}).resolve("alt+v"); got != "alt+v" {
		t.Fatalf("elsewhere alt+v is itself: %q", got)
	}
	pasteKeyOS = "windows"
	if got := (keyMap{}).resolve("alt+v"); got != "ctrl+v" {
		t.Fatalf("on Windows alt+v is the picture key: %q", got)
	}
	if got := (keyMap{"alt+v": "ctrl+g"}).resolve("alt+v"); got != "ctrl+g" {
		t.Fatalf("a key of the user's own comes first: %q", got)
	}
	m := memoryModel(t)
	m.cmdHotkeys()
	if s := screenText(m); !strings.Contains(s, "ctrl+v, alt+v") {
		t.Fatalf("/hotkeys names both keys on Windows:\n%s", s)
	}
	m = memoryModel(t)
	m.cmdHotkeys()
	for _, want := range []string{"prev_message", "ctrl+up", "next_message", "ctrl+down", "tool outputs in full (newest first; ← → for others)"} {
		if !strings.Contains(ansi.Strip(screenText(m)), want) {
			t.Fatalf("/hotkeys lists %q", want)
		}
	}
}
