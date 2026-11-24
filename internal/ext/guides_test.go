package ext

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindGuides(t *testing.T) {
	user, project, plugin := t.TempDir(), t.TempDir(), t.TempDir()
	put := func(dir, name, body string) { os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644) }
	put(user, "sql.md", "---\nwhen: files\npaths:\n  - \"*.sql\"\n  - db/**\n---\nUser version.")
	put(project, "sql.md", "---\nwhen: files\npaths: [\"*.sql\"]\n---\nProject version.")
	put(user, "push.md", "---\nwhen: command\nmatch: git push, /npm\\s+publish/\nonce: session\n---\nMain only.")
	put(user, "nomatch.md", "---\nwhen: prompt\n---\nNever fires.")
	put(user, "badwhen.md", "---\nwhen: always\n---\nNo.")
	put(user, "empty.md", "---\nwhen: failure\n---\n")
	put(user, "long.md", "---\nwhen: failure\nmatch: [\"/timed? ?out/i\"]\n---\n"+strings.Repeat("x", 1500))
	put(user, "notes.txt", "not a guide")
	put(plugin, "fmt.md", "---\nname: format\nwhen: finish\n---\nRun the formatter.")

	list, warnings := FindGuides(user, project, SkillSource{Dir: plugin, Source: "plugin p"})
	by := map[string]Guide{}
	var names []string
	for _, g := range list {
		by[g.Name] = g
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "format,long,push,sql" {
		t.Fatalf("guides: %v (warnings %v)", names, warnings)
	}
	if g := by["sql"]; g.Source != "project" || g.Text != "Project version." {
		t.Fatalf("a project guide replaces the user's: %+v", g)
	}
	if g := by["push"]; g.Once != "session" || !g.Matches("git push origin main") || !g.Matches("npm  publish") || g.Matches("git pull") {
		t.Fatalf("command guide: %+v", g)
	}
	if g := by["long"]; len(g.Text) > maxGuideText+10 || !g.Matches("request TIMED OUT") {
		t.Fatalf("long guide is cut and its regex matches any case: %d", len(g.Text))
	}
	if g := by["format"]; g.Source != "plugin p" || g.When != "finish" || !g.Matches("anything") {
		t.Fatalf("plugin guide: %+v", g)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"nomatch.md: when: prompt needs match", "badwhen.md: when: \"always\" is not a trigger", "empty.md: it has no text", "long.md: only its first 1200 characters"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warning %q missing from:\n%s", want, joined)
		}
	}
	g, _, ok := ReadGuide(filepath.Join(user, "sql.md"), "user")
	if !ok || strings.Join(g.Paths, "|") != "*.sql|db/**" {
		t.Fatalf("a YAML list: %q", g.Paths)
	}
}

func TestSplitList(t *testing.T) {
	for in, want := range map[string]string{
		`[a, "b c", 'd']`:    "a|b c|d",
		`a, b`:               "a|b",
		`- x - y`:            "x|y",
		`[/a,b/i, plain]`:    "/a,b/i|plain",
		``:                   "",
		`["**/x/**", "*.y"]`: "**/x/**|*.y",
	} {
		if got := strings.Join(splitList(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
