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

// An address on api.anthropic.com is connected as Anthropic however it was
// given (kyro setup and /connect both ask PresetFor): Anthropic's name, key
// variable and need of a key. Any other address keeps its preset.
func TestPresetForAnthropicAddress(t *testing.T) {
	kyro, _ := PresetByID("kyro")
	for _, p := range []Preset{CustomPreset, kyro} {
		got := PresetFor(p, "https://api.anthropic.com/v1")
		if got.ID != "anthropic" || got.KeyEnv != "ANTHROPIC_API_KEY" || !got.NeedsKey() || got.Kind != KindAnthropic {
			t.Errorf("%s: %+v", p.ID, got)
		}
	}
	if got := PresetFor(CustomPreset, "http://192.168.1.20:8080/v1"); got.ID != CustomPreset.ID {
		t.Errorf("another address: %+v", got)
	}
	vllm, _ := PresetByID("vllm")
	if got := PresetFor(vllm, "http://localhost:8000/v1"); got.ID != "vllm" {
		t.Errorf("vllm: %+v", got)
	}
}

// Anthropic's API is always reached over https: an address typed with http
// is changed before it is tested or saved, so the key never goes out in
// plain text. Any other address keeps its scheme.
func TestAnthropicAddressOverHTTPS(t *testing.T) {
	cases := map[string]string{
		"http://api.anthropic.com":        "https://api.anthropic.com/v1",
		"http://api.anthropic.com/v1":     "https://api.anthropic.com/v1",
		"http://API.anthropic.com:80/v1/": "https://API.anthropic.com/v1",
		"api.anthropic.com":               "https://api.anthropic.com/v1",
		"https://api.anthropic.com/v1":    "https://api.anthropic.com/v1",
		"http://192.168.1.20:8080":        "http://192.168.1.20:8080/v1",
		"http://gateway.example.com/v1":   "http://gateway.example.com/v1",
	}
	for typed, want := range cases {
		if got := NormaliseAddress(typed, 0); got != want {
			t.Errorf("%s: %s, want %s", typed, got, want)
		}
	}
	if c := NewKind(KindAnthropic, "http://api.anthropic.com/v1", "sk-ant-x"); c.BaseURL != "https://api.anthropic.com/v1" {
		t.Errorf("client: %s", c.BaseURL)
	}
	for base, want := range map[string]bool{
		"https://api.anthropic.com/v1":  true,
		"http://api.anthropic.com/v1":   false,
		"http://gateway.example.com/v1": false,
		"http://10.0.0.20:8888/v1":      true,
		"http://kyro.lan:8443/v1":       true,
		"https://kyro.example.com/v1":   true,
		"not an address":                false,
		"ftp://files.example.com/v1":    false,
		// An IP address is local only when it is loopback, private or
		// link-local: a public one gets the key in plain text never.
		"http://203.0.113.5:8443/v1":            false,
		"http://8.8.8.8/v1":                     false,
		"http://[2001:4860:4860::8888]:8443/v1": false,
		"http://[::ffff:8.8.8.8]:8443/v1":       false,
		"https://203.0.113.5:8443/v1":           true,
		"http://192.168.1.20:8080/v1":           true,
		"http://172.16.4.2/v1":                  true,
		"http://127.0.0.1:8080/v1":              true,
		"http://[::1]:8080/v1":                  true,
		"http://169.254.10.1/v1":                true,
		"http://[fe80::1]:8080/v1":              true,
		"http://[fd12:3456:789a::1]:8443/v1":    true,
		"http://localhost:8080/v1":              true,
		"http://spark:8888/v1":                  true,
		// A host written as a number is the IPv4 address the system's
		// resolver reads it as (inet_aton), never a local name: local only
		// when that address is.
		"http://134744072/v1":       false, // 8.8.8.8
		"http://0x08080808/v1":      false,
		"http://0X08080808:8443/v1": false,
		"http://0x8.0x8.0x8.0x8/v1": false,
		"http://010.0.0.1/v1":       false, // octal: 8.0.0.1
		"http://8.8.2056/v1":        false,
		"http://99999999999/v1":     false, // not an address
		"http://0x1g/v1":            true,  // not a number to inet_aton: a name
		"http://2130706433:8080/v1": true,  // 127.0.0.1
		"http://0x7f000001/v1":      true,
		"http://0177.0.0.1/v1":      true,
		"http://10.1/v1":            true, // 10.0.0.1
		"http://192.168.0x10.1/v1":  true,
		"http://3dprinter:8080/v1":  true, // a name, not a number
		"https://134744072:8443/v1": true,
	} {
		if EnvKeyAllowed(base) != want {
			t.Errorf("EnvKeyAllowed(%s) = %v", base, !want)
		}
	}
}

// A host written as a number reads as inet_aton reads it.
func TestNumericIPv4(t *testing.T) {
	for h, want := range map[string]string{
		"134744072":       "8.8.8.8",
		"0x08080808":      "8.8.8.8",
		"0x8.0x8.0x8.0x8": "8.8.8.8",
		"010.0.0.1":       "8.0.0.1",
		"0177.1":          "127.0.0.1",
		"10.1":            "10.0.0.1",
		"192.168.257":     "192.168.1.1",
		"4294967295":      "255.255.255.255",
		"0":               "0.0.0.0",
		"4294967296":      "",
		"1.2.3.4.5":       "",
		"256.1.1.1":       "",
		"08":              "",
		"1.":              "",
		"1abc":            "",
	} {
		ip, numeric, ok := numericIPv4(h)
		if !numeric || ok != (want != "") || ok && ip.String() != want {
			t.Errorf("numericIPv4(%s) = %v %v %v, want %q", h, ip, numeric, ok, want)
		}
	}
	for _, h := range []string{"spark", "3dprinter", "kyro.lan", "", "::1", "a1"} {
		if _, numeric, _ := numericIPv4(h); numeric {
			t.Errorf("%q is not written as a number", h)
		}
	}
	// What is typed as a number is reached over https unless the address it
	// reads as is local.
	for typed, want := range map[string]string{
		"134744072:8443":  "https://134744072:8443/v1",
		"2130706433:8080": "http://2130706433:8080/v1",
	} {
		if got := NormaliseAddress(typed, 0); got != want {
			t.Errorf("NormaliseAddress(%s) = %s, want %s", typed, got, want)
		}
	}
}
