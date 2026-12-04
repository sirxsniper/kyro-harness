package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinsLoad(t *testing.T) {
	m := Load("", "")
	for _, n := range []string{"plan", "build", "goal", "review", "init"} {
		c, ok := m[n]
		if !ok || c.Description == "" || c.Body == "" {
			t.Fatalf("command %s missing or empty: %+v", n, c)
		}
	}
	// The workflow's own steps are not commands for the user.
	for _, n := range []string{"critique", "explain", "fix", "test", "verify", "commit"} {
		if _, ok := m[n]; ok {
			t.Fatalf("/%s is a step of the workflow, not a command", n)
		}
	}
	if p := m["plan"]; len(p.Write) != 1 || p.Write[0] != ".kyro/plans/*.md" {
		t.Fatalf("/plan writes only plans: %v", p.Write)
	}
	if d := m["build"].Description; d != "Build a plan from .kyro/plans/ with a workflow: build, critique, review, fix, final checks" {
		t.Fatalf("/build names the phases: %q", d)
	}
	if len(m) != 5 {
		t.Fatalf("built-in commands: %d", len(m))
	}
	r := m["review"]
	if r.Agent != "reviewer" || r.Flow != "quick" {
		t.Fatalf("review front matter: %+v", r)
	}
	names, prefixes := r.ToolNames()
	if !names["read_file"] || !names["run_shell_command"] || len(prefixes) != 1 || prefixes[0] != "git" {
		t.Fatalf("review tools: %v %v", names, prefixes)
	}
	if !strings.Contains(r.Expand("main..feature"), "main..feature") {
		t.Fatal("target not expanded")
	}
}

func TestProjectOverride(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "review.md"), []byte("---\ndescription: our review\n---\nReview it our way."), 0o644)
	os.WriteFile(filepath.Join(d, "deploy.md"), []byte("Deploy to staging."), 0o644)
	m := Load("", d)
	if m["review"].Description != "our review" || m["review"].Source != "project" {
		t.Fatalf("override failed: %+v", m["review"])
	}
	if m["deploy"] == nil || m["deploy"].Body != "Deploy to staging." {
		t.Fatal("new command not loaded")
	}
}

func TestPluginCommands(t *testing.T) {
	user, project, a, b := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	write := func(dir, name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(a, "changelog.md", "---\ndescription: from plugin a\n---\nWrite the changelog.")
	write(a, "review.md", "---\ndescription: the plugin's review\n---\nReview it the plugin's way.")
	write(a, "mine.md", "From plugin a.")
	write(a, "ours.md", "From plugin a.")
	write(a, "both.md", "From plugin a.")
	write(a, "notes.txt", "not a command")
	write(b, "both.md", "From plugin b.")
	write(user, "mine.md", "The user's.")
	write(project, "ours.md", "The project's.")
	m := Load(user, project, Dir{a, "plugin a"}, Dir{b, "plugin b"})
	want := map[string]string{"changelog": "plugin a", "review": "plugin a", "mine": "user", "ours": "project", "both": "plugin b", "plan": "built-in"}
	for name, src := range want {
		if m[name] == nil || m[name].Source != src {
			t.Errorf("/%s: %+v, want it from %s", name, m[name], src)
		}
	}
	if m["notes"] != nil || m["changelog"].Description != "from plugin a" {
		t.Fatal("only .md files are commands")
	}
	if got := LoadDir(a, "plugin a"); len(got) != 5 || got[0].Name != "both" || LoadDir("", "x") != nil {
		t.Fatalf("LoadDir = %v", got)
	}
}

// /goal agrees its criteria through the workflow, which records the
// user's answer, not through a question of the model's own.
func TestGoalCommandText(t *testing.T) {
	c := Load("", "")["goal"]
	for _, want := range []string{
		"3. Agree the criteria with the user: call workflow with action agree, the goal in one or two sentences and the criteria. Kyro shows them to the user and records their answer itself.",
		"Do not ask about the criteria with ask_user.",
		"call workflow with action blocked, the reason and what you tried",
		"Done when Kyro has marked the goal met",
	} {
		if !strings.Contains(c.Body, want) {
			t.Errorf("/goal lacks %q", want)
		}
	}
	if strings.Contains(c.Body, "Show the criteria to the user with ask_user") || !strings.Contains(c.Usage, "status · pause · resume · clear") {
		t.Fatalf("/goal: %s\n%s", c.Usage, c.Body)
	}
}
