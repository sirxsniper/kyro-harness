package ext

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// makePlugin writes a plugin folder: plugin.json and the given files.
func makePlugin(t *testing.T, dir, manifest string, files map[string]string) string {
	t.Helper()
	if manifest != "" {
		writeFile(t, filepath.Join(dir, PluginManifest), manifest)
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		writeFile(t, filepath.Join(dir, name), text)
	}
	return dir
}

func TestReadPlugin(t *testing.T) {
	dir := makePlugin(t, filepath.Join(t.TempDir(), "changelog"), `{
  "name": "changelog",
  "version": "1.2.0",
  "description": "Changelog entries in the house style.",
  "hooks": {
    "post_tool": [{"match": "edit|write_file", "command": "\"$KYRO_PLUGIN_DIR/scripts/check.sh\""}],
    "stop": [{"command": ""}],
    "PreToolUse": [{"command": "x"}]
  },
  "mcp_servers": {
    "notes": {"command": "${KYRO_PLUGIN_DIR}/bin/notes", "args": ["--dir", "${KYRO_PLUGIN_DIR}/data", "."], "env": {"KEY": "${NOTES_KEY}"}},
    "docs": {"url": "https://docs.example.com/mcp", "headers": {"X-Root": "${KYRO_PLUGIN_DIR}"}},
    "empty": {}
  },
  "colour": "blue"
}`, map[string]string{
		"skills/changelog-entry/SKILL.md": "---\nname: changelog-entry\ndescription: Write a changelog entry. Use when asked for one.\n---\nNewest first.\n",
		"skills/loose.md":                 "not a skill folder",
		"commands/changelog.md":           "---\ndescription: Add a changelog entry\n---\nAdd an entry for $TARGET.\n",
		"commands/notes.txt":              "not a command",
		"themes/dusk.json":                `{"name": "dusk"}`,
		"scripts/check.sh":                "#!/bin/sh\n",
	})
	p, err := ReadPlugin(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "changelog" || p.Version != "1.2.0" || p.Description != "Changelog entries in the house style." || p.Source() != "plugin changelog" {
		t.Fatalf("manifest = %+v", p.Manifest)
	}
	if len(p.Skills) != 1 || p.Skills[0].Name != "changelog-entry" || p.Skills[0].Source != "plugin changelog" {
		t.Fatalf("skills = %+v", p.Skills)
	}
	if len(p.Commands) != 1 || p.Commands[0].Name != "changelog" || p.Commands[0].Source != "plugin changelog" || p.Commands[0].Description != "Add a changelog entry" {
		t.Fatalf("commands = %+v", p.Commands)
	}
	if len(p.Themes) != 1 || filepath.Base(p.Themes[0]) != "dusk.json" {
		t.Fatalf("themes = %v", p.Themes)
	}
	if p.Hooks.Count() != 2 || len(p.MCPServers) != 3 || !p.RunsPrograms() || !p.Active() {
		t.Fatalf("hooks %d, servers %d", p.Hooks.Count(), len(p.MCPServers))
	}
	warnings := strings.Join(p.Warnings, "\n")
	for _, want := range []string{`"colour" is not a field`, `"PreToolUse" is not a hook event`, "a stop hook has no command", `MCP server "empty" needs a command or a url`, "skills/loose.md is not used"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}

	// ${KYRO_PLUGIN_DIR} becomes the folder; ${NAME} stays for the user's environment.
	s := p.Servers()
	if s["notes"].Command != dir+"/bin/notes" || s["notes"].Args[1] != dir+"/data" || s["notes"].Args[2] != "." {
		t.Fatalf("notes = %+v", s["notes"])
	}
	if s["notes"].Env["KEY"] != "${NOTES_KEY}" || s["notes"].Env[PluginDirVar] != dir || s["docs"].Headers["X-Root"] != dir {
		t.Fatalf("env and headers: %+v %+v", s["notes"].Env, s["docs"].Headers)
	}
	if p.MCPServers["notes"].Command != "${KYRO_PLUGIN_DIR}/bin/notes" {
		t.Fatal("Servers must not change the manifest")
	}
	h := p.TaggedHooks()
	if h.PostTool[0].Plugin != "changelog" || h.PostTool[0].Dir != dir || p.Hooks.PostTool[0].Plugin != "" {
		t.Fatalf("tagged hooks = %+v", h)
	}

	// A plugin that adds nothing is still a plugin, with a warning.
	bare, err := ReadPlugin(makePlugin(t, filepath.Join(t.TempDir(), "bare"), `{"name": "bare"}`, nil))
	if err != nil || len(bare.Warnings) != 1 || !strings.Contains(bare.Warnings[0], "adds nothing") {
		t.Fatalf("bare = %+v %v", bare, err)
	}
}

func TestReadPluginErrors(t *testing.T) {
	for _, c := range []struct{ manifest, want string }{
		{"", "it has no plugin.json"},
		{"{\n  \"name\": \"x\",\n  \"version\": 1.0.0\n}", "plugin.json: line 3"},
		{`{"version": "1"}`, `plugin.json has no "name"`},
		{`{"name": "  "}`, `has no "name"`},
		{`{"name": "../escape"}`, `the name "../escape" may only have`},
		{`{"name": "a b"}`, "may only have"},
		{`{"name": "x", "hooks": "pre_tool"}`, `"hooks" should be an object, not text`},
		{`{"name": "x", "hooks": {"pre_tool": {"command": "a"}}}`, "should be a list, not an object"},
		{`["x"]`, "should hold one object, not a list"},
	} {
		dir := makePlugin(t, filepath.Join(t.TempDir(), "p"), c.manifest, nil)
		if _, err := ReadPlugin(dir); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("manifest %q: error %v, want %q", c.manifest, err, c.want)
		}
	}
}

func TestFindPlugins(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	makePlugin(t, filepath.Join(user, "alpha"), `{"name": "alpha", "version": "1"}`, map[string]string{"commands/a.md": "A"})
	makePlugin(t, filepath.Join(user, "shared"), `{"name": "shared", "version": "user"}`, map[string]string{"commands/s.md": "S"})
	makePlugin(t, filepath.Join(user, "broken"), `{"name": "broken",}`, nil)
	makePlugin(t, filepath.Join(user, "off"), `{"name": "Off"}`, map[string]string{"commands/o.md": "O"})
	makePlugin(t, filepath.Join(user, "twin"), `{"name": "alpha"}`, nil)
	makePlugin(t, filepath.Join(user, ".hidden"), `{"name": "hidden"}`, nil)
	writeFile(t, filepath.Join(user, "loose.json"), `{"name": "loose"}`)
	makePlugin(t, filepath.Join(project, "shared"), `{"name": "shared", "version": "project"}`, map[string]string{"commands/s.md": "S"})

	list := FindPlugins(user, project, []string{"off"})
	byKey := map[string]Plugin{}
	var keys []string
	for _, p := range list {
		keys = append(keys, p.Scope+":"+filepath.Base(p.Dir))
		byKey[p.Scope+":"+filepath.Base(p.Dir)] = p
	}
	if strings.Join(keys, ",") != "user:alpha,user:broken,user:off,user:shared,user:twin,project:shared" {
		t.Fatalf("plugins = %v", keys)
	}
	if p := byKey["user:broken"]; p.Problem == "" || !strings.Contains(p.Problem, "plugin.json: line 1") || p.Active() || p.Name != "broken" {
		t.Fatalf("a broken plugin is listed with its problem and not used: %+v", p)
	}
	if p := byKey["user:off"]; !p.Disabled || p.Active() {
		t.Fatalf("plugins_disabled matches names in any case: %+v", p)
	}
	if p := byKey["user:twin"]; !strings.Contains(p.Problem, "same name") {
		t.Fatalf("two plugins of one name in one place: %+v", p)
	}
	if !byKey["user:shared"].Replaced || byKey["user:shared"].Active() || !byKey["project:shared"].Active() || byKey["project:shared"].Version != "project" {
		t.Fatal("the project's plugin replaces the user's plugin of the same name")
	}
	if !byKey["user:alpha"].Active() {
		t.Fatal("alpha is in use")
	}

	// Untrusted folder: no project directory.
	if n := len(FindPlugins(user, "", nil)); n != 5 {
		t.Fatalf("user only: %d", n)
	}
	// A project in the home folder: its .kyro/plugins are the user's own.
	if n := len(FindPlugins(user, user+string(filepath.Separator), nil)); n != 5 {
		t.Fatalf("the same folder twice: %d", n)
	}
	if len(FindPlugins(filepath.Join(user, "missing"), "", nil)) != 0 {
		t.Fatal("a missing folder has no plugins")
	}
}

func TestPluginsLoad(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	makePlugin(t, filepath.Join(user, "tools"), `{"name": "tools", "hooks": {"stop": [{"command": "echo tools"}]}}`, map[string]string{
		"skills/lint/SKILL.md": "---\nname: lint\ndescription: Lint.\n---\nRun the linter.\n",
		"commands/lint.md":     "Lint $TARGET.",
		"themes/night.json":    "{}",
	})
	makePlugin(t, filepath.Join(user, "quiet"), `{"name": "quiet", "hooks": {"stop": [{"command": "echo quiet"}]}}`, map[string]string{"themes/day.json": "{}"})
	makePlugin(t, filepath.Join(user, "bad"), `not json`, nil)
	makePlugin(t, filepath.Join(project, "team"), `{"name": "team", "hooks": {"session_start": [{"command": "echo team"}]}}`, map[string]string{"commands/ship.md": "Ship it."})

	var ps Plugins
	ps.Load(user, "", []string{"quiet"})
	if len(ps.List()) != 3 || len(ps.Active()) != 1 || ps.Active()[0].Name != "tools" {
		t.Fatalf("list %d, active %+v", len(ps.List()), ps.Active())
	}
	notes := ps.TakeNotices()
	if len(notes) != 1 || !strings.Contains(notes[0], "bad") || !strings.Contains(notes[0], "is not loaded") {
		t.Fatalf("notices = %q", notes)
	}
	if src := ps.SkillSources(); len(src) != 1 || src[0].Source != "plugin tools" || src[0].Dir != filepath.Join(user, "tools", "skills") {
		t.Fatalf("skill sources = %+v", src)
	}
	if dirs := ps.CommandDirs(); len(dirs) != 1 || dirs[0].Source != "plugin tools" {
		t.Fatalf("command dirs = %+v", dirs)
	}
	if h := ps.Hooks(); h.Count() != 1 || h.Stop[0].Command != "echo tools" || h.Stop[0].Plugin != "tools" {
		t.Fatalf("hooks of a disabled plugin must stay out: %+v", h)
	}
	if th := ps.ThemeFiles(); len(th) != 1 || filepath.Base(th[0]) != "night.json" {
		t.Fatalf("theme files = %v", th)
	}

	// Trusting the folder loads again: the project's plugins join, and a
	// problem already reported is not reported twice.
	ps.Load(user, project, nil)
	if len(ps.Active()) != 3 || ps.Hooks().Count() != 3 || len(ps.TakeNotices()) != 0 {
		t.Fatalf("after trust: active %d hooks %d", len(ps.Active()), ps.Hooks().Count())
	}
	var nilSet *Plugins
	if nilSet.List() != nil || nilSet.Hooks().Count() != 0 || nilSet.ThemeFiles() != nil || nilSet.TakeNotices() != nil {
		t.Fatal("a nil set is empty")
	}
	nilSet.Load(user, "", nil)
}

func TestPluginSkillPrecedence(t *testing.T) {
	user, project, plug, plug2 := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	skill := func(dir, name, desc string) {
		writeFile(t, filepath.Join(dir, name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\nbody\n")
	}
	skill(plug, "only-plugin", "From the plugin.")
	skill(plug, "mine", "The plugin's version.")
	skill(user, "mine", "The user's version.")
	skill(plug, "ours", "The plugin's version.")
	skill(project, "ours", "The project's version.")
	skill(plug, "create-skill", "The plugin's own way.")
	skill(plug, "both", "First plugin.")
	skill(plug2, "both", "Second plugin.")

	var s Skills
	s.Load(user, project, SkillSource{Dir: plug, Source: "plugin a"}, SkillSource{Dir: plug2, Source: "plugin b"})
	by := map[string]Skill{}
	for _, sk := range s.List() {
		by[sk.Name] = sk
	}
	checks := map[string]string{"only-plugin": "plugin a", "mine": "user", "ours": "project", "create-skill": "plugin a", "both": "plugin b", "create-plugin": "built-in"}
	for name, src := range checks {
		if by[name].Source != src {
			t.Errorf("%s comes from %q, want %q", name, by[name].Source, src)
		}
	}
	// The skill tool reads a plugin's skill from its folder.
	r := SkillTool{Skills: &s}.Run(context.Background(), nil, map[string]any{"name": "only-plugin"})
	if r.IsError || !strings.Contains(r.Content, filepath.ToSlash(filepath.Join(plug, "only-plugin"))) {
		t.Fatalf("plugin skill: %+v", r)
	}
	// A skill added to a plugin's folder during the session is found too.
	skill(plug, "later", "Made during the session.")
	if sk, ok := s.Find("later"); !ok || sk.Source != "plugin a" {
		t.Fatalf("later = %+v %v", sk, ok)
	}
	if s.OwnCount() != 6 { // only-plugin, mine, ours, create-skill, both, later
		t.Fatalf("plugin skills count as the user's own: %d", s.OwnCount())
	}
}

func TestPluginServers(t *testing.T) {
	user := t.TempDir()
	makePlugin(t, filepath.Join(user, "kit"), `{"name": "kit", "mcp_servers": {
  "kit": {"command": "`+filepath.ToSlash(serverBin)+`", "env": {"MCP_TEST_VALUE": "${KYRO_PLUGIN_DIR}"}},
  "mine": {"command": "/bin/false"}
}}`, nil)
	makePlugin(t, filepath.Join(user, "off"), `{"name": "off", "mcp_servers": {"off": {"command": "`+filepath.ToSlash(serverBin)+`"}}}`, nil)
	var ps Plugins
	ps.Load(user, "", []string{"off"})

	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	m.Start(map[string]config.MCPServer{"mine": {Command: serverBin}}, "user")
	ps.StartServers(m)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	byName := toolMap(m.Wait(ctx))
	if byName["kit__echo"] == nil || byName["mine__echo"] == nil || byName["off__echo"] != nil {
		t.Fatalf("tools = %v", keysOf(byName))
	}
	if r := byName["kit__env"].Run(ctx, nil, nil); r.Content != filepath.Join(user, "kit") {
		t.Fatalf("the server gets its folder through ${KYRO_PLUGIN_DIR}: %+v", r)
	}
	st := map[string]ServerStatus{}
	for _, s := range m.Status() {
		st[s.Name] = s
	}
	if st["kit"].Source != "plugin kit" || st["mine"].Source != "user" || st["mine"].State != StateConnected {
		t.Fatalf("status = %+v", st)
	}
	notes := m.TakeNotices()
	if len(notes) != 1 || !strings.Contains(notes[0], `"mine" from plugin kit`) || !strings.Contains(notes[0], "your settings, which is used") {
		t.Fatalf("the user's server wins, with a notice: %q", notes)
	}
}

func TestPluginHookGetsItsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hooks use sh")
	}
	root, plug := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(plug, "scripts", "where.sh"), "#!/bin/sh\necho \"plugin at $KYRO_PLUGIN_DIR\"\n")
	os.Chmod(filepath.Join(plug, "scripts", "where.sh"), 0o755)
	p := Plugin{Manifest: Manifest{Name: "where", Hooks: config.Hooks{
		PostTool: []config.Hook{{Command: `"$KYRO_PLUGIN_DIR/scripts/where.sh"`}},
		Stop:     []config.Hook{{Command: "exit 3"}},
	}}, Dir: plug}
	h := NewHooks(root, "/bin/sh")
	h.Set(config.Hooks{PostTool: []config.Hook{{Command: `echo "user hook sees [$KYRO_PLUGIN_DIR]"`}}}.Append(p.TaggedHooks()))
	out := h.PostTool(context.Background(), "edit", nil, "ok")
	if out.Output != "user hook sees []\nplugin at "+plug {
		t.Fatalf("output = %q", out.Output)
	}
	if n := h.Stop(context.Background()).Notices; len(n) != 1 || !strings.Contains(n[0], "of plugin where failed (exit code 3)") {
		t.Fatalf("a failing plugin hook names the plugin: %q", n)
	}
}

// Every kind of hook a plugin declares reaches the hooks that run, user_prompt
// hooks too.
func TestPluginHooksKeepEveryKind(t *testing.T) {
	user := t.TempDir()
	makePlugin(t, filepath.Join(user, "p"), `{"name":"p","hooks":{
		"pre_tool":[{"command":"a"}],"post_tool":[{"command":"b"}],"session_start":[{"command":"c"}],
		"user_prompt":[{"command":"echo context"}],"stop":[{"command":"e"}]}}`, nil)
	var ps Plugins
	ps.Load(user, "", nil)
	if len(ps.Active()) != 1 {
		t.Fatalf("plugin not active: %+v", ps.List())
	}
	got := ps.Hooks()
	if got.Count() != 5 || len(got.UserPrompt) != 1 {
		t.Fatalf("hooks of the plugin: %+v", got)
	}
	if h := got.UserPrompt[0]; h.Command != "echo context" || h.Plugin != "p" || h.Dir == "" {
		t.Fatalf("the user_prompt hook is not marked with its plugin: %+v", h)
	}
}

func TestBuiltInCreatePlugin(t *testing.T) {
	var s Skills
	s.Load(t.TempDir(), t.TempDir())
	sk, ok := s.Find("create-plugin")
	if !ok || sk.Source != "built-in" || !strings.Contains(sk.Description, "Use when") || len(sk.Description) > maxSkillDesc {
		t.Fatalf("built-in skill: %+v %v", sk, ok)
	}
	if !strings.Contains(SkillsPrompt(s.List()), "- create-plugin: ") {
		t.Fatal("the skills block lists create-plugin")
	}
	r := SkillTool{Skills: &s}.Run(context.Background(), nil, map[string]any{"name": "create-plugin"})
	for _, want := range []string{"plugin.json", "mcp_servers", "$KYRO_PLUGIN_DIR", "create-skill", "exit code 2", "kyro plugin add ./<name>", "/plugins", "Examples to adapt, not to copy", "secrets"} {
		if r.IsError || !strings.Contains(r.Content, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(r.Content, "name: create-plugin") {
		t.Fatal("the front matter is not part of the instructions")
	}
}
