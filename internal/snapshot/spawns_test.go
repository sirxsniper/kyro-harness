package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// How many times each call runs git, on a folder used for the first time:
// Open is one run (init; the settings are written as a file), a snapshot
// is four (add, write-tree, commit-tree, update-ref: HEAD is read from
// the store's files), and the tree, the changes and a second snapshot of
// files that did not change run none or two, not two and three.
func TestGitRunsPerCall(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	count := func(what string, want int64, f func()) {
		t.Helper()
		before := s.Spawns()
		f()
		if got := s.Spawns() - before; got != want {
			t.Errorf("%s ran git %d times, want %d", what, got, want)
		}
	}
	if n := s.Spawns(); n != 1 {
		t.Errorf("Open ran git %d times, want 1 (init)", n)
	}
	for _, want := range []string{"name = kyro", "email = kyro@localhost", "autocrlf = false", "auto = 0"} {
		if b, _ := os.ReadFile(filepath.Join(s.dir, "config")); !strings.Contains(string(b), want) {
			t.Errorf("the store's config lacks %q:\n%s", want, b)
		}
	}
	var id string
	count("the first snapshot", 4, func() {
		var err error
		if id, err = s.Take(ctx, "turn 1"); err != nil {
			t.Fatal(err)
		}
	})
	count("the tree of unchanged files", 0, func() {
		if s.Tree() != s.trees[id] {
			t.Error("the tree changed with no change to the files")
		}
	})
	count("the changes since the snapshot, none", 0, func() {
		cs, tree, err := s.ChangesTo(ctx, id)
		if err != nil || len(cs) != 0 || tree != s.trees[id] {
			t.Errorf("%v %q %v", cs, tree, err)
		}
	})
	var id2 string
	count("a second snapshot of the same files", 2, func() {
		var err error
		if id2, err = s.Take(ctx, "turn 2"); err != nil {
			t.Fatal(err)
		}
	})
	if id2 == id || len(s.List(5)) != 2 {
		t.Errorf("two snapshots in a row, the second the child of the first: %v", s.List(5))
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("two\n"), 0o644)
	count("the changes after an edit", 3, func() {
		cs, _, err := s.ChangesTo(ctx, id2)
		if err != nil || len(cs) != 1 || cs[0].Path != "a.txt" {
			t.Errorf("%v %v", cs, err)
		}
	})
	// A file written again with the same size within the race window of
	// the last walk is known by its content, as git knows a racy file.
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("TWO\n"), 0o644)
	was := s.fp.tree
	count("the tree after a same-size write moments later", 2, func() {
		if s.Tree() == was {
			t.Error("a same-size write within the race window was missed")
		}
	})
	// A new file, a removed file and a renamed file each change the tree.
	for i, change := range []func(){
		func() { os.WriteFile(filepath.Join(root, "b.txt"), []byte("b\n"), 0o644) },
		func() { os.Rename(filepath.Join(root, "b.txt"), filepath.Join(root, "c.txt")) },
		func() { os.Remove(filepath.Join(root, "c.txt")) },
	} {
		was := s.Tree()
		change()
		if s.Tree() == was {
			t.Errorf("change %d was missed", i)
		}
	}
}

// A file whose time is long before the walk is trusted by its size and
// time alone (no content read), and one written just now is not.
func TestRacyFilesAreKnownByContent(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	old, now := filepath.Join(root, "old.txt"), filepath.Join(root, "now.txt")
	os.WriteFile(old, []byte("1\n"), 0o644)
	then := time.Now().Add(-time.Minute)
	os.Chtimes(old, then, then)
	os.WriteFile(now, []byte("1\n"), 0o644)
	if s.Tree() == "" {
		t.Fatal("no tree")
	}
	if _, racy := s.fp.racy["old.txt"]; racy {
		t.Error("a file a minute old is not racy")
	}
	if _, racy := s.fp.racy["now.txt"]; !racy {
		t.Error("a file written just now is racy")
	}
	// The same size and time, other content: only the racy file is seen
	// to change (the old one is the case git itself cannot see either).
	was := s.fp.tree
	os.WriteFile(now, []byte("2\n"), 0o644)
	if s.Tree() == was {
		t.Error("a racy file's new content was missed")
	}
}
