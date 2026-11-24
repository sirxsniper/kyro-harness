package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestExtViews(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "charts"), 0o755)
	os.WriteFile(filepath.Join(dir, "charts", "SKILL.md"), []byte("---\nname: charts\ndescription: Draw charts.\n---\nbody\n"), 0o644)
	ex := ext.New(dir, "", "/bin/sh")
	ex.Skills.Set(ext.FindSkills(dir, ""))
	ex.Hooks.Set(config.Hooks{
		PreTool: []config.Hook{{Match: "run_shell_command", Command: "./guard.sh"}},
		Stop:    []config.Hook{{Command: "notify-send done"}},
	})
	off := false
	ex.MCP.Start(map[string]config.MCPServer{"later": {Command: "x", Enabled: &off}, "bad": {}}, "user")

	m := &model{o: Options{Ext: ex, MCPCount: 1}}
	if m.mcpCount() != 1 || m.skillCount() != 1 || m.hookCount() != 2 {
		t.Fatalf("counts: mcp %d skills %d hooks %d", m.mcpCount(), m.skillCount(), m.hookCount())
	}
	mcp := ansi.Strip(m.mcpView(100))
	for _, want := range []string{"exa", "built in", "later", "off", "bad", "failed", "needs a command or a url", "mcp_servers"} {
		if !strings.Contains(mcp, want) {
			t.Errorf("/mcp lacks %q:\n%s", want, mcp)
		}
	}
	skills := ansi.Strip(m.skillsView(100))
	if !strings.Contains(skills, "charts") || !strings.Contains(skills, "Draw charts.") || !strings.Contains(skills, "user") {
		t.Errorf("/skills:\n%s", skills)
	}
	hooks := ansi.Strip(m.hooksView(100))
	for _, want := range []string{"pre_tool", "run_shell_command", "./guard.sh", "stop", "notify-send done", "exit code 2 blocks"} {
		if !strings.Contains(hooks, want) {
			t.Errorf("/hooks lacks %q:\n%s", want, hooks)
		}
	}

	// Without extensions the views still draw and the counts fall back.
	empty := &model{o: Options{MCPCount: 1, SkillCount: 0}}
	if empty.mcpCount() != 1 || empty.skillCount() != 0 || empty.hookCount() != 0 {
		t.Fatal("fallback counts")
	}
	if !strings.Contains(ansi.Strip(empty.hooksView(80)), "No hooks yet.") || !strings.Contains(ansi.Strip(empty.skillsView(80)), "No skills yet.") {
		t.Fatal("empty views")
	}
}

func TestMemoryNoteNamesKyroHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	got := memoryNote(1)
	if !strings.Contains(got, tildify(filepath.Join(home, "memory"))) {
		t.Errorf("memoryNote = %q, want the notes folder under %s", got, home)
	}
	if !strings.HasPrefix(got, "1 memory note for") {
		t.Errorf("memoryNote = %q, want it to start with \"1 memory note for\"", got)
	}
}

func TestResumeListSaysOneTurn(t *testing.T) {
	dir := t.TempDir()
	l, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "Fix the failing test"})
	l.Close()
	m := &model{o: Options{SessionsDir: dir}}
	m.cmdResume()
	if m.pick == nil || len(m.pick.items) != 1 || !strings.HasSuffix(m.pick.items[0].Detail, " · 1 turn") {
		t.Fatalf("resume picker = %+v, want one session ending in \" · 1 turn\"", m.pick)
	}
}
