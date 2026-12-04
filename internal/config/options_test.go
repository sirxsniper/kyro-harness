package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// The switches chosen for a server are kept in settings.json and come back
// at the next start; choosing the model's default again removes the choice.
func TestOptionsKeptAndRestored(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s := &Settings{Providers: []Provider{{Name: "console", Kind: "openai", BaseURL: "https://gateway.example/v1"}, {Name: "spark", Kind: "openai", BaseURL: "http://10.0.0.20:8888/v1"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ = Load()
	s.SetOption("console", "ultracode", true, false)
	s.SetOption("console", "filters", false, true)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := Load()
	if o := got.Options("console"); !reflect.DeepEqual(o, map[string]bool{"ultracode": true, "filters": false}) {
		t.Fatalf("restored: %v", o)
	}
	if o := got.Options("spark"); o != nil {
		t.Fatalf("another server's: %v", o)
	}
	// A copy: changing it changes nothing kept.
	got.Options("console")["ultracode"] = false
	if !got.Options("console")["ultracode"] {
		t.Fatal("the settings changed through a copy")
	}
	got.SetOption("console", "ultracode", false, false)
	got.SetOption("console", "filters", true, true)
	if err := got.Save(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(SettingsPath()); strings.Contains(string(b), "options") {
		t.Fatalf("the defaults were kept as choices:\n%s", b)
	}
	if again, _ := Load(); again.Options("console") != nil {
		t.Fatalf("after going back to the defaults: %v", again.Options("console"))
	}
}

// A server saved with Anthropic's preset whose address was moved off
// api.anthropic.com is a server by address: Anthropic's key variable goes
// with the preset. Every other server keeps its own.
func TestAnthropicKeyEnvLeavesAServerByAddress(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	body := `{"providers": [
		{"name": "moved", "kind": "openai", "base_url": "http://10.0.0.5:8080/v1", "key_env": "ANTHROPIC_API_KEY", "preset": "custom"},
		{"name": "was-anthropic", "kind": "anthropic", "base_url": "https://gateway.example/v1", "key_env": "ANTHROPIC_API_KEY", "preset": "anthropic"},
		{"name": "claude", "kind": "anthropic", "base_url": "https://api.anthropic.com/v1", "key_env": "ANTHROPIC_API_KEY", "preset": "anthropic"},
		{"name": "own", "kind": "openai", "base_url": "http://10.0.0.6:8080/v1", "key_env": "MY_KEY", "preset": "custom"},
		{"name": "openai", "kind": "openai", "base_url": "https://api.openai.com/v1", "key_env": "OPENAI_API_KEY", "preset": "openai"}
	]}`
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"moved":         {"custom", ""},
		"was-anthropic": {"custom", ""},
		"claude":        {"anthropic", "ANTHROPIC_API_KEY"},
		"own":           {"custom", "MY_KEY"},
		"openai":        {"openai", "OPENAI_API_KEY"},
	}
	for name, w := range want {
		p, _ := s.Provider(name)
		if p.Preset != w[0] || p.KeyEnv != w[1] {
			t.Errorf("%s: preset %q, key_env %q; want %q, %q", name, p.Preset, p.KeyEnv, w[0], w[1])
		}
	}
}
