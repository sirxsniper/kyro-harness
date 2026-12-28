package config

import (
	"os"
	"strings"
	"testing"
)

// withVirtual sets the Virtual hook for a test: a Kyro Cloud provider for
// each saved provider with preset kyro, as cmd/kyro makes them.
func withVirtual(t *testing.T) {
	t.Helper()
	old := Virtual
	Virtual = func(s *Settings) []Provider {
		var out []Provider
		for _, p := range s.Providers {
			if p.Preset == "kyro" {
				out = append(out, Provider{Name: "Kyro Cloud", Kind: "openai", BaseURL: strings.TrimRight(p.BaseURL, "/") + "/cloud", Preset: "kyro-cloud", Via: p.Name})
			}
		}
		return out
	}
	t.Cleanup(func() { Virtual = old })
}

// A provider Kyro makes itself is found by name, so a saved
// "Kyro Cloud/Sparky" is usable, and listed after the saved ones; it is
// never written to settings.json, whatever is saved.
func TestVirtualProviders(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	withVirtual(t)
	s := &Settings{Providers: []Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example.com/v1", Preset: "kyro"}},
		Model: ModelRef{Provider: "Kyro Cloud", Model: "Sparky"}}
	p, ok := s.Provider("Kyro Cloud")
	if !ok || p.Via != "kyro" || p.BaseURL != "https://kyro.example.com/v1/cloud" {
		t.Fatalf("virtual: %+v %v", p, ok)
	}
	if !UsableModel(s) {
		t.Fatal("a saved Kyro Cloud model is not usable")
	}
	all := s.AllProviders()
	if len(all) != 2 || all[0].Name != "kyro" || all[1].Name != "Kyro Cloud" {
		t.Fatalf("all: %+v", all)
	}
	s.UpsertProvider(p) // never kept
	if len(s.Providers) != 1 {
		t.Fatalf("a virtual provider was kept: %+v", s.Providers)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if strings.Contains(string(b), "kyro-cloud") || strings.Contains(string(b), "kyro_cloud") || strings.Contains(string(b), `"via"`) {
		t.Fatalf("settings.json holds the virtual provider or an empty kyro_cloud:\n%s", b)
	}
	// A saved provider of the same name wins.
	s.Providers = append(s.Providers, Provider{Name: "Kyro Cloud", BaseURL: "http://other/v1"})
	if p, _ := s.Provider("Kyro Cloud"); p.Via != "" || len(s.AllProviders()) != 2 {
		t.Fatalf("the saved one does not win: %+v", p)
	}
	// Without the hook there is none.
	Virtual = nil
	if _, ok := (&Settings{Providers: s.Providers[:1]}).Provider("Kyro Cloud"); ok {
		t.Fatal("a virtual provider without the hook")
	}
}

// kyro_cloud is read and written as it is set.
func TestKyroCloudSettings(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	off := false
	s := &Settings{KyroCloud: CloudOpts{Folder: "D:/made/{project}", Tools: &off}}
	if s.KyroCloud.ToolsOn() {
		t.Fatal("tools on")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got.KyroCloud.Folder != "D:/made/{project}" || got.KyroCloud.ToolsOn() {
		t.Fatalf("read back: %+v %v", got.KyroCloud, err)
	}
	if !(&Settings{}).KyroCloud.ToolsOn() {
		t.Fatal("tools off by default")
	}
}
