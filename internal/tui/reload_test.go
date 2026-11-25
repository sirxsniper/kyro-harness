package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestReloadFindsASkillMadeAfterStart(t *testing.T) {
	skills := t.TempDir()
	ex := ext.New(t.TempDir(), "", "sh")
	ex.Skills.Load(skills, "")
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	reloads := 0
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, Ext: ex, Commands: map[string]*commands.Command{"review": {}},
		Reload: func() (Reloaded, error) {
			reloads++
			ex.Skills.Load(skills, "")
			res := Reloaded{Commands: map[string]*commands.Command{"review": {}, "ship": {}}, MemoryCount: 2}
			if reloads == 1 {
				res.MCP = ext.ReloadReport{Restarted: []string{"github"}}
			}
			return res, nil
		}})
	m.Update(teaSize(120, 30))
	os.MkdirAll(filepath.Join(skills, "demo-skill"), 0o755)
	os.WriteFile(filepath.Join(skills, "demo-skill", "SKILL.md"), []byte("---\nname: demo-skill\ndescription: Use when demoing.\n---\nDo the demo.\n"), 0o644)
	m.slash("/reload")
	out := screenText(m)
	for _, want := range []string{"Reloaded: new skill demo-skill", "new command /ship", "MCP server github restarting", "1 skill", "2 commands"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing:\n%s", want, out)
		}
	}
	if reloads != 1 || m.o.Commands["ship"] == nil || m.o.MemoryCount != 2 {
		t.Fatal("the screen takes the new commands and memory count")
	}
	m.slash("/reload")
	if !strings.Contains(screenText(m), "Reloaded: nothing new.") {
		t.Fatal("a second reload has nothing new")
	}
	m.running = true
	m.slash("/reload")
	if reloads != 2 {
		t.Fatal("never while Kyro works")
	}
}
