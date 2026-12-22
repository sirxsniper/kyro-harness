package snapshot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTakeAndRestore(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0o644)
	t1 := s.Tree()
	id, err := s.Take(context.Background(), "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("two"), 0o644)
	os.WriteFile(filepath.Join(root, "new.txt"), []byte("new"), 0o644)
	if s.Tree() == t1 {
		t.Fatal("tree id must change after a change")
	}
	if _, removed, err := s.Restore(id); err != nil || removed != 1 {
		t.Fatalf("restore: removed=%d err=%v", removed, err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(b) != "one" {
		t.Fatalf("a.txt = %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err == nil {
		t.Fatal("new.txt should be gone")
	}
	if s.Tree() != t1 {
		t.Fatal("tree should match the snapshot again")
	}
	if len(s.List(5)) != 1 {
		t.Fatal("one snapshot expected")
	}
}

func TestRestoreRemovesNewFilesWithAnyName(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("one"), 0o644)
	id, err := s.Take(context.Background(), "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"日本語-📄.txt", "café.txt", "a \"quoted\" name.txt"}
	var made []string
	for _, n := range names {
		if os.WriteFile(filepath.Join(root, n), []byte("new"), 0o644) == nil {
			made = append(made, n)
		}
	}
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("two"), 0o644)
	restored, removed, err := s.Restore(id)
	if err != nil {
		t.Fatal(err)
	}
	if removed != len(made) || restored != 1 {
		t.Errorf("restored=%d removed=%d, want 1 and %d", restored, removed, len(made))
	}
	for _, n := range made {
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			t.Errorf("%s should be gone after the restore", n)
		}
	}
}

func TestChanges(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\n"), 0o644)
	os.WriteFile(filepath.Join(root, "gone.txt"), []byte("x\n"), 0o644)
	s := Open(root, t.TempDir())
	if !s.Available() {
		t.Skip("git is not available")
	}
	id, err := s.Take(context.Background(), "before")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n2\nthree\n"), 0o644)
	os.Remove(filepath.Join(root, "gone.txt"))
	os.WriteFile(filepath.Join(root, "new.txt"), []byte("n\n"), 0o644)
	cs, err := s.Changes(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(cs)
	if got != "[{a.txt 2 1 false} {gone.txt 0 1 false} {new.txt 1 0 false}]" {
		t.Fatal(got)
	}
}

// What only looks makes no store, and works beside the snapshots: it reads
// a copy of the index and is told which tree the changes led to.
func TestLookingAtAStore(t *testing.T) {
	root, dir := t.TempDir(), filepath.Join(t.TempDir(), "snap")
	if v := View(root, dir); v.Available() || v.Reason == "" {
		t.Fatalf("a folder without snapshots: %q", v.Reason)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("looking made a store")
	}
	s := Open(root, dir)
	if !s.Available() {
		t.Skip("git not installed")
	}
	index := filepath.Join(t.TempDir(), "index")
	if err := s.CopyIndex(index); err != nil {
		t.Fatalf("a store with no snapshot yet: %v", err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	id, err := s.Take(context.Background(), "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("two\n"), 0o644)
	cs, tree, err := s.ChangesTo(context.Background(), id)
	if err != nil || len(cs) != 1 || cs[0].Path != "a.txt" || tree != s.Tree() {
		t.Fatalf("%+v %q %v", cs, tree, err)
	}
	if err := s.CopyIndex(index); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(index); len(b) == 0 {
		t.Fatal("the index was not copied")
	}
	v := View(root, dir)
	if !v.Available() {
		t.Fatalf("a folder with snapshots: %q", v.Reason)
	}
	if out, err := v.Git(context.Background(), "cat-file", "-p", tree+":a.txt").Output(); err != nil || string(out) != "two\n" {
		t.Fatalf("%q %v", out, err)
	}
}

// A session in a git worktree: .git is a file there, which a snapshot
// leaves alone, and the repository it names is not touched.
func TestTakeAndRestoreInAGitWorktree(t *testing.T) {
	top := t.TempDir()
	proj, root := filepath.Join(top, "proj"), filepath.Join(top, "tree")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", proj, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	os.Mkdir(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "a.txt"), []byte("one"), 0o644)
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "one")
	git("worktree", "add", "-q", "-b", "side", root)
	link, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	id, err := s.Take(context.Background(), "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("two"), 0o644)
	os.WriteFile(filepath.Join(root, "new.txt"), []byte("new"), 0o644)
	if _, removed, err := s.Restore(id); err != nil || removed != 1 {
		t.Fatalf("restore: removed=%d err=%v", removed, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "one" {
		t.Errorf("a.txt = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".git")); string(b) != string(link) {
		t.Errorf("the .git file changed: %q, was %q", b, link)
	}
	if got := git("-C", root, "status", "--porcelain"); got != "" {
		t.Errorf("git sees changes in the worktree: %s", got)
	}
}

// An edit of the same size in the second of the snapshot: git finds it only
// because the index is no younger than the file, so a copy has to keep that.
func TestCopyIndexKeepsItsTime(t *testing.T) {
	root, dir := t.TempDir(), filepath.Join(t.TempDir(), "snap")
	s := Open(root, dir)
	if !s.Available() {
		t.Skip("git not installed")
	}
	file, then := filepath.Join(root, "a.txt"), time.Now().Add(-time.Minute).Truncate(time.Second)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, then, then); err != nil {
			t.Fatal(err)
		}
	}
	// Linux also has the time of the last change of any kind, which cannot
	// be set: git is told to go by the other one, as on Windows.
	if _, err := s.git("config", "core.trustctime", "false"); err != nil {
		t.Fatal(err)
	}
	write("1\n")
	was := s.Tree()
	if err := os.Chtimes(filepath.Join(dir, "index"), then, then); err != nil {
		t.Fatal(err)
	}
	write("2\n")
	index := filepath.Join(t.TempDir(), "index")
	if err := s.CopyIndex(index); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A", "."}, {"write-tree"}} {
		cmd := s.Git(context.Background(), args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(args, err)
		}
		if args[0] == "write-tree" && strings.TrimSpace(string(out)) == was {
			t.Fatal("the copy does not see the edit")
		}
	}
}
