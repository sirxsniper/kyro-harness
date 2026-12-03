package tui

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// changeAddress changes a saved server's address under Servers and keys.
func changeAddress(t *testing.T, m *model, name, typed string) config.Provider {
	t.Helper()
	m.configServers()
	m.pick.onPick(pickItem{Value: name})
	m.pick.onPick(pickItem{Value: "addr"})
	if m.input == nil {
		t.Fatal("no address asked for")
	}
	m.input.onSubmit(typed)
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.Provider(name)
	if !ok {
		t.Fatalf("%s is gone", name)
	}
	return p
}

// A server's kind is worked out again when its address changes: Anthropic's
// server moved to an engine on the LAN is a server by address on the OpenAI
// chat completions API, whose calls take turns as a local engine's do, and
// a server moved onto api.anthropic.com is Anthropic's, over https.
func TestChangedAddressSetsTheKind(t *testing.T) {
	m, _ := connectModel(t)
	s := m.o.Settings
	s.UpsertProvider(config.Provider{Name: "anthropic", Kind: provider.KindAnthropic, BaseURL: "https://api.anthropic.com/v1", Preset: "anthropic"})
	s.UpsertProvider(config.Provider{Name: "spark", Kind: provider.KindOpenAI, BaseURL: "http://192.168.77.30:8080/v1", Preset: "llamacpp"})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	p := changeAddress(t, m, "anthropic", "192.168.77.31:8080")
	if p.BaseURL != "http://192.168.77.31:8080/v1" || p.Kind != provider.KindOpenAI || p.Preset != provider.CustomPreset.ID {
		t.Fatalf("moved to the LAN: %+v", p)
	}
	if p.Kind != provider.KindFor(p.Preset, p.BaseURL) {
		t.Errorf("kind %q, a server added there is %q", p.Kind, provider.KindFor(p.Preset, p.BaseURL))
	}
	if c := provider.NewKind(p.Kind, p.BaseURL, ""); c.SideBySide() || !c.TextCalls() {
		t.Error("the local engine's calls no longer take turns")
	}

	p = changeAddress(t, m, "spark", "http://api.anthropic.com")
	if p.BaseURL != "https://api.anthropic.com/v1" || p.Kind != provider.KindAnthropic || p.Preset != "anthropic" {
		t.Fatalf("moved onto Anthropic: %+v", p)
	}
}
