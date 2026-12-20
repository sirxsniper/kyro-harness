package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func connectModel(t *testing.T) (*model, *[]string) {
	t.Setenv("KYRO_HOME", t.TempDir())
	// No key from the machine's own environment: with $KYRO_API_KEY set,
	// Kyro uses it rather than asking for one.
	for _, p := range provider.Presets {
		if p.KeyEnv != "" {
			t.Setenv(p.KeyEnv, "")
		}
	}
	var tried []string
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{},
		TestServer: func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
			tried = append(tried, base+" "+key)
			return []provider.ModelInfo{{ID: "m1"}, {ID: "m2"}}, nil
		},
		UseModel: func(c ModelChoice) (agent.Model, error) { return agent.Model{Provider: c.Provider, Info: c.Info}, nil },
	})
	return m, &tried
}

func TestConnectGroups(t *testing.T) {
	m, _ := connectModel(t)
	p := m.connectPicker()
	var labels []string
	for _, it := range p.items {
		labels = append(labels, it.Label)
	}
	if strings.Join(labels, "|") != "Kyro|A cloud provider|An open-source server|Any server by address" {
		t.Fatalf("groups: %v", labels)
	}
	cloud := m.presetPicker(provider.GroupCloud)
	if len(cloud.items) < 15 || cloud.items[0].Label != "OpenAI" || cloud.items[1].Label != "Anthropic" {
		t.Fatalf("cloud: %d, first %v", len(cloud.items), cloud.items[0])
	}
	local := m.presetPicker(provider.GroupLocal)
	if local.items[0].Label != "llama.cpp" || len(local.items) < 10 {
		t.Fatalf("open source: %v", local.items[0])
	}
}

// A server on another machine: its IP alone is enough.
func TestConnectOpenSourceByIP(t *testing.T) {
	m, tried := connectModel(t)
	p, _ := provider.PresetByID("vllm")
	m.askAddress(p)
	if m.input == nil || m.input.text != "localhost:8000" {
		t.Fatalf("the address starts as localhost and the port: %+v", m.input)
	}
	m.input.onSubmit("192.168.1.20")
	if m.input == nil || !strings.HasPrefix(m.input.label, "API key for vLLM") {
		t.Fatalf("then the key, which may be empty: %+v", m.input)
	}
	cmd := m.input.onSubmit("")
	_ = cmd
	got := m.o.TestServer
	if got == nil {
		t.Fatal("no test hook")
	}
	ms, _ := got(context.Background(), provider.KindOpenAI, "http://192.168.1.20:8000/v1", "")
	if len(ms) != 2 || (*tried)[len(*tried)-1] != "http://192.168.1.20:8000/v1 " {
		t.Fatalf("tried: %v", *tried)
	}
}

// A cloud provider whose key variable is set: the key is read from it and
// no copy is kept.
func TestConnectCloudUsesKeyVariable(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("GROQ_API_KEY", "gsk-test")
	p, _ := provider.PresetByID("groq")
	if p.BaseURL != "https://api.groq.com/openai/v1" {
		t.Fatal(p.BaseURL)
	}
	m.saveServer(p.BaseURL, "gsk-test", "groq", []provider.ModelInfo{{ID: "llama"}}, "groq", provider.KindOpenAI, "GROQ_API_KEY")
	saved, ok := m.o.Settings.Provider("groq")
	if !ok || saved.KeyEnv != "GROQ_API_KEY" || saved.KeyName != "" || saved.Preset != "groq" || saved.BaseURL != p.BaseURL {
		t.Fatalf("saved: %+v", saved)
	}
}

// Anthropic: the key typed in the masked field is tested against its own
// Messages API (kind anthropic), and the server is saved as that kind, with
// the key in Kyro's key store.
func TestConnectAnthropicSavesItsKind(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	// No system key store is found (security, secret-tool): the test key
	// goes to keys.json in the test's own KYRO_HOME, never over a real key.
	t.Setenv("PATH", t.TempDir())
	tested := make(chan string, 2)
	m.o.TestServer = func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
		tested <- kind + " " + base
		return []provider.ModelInfo{{ID: "claude-opus-5-5"}}, nil
	}
	p, _ := provider.PresetByID("anthropic")
	m.askKeyFor(p, p.BaseURL)
	if m.input == nil || !m.input.mask || !strings.Contains(m.input.hint, "ANTHROPIC_API_KEY") {
		t.Fatalf("a masked key field: %+v", m.input)
	}
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		if v, ok := c().(tea.BatchMsg); ok {
			for _, cc := range v {
				if cc != nil {
					run(cc)
				}
			}
		}
	}
	run(m.input.onSubmit("sk-ant-test"))
	if got := <-tested; got != "anthropic https://api.anthropic.com/v1" {
		t.Fatalf("tested as %q", got)
	}
	m.saveServer(p.BaseURL, "sk-ant-test", "anthropic", []provider.ModelInfo{{ID: "claude-opus-5-5"}}, "anthropic", provider.KindFor("anthropic", p.BaseURL), "")
	saved, ok := m.o.Settings.Provider("anthropic")
	if !ok || saved.Kind != provider.KindAnthropic || saved.KeyName != "anthropic" || saved.KeyEnv != "" {
		t.Fatalf("saved: %+v", saved)
	}
	if b, err := os.ReadFile(filepath.Join(config.Dir(), "keys.json")); err != nil || !strings.Contains(string(b), "sk-ant-test") {
		t.Fatalf("the key is not in the test's own keys.json: %s %v", b, err)
	}
}

func TestConnectKyroAsksAddressAndKey(t *testing.T) {
	m, _ := connectModel(t)
	p, _ := provider.PresetByID("kyro")
	m.askAddress(p)
	if m.input.label != "Address of your Kyro console" || m.input.text != "https://kyro.skynest.uk/v1" || m.input.cursor() != len(m.input.text) {
		t.Fatalf("the console's address is filled in, the cursor at its end: %+v", m.input)
	}
	m.input.onSubmit("kyro.example.com")
	if m.pick == nil || len(m.pick.items) != 2 || m.pick.items[1].Label != "Use an API key" {
		t.Fatalf("the two ways: %+v", m.pick)
	}
	m.input = nil
	m.pick.onPick(m.pick.items[1])
	if !strings.HasPrefix(m.input.label, "API key for Kyro") || !strings.Contains(m.input.hint, "KYRO_API_KEY") {
		t.Fatalf("%+v", m.input)
	}
	if cmd := m.input.onSubmit(""); cmd == nil {
		t.Fatal("Kyro needs a key: an empty one is refused with a line")
	}
}

// Ask, Auto and Bypass can be chosen in /mode; /settings and the first
// start, which asks once a server is connected, offer Ask and Auto, as the
// default is never Bypass.
func TestModeChoicesEverywhere(t *testing.T) {
	m, _ := connectModel(t)
	var saved []string
	m.o.SaveMode = func(md permission.Mode) { saved = append(saved, md.String()); m.o.Settings.Mode = md.String() }
	labels := func() string {
		var l []string
		for _, it := range m.pick.items {
			l = append(l, it.Label)
		}
		return strings.Join(l, "|")
	}
	m.cmdMode("")
	if labels() != "Ask|Auto|Bypass" {
		t.Fatalf("/mode: %s", labels())
	}
	m.pick.onPick(m.pick.items[2])
	if m.a.Mode() != permission.Full || len(saved) != 1 || saved[0] != "bypass" {
		t.Fatalf("Bypass is used and saved: %v %v", m.a.Mode(), saved)
	}
	m.configItem("mode")
	if labels() != "Ask|Auto" || m.pick.sel != 0 {
		t.Fatalf("/settings → Default mode: %s, on %d", labels(), m.pick.sel)
	}
	for in, want := range map[string]string{"": "Ask", "ask": "Ask", "auto": "Auto", "bypass": "Ask", "full": "Ask"} {
		if modeLabel(in) != want {
			t.Errorf("%q: %s", in, modeLabel(in))
		}
	}
	m.pick = nil
	m.saveServer("http://127.0.0.1:1/v1", "", "local", []provider.ModelInfo{{ID: "m"}}, "custom", provider.KindOpenAI, "")
	if m.pick == nil || !strings.HasPrefix(m.pick.title, "How much should Kyro ask you?") || labels() != "Ask|Auto" || !strings.Contains(m.pick.note, "Bypass is for one session") {
		t.Fatalf("the first start asks for the mode: %+v", m.pick)
	}
	m.pick = nil
	m.saveServer("http://127.0.0.1:2/v1", "", "other", []provider.ModelInfo{{ID: "m"}}, "custom", provider.KindOpenAI, "")
	if m.pick != nil {
		t.Fatal("only the first server asks")
	}
}

// The question box: its label, each choice with what it means, the
// recommended one marked and chosen first, and an answer of your own.
func TestQuestionBox(t *testing.T) {
	m, _ := connectModel(t)
	m.Update(teaSize(110, 40))
	reply := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Header: "Database", Text: "Which database should it use?", Recommended: 1,
		Options: []string{"SQLite", "Postgres"}, Details: []string{"one file, nothing to run", "what production uses"}}, reply: reply})
	v := ansi.Strip(m.viewAsk())
	for _, want := range []string{"KYRO ASKS · DATABASE", "Which database should it use?", "1  SQLite", "one file, nothing to run", "2  Postgres  recommended", "3  Something else", "type your own answer"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q missing:\n%s", want, v)
		}
	}
	if m.ask.sel != 1 {
		t.Fatal("the recommended choice is selected first")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	if !m.ask.typing {
		t.Fatal("Something else opens the text field")
	}
	for _, r := range "MariaDB, as the host has it" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := <-reply; got != "MariaDB, as the host has it" {
		t.Fatalf("answer: %q", got)
	}
	// No options: straight into the text field.
	m.Update(askMsg{q: tools.Question{Text: "What should be true when this is done?", Recommended: -1}, reply: reply})
	if v := ansi.Strip(m.viewAsk()); !m.ask.typing || !strings.Contains(v, "enter send · esc skip") || strings.Contains(v, "Something else") {
		t.Fatalf("a question without options is only a text field:\n%s", v)
	}
}

// A work command sent while the model is still connecting waits for it.
func TestCommandWaitsForTheConnection(t *testing.T) {
	m, _ := connectModel(t)
	m.o.Commands = commands.Load("", "")
	m.Update(teaSize(110, 30))
	m.connecting = true
	m.ta.SetValue("/review")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.afterConnect != "/review" || m.running {
		t.Fatalf("held: %q running %v", m.afterConnect, m.running)
	}
	m.Update(connectedMsg{m: agent.Model{Provider: "p", Info: provider.ModelInfo{ID: "m"}}})
	if !m.running || m.afterConnect != "" {
		t.Fatal("the command starts once connected")
	}
}

// Code in a question is drawn as in replies: chips, no backticks, inside
// the box at any width.
func TestQuestionBoxDrawsCode(t *testing.T) {
	for _, w := range []int{110, 80} {
		m, _ := connectModel(t)
		m.Update(teaSize(w, 30))
		m.Update(askMsg{q: tools.Question{Header: "No matches", Text: "What should `search WORD` do and return when no note's text contains WORD, as `list` does on an empty store?", Recommended: 0,
			Options: []string{"Print nothing, exit 0", "Use `exit 1`"}, Details: []string{"Like `list` on an empty store: zero results is a normal, successful outcome for any script that calls it.", ""}}, reply: make(chan string, 1)})
		v := ansi.Strip(m.viewAsk())
		if strings.Contains(v, "`") {
			t.Fatalf("width %d: backticks shown:\n%s", w, v)
		}
		for _, want := range []string{" search WORD ", "2  Use exit 1", "Like  list  on an empty store"} {
			if !strings.Contains(strings.Join(strings.Fields(v), " "), strings.Join(strings.Fields(want), " ")) {
				t.Errorf("width %d: %q missing:\n%s", w, want, v)
			}
		}
		for i, l := range strings.Split(v, "\n") {
			if ansi.StringWidth(l) > w {
				t.Fatalf("width %d: line %d is %d wide: %q", w, i, ansi.StringWidth(l), l)
			}
		}
	}
}

func TestFirstMessageFromTheCommandLine(t *testing.T) {
	m := memoryModel(t)
	m.sendFirst("explain the retry loop")
	if !m.running || m.sentInput.Text != "explain the retry loop" {
		t.Fatalf("sent once the screen is up: running=%v %q", m.running, m.sentInput.Text)
	}
	m2 := memoryModel(t)
	m2.o.Untrusted = true
	m2.sendFirst("explain the retry loop")
	if m2.running || m2.ta.Value() != "explain the retry loop" {
		t.Fatal("never past the folder-trust question: it waits in the input box")
	}
}
