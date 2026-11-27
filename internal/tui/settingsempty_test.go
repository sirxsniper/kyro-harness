package tui

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func settingsRow(t *testing.T, m *model, label string) string {
	t.Helper()
	m.cmdConfig()
	for _, it := range m.pick.items {
		if it.Label == label {
			return it.Detail
		}
	}
	t.Fatalf("no %q row", label)
	return ""
}

// Settings says what applies when nothing is saved: the model in use, or
// that none is chosen, and that the effort is the model's own, with its
// level when the server reports it.
func TestSettingsSayWhatAppliesWhenNothingIsSaved(t *testing.T) {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "local", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144, DefaultEffort: "medium"}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	if got := settingsRow(t, m, "Model"); got != "local/m (not saved)" {
		t.Fatalf("model: %q", got)
	}
	if got := settingsRow(t, m, "Reasoning effort"); got != "the model's default (medium)" {
		t.Fatalf("effort: %q", got)
	}
	m.o.Settings.Model = config.ModelRef{Provider: "local", Model: "m"}
	m.o.Settings.Effort = "high"
	if got := settingsRow(t, m, "Model"); got != "local/m" {
		t.Fatalf("a saved model: %q", got)
	}
	if got := settingsRow(t, m, "Reasoning effort"); got != "high" {
		t.Fatalf("a saved effort: %q", got)
	}

	// A level set for this session only (--effort, /effort) is what
	// applies, not the model's default; one the server lists no levels
	// for is not sent, so the default applies.
	info := provider.ModelInfo{ID: "m", Context: 262144, DefaultEffort: "medium", EffortLevels: []string{"low", "medium", "high"}}
	a = agent.New(agent.Config{Root: t.TempDir(), Effort: "high", Main: agent.Model{Provider: "local", Client: c, Info: info}}, NewBridge())
	m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	if got := settingsRow(t, m, "Reasoning effort"); got != "high (not saved)" {
		t.Fatalf("a session's own effort: %q", got)
	}
	info.EffortLevels = nil
	a = agent.New(agent.Config{Root: t.TempDir(), Effort: "high", Main: agent.Model{Provider: "local", Client: c, Info: info}}, NewBridge())
	m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	if got := settingsRow(t, m, "Reasoning effort"); got != "the model's default (medium)" {
		t.Fatalf("an effort the server takes no levels for: %q", got)
	}

	// No model connected and none saved.
	a = agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	if got := settingsRow(t, m, "Model"); got != "none chosen" {
		t.Fatalf("no model: %q", got)
	}
	if got := settingsRow(t, m, "Reasoning effort"); got != "the model's default" {
		t.Fatalf("no model, effort: %q", got)
	}
}
