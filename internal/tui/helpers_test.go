package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// helperScreen is a screen whose main model is on a console with one chat,
// with a llama.cpp server of four slots for the helpers; small is the
// helpers' model, not chosen yet.
func helperScreen(t *testing.T) (m *model, small agent.Model) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"object":"list","data":[{"id":"big","object":"model","loaded":true,"context_length":262144,"parallel":{"chats":1,"context_per_chat":262144}}]}`)
	}))
	t.Cleanup(console.Close)
	llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"small","object":"model","owned_by":"llamacpp","meta":{"n_ctx_train":131072}}]}`)
		case "/props":
			fmt.Fprint(w, `{"default_generation_settings":{"n_ctx":65536},"n_parallel":4}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(llama.Close)
	read := func(base, provName string) agent.Model {
		c := provider.New(base+"/v1", "")
		ms, err := c.Models(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return agent.Model{Provider: provName, Client: c, Info: ms[0]}
	}
	big := read(console.URL, "console")
	small = read(llama.URL, "llama")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: big, MaxSubagents: config.SubagentsAuto}, NewBridge())
	m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(140, 40))
	return m, small
}

// The sidebar and /context say where helpers run and how many at once.
func TestTheHelpersShowInTheSidebarAndContext(t *testing.T) {
	m, small := helperScreen(t)
	side := func() string { return ansi.Strip(strings.Join(m.sideSession(46), "\n")) }
	if s := side(); !strings.Contains(s, "Subagents same as main · 1 at a time") {
		t.Fatalf("helpers on the main model's one chat:\n%s", s)
	}
	m.a.SetSubagent("llama/small", &small, nil)
	if s := side(); !strings.Contains(s, "Subagents llama · small · 4 at once") {
		t.Fatalf("helpers on their own server:\n%s", s)
	}
	if view := ansi.Strip(m.contextView()); !strings.Contains(view, "Subagents llama · small · 4 at once") {
		t.Fatalf("the helpers in /context:\n%s", view)
	}
}

// /model asks what the model picked is for: the main conversation, the
// subagents, or pictures for one that can see. Subagents takes effect at
// once, connected in the background, and is saved; the main model stays.
func TestModelOffersAModelForSubagents(t *testing.T) {
	m, small := helperScreen(t)
	big := m.a.Model()
	sees := provider.ModelInfo{ID: "eyes", Vision: true}
	m.o.ListModels = func(context.Context) []ModelChoice {
		return []ModelChoice{{Provider: "console", Info: big.Info}, {Provider: "llama", Info: small.Info}, {Provider: "llama", Info: sees}}
	}
	connected := 0
	m.o.ConnectSubagent = func(c *ModelChoice) (*agent.Model, error) {
		connected++
		if c == nil || c.Info.ID != "small" {
			t.Fatalf("connected %+v", c)
		}
		return &small, nil
	}
	pick := func(label string) {
		t.Helper()
		m.Update(m.cmdModel("")())
		for i, it := range m.pick.items {
			if it.Label == label {
				m.pick.sel = i
			}
		}
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	pick("eyes")
	if m.pick == nil || len(m.pick.items) != 3 || m.pick.items[2].Label != "Use as the vision model" {
		t.Fatalf("a model that can see is offered for pictures: %+v", m.pick)
	}
	m.pick = nil
	pick("small")
	var labels []string
	for _, it := range m.pick.items {
		labels = append(labels, it.Label)
	}
	if strings.Join(labels, "|") != "Use for the main conversation|Use for subagents" {
		t.Fatalf("offered: %v", labels)
	}
	m.pick.sel = 1
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runConnect(m, cmd)
	if connected != 1 || m.a.SubagentRef() != "llama/small" || m.o.Settings.SubagentModel.String() != "llama/small" {
		t.Fatalf("connected %d, the agent's %q, saved %q", connected, m.a.SubagentRef(), m.o.Settings.SubagentModel.String())
	}
	if m.a.Model().Info.ID != "big" {
		t.Fatal("the main model changed")
	}
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "Subagents: llama · small · 4 at once") {
		t.Fatalf("said:\n%s", out)
	}
	if saved, _ := config.Load(); saved.SubagentModel.String() != "llama/small" {
		t.Fatalf("saved %q", saved.SubagentModel.String())
	}
}

// Subagents at once is automatic by default and shows the figure it comes
// to; a number is a limit, and a number saved before keeps working as one.
func TestSubagentsAtOnceIsAutomatic(t *testing.T) {
	m, small := helperScreen(t)
	m.a.SetSubagent("llama/small", &small, nil)
	if row := m.agentsRow(); row != "automatic: 4 at once" {
		t.Fatalf("row %q", row)
	}
	m.agentsPicker()
	if p := m.pick; p.items[0].Label != "Automatic" || p.cur != 1 || !strings.Contains(p.items[0].Detail, "4 at once now") {
		t.Fatalf("picker %+v", p)
	}
	for i, it := range m.pick.items {
		if it.Value == 2 {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.o.Settings.Subagents() != 2 || m.a.Subagents() != 2 || m.a.HelpersAtOnce() != 2 {
		t.Fatalf("saved %d, agent %d, at once %d", m.o.Settings.Subagents(), m.a.Subagents(), m.a.HelpersAtOnce())
	}
	if row := m.agentsRow(); row != "at most 2 · 2 at once now" {
		t.Fatalf("row %q", row)
	}

	one := 1
	m.o.Settings.MaxSubagents = &one
	m.a.SetSubagents(m.o.Settings.Subagents())
	if row := m.agentsRow(); row != "at most 1 · 1 at a time now" || m.a.HelpersAtOnce() != 1 {
		t.Fatalf("a number saved before: %q", row)
	}

	saved := 0
	m.o.SaveAgents = func(n int) { saved = n }
	m.cmdAgents("auto")
	if m.a.Subagents() != config.SubagentsAuto || saved != config.SubagentsAuto || m.a.HelpersAtOnce() != 4 {
		t.Fatalf("/agents auto: %d, saved %d", m.a.Subagents(), saved)
	}
	m.cmdAgents("")
	out := strings.Join(printedText(m), "\n")
	for _, want := range []string{"Subagents at once: automatic, 4 at once now. Saved as your default.", "Subagents: llama · small · 4 at once (automatic)."} {
		if !strings.Contains(out, want) {
			t.Fatalf("said %q? \n%s", want, out)
		}
	}
}

// A model list opened from /settings and left, with Esc or with a pick
// that cannot be used, leaves nothing behind: /model after it still asks
// what the model picked is for, and changes nothing until told. The Model
// row of /settings itself still switches the main model at once.
func TestModelAsksAfterSettingsWasLeft(t *testing.T) {
	esc := func(m *model) { m.keyPicker(tea.KeyMsg{Type: tea.KeyEsc}) }
	refused := func(m *model) { // a model the server has not loaded
		choose(m, "nova")
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	for _, tc := range []struct {
		name, row string
		leave     func(m *model)
	}{
		{"esc on the subagent model", "submodel", esc},
		{"esc on the model", "model", esc},
		{"esc on the vision model", "vision", esc},
		{"a refused vision model", "vision", refused},
		{"a refused subagent model", "submodel", refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, small := helperScreen(t)
			big := m.a.Model()
			nova := provider.ModelInfo{ID: "nova", LoadReported: true}
			m.o.ListModels = func(context.Context) []ModelChoice {
				return []ModelChoice{{Provider: "console", Info: big.Info}, {Provider: "llama", Info: small.Info}, {Provider: "console", Info: nova}}
			}
			used := 0
			m.o.UseModel = func(c ModelChoice) (agent.Model, error) { used++; return small, nil }
			m.o.SetVision = func(ModelChoice) error { t.Fatal("a vision model was set"); return nil }
			openRow(t, m, tc.row)
			tc.leave(m)
			if m.pick != nil {
				t.Fatalf("still open: %q", m.pick.title)
			}
			m.Update(m.cmdModel("")())
			choose(m, "small")
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if m.pick == nil || len(m.pick.items) == 0 || m.pick.items[0].Label != "Use for the main conversation" {
				t.Fatalf("/model did not ask what small is for: %d switches, main %s", used, m.a.Model().Info.ID)
			}
			if used != 0 || m.a.Model().Info.ID != "big" {
				t.Fatalf("the main model changed before the answer: %d switches", used)
			}
			m.pick.sel = 0
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if used != 1 || m.pick != nil {
				t.Fatalf("for the main conversation: %d switches, then %+v (not back in Settings)", used, m.pick)
			}

			// The Model row: the pick is for the main conversation, and
			// Settings comes back after it.
			openRow(t, m, "model")
			choose(m, "small")
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if used != 2 || m.pick == nil || m.pick.title != "Settings" {
				t.Fatalf("the Model row: %d switches, then %+v", used, m.pick)
			}
		})
	}
}

// openRow opens the list of a row of /settings.
func openRow(t *testing.T, m *model, row string) {
	t.Helper()
	m.cmdConfig()
	for i, it := range m.pick.items {
		if it.Value == row {
			m.pick.sel = i
		}
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		m.Update(cmd())
	}
	if m.pick == nil || m.pick.title == "Settings" {
		t.Fatalf("the %s row opened no list: %+v", row, m.pick)
	}
}

// choose moves the picker to the item labelled label.
func choose(m *model, label string) {
	for i, it := range m.pick.items {
		if it.Label == label {
			m.pick.sel = i
		}
	}
}
