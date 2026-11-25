package snapshot

import (
	"context"
	"fmt"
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
