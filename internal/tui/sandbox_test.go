package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
)

func TestSandboxSetting(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := thinkingModel(t)
	pick := func(value string) {
		t.Helper()
		m.configItem("sandbox")
		if m.pick == nil || !strings.HasPrefix(m.pick.note, "sandbox: ") {
			t.Fatalf("the picker says what this computer can enforce: %+v", m.pick)
		}
		for i, it := range m.pick.items {
			if it.Value == value {
				m.pick.sel = i
			}
		}
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	saved := func() *config.Settings {
		t.Helper()
		s, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	pick("on")
	if !saved().SandboxOn() {
		t.Error("On is not saved")
	}
	if !sandbox.Check().Works && !strings.Contains(sandboxText(m.o.Settings), "nothing is enforced") {
		t.Errorf("the row pretends: %q", sandboxText(m.o.Settings))
	}
	m.pick = nil
	pick("folders")
	if m.input == nil {
		t.Fatal("Extra folders asks for them")
	}
	m.input.onSubmit(" ~/notes, , /srv/data ")
	if got := strings.Join(saved().SandboxWrite, "|"); got != "~/notes|/srv/data" {
		t.Errorf("extra folders: %q", got)
	}
	m.pick, m.input = nil, nil
	pick("folders")
	if m.input == nil || m.input.text != "~/notes, /srv/data" {
		t.Errorf("the field opens on the folders saved: %+v", m.input)
	}
	m.pick, m.input = nil, nil
	pick("off")
	if s := saved(); s.SandboxOn() || len(s.SandboxWrite) != 2 {
		t.Errorf("Off keeps the folders: %q %q", s.Sandbox, s.SandboxWrite)
	}
}

func TestContextShowsTheSandboxWhenOn(t *testing.T) {
	view := func(cfg agent.Config) string {
		cfg.Root = t.TempDir()
		m := newModel(Options{Agent: agent.New(cfg, NewBridge()), Root: cfg.Root, Settings: &config.Settings{}})
		m.Update(teaSize(100, 30))
		return ansi.Strip(m.contextView())
	}
	if v := view(agent.Config{}); strings.Contains(v, "Sandbox") {
		t.Errorf("off, it takes no row:\n%s", v)
	}
	if v := view(agent.Config{Sandbox: sandbox.New(sandbox.Options{})}); !strings.Contains(v, "Sandbox on") {
		t.Errorf("on:\n%s", v)
	}
}

func TestOutsideTheSandboxHasNoDontAskAgain(t *testing.T) {
	r := agent.PermissionRequest{Tool: "run_shell_command", Remember: "`make`", Verdict: permission.Verdict{Category: permission.CatUnboxed}}
	if got := permOptions(r); len(got) != 2 {
		t.Errorf("options: %q", got)
	}
}
