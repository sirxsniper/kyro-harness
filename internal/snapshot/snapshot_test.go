package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
