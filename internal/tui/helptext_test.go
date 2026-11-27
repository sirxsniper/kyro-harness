package tui

import (
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// /help lists the keys as they are: ctrl+r searches, ctrl+o steps through
// outputs, the new-line keys of this system, ctrl+v with no condition, and
// in the full window the message jumps and this terminal's select gesture.
func TestHelpListsTheKeysAsTheyAre(t *testing.T) {
	m := fullModel(t, 160, 45)
	h := ansi.Strip(m.helpBlock()(160))
	nl, _, _ := newlineKeys(runtime.GOOS)
	for _, want := range []string{
		"ctrl+r                search earlier messages",
		"ctrl+o                tool outputs in full (newest first; ← → for others)",
		nl,
		pasteKeys(runtime.GOOS),
		"ctrl+↑ ctrl+↓         your earlier / later messages (bind your own in keybindings.json)",
		selectHint(),
		"/copy code",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("%q missing:\n%s", want, h)
		}
	}
	for _, gone := range []string{"(input empty)", "show the last tool output in full"} {
		if strings.Contains(h, gone) {
			t.Errorf("%q still shows", gone)
		}
	}
	// The Classic layout has no message jumps or mouse.
	m.full = false
	if h := ansi.Strip(m.helpBlock()(160)); strings.Contains(h, "ctrl+↑") || strings.Contains(h, selectHint()) {
		t.Errorf("full-window keys in the Classic layout:\n%s", h)
	}
}

func TestNewLineAndPasteKeysBySystem(t *testing.T) {
	for goos, want := range map[string]string{"windows": "shift+enter, ctrl+j", "darwin": "ctrl+j", "linux": "ctrl+j, alt+enter"} {
		keys, what, note := newlineKeys(goos)
		if keys != want || what != `new line (or \ then enter)` || (note != "") != (goos == "darwin") {
			t.Errorf("%s: %q %q %q", goos, keys, what, note)
		}
	}
	if _, _, note := newlineKeys("darwin"); note != "option+enter only with Option as Meta" {
		t.Errorf("darwin: %q", note)
	}
	if pasteKeys("windows") != "ctrl+v, alt+v" || pasteKeys("linux") != "ctrl+v" {
		t.Error("the paste keys")
	}
}

// A key too wide for the column puts its meaning on the next row, in the
// column.
func TestHelpLongKeyKeepsTheColumn(t *testing.T) {
	m := fullModel(t, 160, 45)
	h := ansi.Strip(m.helpBlock()(160))
	at := strings.Index(h, "ctrl+home / ctrl+end")
	row := strings.Split(h[at:], "\n")[0]
	if !strings.Contains(row, "its start / back to its end") {
		t.Fatalf("row %q", row)
	}
}

// /terminal-setup says how to make Shift+Enter a new line here.
func TestTerminalSetupCommand(t *testing.T) {
	m := memoryModel(t)
	before := len(m.printed)
	m.slash("/terminal-setup")
	if len(m.printed) == before {
		t.Fatal("nothing said")
	}
	out := ansi.Strip(m.printed[len(m.printed)-1](100))
	if want := terminalSetup(); !strings.Contains(strings.Join(strings.Fields(out), " "), strings.Join(strings.Fields(want), " ")[:30]) {
		t.Fatalf("said %q, want %q", out, want)
	}
	if strings.TrimSpace(terminalSetup()) == "" {
		t.Fatal("an empty answer")
	}
	_ = agent.Event{}
}

// The welcome names the new-line key.
func TestWelcomeNamesTheNewLineKey(t *testing.T) {
	m := fullModel(t, 120, 40)
	if w := ansi.Strip(m.welcome(110, 20)); !strings.Contains(w, "ctrl+j new line") {
		t.Fatalf("welcome:\n%s", w)
	}
}
