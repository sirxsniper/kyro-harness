package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func pasteOf(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

// The address filled in for Kyro or for a server you run is offered, drawn
// as selected: a paste or what is typed takes its place, never joins it,
// and the arrows, Home and End keep it to change.
func TestAnOfferedAddressIsReplacedByAPaste(t *testing.T) {
	m, _ := connectModel(t)
	m.pick = m.connectPicker()
	m.pick.onPick(pickItem{Value: "kyro"})
	m.Update(pasteOf("https://console.example.com/v1"))
	if got := fieldAt(m.input); got != "https://console.example.com/v1|" {
		t.Fatalf("a paste over Kyro's console: %s", got)
	}

	llama, _ := provider.PresetByID("llamacpp")
	m.askAddress(llama)
	m.Update(pasteOf("192.168.1.20"))
	if got := fieldAt(m.input); got != "192.168.1.20|" {
		t.Fatalf("a paste over localhost and the port: %s", got)
	}
	m.askAddress(llama)
	typeIn(m, "10.0.0.5")
	if got := fieldAt(m.input); got != "10.0.0.5|" {
		t.Fatalf("typed over it: %s", got)
	}
	m.askAddress(llama)
	sendKeys(m, keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyBackspace))
	typeIn(m, "1")
	if got := fieldAt(m.input); got != "localhost1|8080" {
		t.Fatalf("an arrow keeps it to change: %s", got)
	}

	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m.askAddress(llama)
	if v := m.viewInput(); !strings.Contains(v, "\x1b[7mlocalhost:8080") || strings.Contains(v, "█") {
		t.Fatalf("an offered address is drawn selected: %q", v)
	}
	m.Update(keyOf(tea.KeyEnd))
	if v := m.viewInput(); strings.Contains(v, "\x1b[7mlocalhost") || !strings.Contains(v, "localhost:8080█") {
		t.Fatalf("End keeps it, the cursor after it: %q", v)
	}
}

// Two addresses run together, as a paste after Kyro's console makes, are
// refused: the field stays open, and the key, even one in $KYRO_API_KEY,
// is never asked for or sent.
func TestTwoAddressesRunTogetherAreRefused(t *testing.T) {
	m, tried := connectModel(t)
	t.Setenv("KYRO_API_KEY", "sk-kyro-env")
	m.pick = m.connectPicker()
	m.pick.onPick(pickItem{Value: "kyro"})
	m.Update(keyOf(tea.KeyEnd))
	m.Update(pasteOf("https://console.example.com/v1"))
	_, cmd := m.Update(keyOf(tea.KeyEnter))
	runConnect(m, cmd)
	if len(*tried) != 0 {
		t.Fatalf("the key went to %v", *tried)
	}
	if m.input == nil || m.input.label != "Address of your Kyro console" || m.input.text != "https://kyro.skynest.uk/v1https://console.example.com/v1" {
		t.Fatalf("the address field stays open: %+v", m.input)
	}
	m.Update(keyOf(tea.KeyCtrlU))
	m.Update(pasteOf("https://console.example.com/v1"))
	_, cmd = m.Update(keyOf(tea.KeyEnter))
	runConnect(m, cmd)
	runConnect(m, pickAPIKey(t, m))
	if len(*tried) != 1 || (*tried)[0] != "https://console.example.com/v1 sk-kyro-env" {
		t.Fatalf("one address is tested: %v", *tried)
	}
}

// pickAPIKey takes the API key way from the choice a Kyro address brings up.
func pickAPIKey(t *testing.T, m *model) tea.Cmd {
	t.Helper()
	if m.pick == nil || len(m.pick.items) != 2 || m.pick.items[1].Label != useKeyLabel {
		t.Fatalf("the two ways to connect: %+v", m.pick)
	}
	p := m.pick
	m.pick = nil
	return p.onPick(p.items[1])
}
