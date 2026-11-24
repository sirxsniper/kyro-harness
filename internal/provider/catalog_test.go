package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormaliseAddress(t *testing.T) {
	for _, c := range []struct {
		in   string
		port int
		want string
	}{
		{"localhost", 11434, "http://localhost:11434/v1"},
		{"192.168.1.20", 8080, "http://192.168.1.20:8080/v1"},
		{"192.168.1.20:9000", 8080, "http://192.168.1.20:9000/v1"},
		{"spark", 8000, "http://spark:8000/v1"},
		{"studio.local", 1234, "http://studio.local:1234/v1"},
		{"http://10.0.0.20:8888/v1/", 0, "http://10.0.0.20:8888/v1"},
		{"gateway.example.com", 0, "https://gateway.example.com/v1"},
		{"gateway.example.com", 8080, "https://gateway.example.com/v1"},
		{"https://kyro.example.com/v1", 0, "https://kyro.example.com/v1"},
		{"http://host:5000/api/v1", 5000, "http://host:5000/api/v1"},
		{"[::1]:8080", 0, "http://[::1]:8080/v1"},
		{"  ", 8080, ""},
	} {
		if got := NormaliseAddress(c.in, c.port); got != c.want {
			t.Errorf("%q port %d: %q, want %q", c.in, c.port, got, c.want)
		}
	}
}

func TestPresets(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets {
		if p.ID == "" || p.Name == "" || p.Detail == "" || seen[p.ID] {
			t.Errorf("preset %+v", p)
		}
		seen[p.ID] = true
		switch p.Group {
		case GroupCloud:
			if !strings.HasPrefix(p.BaseURL, "https://") || p.KeyEnv == "" || !p.NeedsKey() {
				t.Errorf("a cloud provider has an https address and a key: %+v", p)
			}
		case GroupLocal:
			if p.BaseURL != "" || p.Port == 0 || p.NeedsKey() {
				t.Errorf("a server you run has a port and no fixed address: %+v", p)
			}
		case GroupKyro:
			if p.BaseURL != "" || !p.NeedsKey() {
				t.Errorf("Kyro: its address is given, and it needs a key: %+v", p)
			}
		default:
			t.Errorf("group %q", p.Group)
		}
	}
	for _, id := range []string{"kyro", "openai", "anthropic", "gemini", "openrouter", "llamacpp", "ollama", "vllm", "custom"} {
		if _, ok := PresetByID(id); !ok {
			t.Errorf("%s missing", id)
		}
	}
	ports := map[int]bool{}
	for _, c := range LocalCandidates() {
		if ports[c.Port] || !strings.HasPrefix(c.BaseURL, "http://localhost:") {
			t.Errorf("candidate %+v", c)
		}
		ports[c.Port] = true
	}
	if c := LocalCandidates(); c[0].ID != "llamacpp" {
		t.Errorf("port 8080 is tried as llama.cpp: %+v", c[0])
	}
}

// Discover finds the API at /v1 when the address was typed without it.
func TestDiscoverAddsV1(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Write([]byte(`{"data":[{"id":"qwen"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	models, base, err := Discover(context.Background(), srv.URL, "")
	if err != nil || base != srv.URL+"/v1" || len(models) != 1 {
		t.Fatalf("%v %s %v", models, base, err)
	}
	if _, _, err := Discover(context.Background(), srv.URL+"/nothing/v1", ""); err == nil {
		t.Fatal("an address that does not answer is an error")
	}
}
