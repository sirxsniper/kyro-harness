package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// removeModel is a screen whose model in use, Velo, is on the signed-in
// Kyro console "kyro" (the tiny console), with keys.json holding a key left
// under its name and the leftovers of servers removed before.
func removeModel(t *testing.T, keys ...string) (*model, *tinyConsole) {
	t.Setenv("KYRO_HOME", t.TempDir())
	c := newTinyConsole(t, 0)
	base := c.srv.URL + "/v1"
	cl := provider.New(base, "")
	cl.Preset = provider.KyroPreset
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "kyro", Client: cl, Info: provider.ModelInfo{ID: "velo", Name: "Velo", Context: 1 << 20}}}, NewBridge())
	s := &config.Settings{
		Providers:  []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: base, Preset: "kyro"}},
		Model:      config.ModelRef{Provider: "kyro", Model: "velo"},
		ExaKeyName: "exa",
	}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	signedInAt(t, c, "kyro")
	stored := map[string]string{}
	for _, k := range keys {
		stored[k] = "sk-" + k + "-1234"
	}
	b, _ := json.Marshal(stored)
	os.MkdirAll(config.Dir(), 0o700)
	if err := os.WriteFile(filepath.Join(config.Dir(), "keys.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return m, c
}

// pickRemove opens the server's actions in /settings and picks Remove.
func pickRemove(t *testing.T, m *model, server string) tea.Cmd {
	t.Helper()
	m.configServers()
	for _, it := range m.pick.items {
		if it.Value == server {
			m.pick.onPick(it)
			break
		}
	}
	for _, it := range m.pick.items {
		if it.Value == "remove" {
			p := m.pick
			m.pick = nil // as enter does
			return p.onPick(it)
		}
	}
	t.Fatalf("no Remove for %s: %v", server, labels(m.pick))
	return nil
}

// The only server, holding the model in use and signed in, can be removed:
// after a confirmation its sign-in ends (the console is told), its key and
// every key no server uses go, the model is let go and the session goes
// back to connecting a server.
func TestRemoveTheOnlyServer(t *testing.T) {
	m, c := removeModel(t, "kyro", "skynest", "exa")
	pickRemove(t, m, "kyro")
	if m.pick == nil || m.pick.title != "Remove kyro? Velo, the model in use, is on it: the session goes back to connecting a server." {
		t.Fatalf("no confirmation: %+v", m.pick)
	}
	if got := labels(m.pick); !reflect.DeepEqual(got, []string{"Remove kyro", "Keep it"}) || m.pick.items[0].Detail != "its sign-in ends, on the console too, and its key is deleted" {
		t.Fatalf("choices: %v", got)
	}
	runConnect(m, m.pick.onPick(m.pick.items[0]))
	s := m.o.Settings
	if len(s.Providers) != 0 || s.Model.Model != "" || m.a.HasModel() {
		t.Fatalf("left: %+v %+v model=%v", s.Providers, s.Model, m.a.HasModel())
	}
	if got := config.FileKeyNames(); !reflect.DeepEqual(got, []string{"exa"}) {
		t.Fatalf("keys.json holds %q", got)
	}
	if signin.SignedIn("kyro") {
		t.Fatal("still signed in")
	}
	c.mu.Lock()
	revoked := len(c.revoked)
	c.mu.Unlock()
	if revoked != 1 {
		t.Fatalf("the console was told %d times", revoked)
	}
	if m.pick == nil || m.pick.title != "Welcome to Kyro Code. Connect a model server to start." {
		t.Fatalf("not back at connecting: %+v", m.pick)
	}
	saved, err := config.Load()
	if err != nil || len(saved.Providers) != 0 || saved.Model.Model != "" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	said := strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " ")
	if !strings.Contains(said, "Removed kyro: its sign-in ended and its key was deleted. Connect a server to go on. Also deleted keys no server uses: skynest.") {
		t.Fatalf("the line:\n%s", said)
	}
	if !strings.Contains(stripView(m), "no model connected") {
		t.Fatal("the screen still names a model")
	}
}

// stripView is the screen as drawn, without its colours.
func stripView(m *model) string { return ansi.Strip(m.View()) }

// Keep it keeps everything.
func TestRemoveServerKeepIt(t *testing.T) {
	m, _ := removeModel(t, "kyro")
	pickRemove(t, m, "kyro")
	m.pick.onPick(m.pick.items[1])
	if len(m.o.Settings.Providers) != 1 || !m.a.HasModel() || !signin.SignedIn("kyro") || !config.KeyStored("kyro") {
		t.Fatal("kept it, but something went")
	}
}

// Another server, holding no model in use, goes at once; the model in use
// stays.
func TestRemoveOtherServerAtOnce(t *testing.T) {
	m, _ := removeModel(t, "lab", "exa")
	m.o.Settings.Providers = append(m.o.Settings.Providers, config.Provider{Name: "lab", Kind: "openai", BaseURL: "http://10.0.0.20:8080/v1", KeyName: "lab"})
	runConnect(m, pickRemove(t, m, "lab"))
	if m.pick != nil {
		t.Fatalf("asked first: %s", m.pick.title)
	}
	if len(m.o.Settings.Providers) != 1 || !m.a.HasModel() || m.a.Model().Info.ID != "velo" || m.o.Settings.Model.Model != "velo" {
		t.Fatalf("the model in use went: %+v", m.o.Settings)
	}
	if config.KeyStored("lab") || !config.KeyStored("exa") || !signin.SignedIn("kyro") {
		t.Fatalf("keys: %q", config.FileKeyNames())
	}
	if !strings.Contains(strings.Join(printedText(m), "\n"), "Removed lab: its key was deleted.") {
		t.Fatalf("the line: %q", printedText(m))
	}
}

// The line says what was done and no more: a server with no sign-in and
// no key is just removed.
func TestRemoveSaysWhatWasDone(t *testing.T) {
	m, _ := removeModel(t, "exa")
	m.o.Settings.Providers = append(m.o.Settings.Providers, config.Provider{Name: "lan", Kind: "openai", BaseURL: "http://10.0.0.21:8080/v1"})
	runConnect(m, pickRemove(t, m, "lan"))
	said := strings.Join(printedText(m), "\n")
	if !strings.Contains(said, "Removed lan.") || strings.Contains(said, "sign-in") || strings.Contains(said, "key") {
		t.Fatalf("the line: %q", printedText(m))
	}
}

// A vision model the session picked by itself (the main model cannot see)
// on the server removed is asked about first and let go; so is a subagent
// model given with --sub-model and no server.
func TestRemoveServerOfAPickedVisionModel(t *testing.T) {
	m, _ := removeModel(t, "lab")
	m.o.Settings.Providers = append(m.o.Settings.Providers, config.Provider{Name: "lab", Kind: "openai", BaseURL: "http://10.0.0.20:8080/v1", KeyName: "lab"})
	m.a.SetVisionModel(&agent.Model{Provider: "lab", Info: provider.ModelInfo{ID: "seer", Vision: true}})
	m.a.SetSubagent("seer", &agent.Model{Provider: "lab", Info: provider.ModelInfo{ID: "seer"}}, nil)
	helped := make(chan string, 1)
	m.o.Helpers = func(mm agent.Model) { helped <- mm.Info.ID }
	cmd := pickRemove(t, m, "lab")
	if m.pick == nil || !strings.Contains(m.pick.title, "seer, the subagent model, is on it") {
		t.Fatalf("not asked: %+v", m.pick)
	}
	runConnect(m, cmd)
	runConnect(m, m.pick.onPick(m.pick.items[0]))
	if v := m.a.VisionModel(); v != nil {
		t.Fatalf("pictures still go to %s/%s", v.Provider, v.Info.ID)
	}
	if s := m.a.SubagentModel(); s != nil || m.a.SubagentRef() != "" {
		t.Fatalf("subagents still on %v %q", s, m.a.SubagentRef())
	}
	select {
	case id := <-helped:
		if id != "velo" {
			t.Fatalf("helpers found again for %s", id)
		}
	default:
		t.Fatal("the helpers were not found again for the model in use")
	}
	// The vision model alone is asked about too.
	m, _ = removeModel(t, "lab")
	m.o.Settings.Providers = append(m.o.Settings.Providers, config.Provider{Name: "lab", Kind: "openai", BaseURL: "http://10.0.0.20:8080/v1", KeyName: "lab"})
	m.a.SetVisionModel(&agent.Model{Provider: "lab", Info: provider.ModelInfo{ID: "seer", Name: "Seer", Vision: true}})
	pickRemove(t, m, "lab")
	if m.pick == nil || m.pick.title != "Remove lab? Seer, the vision model, is on it: pictures go to the main model." || m.pick.items[0].Detail != "its key is deleted" {
		t.Fatalf("not asked: %+v", m.pick)
	}
}

// While the session still connects its model, nothing is removed: the
// connection could land on the server being removed.
func TestRemoveWhileConnectingWaits(t *testing.T) {
	m, _ := removeModel(t, "kyro")
	m.connecting = true
	runConnect(m, pickRemove(t, m, "kyro"))
	if len(m.o.Settings.Providers) != 1 || !config.KeyStored("kyro") || !signin.SignedIn("kyro") {
		t.Fatal("removed while connecting")
	}
	if !strings.Contains(strings.Join(printedText(m), "\n"), "Wait for Kyro to finish connecting first.") {
		t.Fatalf("not said: %q", printedText(m))
	}
}

// While a turn runs nothing is removed.
func TestRemoveWhileRunningWaits(t *testing.T) {
	m, _ := removeModel(t, "kyro")
	m.running = true
	runConnect(m, pickRemove(t, m, "kyro"))
	if len(m.o.Settings.Providers) != 1 || !config.KeyStored("kyro") || !signin.SignedIn("kyro") {
		t.Fatal("removed while a turn ran")
	}
	if !strings.Contains(strings.Join(printedText(m), "\n"), "Wait for Kyro to finish first.") {
		t.Fatalf("not said: %q", printedText(m))
	}
}
