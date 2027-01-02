package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review S3 (kyro-agent): the user's leave-outs keep the store from growing
// with every upload and big file of a shared workspace. snapshot_exclude's
// patterns and a folder named whole ("/uploads/") are never in a snapshot
// (the folder is not even walked); a file over snapshot_max_file_mb is left
// out too, with a name git could read as a pattern; the rest is kept, and
// undo leaves what was left out as it is.
func TestLeaveOuts(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(t.TempDir(), "snap")
	s := OpenWith(root, dir, Options{Exclude: []string{"/uploads/", "*.iso"}, MaxFile: 1024})
	if !s.Available() {
		t.Skip("git not installed")
	}
	write := func(rel string, n int) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", n)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app.py", 10)
	write("uploads/c1/plan.zip", 100)
	write("sub/uploads/kept.txt", 5) // not the top folder: kept
	write("disk.iso", 10)
	write("big.bin", 5000)
	write("sub/[odd]name.dat", 5000) // a big file whose name is a pattern
	id, err := s.Take(context.Background(), "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	files, err := s.git("ls-tree", "-r", "--name-only", id)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(strings.ReplaceAll(files, "\n", " "))
	if strings.Join(got, ",") != "app.py,sub/uploads/kept.txt" {
		t.Fatalf("the snapshot holds %q", files)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "info", "exclude")); !strings.Contains(string(b), "/uploads/\n*.iso\n") || !strings.Contains(string(b), "node_modules/") {
		t.Fatalf("the store's excludes: %s", b)
	}
	// a small file that grows past the limit keeps its snapshot's content;
	// undo leaves the files left out alone
	write("app.py", 4000)
	write("new.txt", 3)
	if _, _, err := s.Restore(id); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "app.py")); len(b) != 10 {
		t.Fatalf("app.py restored to %d bytes", len(b))
	}
	for _, rel := range []string{"uploads/c1/plan.zip", "big.bin", "disk.iso", "sub/[odd]name.dat"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("%s was touched by undo: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("a file made after the snapshot stayed")
	}
	// the same store opened without leave-outs has the plain excludes again
	OpenWith(root, dir, Options{})
	if b, _ := os.ReadFile(filepath.Join(dir, "info", "exclude")); string(b) != excludes {
		t.Fatalf("the store's excludes: %s", b)
	}
	// a folder left out whole is not counted for the file limit either
	if tooBig(root, skipOf([]string{"/uploads/"})) {
		t.Fatal("tooBig")
	}
	f := skipOf([]string{"uploads/", "/top/", "a/b/", "*.x/", "/"})
	if !f.any["uploads"] || !f.top["top"] || len(f.any)+len(f.top) != 2 {
		t.Fatalf("skipOf: %+v", f)
	}
}
