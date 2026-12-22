package ext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// other_skills: another tool's skills load too, and one of Kyro's own places
// or built in wins over one of the same name there, as an earlier folder does.
func TestOtherSkills(t *testing.T) {
	home, second, plug, user := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MY_SKILLS", second)
	one := filepath.Join(home, "their", "skills")
	put := func(dir, name string) {
		writeFile(t, filepath.Join(dir, name, "SKILL.md"), "---\nname: "+name+"\ndescription: x\n---\nBody.\n")
	}
	for _, n := range []string{"theirs", "create-skill", "plugged", "mine", "twice"} {
		put(one, n)
	}
	put(second, "twice")
	put(second, "more")
	put(plug, "plugged")
	put(user, "mine")

	src := OtherSkillSources([]string{" ~/their/skills ", "${MY_SKILLS}", "skills", "", filepath.Join(home, "gone")})
	if len(src) != 3 { // a relative path and an empty line are left out
		t.Fatalf("sources = %+v", src)
	}
	got := map[string]string{}
	for _, sk := range FindSkills(user, "", append(src, SkillSource{Dir: plug, Source: "plugin a"})...) {
		got[sk.Name] = sk.Source
	}
	for name, want := range map[string]string{
		"theirs": "other (" + one + ")", "twice": "other (" + one + ")", "more": "other (" + second + ")",
		"create-skill": "built-in", "plugged": "plugin a", "mine": "user",
	} {
		if got[name] != want {
			t.Errorf("%s comes from %q, want %q", name, got[name], want)
		}
	}
}

func TestFindSkills(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(user, "release", "SKILL.md"), "---\nname: release\ndescription: Cut a release of the app.\n---\n\n# Release\nSteps.\n")
	writeFile(t, filepath.Join(user, "shared", "SKILL.md"), "---\nname: shared\ndescription: The user's version.\n---\nUser body.\n")
	writeFile(t, filepath.Join(user, "quoted", "SKILL.md"), "---\r\nname: \"quoted\"\r\ndescription: 'With: a colon'\r\n---\r\nBody.\r\n")
	writeFile(t, filepath.Join(user, "folded", "SKILL.md"), "---\nname: folded\ndescription: >\n  Spread over\n  two lines.\nlicense: MIT\n---\nBody.\n")
	writeFile(t, filepath.Join(user, "nofront", "SKILL.md"), "# Make charts\n\nUse the chart tool.\n")
	writeFile(t, filepath.Join(user, "badname", "SKILL.md"), "---\nname: has spaces!\ndescription: Name falls back to the folder.\n---\nx\n")
	writeFile(t, filepath.Join(user, "empty-dir", "notes.txt"), "no SKILL.md here")
	writeFile(t, filepath.Join(user, ".hidden", "SKILL.md"), "---\nname: hidden\ndescription: x\n---\nx\n")
	writeFile(t, filepath.Join(user, "loose.md"), "not a folder")
	writeFile(t, filepath.Join(project, "shared", "SKILL.md"), "---\nname: shared\ndescription: The project's version.\n---\nProject body.\n")
	writeFile(t, filepath.Join(project, "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Deploy to staging.\n---\nRun the script.\n")

	got := FindSkills(user, project)
	var names []string
	byName := map[string]Skill{}
	for _, s := range got {
		names = append(names, s.Name)
		byName[s.Name] = s
	}
	if strings.Join(names, ",") != "badname,create-agent,create-command,create-guide,create-plugin,create-skill,deploy,folded,git,nofront,quoted,release,shared" {
		t.Fatalf("skills = %v", names)
	}
	if s := byName["shared"]; s.Source != "project" || s.Description != "The project's version." {
		t.Fatalf("project skill must replace the user's: %+v", s)
	}
	if byName["release"].Source != "user" || byName["release"].Description != "Cut a release of the app." {
		t.Fatalf("release = %+v", byName["release"])
	}
	if byName["quoted"].Description != "With: a colon" {
		t.Fatalf("quoted = %+v", byName["quoted"])
	}
	if byName["folded"].Description != "Spread over two lines." {
		t.Fatalf("folded = %q", byName["folded"].Description)
	}
	if byName["nofront"].Description != "Make charts" {
		t.Fatalf("a skill without front matter uses its first line: %q", byName["nofront"].Description)
	}

	// Untrusted folder: no project directory, only the user's skills.
	if n := len(FindSkills(user, "")); n != 12 { // the user's six and the six built-in ones
		t.Fatalf("user only: %d skills", n)
	}
	if got := FindSkills(filepath.Join(user, "missing"), ""); len(got) != 6 || got[0].Source != "built-in" || got[5].Source != "built-in" {
		t.Fatal("a missing folder adds no skills to the built-in ones")
	}
}

func TestSkillsPrompt(t *testing.T) {
	if SkillsPrompt(nil) != "" {
		t.Fatal("no skills, no block")
	}
	p := SkillsPrompt([]Skill{{Name: "a", Description: "Does A."}, {Name: "b", Description: "Does B."}})
	if !strings.Contains(p, "# Skills") || !strings.Contains(p, "- a: Does A.\n- b: Does B.\n") || !strings.Contains(p, "skill tool") {
		t.Fatalf("prompt block:\n%s", p)
	}
	if SkillsPrompt([]Skill{{Name: "a", Description: "Does A."}}) != SkillsPrompt([]Skill{{Name: "a", Description: "Does A."}}) {
		t.Fatal("the block must be the same every time")
	}
}

func TestSkillTool(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "charts", "SKILL.md"), "---\nname: charts\ndescription: Draw charts.\n---\n\n# Charts\n\nRun scripts/draw.py with the data.\n")
	writeFile(t, filepath.Join(dir, "charts", "scripts", "draw.py"), "print('chart')\n")
	writeFile(t, filepath.Join(dir, "charts", "reference.md"), "colours\n")
	writeFile(t, filepath.Join(dir, "charts", ".cache", "junk"), "x")
	sk := &Skills{}
	sk.Set(FindSkills(dir, ""))
	tool := SkillTool{Skills: sk}
	if tool.Name() != "skill" || tool.Schema()["type"] != "object" {
		t.Fatal("tool definition")
	}

	res := tool.Run(context.Background(), nil, map[string]any{"name": "Charts"})
	if res.IsError {
		t.Fatal(res.Content)
	}
	for _, want := range []string{"# Charts", "Run scripts/draw.py", filepath.Join(dir, "charts", "scripts", "draw.py"), filepath.Join(dir, "charts", "reference.md")} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("skill output lacks %q:\n%s", want, res.Content)
		}
	}
	if strings.Contains(res.Content, "description: Draw charts") || strings.Contains(res.Content, ".cache") || strings.Contains(res.Content, "- "+filepath.Join(dir, "charts", "SKILL.md")) {
		t.Errorf("front matter, hidden files and SKILL.md itself stay out:\n%s", res.Content)
	}
	if res.Display != "charts · 2 other files" {
		t.Errorf("display = %q", res.Display)
	}

	res = tool.Run(context.Background(), nil, map[string]any{"name": "nope"})
	if !res.IsError || !strings.Contains(res.Content, "charts") {
		t.Fatalf("unknown skill: %+v", res)
	}
}

func TestExtensionsHandOutSkillToolOnce(t *testing.T) {
	dir := t.TempDir()
	e := New(dir, "", "/bin/sh")
	if n := len(e.Tools(context.Background())); n != 0 {
		t.Fatalf("no skills, no MCP: %d tools", n)
	}
	writeFile(t, filepath.Join(dir, "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nbody\n")
	e.Skills.Set(FindSkills(dir, ""))
	ts := e.Tools(context.Background())
	if len(ts) != 1 || ts[0].Name() != "skill" {
		t.Fatalf("tools = %v", ts)
	}
	if len(e.Tools(context.Background())) != 0 {
		t.Fatal("the skill tool is handed out once")
	}
}

func TestBuiltInCreateSkill(t *testing.T) {
	var s Skills
	user, project := t.TempDir(), t.TempDir()
	s.Load(user, project)
	sk, ok := s.Find("create-skill")
	if !ok || sk.Source != "built-in" || !strings.Contains(sk.Description, "Use when") {
		t.Fatalf("built-in skill: %+v %v", sk, ok)
	}
	r := SkillTool{Skills: &s}.Run(context.Background(), nil, map[string]any{"name": "create-skill"})
	for _, want := range []string{".kyro/skills/<name>/SKILL.md", "description", "verify", "Examples to adapt, not to copy"} {
		if r.IsError || !strings.Contains(r.Content, want) {
			t.Fatalf("missing %q in:\n%s", want, r.Content)
		}
	}
	if strings.Contains(r.Content, "name: create-skill") {
		t.Fatal("the front matter is not part of the instructions")
	}

	// A skill made during the session is found without a restart.
	writeFile(t, filepath.Join(project, "release-notes", "SKILL.md"), "---\nname: release-notes\ndescription: Write release notes. Use when asked for release notes.\n---\nGroup by Added, Changed, Fixed.\n")
	if sk, ok := s.Find("release-notes"); !ok || sk.Source != "project" {
		t.Fatalf("new skill not found: %+v %v", sk, ok)
	}

	// The user's own create-skill replaces the built-in one.
	writeFile(t, filepath.Join(user, "create-skill", "SKILL.md"), "---\nname: create-skill\ndescription: My own way.\n---\nMine.\n")
	s.Load(user, project)
	if sk, _ := s.Find("create-skill"); sk.Source != "user" {
		t.Fatalf("the user's skill must win: %+v", sk)
	}
}

// create-guide names the workflow phases a phase guide can match, and only
// those.
func TestCreateGuideNamesThePhases(t *testing.T) {
	var s Skills
	s.Load(t.TempDir(), t.TempDir())
	r := SkillTool{Skills: &s}.Run(context.Background(), nil, map[string]any{"name": "create-guide"})
	if want := "a workflow phase named in `match` starts (" + strings.Join(tools.Phases, ", ") + ")"; r.IsError || !strings.Contains(r.Content, want) {
		t.Fatalf("missing %q in:\n%s", want, r.Content)
	}
}
