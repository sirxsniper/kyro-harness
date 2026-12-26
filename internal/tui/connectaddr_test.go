package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// runConnect runs what a step of the connect flow returned, the results of
// the background work included, on m.
func runConnect(m *model, c tea.Cmd) {
	if c == nil {
		return
	}
	switch v := c().(type) {
	case tea.BatchMsg:
		for _, cc := range v {
			runConnect(m, cc)
		}
	case funcMsg:
		runConnect(m, v(m))
	}
}

// An address on api.anthropic.com given as any server by address is
// Anthropic: with ANTHROPIC_API_KEY set, that key is used and the server is
// saved as Anthropic with the variable, not with no key.
func TestConnectAnthropicAddressUsesKeyVariable(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-from-env")
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, kind+" "+base+" key="+key)
		return []provider.ModelInfo{{ID: "claude-opus-5-5"}}, nil
	}
	m.askAddress(provider.CustomPreset)
	addr := m.input
	cmd := addr.onSubmit("https://api.anthropic.com/v1")
	if m.input != addr {
		t.Fatalf("asked for a key although $ANTHROPIC_API_KEY is set: %q / %q", m.input.label, m.input.hint)
	}
	runConnect(m, cmd)
	if len(tested) != 1 || tested[0] != "anthropic https://api.anthropic.com/v1 key=sk-ant-from-env" {
		t.Fatalf("tested as %v", tested)
	}
	if m.input == nil || m.input.text != "anthropic" {
		t.Fatalf("the name asked for: %+v", m.input)
	}
	runConnect(m, m.input.onSubmit(""))
	saved, ok := m.o.Settings.Provider("anthropic")
	if !ok || saved.Kind != provider.KindAnthropic || saved.KeyEnv != "ANTHROPIC_API_KEY" || saved.KeyName != "" || saved.Preset != "anthropic" {
		t.Fatalf("saved: %+v", saved)
	}
}

// Without the variable the key is asked for as Anthropic's: needed, and the
// hint names the variable. An empty key is refused, never tested.
func TestConnectAnthropicAddressNeedsAKey(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, kind+" "+base+" key="+key)
		return nil, &provider.APIError{Status: 401}
	}
	m.askAddress(provider.CustomPreset)
	m.input.onSubmit("api.anthropic.com")
	if m.input == nil || !m.input.mask || m.input.label != "API key for Anthropic" || !strings.Contains(m.input.hint, "ANTHROPIC_API_KEY") || strings.Contains(m.input.hint, "Leave empty") {
		t.Fatalf("the key field: %+v", m.input)
	}
	runConnect(m, m.input.onSubmit(""))
	if len(tested) != 0 {
		t.Fatalf("an empty key was tested: %v", tested)
	}
}

// Anthropic's address typed with http is reached over https: the key from
// ANTHROPIC_API_KEY is only ever sent there, and the server is saved with
// the https address.
func TestConnectAnthropicHTTPAddressGoesOverHTTPS(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-from-env")
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, kind+" "+base+" key="+key)
		return []provider.ModelInfo{{ID: "claude-opus-5-5"}}, nil
	}
	m.askAddress(provider.CustomPreset)
	runConnect(m, m.input.onSubmit("http://api.anthropic.com"))
	if len(tested) != 1 || tested[0] != "anthropic https://api.anthropic.com/v1 key=sk-ant-from-env" {
		t.Fatalf("tested as %v", tested)
	}
	runConnect(m, m.input.onSubmit(""))
	if saved, ok := m.o.Settings.Provider("anthropic"); !ok || saved.BaseURL != "https://api.anthropic.com/v1" || saved.Kind != provider.KindAnthropic {
		t.Fatalf("saved: %+v", saved)
	}
}

// A key from the environment never goes in plain text to a host off the
// local network: for such an address the key is asked for instead. A Kyro
// console on the local network over http still uses $KYRO_API_KEY.
func TestEnvironmentKeyNotSentInPlainText(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-from-env")
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, base+" key="+key)
		return []provider.ModelInfo{{ID: "m"}}, nil
	}
	p, ok := provider.PresetByID("openrouter")
	if !ok || p.KeyEnv != "OPENROUTER_API_KEY" {
		t.Fatalf("preset: %+v", p)
	}
	m.askKeyFor(p, "http://openrouter.example.com/api/v1")
	if len(tested) != 0 || m.input == nil || !m.input.mask {
		t.Fatalf("the key from the environment went over http: %v, input %+v", tested, m.input)
	}

	m, _ = connectModel(t)
	t.Setenv("KYRO_API_KEY", "kyro-from-env")
	tested = nil
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, base+" key="+key)
		return []provider.ModelInfo{{ID: "m"}}, nil
	}
	k, _ := provider.PresetByID("kyro")
	runConnect(m, m.askKeyFor(k, "http://10.0.0.20:8443/v1"))
	if len(tested) != 1 || tested[0] != "http://10.0.0.20:8443/v1 key=kyro-from-env" {
		t.Fatalf("a console on the local network: %v", tested)
	}
}

// When the key variable is set but not used for the address (plain http to
// a host off the local network), the key field never tells the user to set
// it: it says why it was not used. Unset, it is not named at all, as
// setting it would not help.
func TestKeyHintForVariableNotUsed(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("KYRO_API_KEY", "kyro-from-env")
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, base+" key="+key)
		return []provider.ModelInfo{{ID: "m"}}, nil
	}
	k, _ := provider.PresetByID("kyro")
	m.askKeyFor(k, "http://203.0.113.5:8443/v1")
	if len(tested) != 0 || m.input == nil || !m.input.mask || m.input.label != "API key for Kyro" {
		t.Fatalf("tested %v, input %+v", tested, m.input)
	}
	h := m.input.hint
	if strings.Contains(h, "Or set") || !strings.Contains(h, "$KYRO_API_KEY is not sent in plain text to a host off the local network") {
		t.Errorf("hint: %q", h)
	}

	t.Setenv("KYRO_API_KEY", "")
	m.askKeyFor(k, "http://203.0.113.5:8443/v1")
	if h := m.input.hint; strings.Contains(h, "KYRO_API_KEY") {
		t.Errorf("unset: %q", h)
	}
	// Over https the variable is read, so the hint still names it.
	m.askKeyFor(k, "https://kyro.example.com/v1")
	if h := m.input.hint; !strings.Contains(h, "Or set $KYRO_API_KEY and Kyro reads it from there.") {
		t.Errorf("https: %q", h)
	}
}

// A server by address takes $NAME in its key field: the key in that
// environment variable is used and the server saved with the variable, the
// key itself never stored. Unset, or for plain http off the local network,
// the field stays open and says why.
func TestKeyFieldTakesAVariable(t *testing.T) {
	m, _ := connectModel(t)
	var tested []string
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, base+" key="+key)
		return []provider.ModelInfo{{ID: "m"}}, nil
	}
	t.Setenv("KD_TEST_SERVER_KEY", "from-the-variable")
	runConnect(m, m.askKeyFor(provider.CustomPreset, "http://127.0.0.1:9123/v1"))
	if m.input == nil || !strings.Contains(m.input.hint, "Or type $NAME to read it from that environment variable.") {
		t.Fatalf("input: %+v", m.input)
	}
	runConnect(m, m.input.onSubmit("${KD_TEST_SERVER_KEY}"))
	if len(tested) != 1 || tested[0] != "http://127.0.0.1:9123/v1 key=from-the-variable" {
		t.Fatalf("tested: %v", tested)
	}
	runConnect(m, m.input.onSubmit("mine")) // the server's name
	saved, ok := m.o.Settings.Provider("mine")
	if !ok || saved.KeyEnv != "KD_TEST_SERVER_KEY" || saved.KeyName != "" {
		t.Fatalf("saved: %+v", saved)
	}
	if k, _ := saved.Key(); k != "from-the-variable" {
		t.Fatalf("key: %q", k)
	}

	// Unset: the field stays open, empty, and nothing is tried.
	m, _ = connectModel(t)
	tested = nil
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested = append(tested, base+" key="+key)
		return []provider.ModelInfo{{ID: "m"}}, nil
	}
	m.askKeyFor(provider.CustomPreset, "http://127.0.0.1:9123/v1")
	first := m.input
	runConnect(m, first.onSubmit("$KD_TEST_NO_SUCH_VARIABLE"))
	if len(tested) != 0 || m.input == nil || m.input == first || m.input.text != "" || !m.input.mask {
		t.Fatalf("unset: tested %v, input %+v", tested, m.input)
	}

	// Plain http off the local network: never sent there, the field stays open.
	m.askKeyFor(provider.CustomPreset, "http://203.0.113.5:9123/v1")
	if strings.Contains(m.input.hint, "$NAME") {
		t.Errorf("hint off the local network: %q", m.input.hint)
	}
	runConnect(m, m.input.onSubmit("$KD_TEST_SERVER_KEY"))
	if len(tested) != 0 || m.input == nil {
		t.Fatalf("off the network: tested %v", tested)
	}

	// A key is a key: only $ and a name read a variable.
	for s, want := range map[string]string{"$A_1": "A_1", "${B}": "B", " $C ": "C", "$1A": "", "${D": "", "$": "", "sk-$X": "", "$E-F": ""} {
		if got, ok := keyVariable(s); got != want || ok != (want != "") {
			t.Errorf("keyVariable(%q) = %q, %v", s, got, ok)
		}
	}
}
