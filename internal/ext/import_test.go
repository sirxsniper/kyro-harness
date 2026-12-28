package ext

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestClaudeMatcherConversion(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"", "", true},
		{"*", "", true},
		{".*", "", true},
		{"Bash", "run_shell_command", true},
		{"Write|Edit", "write_file|edit", true},
		{"Edit|MultiEdit|Write", "edit|write_file", true},
		{"Read", "read_file", true},
		{"Task", "agent", true},
		{"mcp__github__create_issue", "github__create_issue", true},
		{"mcp__s__.*", "s__*", true},
		{"mcp__plugin_p_s__t", "s__t", true},
		{"Notebook.*", "edit", true},
		{"(Bash|Read)", "", false},
		{"Bash(git:*)", "", false},
		{"^Write$", "", false},
		{"Skill", "", false}, // Claude's tool with no Kyro one
		{"Bash|", "", false},
	}
	for _, c := range cases {
		got, ok := ClaudeMatcher(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ClaudeMatcher(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// A Claude-format hook gets Claude Code's stdin fields and environment, and
// its ${CLAUDE_PLUGIN_ROOT} is the plugin's folder.
func TestClaudeHookStdin(t *testing.T) {
	plugin := t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o755)
	}
	write(filepath.Join(plugin, "hooks", "seen.sh"), "#!/bin/sh\ncat > \"$CLAUDE_PROJECT_DIR/stdin.json\"\necho \"root=$CLAUDE_PLUGIN_ROOT\" > \"$CLAUDE_PROJECT_DIR/env.txt\"\n")
	h, root := newHooks(t, config.Hooks{PreTool: []config.Hook{{Match: "run_shell_command", Command: `sh "${CLAUDE_PLUGIN_ROOT}/hooks/seen.sh"`, Plugin: "guard", Dir: plugin, Format: "claude"}}})
	out := h.PreTool(context.Background(), "run_shell_command", map[string]any{"command": "git push"})
	if out.Block || len(out.Notices) > 0 {
		t.Fatalf("outcome: %+v", out)
	}
	b, err := os.ReadFile(filepath.Join(root, "stdin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in map[string]any
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	ti, _ := in["tool_input"].(map[string]any)
	if in["hook_event_name"] != "PreToolUse" || in["tool_name"] != "Bash" || ti["command"] != "git push" || in["cwd"] != root || in["session_id"] == "" || in["tool"] != "run_shell_command" {
		t.Fatalf("stdin = %s", b)
	}
	if env, _ := os.ReadFile(filepath.Join(root, "env.txt")); !strings.Contains(string(env), "root="+plugin) {
		t.Fatalf("env = %q", env)
	}
	// Kyro's own hook gets Kyro's fields only.
	h2, root2 := newHooks(t, config.Hooks{PreTool: []config.Hook{{Command: `cat > stdin.json`}}})
	h2.PreTool(context.Background(), "edit", map[string]any{"file_path": "a.go"})
	b2, _ := os.ReadFile(filepath.Join(root2, "stdin.json"))
	if strings.Contains(string(b2), "hook_event_name") {
		t.Fatalf("a native hook got Claude's fields: %s", b2)
	}
}

// A Claude-format hook's JSON answer blocks a call as exit code 2 does,
// and its additionalContext is the note; Kyro's own hooks' stdout is text.
func TestClaudeHookJSONBlocks(t *testing.T) {
	claude := func(cmd string) config.Hook { return config.Hook{Command: cmd, Plugin: "rules", Format: "claude"} }
	h, _ := newHooks(t, config.Hooks{PreTool: []config.Hook{claude(`echo '{"decision":"block","reason":"no force pushes"}'`)}})
	if out := h.PreTool(context.Background(), "run_shell_command", nil); !out.Block || out.Reason != "no force pushes" {
		t.Fatalf("decision block: %+v", out)
	}
	h, _ = newHooks(t, config.Hooks{PreTool: []config.Hook{claude(`echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"protected file"}}'`)}})
	if out := h.PreTool(context.Background(), "edit", nil); !out.Block || out.Reason != "protected file" {
		t.Fatalf("permissionDecision deny: %+v", out)
	}
	h, _ = newHooks(t, config.Hooks{PreTool: []config.Hook{claude(`echo '{"hookSpecificOutput":{"permissionDecision":"allow"}}'`)}})
	if out := h.PreTool(context.Background(), "edit", nil); out.Block {
		t.Fatalf("allow is no block: %+v", out)
	}
	h, _ = newHooks(t, config.Hooks{PostTool: []config.Hook{claude(`echo '{"hookSpecificOutput":{"additionalContext":"run the linter next"},"systemMessage":"rules checked"}'`)}})
	out := h.PostTool(context.Background(), "edit", nil, "ok")
	if out.Output != "run the linter next" || len(out.Notices) != 1 || !strings.Contains(out.Notices[0], "rules checked") {
		t.Fatalf("additionalContext: %+v", out)
	}
	h, _ = newHooks(t, config.Hooks{PostTool: []config.Hook{claude(`echo plain words`)}})
	if out := h.PostTool(context.Background(), "edit", nil, "ok"); out.Output != "plain words" {
		t.Fatalf("plain text: %+v", out)
	}
	h, _ = newHooks(t, config.Hooks{PreTool: []config.Hook{{Command: `echo '{"decision":"block","reason":"x"}'`}}})
	if out := h.PreTool(context.Background(), "edit", nil); out.Block {
		t.Fatalf("a native hook's JSON is only text: %+v", out)
	}
}

// What imported plugins' session_start hooks print is Imported, named by
// the plugin, never Output (the system prompt's); they run again with
// Claude Code's word for why.
func TestImportedSessionStartSplit(t *testing.T) {
	h, root := newHooks(t, config.Hooks{SessionStart: []config.Hook{
		{Command: "echo native words"},
		{Command: `cat > start.json; echo hookify ready`, Plugin: "hookify", Format: "claude"},
		{Command: "echo kit words", Plugin: "kit", Format: "kyro"},
	}})
	out := h.SessionStart(context.Background())
	if out.Output != "native words" {
		t.Fatalf("output = %q", out.Output)
	}
	want := "[Kyro] The plugin hookify's session start says: hookify ready\n[Kyro] The plugin kit's session start says: kit words"
	if out.Imported != want {
		t.Fatalf("imported = %q", out.Imported)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "start.json")); !strings.Contains(string(b), `"source":"startup"`) || !strings.Contains(string(b), `"hook_event_name":"SessionStart"`) {
		t.Fatalf("stdin = %s", b)
	}
	again := h.SessionStartAgain(context.Background(), "clear")
	if again.Output != "" || !strings.Contains(again.Imported, "hookify ready") {
		t.Fatalf("again = %+v", again)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "start.json")); !strings.Contains(string(b), `"source":"clear"`) {
		t.Fatalf("stdin again = %s", b)
	}
}

// importPlugin writes a plugin with an import's record.
func importPlugin(t *testing.T, dir, name, format string, files map[string]string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	manifest := `{"name":"` + name + `","hooks":{"session_start":[{"command":"echo ` + name + ` hook"}]},"mcp_servers":{"` + name + `-srv":{"command":"srv","enabled":false}}}`
	makePlugin(t, p, manifest, files)
	if format != "" {
		writeFile(t, filepath.Join(p, ".kyro-source.json"), `{"kind":"git","source":"https://github.com/acme/`+name+`.git","format":"`+format+`","harness":"claude","commit":"abc"}`)
	}
	return p
}

func TestProgramsOffUntilYes(t *testing.T) {
	user := t.TempDir()
	importPlugin(t, user, "hookify", "claude-plugin", map[string]string{"skills/rules/SKILL.md": "---\nname: rules\ndescription: Rules.\n---\nx\n"})
	importPlugin(t, user, "old", "", nil) // added the old way: its programs run
	var ps Plugins
	ps.LoadWith(LoadOptions{UserDir: user})
	byName := map[string]Plugin{}
	for _, p := range ps.List() {
		byName[p.Name] = p
	}
	if !byName["hookify"].ProgramsOff || byName["old"].ProgramsOff || !byName["hookify"].Imported() {
		t.Fatalf("programs off: %+v", byName)
	}
	if h := ps.Hooks(); len(h.SessionStart) != 1 || h.SessionStart[0].Plugin != "old" || h.SessionStart[0].Format != "" {
		t.Fatalf("only the old plugin's hooks: %+v", h)
	}
	// The skills come either way.
	if src := ps.SkillSources(); len(src) != 2 {
		t.Fatalf("sources: %+v", src)
	}
	ps.LoadWith(LoadOptions{UserDir: user, ProgramsOn: func(n string) bool { return n == "hookify" }})
	h := ps.Hooks()
	if len(h.SessionStart) != 2 {
		t.Fatalf("both now: %+v", h)
	}
	for _, hk := range h.SessionStart {
		if hk.Plugin == "hookify" && hk.Format != "claude" {
			t.Fatalf("a Claude plugin's hook runs as Claude's: %+v", hk)
		}
	}
}

func TestSkillSourcesCarryImport(t *testing.T) {
	user := t.TempDir()
	importPlugin(t, user, "pdf", "skill", map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs.\n---\nx\n"})
	var ps Plugins
	ps.LoadWith(LoadOptions{UserDir: user})
	src := ps.SkillSources()
	if len(src) != 1 || src[0].Bundle != "pdf" || src[0].Origin != "claude" || src[0].From != "https://github.com/acme/pdf.git" {
		t.Fatalf("sources: %+v", src)
	}
	list := FindSkills("", "", src...)
	for _, sk := range list {
		if sk.Name == "pdf" && (sk.Bundle != "pdf" || sk.From == "" || sk.Origin != "claude") {
			t.Fatalf("skill = %+v", sk)
		}
	}
}

// From Kyro Code's folder Kyro Desktop loads only the imports, and its own
// plugin of the same name wins.
func TestSharedPluginsOnlyImported(t *testing.T) {
	shared, own := t.TempDir(), t.TempDir()
	importPlugin(t, shared, "pdf", "skill", nil)
	importPlugin(t, shared, "codes-own", "", nil)
	importPlugin(t, shared, "xlsx", "skill-collection", nil)
	importPlugin(t, own, "xlsx", "", nil)
	var ps Plugins
	ps.LoadWith(LoadOptions{UserDir: own, Shared: shared})
	got := map[string]Plugin{}
	for _, p := range ps.List() {
		got[p.Scope+"/"+p.Name] = p
	}
	if _, ok := got["shared/codes-own"]; ok {
		t.Fatalf("Kyro Code's own plugin is not shared: %v", got)
	}
	if p, ok := got["shared/pdf"]; !ok || !p.Active() {
		t.Fatalf("the shared import loads: %v", got)
	}
	if p := got["shared/xlsx"]; !p.Replaced || p.ReplacedBy != "Kyro Desktop's own" || !got["user/xlsx"].Active() {
		t.Fatalf("Kyro Desktop's own wins: %+v %+v", p, got["user/xlsx"])
	}
}

func TestPluginAgentDirs(t *testing.T) {
	user := t.TempDir()
	makePlugin(t, filepath.Join(user, "with"), `{"name":"with"}`, map[string]string{"agents/helper.md": "---\nname: helper\ndescription: Helps.\n---\nHelp.\n", "skills/a/SKILL.md": "---\nname: a\ndescription: A.\n---\nx\n"})
	makePlugin(t, filepath.Join(user, "without"), `{"name":"without"}`, map[string]string{"skills/b/SKILL.md": "---\nname: b\ndescription: B.\n---\nx\n"})
	makePlugin(t, filepath.Join(user, "off"), `{"name":"off"}`, map[string]string{"agents/x.md": "x"})
	var ps Plugins
	ps.LoadWith(LoadOptions{UserDir: user, Disabled: []string{"off"}})
	dirs := ps.AgentDirs()
	if len(dirs) != 1 || dirs[0] != filepath.Join(user, "with", "agents") {
		t.Fatalf("agent dirs: %v", dirs)
	}
}
