package tui

import (
	"slices"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /effort lists Default first, with the level the server uses where it
// says which, then only the model's own levels; never a list of Kyro's
// own. A model that lists none, and no model, have Default alone, which
// says the server's own default applies.
func TestEffortListsDefaultThenTheModelsOwnLevels(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	if got, want := m.effortNames(), []string{"Default"}; !slices.Equal(got, want) {
		t.Fatalf("no model: levels %v, want %v", got, want)
	}
	m.slash("/effort max")
	if got := a.Effort(); got != "" {
		t.Fatalf("/effort max with no model to list it: %q", got)
	}

	info := provider.ModelInfo{ID: "m", Context: 262144, EffortLevels: []string{"none", "low", "think-hard"}, DefaultEffort: "low"}
	a = agent.New(agent.Config{Root: t.TempDir(), Effort: provider.DefaultEffort, Main: agent.Model{Provider: "local", Client: provider.New("http://127.0.0.1:1", ""), Info: info}}, NewBridge())
	m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	if got, want := m.effortNames(), []string{"Default (low)", "none", "low", "think-hard"}; !slices.Equal(got, want) {
		t.Fatalf("levels %v, want %v", got, want)
	}
	m.slash("/effort think-hard")
	if got := a.EffortActive(); got != "think-hard" {
		t.Fatalf("/effort think-hard sends %q", got)
	}
	m.slash("/effort off")
	if got := a.EffortActive(); got != "none" {
		t.Fatalf("/effort off picks the model's none: %q", got)
	}
	m.slash("/effort default")
	if got := a.EffortActive(); got != "" || a.EffortShown() != "default (low)" {
		t.Fatalf("/effort default sends %q, shown %q", got, a.EffortShown())
	}

	info.EffortLevels, info.DefaultEffort = nil, ""
	a.SetModel(agent.Model{Provider: "local", Client: provider.New("http://127.0.0.1:1", ""), Info: info})
	items := m.effortItems()
	if len(items) != 1 || items[0].Label != "Default" || items[0].Detail != "this model lists no levels: the server's own default applies" {
		t.Fatalf("a model that lists none: %+v", items)
	}
}

// A level picked in /settings is kept for later sessions as the user's
// pick, xhigh too; Default there picks none again.
func TestSettingsEffortIsKeptAsAPick(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	info := provider.ModelInfo{ID: "m", Context: 262144, EffortLevels: []string{"low", "high", "xhigh"}, DefaultEffort: "high"}
	a := agent.New(agent.Config{Root: t.TempDir(), Effort: provider.DefaultEffort, Main: agent.Model{Provider: "local", Client: provider.New("http://127.0.0.1:1", ""), Info: info}}, NewBridge())
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s})
	m.Update(teaSize(100, 30))
	pick := func(value string) {
		t.Helper()
		m.effortPicker(true)
		for i, it := range m.pick.items {
			if it.Value == value {
				m.pick.onPick(m.pick.items[i])
				return
			}
		}
		t.Fatalf("no %s in %+v", value, m.pick.items)
	}
	pick("xhigh")
	if again, _ := config.Load(); again.Effort != "xhigh" || !again.EffortPicked || a.EffortActive() != "xhigh" {
		t.Fatalf("xhigh picked: saved %q %v, sent %q", again.Effort, again.EffortPicked, a.EffortActive())
	}
	pick(provider.DefaultEffort)
	if again, _ := config.Load(); again.Effort != provider.DefaultEffort || again.EffortPicked || a.EffortActive() != "" {
		t.Fatalf("Default picked: saved %q %v, sent %q", again.Effort, again.EffortPicked, a.EffortActive())
	}
}
