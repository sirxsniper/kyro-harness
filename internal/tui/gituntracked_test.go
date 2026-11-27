package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The sidebar counts a file not added to git as not committed, even when
// the user's git settings hide untracked files from git status.
func TestSidebarCountsUntrackedFilesWhateverTheSettings(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "first")
	os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n"), 0o644)
	gc := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(gc, []byte("[status]\n\tshowUntrackedFiles = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gc)
	m := fullModel(t, 160, 45)
	m.o.Root = repo
	m.Update(gitTick(m.o.Root, nil, 0)())
	if !m.git.read || m.git.branch != "main" || m.git.dirty != 1 {
		t.Fatalf("git state: %+v", m.git)
	}
}
