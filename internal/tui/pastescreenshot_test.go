package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// On Windows alt+v reads the clipboard as ctrl+v does: a screenshot is
// attached at the cursor, and with no picture the clipboard's text goes in
// there instead.
func TestAltVPastesAPictureOrTheText(t *testing.T) {
	oldOS, oldImg, oldText := pasteKeyOS, clipImage, clipText
	t.Cleanup(func() { pasteKeyOS, clipImage, clipText = oldOS, oldImg, oldText })
	pasteKeyOS = "windows"
	m := memoryModel(t)
	shot := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(shot, pngMagic, 0o600)
	clipImage = func(string) (string, error) { return shot, nil }
	clipText = func() (string, error) { t.Fatal("the text is not read when there is a picture"); return "", nil }
	altV := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}, Alt: true}
	run := func() {
		t.Helper()
		_, cmd := m.Update(altV)
		if cmd == nil {
			t.Fatal("alt+v reads the clipboard")
		}
		m.Update(cmd())
	}
	typeIn(m, "see  please")
	sendKeys(m, keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft))
	run()
	if v := m.ta.Value(); v != "see @"+shot+"  please" {
		t.Fatalf("the picture goes in at the cursor: %q", v)
	}
	clipImage = func(string) (string, error) { return "", errNoImage }
	clipText = func() (string, error) { return "http://10.0.0.20:8080/v1", nil }
	m.clearInput()
	typeIn(m, "use  now")
	sendKeys(m, keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft))
	run()
	if got := boxAt(m); got != "use http://10.0.0.20:8080/v1| now" {
		t.Fatalf("with no picture the text goes in at the cursor: %s", got)
	}
}

// A clipboard with neither a picture nor text says so in one line; over
// SSH it says why a screenshot cannot come from there and what works.
func TestEmptyClipboardLine(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	if got := emptyClipboard(env(nil)); got != "No picture or text found on the clipboard." {
		t.Fatalf("here: %q", got)
	}
	for _, v := range []string{"SSH_CONNECTION", "SSH_TTY"} {
		got := emptyClipboard(env(map[string]string{v: "x"}))
		if !strings.HasPrefix(got, "No picture or text found on the clipboard. Over SSH") || !strings.Contains(got, "give Kyro its path") || strings.Contains(got, "\n") {
			t.Errorf("%s: %q", v, got)
		}
		if strings.ContainsAny(got, "–—") {
			t.Errorf("a dash: %q", got)
		}
	}
}

// /help and /hotkeys say that the paste keys paste the text when there is
// no picture.
func TestPasteKeysSayTheyPasteText(t *testing.T) {
	m := memoryModel(t)
	m.cmdHotkeys()
	if s := screenText(m); !strings.Contains(s, "attach a picture from the clipboard, or paste its text") {
		t.Fatalf("/hotkeys:\n%s", s)
	}
	help := ansi.Strip(m.helpBlock()(100))
	if !strings.Contains(help, "attach a picture from the clipboard, or paste its text") {
		t.Fatalf("/help:\n%s", help)
	}
}

// Choosing Kyro offers its console's address in the field, to keep with
// Enter or change in place.
func TestKyroAddressIsOffered(t *testing.T) {
	m, tried := connectModel(t)
	m.pick = m.connectPicker()
	m.pick.onPick(pickItem{Value: "kyro"})
	if m.input == nil || m.input.text != provider.KyroAddress || provider.KyroAddress != "https://kyro.skynest.uk/v1" {
		t.Fatalf("the address field: %+v", m.input)
	}
	if !strings.Contains(m.input.hint, "Enter to keep it") {
		t.Fatalf("the hint: %q", m.input.hint)
	}
	m.Update(keyOf(tea.KeyEnter))
	pickAPIKey(t, m)
	if m.input == nil || m.input.label != "API key for Kyro" {
		t.Fatalf("enter keeps the address and asks for the key: %+v", m.input)
	}
	typeIn(m, "kyro-key")
	runConnect(m, m.input.onSubmit(m.input.text))
	if len(*tried) != 1 || (*tried)[0] != "https://kyro.skynest.uk/v1 kyro-key" {
		t.Fatalf("tested %v", *tried)
	}

	// From Settings, Servers and keys, Add a server: the same.
	m, _ = connectModel(t)
	m.configServers()
	m.pick.onPick(pickItem{Value: ""})
	m.pick.onPick(pickItem{Value: "kyro"})
	if m.input == nil || m.input.text != provider.KyroAddress {
		t.Fatalf("from Settings: %+v", m.input)
	}
	// Changed in place: the cursor goes back over "kyro.skynest.uk/v1" and
	// a console of one's own is typed instead.
	sendKeys(m, keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlK))
	typeIn(m, "console.example.org/v1")
	if m.input.text != "https://console.example.org/v1" {
		t.Fatalf("changed: %q", m.input.text)
	}
}
