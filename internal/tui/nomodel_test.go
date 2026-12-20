package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// consoleChoices are a Kyro console's three models, loaded the one named
// ("" for none), as /model lists them.
func consoleChoices(server, loaded string) []ModelChoice {
	var out []ModelChoice
	for _, m := range []struct{ id, name, desc string }{
		{"kyro", "Kyro", "The deepest thinker, for hard problems."},
		{"velo", "Velo", "Quickest for everyday questions."},
		{"nova", "Nova", ""},
	} {
		out = append(out, ModelChoice{Provider: server, Console: true, Info: provider.ModelInfo{ID: m.id, Name: m.name, Description: m.desc,
			Context: 262144, ToolsNative: true, Chats: 4, LoadReported: true, Loaded: m.id == loaded}})
	}
	return out
}

// noModelScreen is a screen with a Kyro console set up, no model chosen
// and none connected; its model list is choices, and what UseModel and
// LoadModel were asked is kept.
type noModelScreen struct {
	*model
	used, loads []string
	choices     []ModelChoice
}

func newNoModelScreen(t *testing.T, loaded string) *noModelScreen {
	t.Helper()
	f := &noModelScreen{choices: consoleChoices("kyro", loaded)}
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1", Preset: kyroPreset}}}
	f.model = newModel(Options{Agent: a, Root: t.TempDir(), Settings: s, MemDir: t.TempDir(), Version: "v0.1.68",
		ListModels: func(context.Context) []ModelChoice { return f.choices },
		UseModel: func(c ModelChoice) (agent.Model, error) {
			f.used = append(f.used, c.Provider+"/"+c.Info.ID)
			s.Model = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
			return agent.Model{Provider: c.Provider, Client: provider.New("http://127.0.0.1:1/v1", ""), Info: c.Info}, nil
		},
		LoadModel: func(ctx context.Context, c ModelChoice, progress func(string)) error {
			f.loads = append(f.loads, c.Info.ID)
			return nil
		},
	})
	f.Update(teaSize(120, 40))
	return f
}

// feed runs cmd and gives the screen every message it makes, and what
// those make, as the program would.
func feed(m *model, cmd tea.Cmd) {
	for _, msg := range quickMsgs(cmd) {
		switch v := msg.(type) {
		case funcMsg:
			feed(m, v(m))
		case connectedMsg, pickerMsg:
			_, next := m.Update(v)
			feed(m, next)
		}
	}
}

// lastNotice is the newest notice item the mirror holds.
func lastNotice(m *model) remote.Fields {
	items := m.mirror().Items()
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == "notice" {
			return items[i].Fields
		}
	}
	return nil
}

// A start with no model chosen says so once, in plain words, and opens the
// model picker to choose one; it never says to send a message again. A
// model picked there that the console has not loaded asks first.
func TestNoModelOpensPicker(t *testing.T) {
	f := newNoModelScreen(t, "")
	feed(f.model, f.connected(connectedMsg{err: config.ErrNoModel}))
	out := printedPlain(f.model)
	if !strings.Contains(out, "! No model is chosen.\n    Pick one with /model.") || strings.Contains(out, "Send a message") || strings.Contains(out, "kyro setup") {
		t.Fatalf("printed:\n%s", out)
	}
	if f.pick == nil || f.pick.title != "Choose a model to start." || len(f.pick.items) != 3 {
		t.Fatalf("the picker: %+v", f.pick)
	}
	if v := ansi.Strip(f.View()); !strings.Contains(v, "no model chosen") {
		t.Fatalf("the screen says no model chosen:\n%s", v)
	}
	f.pick.sel = 1 // Velo, not loaded
	f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if f.pick == nil || f.pick.title != "Load Velo on the console? It takes about a minute." || len(f.used) != 0 || len(f.loads) != 0 {
		t.Fatalf("not asked first: %+v, used %v, loads %v", f.pick, f.used, f.loads)
	}
	// A message typed meanwhile is kept, in words for the terminal.
	f.pick = nil
	f.o.Reconnect = func() (agent.Model, error) { return agent.Model{}, config.ErrNoModel }
	f.ta.SetValue("fix the tests")
	feed(f.model, f.deliver("fix the tests", nil))
	if !strings.Contains(printedPlain(f.model), "No model is chosen. Pick one with /model; your message is kept.") || f.ta.Value() != "fix the tests" {
		t.Fatalf("kept: %q\n%s", f.ta.Value(), printedPlain(f.model))
	}
	if f.pick == nil || f.pick.title != "Choose a model to start." {
		t.Fatalf("the picker again: %+v", f.pick)
	}
	// With one loaded, picking it uses it.
	f.choices = consoleChoices("kyro", "velo")
	f.pick = nil
	feed(f.model, f.chooseToStart())
	f.pick.sel = 1
	f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !f.a.HasModel() || f.a.Model().Info.ID != "velo" || f.o.Settings.Model.Model != "velo" {
		t.Fatalf("model: %+v", f.a.Model().Info)
	}
}

// The picker waits while another box is open (the folder's trust at
// start), and opens once that box is answered.
func TestNoModelPickerWaitsForTheBoxOpen(t *testing.T) {
	f := newNoModelScreen(t, "")
	f.pick = &picker{title: "Do you trust the files in this folder?", items: []pickItem{{Label: "Yes"}}, onPick: func(pickItem) tea.Cmd { return nil }}
	feed(f.model, f.connected(connectedMsg{err: config.ErrNoModel}))
	if f.pick.title != "Do you trust the files in this folder?" || !f.bx.startPickDue {
		t.Fatalf("the box open was replaced: %+v", f.pick)
	}
	_, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	feed(f.model, cmd)
	if f.pick == nil || f.pick.title != "Choose a model to start." {
		t.Fatalf("not opened after the box: %+v", f.pick)
	}
}

// A connection that fails says why, and what to do on a faint line of its
// own; a page gets one notice with the two apart, never glued.
func TestConnectErrorNotGlued(t *testing.T) {
	f := newNoModelScreen(t, "")
	feed(f.model, f.connected(connectedMsg{err: errors.New("kyro does not answer (connection refused).")}))
	out := printedPlain(f.model)
	if !strings.Contains(out, "! kyro does not answer (connection refused).\n    Send a message to try again, or change the server in /settings → Servers and keys.") {
		t.Fatalf("printed:\n%s", out)
	}
	n := lastNotice(f.model)
	if n["text"] != "kyro does not answer (connection refused)." || n["hint"] != "Send a message to try again, or change the server in /settings → Servers and keys." ||
		n["code"] != "connect_failed" || n["level"] != "warn" {
		t.Fatalf("notice: %v", n)
	}
	if f.pick != nil {
		t.Fatal("a picker opened for a server that did not answer")
	}
}

// keptSignIn is a new sign-in to keep as kyro's.
func keptSignIn(t *testing.T) *signin.Session {
	t.Helper()
	u := "http://127.0.0.1:1"
	return signin.Hold(&signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke",
		Access: rcToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_000000000000000000000000000000000000000000s1",
		RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()})
}

func infos(cs []ModelChoice) []provider.ModelInfo {
	var out []provider.ModelInfo
	for _, c := range cs {
		out = append(out, c.Info)
	}
	return out
}

// Signing in with no model chosen takes the model the console has loaded.
func TestSignInChoosesLoadedModel(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	f := newNoModelScreen(t, "nova")
	feed(f.model, f.keepSignIn(keptSignIn(t), "kyro", "Signed in as Dana Cole", infos(f.choices)))
	if !f.a.HasModel() || f.a.Model().Info.ID != "nova" || len(f.used) != 1 || f.used[0] != "kyro/nova" || len(f.loads) != 0 {
		t.Fatalf("model %+v, used %v, loads %v", f.a.Model().Info, f.used, f.loads)
	}
	if f.pick != nil {
		t.Fatalf("a picker opened: %+v", f.pick)
	}
}

// Signing in with nothing loaded loads nothing: the picker opens to
// choose.
func TestSignInNothingLoadedOpensPicker(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	f := newNoModelScreen(t, "")
	feed(f.model, f.keepSignIn(keptSignIn(t), "kyro", "Signed in as Dana Cole", infos(f.choices)))
	if f.a.HasModel() || len(f.used) != 0 || len(f.loads) != 0 {
		t.Fatalf("used %v, loads %v", f.used, f.loads)
	}
	if f.pick == nil || f.pick.title != "Choose a model to start." {
		t.Fatalf("the picker: %+v", f.pick)
	}
	// A new server signed in to: the same.
	g := newNoModelScreen(t, "")
	g.o.Settings.Providers = nil
	feed(g.model, g.saveServer("http://127.0.0.1:1/v1", "", "kyro", infos(g.choices), kyroPreset, "openai", ""))
	if g.a.HasModel() || g.pick == nil || g.pick.title != "Choose a model to start." {
		t.Fatalf("a new server: %v %+v", g.used, g.pick)
	}
	g.pick.sel = 0 // Kyro, not loaded: asked first
	g.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if g.pick == nil || !strings.HasPrefix(g.pick.title, "Load Kyro on the console?") || len(g.used) != 0 {
		t.Fatalf("not asked: %+v %v", g.pick, g.used)
	}
	// With one loaded, it is used at once.
	h := newNoModelScreen(t, "kyro")
	h.o.Settings.Providers = nil
	feed(h.model, h.saveServer("http://127.0.0.1:1/v1", "", "kyro", infos(h.choices), kyroPreset, "openai", ""))
	if !h.a.HasModel() || h.a.Model().Info.ID != "kyro" {
		t.Fatalf("the loaded one: %v %+v", h.used, h.pick)
	}
}

// rcScreen is a screen with remote control on against the fake console,
// with no model chosen and the console's models choices.
func rcScreen(t *testing.T, loaded string) (*model, *Bridge, *remotetest.Console, *[]string) {
	t.Helper()
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	m.a.SetModel(agent.Model{})
	choices := consoleChoices("kyro", loaded)
	var loads []string
	m.o.ListModels = func(context.Context) []ModelChoice { return choices }
	m.o.UseModel = func(ch ModelChoice) (agent.Model, error) {
		return agent.Model{Provider: ch.Provider, Client: provider.New("http://127.0.0.1:1/v1", ""), Info: ch.Info}, nil
	}
	m.o.LoadModel = func(ctx context.Context, ch ModelChoice, progress func(string)) error {
		loads = append(loads, ch.Info.ID)
		return nil
	}
	feed(m, m.slash("/remote-control")) // the model list is read as it starts
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	return m, b, c, &loads
}

// ackRun waits for the result of command id as ackFor does, running what
// the screen returns for a page's command as the program would (a list
// read in the background).
func ackRun(t *testing.T, m *model, b *Bridge, c *remotetest.Console, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		for _, f := range c.All() {
			if f["type"] == "command_ack" && f["command_id"] == id {
				return f
			}
		}
		select {
		case msg := <-b.q:
			_, cmd := m.Update(msg)
			if _, page := msg.(rcCmdMsg); page {
				feed(m, cmd)
			}
		case <-time.After(20 * time.Millisecond):
			m.Update(rcTickMsg{})
		}
		if time.Now().After(deadline) {
			t.Fatalf("the result of %s: not within 8s", id)
		}
	}
}

// A page's message with no model chosen is refused in words for the page;
// the terminal's box is left alone.
func TestRemoteMessageWithNoModel(t *testing.T) {
	m, b, c, _ := rcScreen(t, "")
	m.o.Reconnect = func() (agent.Model, error) { return agent.Model{}, config.ErrNoModel }
	m.ta.SetValue("half a sentence")
	c.Command("send_message", "cmd-msg", map[string]any{"text": "fix the tests"})
	ack := ackFor(t, m, b, c, "cmd-msg")
	if ack["status"] != "refused" || ack["what"] != "no_model" || ack["message"] != "No model is chosen. Pick one first." || m.ta.Value() != "half a sentence" {
		t.Fatalf("ack %v, box %q", ack, m.ta.Value())
	}
	st, _ := c.StatePart("status").(map[string]any)
	if st["state"] != "no_model" {
		t.Fatalf("state: %v", st)
	}
}

// The no-model line goes to a page as one notice: its text and hint apart,
// its kind, and the page's way to mend it.
func TestRemoteNoModelNotice(t *testing.T) {
	f := newNoModelScreen(t, "")
	feed(f.model, f.connected(connectedMsg{err: config.ErrNoModel}))
	n := lastNotice(f.model)
	action, _ := n["action"].(map[string]any)
	if n["text"] != "No model is chosen." || n["hint"] != "Pick one with /model." || n["tag"] != "no_model" || n["code"] != "no_model" ||
		n["level"] != "warn" || action["label"] != "Choose a model" || action["control"] != "model" {
		t.Fatalf("notice: %v", n)
	}
	if st := f.rcStatusPart(); st["state"] != "no_model" {
		t.Fatalf("state: %v", st["state"])
	}
}
