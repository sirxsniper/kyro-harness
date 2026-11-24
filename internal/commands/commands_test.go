package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinsLoad(t *testing.T) {
	m := Load("", "")
	for _, n := range []string{"plan", "build", "goal", "review", "critique", "fix", "verify", "test", "commit", "explain", "init"} {
		c, ok := m[n]
		if !ok || c.Description == "" || c.Body == "" {
			t.Fatalf("command %s missing or empty: %+v", n, c)
		}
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
