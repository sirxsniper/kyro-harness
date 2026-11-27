package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// The branch shows in a git worktree (whose .git is a file) and in a folder
// inside the repository, and the sidebar's GIT section with it.
func TestBranchInWorktreesAndSubfolders(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	os.MkdirAll(filepath.Join(repo, "internal", "tui"), 0o755)
	git(t, repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "internal", "tui", "a.go"), []byte("package tui\n"), 0o644)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "first")
	wt := filepath.Join(base, "wt", "gap-d2")
	git(t, repo, "worktree", "add", "-q", "-b", "gap-d2", wt)

	for dir, want := range map[string]string{
		repo:                                 "main",
		filepath.Join(repo, "internal"):      "main",
		filepath.Join(repo, "internal/tui"):  "main",
		wt:                                   "gap-d2",
		filepath.Join(wt, "internal", "tui"): "gap-d2",
	} {
		if got := gitBranch(dir); got != want {
			t.Errorf("gitBranch(%s) = %q, want %q", dir, got, want)
		}
	}
	if got := gitBranch(base); got != "" {
		t.Errorf("outside a repository: %q", got)
	}
	head := git(t, repo, "rev-parse", "HEAD")
	git(t, repo, "checkout", "-q", "--detach")
	if got := gitBranch(repo); got != "detached "+head[:7] {
		t.Errorf("a detached head: %q", got)
	}

	// The sidebar of a session in the worktree's subfolder: its branch and
	// what is not committed.
	os.WriteFile(filepath.Join(wt, "internal", "tui", "b.go"), []byte("package tui\n"), 0o644)
	m := fullModel(t, 160, 45)
	m.o.Root = filepath.Join(wt, "internal", "tui")
	m.Update(gitTick(m.o.Root, nil, 0)())
	if !m.git.read || m.git.branch != "gap-d2" || m.git.dirty != 1 {
		t.Fatalf("git state: %+v", m.git)
	}
	side := ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n"))
	if !strings.Contains(side, "GIT") || !strings.Contains(side, "gap-d2") || !strings.Contains(side, "1 file not committed") {
		t.Fatalf("the sidebar:\n%s", side)
	}
	if m.statusBranch() != "gap-d2" {
		t.Errorf("the status bar's branch: %q", m.statusBranch())
	}
}

// Where gitTick does not run, the status bar reads the branch itself, at
// most every few seconds, not on every frame.
func TestStatusBranchIsNotReadEveryFrame(t *testing.T) {
	m := memoryModel(t)
	root := t.TempDir()
	m.o.Root = root
	os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/fix/login\n"), 0o644)
	m.fr.branchAt = time.Time{} // the folder was another one until now
	if got := m.statusBranch(); got != "fix/login" {
		t.Fatalf("branch %q", got)
	}
	os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/other\n"), 0o644)
	if got := m.statusBranch(); got != "fix/login" {
		t.Fatalf("read again on the next frame: %q", got)
	}
	m.fr.branchAt = time.Now().Add(-10 * time.Second)
	if got := m.statusBranch(); got != "other" {
		t.Fatalf("read again after a while: %q", got)
	}
}
