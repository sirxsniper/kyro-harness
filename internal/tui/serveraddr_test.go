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

// A server's key goes with its old address where it no longer fits: the old
// preset's variable once the server is another kind (Anthropic's key is
// never read for an engine on the LAN, nor a console's for Anthropic), and
// the stored key once the server is on another host. A new port on the same
// host keeps the stored key, and a preset that stays keeps its variable.
func TestChangedAddressDropsTheOldKey(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("PATH", t.TempDir()) // keys go to keys.json under KYRO_HOME
	s := m.o.Settings
	s.UpsertProvider(config.Provider{Name: "anthropic", Kind: provider.KindAnthropic, BaseURL: "https://api.anthropic.com/v1", Preset: "anthropic", KeyEnv: "ANTHROPIC_API_KEY"})
	s.UpsertProvider(config.Provider{Name: "spark", Kind: provider.KindOpenAI, BaseURL: "http://192.168.77.30:8080/v1", Preset: "llamacpp", KeyName: "spark"})
	s.UpsertProvider(config.Provider{Name: "console", Kind: provider.KindOpenAI, BaseURL: "http://192.168.77.40:8099/v1", Preset: "kyro", KeyEnv: "KYRO_API_KEY"})
	if err := config.SetKey("spark", "lan-key"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	p := changeAddress(t, m, "anthropic", "192.168.77.31:8080")
	if p.Kind != provider.KindOpenAI || p.KeyEnv != "" || p.KeyName != "" {
		t.Fatalf("Anthropic's server moved to the LAN: %+v", p)
	}

	p = changeAddress(t, m, "spark", "192.168.77.30:8888")
	if p.KeyName != "spark" || config.GetKey("spark", "") != "lan-key" {
		t.Fatalf("a new port on the same host: %+v, stored %q", p, config.GetKey("spark", ""))
	}
	p = changeAddress(t, m, "spark", "http://api.anthropic.com")
	if p.Kind != provider.KindAnthropic || p.KeyName != "" || p.KeyEnv != "" {
		t.Fatalf("moved onto Anthropic: %+v", p)
	}
	if k := config.GetKey("spark", ""); k != "" {
		t.Fatalf("the engine's key is still stored: %q", k)
	}

	p = changeAddress(t, m, "console", "192.168.77.41:8099")
	if p.Preset != "kyro" || p.KeyEnv != "KYRO_API_KEY" {
		t.Fatalf("a console moved to another console: %+v", p)
	}
	p = changeAddress(t, m, "console", "api.anthropic.com")
	if p.Kind != provider.KindAnthropic || p.Preset != "anthropic" || p.KeyEnv != "" {
		t.Fatalf("a console moved onto Anthropic: %+v", p)
	}
}
