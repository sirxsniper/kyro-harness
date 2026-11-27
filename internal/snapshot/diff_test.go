package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Diff is the patch from a tree to the files as they are now, exactly as
// git writes it: nothing changed is an empty patch, a renamed file is a
// removal and an addition, and the last line keeps its newline and any
// trailing space.
func TestDiffFromATree(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n \n"), 0o644)
	os.WriteFile(filepath.Join(root, "old.txt"), []byte("moved\n"), 0o644)
	base := s.Tree()
	if base == "" {
		t.Fatal("no tree")
	}
	if p, err := s.Diff(ctx, base); err != nil || p != "" {
		t.Fatalf("nothing changed: %q %v", p, err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n \ntwo\n"), 0o644)
	os.Rename(filepath.Join(root, "old.txt"), filepath.Join(root, "new.txt"))
	p, err := s.Diff(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "\n one\n  \n+two\n", "deleted file mode", "--- a/old.txt", "+++ b/new.txt"} {
		if !strings.Contains(p, want) {
			t.Fatalf("%q is not in:\n%s", want, p)
		}
	}
	if !strings.HasSuffix(p, "\n") || strings.Contains(p, "rename from") {
		t.Fatalf("the patch as git writes it, with no renames:\n%q", p)
	}
	if _, err := s.Diff(ctx, ""); err == nil {
		t.Fatal("no base, no patch")
	}
	var off *Store
	if _, err := off.Diff(ctx, base); err == nil {
		t.Fatal("no snapshots, no patch")
	}
}

// Kyro's plans and check scripts are not part of the change: written after
// the tree was taken they give no patch. Nor is settings.local.json, the
// rules Kyro saves for this machine when the user always allows something.
// The rest of .kyro/ is the project's own, so a command, a skill or the
// shared settings written or changed since are in the patch.
func TestDiffLeavesOutPlansAndChecks(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	put := func(name, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("a.txt", "one\n")
	put(".kyro/commands/old.md", "Old.\n")
	put(".kyro/plans/old.md", "# Old\n")
	base := s.Tree()
	put(".kyro/plans/x.md", "# X\n")
	put(".kyro/plans/old.md", "# Old, changed\n")
	put(".kyro/checks/x.sh", "true\n")
	put(".kyro/settings.local.json", "{\"permissions\": {\"allow\": [\"Bash(npm test)\"]}}\n")
	if p, err := s.Diff(ctx, base); err != nil || p != "" {
		t.Fatalf("only plans, checks and the local rules changed: %q %v", p, err)
	}
	put("a.txt", "two\n")
	put(".kyro/commands/deploy.md", "Deploy the project.\n")
	put(".kyro/commands/old.md", "Old, changed.\n")
	put(".kyro/skills/release/SKILL.md", "Release.\n")
	put(".kyro/settings.json", "{}\n")
	put(".kyro/settings.local.json", "{\"permissions\": {\"allow\": [\"Bash(npm test)\", \"Bash(make)\"]}}\n")
	put(".kyro/plans-old/y.md", "# Y\n")
	p, err := s.Diff(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"diff --git a/a.txt b/a.txt",
		"diff --git a/.kyro/commands/deploy.md b/.kyro/commands/deploy.md",
		"diff --git a/.kyro/commands/old.md b/.kyro/commands/old.md",
		"diff --git a/.kyro/skills/release/SKILL.md b/.kyro/skills/release/SKILL.md",
		"diff --git a/.kyro/settings.json b/.kyro/settings.json",
		"diff --git a/.kyro/plans-old/y.md b/.kyro/plans-old/y.md",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("%q is not in:\n%s", want, p)
		}
	}
	if strings.Contains(p, ".kyro/plans/") || strings.Contains(p, ".kyro/checks/") || strings.Contains(p, "settings.local.json") {
		t.Fatalf("plans, checks and the local rules are not the change:\n%s", p)
	}
}
