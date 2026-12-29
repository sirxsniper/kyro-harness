package skillimport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		kind  string
		skill []string
		code  string
	}{
		{"marketplace", map[string]string{
			".claude-plugin/marketplace.json":         `{"name":"mkt","plugins":[{"name":"docs","source":"./","strict":false,"skills":["./skills/pdf"]},{"name":"tool","source":"./plugins/tool"}]}`,
			"skills/pdf/SKILL.md":                     skillMD("pdf", "PDFs.", "x"),
			"plugins/tool/.claude-plugin/plugin.json": `{"name":"tool"}`,
		}, "claude-marketplace", []string{"pdf"}, ""},
		{"claude plugin", map[string]string{
			".claude-plugin/plugin.json":    `{"name":"hookify","version":"1.0.0"}`,
			"skills/writing-rules/SKILL.md": skillMD("writing-rules", "Rules.", "x"),
			"commands/configure.md":         "---\ndescription: Configure\n---\nDo $ARGUMENTS\n",
		}, "claude-plugin", []string{"writing-rules"}, ""},
		{"claude plugin without a manifest", map[string]string{
			"skills/a/SKILL.md": skillMD("a", "A.", "x"),
			"agents/helper.md":  "---\nname: helper\ndescription: Helps\n---\nHelp.\n",
		}, "claude-plugin", []string{"a"}, ""},
		{"kyro plugin", map[string]string{
			"plugin.json":       `{"name":"changelog","mcp_servers":{}}`,
			"skills/a/SKILL.md": skillMD("a", "A.", "x"),
		}, "kyro-plugin", []string{"a"}, ""},
		{"pi package", map[string]string{
			"package.json":                        `{"name":"@acme/anti-slop","keywords":["pi-package"],"pi":{"skills":[".pi/skills/anti-slop"],"extensions":["./ext.ts"]}}`,
			".pi/skills/anti-slop/SKILL.md":       skillMD("anti-slop", "Less slop.", "x"),
			".pi/skills/anti-slop/SKILL.agent.md": "variant",
		}, "pi-package", []string{"anti-slop"}, ""},
		{"pi extension only", map[string]string{
			"package.json": `{"name":"pi-ext","pi":{"extensions":["./index.ts"]}}`,
			"index.ts":     "export default function (pi: ExtensionAPI) {}",
		}, "", nil, "E20"},
		{"dsh bundle", map[string]string{
			"package.json":           `{"name":"@acme/dsh-x","dsh":{"bundle":{"patch":"./cordis.patch.yml"}}}`,
			"skills/review/SKILL.md": "---\nname: review\ndescription: Review.\nwhenToUse: when asked\n---\nx\n",
			"lib/index.js":           "export {}",
		}, "dsh-bundle", []string{"review"}, ""},
		{"dsh bundle with no skills", map[string]string{
			"package.json": `{"name":"dsh-y","keywords":["dsh-plugin"]}`,
			"lib/index.js": "export {}",
		}, "", nil, "E19"},
		{"one skill", map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x"), "scripts/a.py": "x"}, "skill", []string{"pdf"}, ""},
		{"collection", map[string]string{
			"skills/a/SKILL.md":         skillMD("a", "A.", "x"),
			".claude/skills/b/SKILL.md": skillMD("b", "B.", "x"),
			"deep/er/still/c/SKILL.md":  skillMD("c", "C.", "x"),
			"skills/a/inner/d/SKILL.md": skillMD("d", "Inside a.", "x"),
			".hidden/e/SKILL.md":        skillMD("e", "Hidden.", "x"),
			"node_modules/f/SKILL.md":   skillMD("f", "Module.", "x"),
		}, "skill-collection", []string{"a", "b", "c"}, ""},
		{"flat skills", map[string]string{
			"skills/brave.md":  "---\nname: brave\ndescription: Search.\n---\nx\n",
			"skills/notes.md":  "just notes\n",
			"skills/README.md": "---\nname: readme\ndescription: no\n---\n",
		}, "flat-skills", []string{"brave"}, ""},
		{"nothing", map[string]string{"README.md": "hello\n"}, "", nil, "E10"},
	}
	for _, c := range cases {
		root := t.TempDir()
		writeAll(t, root, c.files)
		lay, err := Detect(root, nil)
		if c.code != "" {
			if Code(err) != c.code {
				t.Errorf("%s: %v, want %s", c.name, err, c.code)
			}
			continue
		}
		if err != nil || lay.Kind != c.kind {
			t.Errorf("%s: %s %v", c.name, lay.Kind, err)
			continue
		}
		var names []string
		for _, s := range lay.Skills {
			names = append(names, s.Name)
		}
		if strings.Join(names, ",") != strings.Join(c.skill, ",") {
			t.Errorf("%s: skills %v, want %v", c.name, names, c.skill)
		}
	}
}

// installClaudePlugin installs a Claude Code plugin with everything Kyro
// converts or leaves out, and answers "Install, programs off".
func TestConvertClaudePlugin(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{
		".claude-plugin/plugin.json":      `{"name":"hookify","version":"0.2.0","description":"Make hooks from rules","author":{"name":"A"}}`,
		"skills/writing-rules/SKILL.md":   skillMD("writing-rules", "How to write rules.", "Use the Read tool, then ${CLAUDE_PLUGIN_ROOT}/core/x.py"),
		"commands/hookify.md":             "---\ndescription: Make a rule\nargument-hint: <what to block>\nallowed-tools: [Read, Write]\nmodel: sonnet\n---\nBlock $1 with ${CLAUDE_PLUGIN_ROOT}/core/rule.py\n",
		"commands/db/migrate.md":          "---\ndescription: Migrate\n---\nMigrate $ARGUMENTS[0]\n",
		"commands/plan.md":                "---\ndescription: Our plan\n---\nPlan it.\n",
		"agents/conversation-analyzer.md": "---\nname: hookify:conversation-analyzer\ndescription: Finds what to block\nmodel: inherit\ncolor: yellow\ntools: [\"Read\", \"Grep\", \"Task\"]\nmaxTurns: 30\n---\nYou analyse conversations.\n",
		".mcp.json":                       `{"mcpServers":{"rules":{"command":"python3","args":["${CLAUDE_PLUGIN_ROOT}/server.py"],"env":{"RULES_API_KEY":"sk-live-abcdefghijklmnopqrstuvwxyz123456","MODE":"strict"}},"remote":{"type":"http","url":"https://rules.example.com/mcp"},"sock":{"type":"ws","url":"wss://x"}}}`,
		"hooks/hooks.json":                `{"hooks":{"PreToolUse":[{"matcher":"Write|Edit","hooks":[{"type":"command","command":"python3 \"${CLAUDE_PLUGIN_ROOT}/hooks/pre.py\"","timeout":10}]},{"matcher":"(Bash|Read)","hooks":[{"type":"command","command":"x"}]}],"Stop":[{"hooks":[{"type":"prompt","prompt":"check"}]}],"SessionStart":[{"hooks":[{"type":"command","command":"echo ready"}]}],"PreSkillShellCommand":[{"hooks":[{"type":"command","command":"y"}]}]}}`,
		"hooks/pre.py":                    "print('pre')\n",
		"core/rule.py":                    "print('rule')\n",
		".lsp.json":                       `{"x":{"command":"clangd"}}`,
		"bin/hookify":                     "#!/bin/sh\n",
	})
	a := &asker{choose: []int{0}}
	res, err := env.add(Request{Source: "git:" + repo}, a)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if a.asked != 1 || strings.Join(a.options[0], "|") != "Install, programs off|Install with them on|No" {
		t.Fatalf("one question with the programs choice: %d %v", a.asked, a.options)
	}
	d := a.details[0]
	for _, want := range []string{
		`Install "hookify"`, "Skill writing-rules: How to write rules.", "Uses tools from another app: Read",
		"Command /hookify: Make a rule", "Command /db-migrate: Migrate", "Command /hookify-plan: Our plan", "Agent conversation-analyzer: Finds what to block",
		"MCP server rules: python3 ${KYRO_PLUGIN_DIR}/server.py (env MODE, RULES_API_KEY)", "MCP server remote: https://rules.example.com/mcp",
		"Hook pre_tool write_file|edit (Claude's PreToolUse Write|Edit): python3", "Hook session_start (Claude's SessionStart): echo ready",
		"matcher (Bash|Read) has no Kyro form", "a kind of hook Kyro cannot run", "a Claude Code hook event Kyro does not have",
		"language servers come from Kyro's own code intelligence settings", "has command-line tools in bin/", "Kyro cannot fetch or run this kind of source",
		"arguments counted from $1, as older Claude commands did", "allowed-tools (Read, Write) dropped", "set RULES_API_KEY",
		"Its hooks and MCP servers run programs on this computer. They stay off unless you choose 'Install with them on'.",
	} {
		if !strings.Contains(d, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	if t.Failed() {
		t.Fatal(d)
	}
	dir := res.Dir
	m, warnings, err := ext.ParseManifest([]byte(read(t, filepath.Join(dir, "plugin.json"))))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("plugin.json: %v %v", err, warnings)
	}
	// Its hooks and servers are never in plugin.json, which an older Kyro
	// runs with no yes: they are in the programs file only this one reads.
	if m.Hooks.Count() != 0 || len(m.MCPServers) != 0 {
		t.Fatalf("plugin.json holds its programs: %+v", m)
	}
	p, err := ext.ReadPlugin(dir)
	if err != nil {
		t.Fatal(err)
	}
	m = p.Manifest
	if m.Name != "hookify" || m.Version != "0.2.0" || len(m.Hooks.PreTool) != 1 || m.Hooks.PreTool[0].Match != "write_file|edit" || len(m.Hooks.SessionStart) != 1 || len(m.Hooks.Stop) != 0 {
		t.Fatalf("manifest: %+v", m)
	}
	srv := m.MCPServers["rules"]
	if srv.IsEnabled() || srv.Env["RULES_API_KEY"] != "${RULES_API_KEY}" || srv.Env["MODE"] != "strict" || srv.Args[0] != "${KYRO_PLUGIN_DIR}/server.py" {
		t.Fatalf("server: %+v", srv)
	}
	if _, ok := m.MCPServers["sock"]; ok {
		t.Fatal("a ws server is not imported")
	}
	if strings.Contains(read(t, filepath.Join(dir, "plugin.json")), "sk-live") {
		t.Fatal("a key is never copied")
	}
	cmd := read(t, filepath.Join(dir, "commands", "hookify.md"))
	if !strings.Contains(cmd, "usage: <what to block>") || !strings.Contains(cmd, "args: claude1") || !strings.Contains(cmd, "${KYRO_PLUGIN_DIR}/core/rule.py") || strings.Contains(cmd, "allowed-tools") || strings.Contains(cmd, "sonnet") {
		t.Fatalf("command:\n%s", cmd)
	}
	if c := read(t, filepath.Join(dir, "commands", "db-migrate.md")); !strings.Contains(c, "args: claude0") {
		t.Fatalf("db-migrate:\n%s", c)
	}
	agent := read(t, filepath.Join(dir, "agents", "conversation-analyzer.md"))
	if !strings.Contains(agent, "name: conversation-analyzer\n") || !strings.Contains(agent, "tools: read_file, grep_search\n") || !strings.Contains(agent, "max_steps: 30") || strings.Contains(agent, "inherit") {
		t.Fatalf("agent:\n%s", agent)
	}
	for _, f := range []string{"skills/writing-rules/SKILL.md", "hooks/pre.py", "core/rule.py", "bin/hookify", ".kyro-import/original/commands/hookify.md", ".kyro-import/original/hooks/hooks.json", ".kyro-import/original/.claude-plugin/plugin.json", ".kyro-import/report.txt"} {
		if !exists(filepath.Join(dir, filepath.FromSlash(f))) {
			t.Errorf("missing %s", f)
		}
	}
	if exists(filepath.Join(dir, ".claude-plugin")) || exists(filepath.Join(dir, ".mcp.json")) || exists(filepath.Join(dir, ".lsp.json")) {
		t.Error("converted files are kept as originals only")
	}
	rec, ok := ReadRecord(dir)
	if !ok || rec.Format != "claude-plugin" || rec.Harness != "claude" || rec.Kind != "git" || len(rec.Commit) != 40 || len(rec.Files) == 0 {
		t.Fatalf("record: %+v", rec)
	}
	if env.s.ProgramsOn("hookify") || res.ProgramsOn {
		t.Fatal("programs stay off")
	}
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{UserDir: env.plugins(), ProgramsOn: env.s.ProgramsOn})
	if list := ps.Active(); len(list) != 1 || !list[0].ProgramsOff || ps.Hooks().Count() != 0 {
		t.Fatalf("loaded: %+v", list)
	}
	fresh, _ := config.Load()
	if len(fresh.PluginPrograms) != 0 {
		t.Fatalf("plugin_programs_on: %v", fresh.PluginPrograms)
	}
}

// A marketplace's plugins: one in its own repository, one from another
// repository at its pinned commit (a git-subdir), each a bundle.
func TestConvertMarketplaceRelativeAndSubdir(t *testing.T) {
	env := newEnv(t)
	other := gitRepo(t, map[string]string{"plugins/far/.claude-plugin/plugin.json": `{"name":"far"}`, "plugins/far/skills/far-skill/SKILL.md": skillMD("far-skill", "From far.", "x")})
	pinned := run(t, other, "rev-parse", "HEAD")
	write(t, filepath.Join(other, "plugins", "far", "skills", "far-skill", "SKILL.md"), skillMD("far-skill", "Changed later.", "x"))
	commitAll(t, other, "later")
	mkt := map[string]any{"name": "acme-mkt", "plugins": []any{
		map[string]any{"name": "near", "description": "Near one", "source": "./plugins/near"},
		map[string]any{"name": "far", "description": "Far one", "source": map[string]any{"source": "git-subdir", "url": other, "path": "plugins/far", "ref": "main", "sha": pinned}},
		map[string]any{"name": "cmd", "source": map[string]any{"source": "command", "command": "make"}},
	}}
	b, _ := json.Marshal(mkt)
	repo := gitRepo(t, map[string]string{
		".claude-plugin/marketplace.json":         string(b),
		"plugins/near/.claude-plugin/plugin.json": `{"name":"near","description":"Near plugin"}`,
		"plugins/near/skills/near-skill/SKILL.md": skillMD("near-skill", "From near.", "x"),
		"plugins/near/commands/go.md":             "---\ndescription: Go\n---\nGo $1\n",
	})
	res, err := env.add(Request{Source: "git:" + repo, Pick: []string{"near", "far"}, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if res.Bundle != "near" || len(res.More) != 1 || res.More[0].Bundle != "far" {
		t.Fatalf("bundles: %+v", res)
	}
	near, _ := ReadRecord(filepath.Join(env.plugins(), "near"))
	if near.Kind != "git" || !sameSource(near.Source, repo) || near.Path != "plugins/near" || near.Entry != "near" || near.Marketplace != "acme-mkt" || near.Format != "claude-plugin" {
		t.Fatalf("near: %+v", near)
	}
	far, _ := ReadRecord(filepath.Join(env.plugins(), "far"))
	if far.Kind != "git" || !sameSource(far.Source, other) || far.Path != "plugins/far" || far.Commit != pinned || far.Ref != "main" {
		t.Fatalf("far: %+v", far)
	}
	if !strings.Contains(read(t, filepath.Join(env.plugins(), "far", "skills", "far-skill", "SKILL.md")), "From far.") {
		t.Fatal("far is taken at its pinned commit")
	}
	if _, err := env.add(Request{Source: "git:" + repo, Pick: []string{"cmd"}, Yes: true}, nil); Code(err) != "E12" {
		t.Fatalf("a command source: %v", err)
	}
}

func TestConvertPi(t *testing.T) {
	env := newEnv(t)
	pkg := t.TempDir()
	writeAll(t, pkg, map[string]string{
		"package.json":                      `{"name":"@acme/pi-kit","version":"1.4.0","pi":{"skills":[".pi/skills"],"prompts":["prompts"],"extensions":["./ext/index.ts"]},"dependencies":{"node-fetch":"^3"}}`,
		".pi/skills/brave-search/SKILL.md":  "---\nname: brave-search\ndescription: Web search with Brave.\n---\ncd {baseDir}\n{baseDir}/search.js \"q\" needs BRAVE_API_KEY\n",
		".pi/skills/brave-search/search.js": "console.log(1)\n",
		".pi/skills/flat-one.md":            "---\nname: flat-one\ndescription: A flat skill.\n---\nFlat.\n",
		"prompts/review.md":                 "---\ndescription: Review the work\nargument-hint: [focus]\n---\nReview ${@:-the latest change} using anti-slop-repo.\n",
		"ext/index.ts":                      "export default function (pi: ExtensionAPI) {}\n",
	})
	res, err := env.add(Request{Source: pkg, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if res.Bundle != "pi-kit" || strings.Join(res.Skills, ",") != "brave-search,flat-one" || strings.Join(res.Commands, ",") != "pi-kit-review" {
		t.Fatalf("res: %+v", res)
	}
	// /review is Kyro's own command: the imported one is named after its bundle.
	cmd := read(t, filepath.Join(res.Dir, "commands", "pi-kit-review.md"))
	if !strings.Contains(cmd, "args: pi") || !strings.Contains(cmd, "usage: [focus]") || !strings.Contains(cmd, "${@:-the latest change}") {
		t.Fatalf("command:\n%s", cmd)
	}
	if !exists(filepath.Join(res.Dir, "skills", "flat-one", "SKILL.md")) || !exists(filepath.Join(res.Dir, "skills", "brave-search", "search.js")) || exists(filepath.Join(res.Dir, "ext")) {
		t.Fatal("layout")
	}
	said := env.said()
	for _, want := range []string{"a pi extension (TypeScript code for pi); Kyro cannot run it", "Mentions BRAVE_API_KEY", "npm install is not run", "A pi package", "named /pi-kit-review, as /review is Kyro's own"} {
		if !strings.Contains(said, want) {
			t.Errorf("the preview lacks %q:\n%s", want, said)
		}
	}
	if r, _ := ReadRecord(res.Dir); r.Format != "pi-package" || r.Harness != "pi" || r.Kind != "folder" {
		t.Fatalf("record %+v", r)
	}
}

func TestConvertDsh(t *testing.T) {
	env := newEnv(t)
	skills := filepath.Join(t.TempDir(), "skills")
	writeAll(t, skills, map[string]string{
		"code-review/SKILL.md":       "---\nname: code-review\ndescription: Review code.\nwhenToUse: when the user asks for a review\nlicense: MIT\n---\nUse bash and browser_screenshot.\n",
		"code-review/ATTRIBUTION.md": "Port of obra/superpowers\n",
		"checklist.md":               "---\nname: checklist\ndescription: A review checklist.\n---\n- one\n",
	})
	res, err := env.add(Request{Source: skills, All: true, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if strings.Join(res.Skills, ",") != "code-review" {
		// A folder of skill folders is a collection; its flat files are
		// read where other apps' folders are linked, not copied.
		t.Logf("skills: %v", res.Skills)
	}
	if !exists(filepath.Join(res.Dir, "skills", "code-review", "ATTRIBUTION.md")) {
		t.Fatal("the skill's files come too")
	}
	flat := filepath.Join(t.TempDir(), "skills")
	writeAll(t, flat, map[string]string{"checklist.md": "---\nname: checklist\ndescription: A review checklist.\n---\n- one\n"})
	res, err = env.add(Request{Source: flat, Yes: true}, nil)
	if err != nil {
		t.Fatalf("flat: %v", err)
	}
	if got := read(t, filepath.Join(res.Dir, "skills", "checklist", "SKILL.md")); !strings.Contains(got, "name: checklist") {
		t.Fatalf("a flat skill is wrapped: %q", got)
	}
	bundle := t.TempDir()
	writeAll(t, bundle, map[string]string{"package.json": `{"name":"dsh-lan-search","keywords":["dsh-plugin"]}`, "lib/index.js": "export {}"})
	if _, err := env.add(Request{Source: bundle, Yes: true}, nil); Code(err) != "E19" {
		t.Fatalf("a dsh bundle with no skills: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.plugins(), "dsh-lan-search")); err == nil {
		t.Fatal("nothing written")
	}
}

func TestClaudeArgsHeuristic(t *testing.T) {
	for body, want := range map[string]string{
		"Fix $0 then $1":          "claude0",
		"Use $ARGUMENTS[0]":       "claude0",
		"Create $1 in $2":         "claude1",
		"Do $ARGUMENTS":           "claude0",
		"No arguments at all":     "claude0",
		"Cell $B$2 is not an arg": "claude0",
	} {
		if got := claudeArgs(body); got != want {
			t.Errorf("%q: %s, want %s", body, got, want)
		}
	}
}

// A Claude plugin's servers in plugin.json and in .mcp.json are both
// imported, as Claude Code merges them; servers or hooks that cannot be
// read are said under "Not imported", never dropped unsaid.
func TestClaudePluginServersMergedAndUnreadSaid(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "both")
	writeAll(t, src, map[string]string{
		".claude-plugin/plugin.json": `{"name":"both","mcpServers":{"inline":{"command":"node","args":["i.js"]}}}`,
		".mcp.json":                  `{"mcpServers":{"file":{"command":"node","args":["f.js"]},"empty":{}}}`,
		"skills/both/SKILL.md":       skillMD("both", "Both.", "x"),
	})
	res, err := env.add(Request{Source: src, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if strings.Join(res.Servers, ",") != "file,inline" || !strings.Contains(env.said(), "Not imported: MCP server empty: it has no command or url") {
		t.Fatalf("servers %v\n%s", res.Servers, env.said())
	}
	bad := filepath.Join(t.TempDir(), "bad")
	writeAll(t, bad, map[string]string{
		".claude-plugin/plugin.json": `{"name":"bad"}`,
		".mcp.json":                  `{"mcpServers":{"x":{"command":"a\q"}}}`,
		"hooks/hooks.json":           `{"hooks":{"SessionStart":`,
		"skills/bad/SKILL.md":        skillMD("bad", "Bad.", "x"),
	})
	env.out = nil
	if _, err := env.add(Request{Source: bad, Yes: true}, nil); err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	for _, want := range []string{"Not imported: MCP servers in .mcp.json: it could not be read", "Not imported: hooks in hooks/hooks.json: it could not be read"} {
		if !strings.Contains(env.said(), want) {
			t.Errorf("lacks %q:\n%s", want, env.said())
		}
	}
	if strings.Contains(env.said(), "Not imported: nothing") {
		t.Fatalf("said nothing was left out:\n%s", env.said())
	}
}
