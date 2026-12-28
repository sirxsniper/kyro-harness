package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kyro plugin add with --ref goes through the import engine: the plugin
// is a Kyro plugin, copied as it is with its programs as confirmed, and
// kyro plugin update fetches the same ref again.
func TestPluginAddLinkWithRef(t *testing.T) {
	home, _, _, asked := pluginEnv(t)
	repo := gitPlugin(t)
	gitIn(t, repo, "branch", "stable")
	out, err := kyroPlugin(t, "add", "git:"+repo, "--ref", "stable")
	if err != nil || *asked != 1 {
		t.Fatalf("add: %v asked=%d\n%s", err, *asked, out)
	}
	dest := filepath.Join(home, "plugins", "changelog")
	r, ok := readRecord(dest)
	if !ok || r.Kind != "git" || r.Ref != "stable" || r.Format != "" || len(r.Commit) != 40 {
		t.Fatalf("record %+v\n%s", r, out)
	}
	if _, err := os.Stat(filepath.Join(dest, "scripts", "check.sh")); err != nil {
		t.Fatal("the plugin is copied as it is")
	}
	if !strings.Contains(out, "Installed changelog in") || !strings.Contains(out, "Hook post_tool edit|write_file") {
		t.Fatalf("out:\n%s", out)
	}
	// A change on the branch the record follows.
	gitIn(t, repo, "checkout", "-q", "stable")
	writeTestFile(t, filepath.Join(repo, "skills", "changelog-entry", "SKILL.md"), "---\nname: changelog-entry\ndescription: Newer.\n---\nNewest first, always.\n")
	gitIn(t, repo, "commit", "-q", "-am", "newer")
	out, err = kyroPlugin(t, "update", "changelog", "-y")
	if err != nil || !strings.Contains(out, "Updated changelog") {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if !strings.Contains(readText(t, filepath.Join(dest, "skills", "changelog-entry", "SKILL.md")), "always") {
		t.Fatal("updated from the ref")
	}
	if r2, _ := readRecord(dest); r2.Ref != "stable" || r2.Commit == r.Commit {
		t.Fatalf("record after update %+v", r2)
	}
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
