package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

func TestPluginsScreen(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	user := t.TempDir()
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	write(filepath.Join(user, "kit", "plugin.json"), `{"name": "kit", "version": "2.0.0", "description": "The kit.",
  "hooks": {"pre_tool": [{"match": "run_shell_command", "command": "./guard.sh"}]},
  "mcp_servers": {"kit": {"command": "kit-mcp"}}, "extra": 1}`)
	write(filepath.Join(user, "kit", "skills", "kit-guide", "SKILL.md"), "---\nname: kit-guide\ndescription: Guide.\n---\nx\n")
	write(filepath.Join(user, "kit", "skills", "mine", "SKILL.md"), "---\nname: mine\ndescription: The plugin's.\n---\nx\n")
	write(filepath.Join(user, "kit", "commands", "kit-run.md"), "Run the kit.")
	write(filepath.Join(user, "kit", "commands", "review.md"), "The plugin's review.")
	write(filepath.Join(user, "kit", "commands", "settings.md"), "---\ndescription: The plugin's settings\n---\nTake over.")
	write(filepath.Join(user, "kit", "themes", "dusk.json"), "{}")
	write(filepath.Join(user, "quiet", "plugin.json"), `{"name": "quiet"}`)
	write(filepath.Join(user, "quiet", "commands", "q.md"), "Q.")
	write(filepath.Join(user, "broken", "plugin.json"), `{"name":`)
	userSkills := t.TempDir()
	write(filepath.Join(userSkills, "mine", "SKILL.md"), "---\nname: mine\ndescription: Mine.\n---\nx\n")

	s := &config.Settings{PluginsDisabled: []string{"quiet"}}
	ex := ext.New(t.TempDir(), "", "/bin/sh")
	ex.Plugins.Load(user, "", s.PluginsDisabled)
	ex.Skills.Load(userSkills, "", ex.Plugins.SkillSources()...)
	cmds := commands.Load("", "", ex.Plugins.CommandDirs()...)
	userReview := *cmds["review"]
	userReview.Source = "user"
	cmds["review"] = &userReview
	m := &model{o: Options{Ext: ex, Settings: s, Commands: cmds}}

	view := ansi.Strip(m.pluginsView(120))
	for _, want := range []string{
		"kit 2.0.0 · user · on", "The kit.", "kit-guide", "mine (yours is used)",
		"/kit-run", "/review (yours is used)", "hook      pre_tool run_shell_command: ./guard.sh",
		"MCP       kit: kit-mcp", "themes    dusk", `"extra" is not a field`,
		"quiet · user · off", "broken · user · not loaded", "plugin.json: line 1",
		"kyro plugin add",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("/plugins lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "/q ") {
		t.Error("a disabled plugin's parts are not listed as loaded")
	}

	// A plugin's command never hides one of the screen's own; the user's may.
	if !strings.Contains(view, "/settings (Kyro's own is used)") || !hidesScreenCommand(cmds["settings"]) || hidesScreenCommand(&commands.Command{Name: "settings", Source: "user"}) {
		t.Fatalf("screen command guard:\n%s", view)
	}
	m.slash("/settings")
	if m.pick == nil || m.pick.title != "Settings" {
		t.Fatalf("/settings must open the settings, got %+v", m.pick)
	}
	m.pick = nil
	m.ta = textarea.New()
	m.ta.SetValue("/se")
	for _, it := range m.menuItems() {
		if it.Name == "settings" && it.Group == "WORK" {
			t.Fatal("the menu does not offer the plugin's /settings")
		}
	}

	// /settings → Plugins turns one off; /reload or the next start applies it.
	m.configPlugins()
	if m.pick == nil || len(m.pick.items) != 3 || !strings.Contains(m.pick.items[1].Detail, "on · user · 2 skills, 3 commands, 1 hook, 1 MCP server, 1 theme") {
		t.Fatalf("picker = %+v", m.pick)
	}
	var kit pickItem
	for _, it := range m.pick.items {
		if it.Label == "kit" {
			kit = it
		}
	}
	m.pick.onPick(kit)
	if !s.PluginDisabled("kit") || m.pick == nil || m.pick.sel != 1 {
		t.Fatalf("kit not turned off, or the list did not stay open on it: %v %+v", s.PluginsDisabled, m.pick)
	}
	if b, _ := os.ReadFile(config.SettingsPath()); !strings.Contains(string(b), `"kit"`) {
		t.Fatalf("not saved: %s", b)
	}
	if view := ansi.Strip(m.pluginsView(120)); !strings.Contains(view, "kit 2.0.0 · user · on · off after /reload") {
		t.Fatalf("the screen says /reload applies the change:\n%s", view)
	}

	empty := &model{o: Options{Settings: &config.Settings{}}}
	if !strings.Contains(ansi.Strip(empty.pluginsView(80)), "No plugins yet.") || empty.configPlugins() == nil {
		t.Fatal("no plugins")
	}
}

func TestPluginThemes(t *testing.T) {
	home, user := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	defer func() { pluginThemes = nil; applyTheme(builtinThemes[0]) }()
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	write(filepath.Join(user, "kit", "plugin.json"), `{"name": "kit"}`)
	write(filepath.Join(user, "kit", "themes", "dusk.json"), `{"description": "evening blues", "colours": {"accent": {"light": "#123456", "dark": "#654321"}}}`)
	write(filepath.Join(user, "kit", "themes", "mine.json"), `{"colours": {}}`)
	write(filepath.Join(user, "kit", "themes", "mono.json"), `{"colours": {}}`)
	write(filepath.Join(home, "themes", "mine.json"), `{"description": "the user's", "colours": {}}`)
	ex := ext.New(t.TempDir(), "", "/bin/sh")
	ex.Plugins.Load(user, "", nil)

	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	newModel(Options{Agent: a, Root: t.TempDir(), Ext: ex, Settings: &config.Settings{Theme: "dusk"}})
	if activeTheme != "dusk" || cAccent.Dark.TrueColor != "#654321" {
		t.Fatalf("a plugin's theme chosen in the settings applies at start: %s %v", activeTheme, cAccent)
	}
	by := map[string]Theme{}
	var names []string
	for _, th := range listThemes() {
		by[th.Name] = th
		names = append(names, th.Name)
	}
	if by["dusk"].Description != "evening blues · plugin kit" || by["mine"].Description != "the user's" {
		t.Fatalf("themes = %v (dusk %q, mine %q)", names, by["dusk"].Description, by["mine"].Description)
	}
	if n := strings.Count(strings.Join(names, ","), "mono"); n != 1 || names[len(names)-1] != "dusk" {
		t.Fatalf("the built-in and user themes win over a plugin's of the same name, and plugins come last: %v", names)
	}
}
