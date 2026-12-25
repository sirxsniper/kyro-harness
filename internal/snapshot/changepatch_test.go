package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ChangePatch holds the lines of the small files' changes only: a big
// file (a data file a command wrote, a bundle) is in it as a binary one,
// made or deleted as it was, so its lines are never read into memory.
func TestChangePatchLeavesBigFilesOut(t *testing.T) {
	root := t.TempDir()
	s := Open(root, filepath.Join(t.TempDir(), "snap"))
	if !s.Available() {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(root, "old data.csv"), []byte(strings.Repeat("x,1\n", changeLines+1)), 0o644)
	base := s.Tree()
	if p, err := s.ChangePatch(ctx, base); err != nil || p != "" {
		t.Fatalf("nothing changed: %q %v", p, err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\n"), 0o644)
	os.WriteFile(filepath.Join(root, "out.csv"), []byte(strings.Repeat("a,b,c\n", changeLines+1)), 0o644)
	os.Remove(filepath.Join(root, "old data.csv"))
	p, err := s.ChangePatch(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"diff --git a/a.txt b/a.txt", "+two\n",
		"diff --git \"a/out.csv\" \"b/out.csv\"\nnew file mode 100644\nBinary files",
		"diff --git \"a/old data.csv\" \"b/old data.csv\"\ndeleted file mode 100644\nBinary files",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("%q is not in:\n%s", want, p)
		}
	}
	if strings.Contains(p, "a,b,c") || strings.Contains(p, "x,1") {
		t.Fatalf("a big file's lines were read:\n%.400s", p)
	}
}
