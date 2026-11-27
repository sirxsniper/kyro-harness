package tools

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileHash(t *testing.T, p string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

// A preview of an edit counts and shows the change, and never touches the
// file.
func TestPreviewChangeOfAnEditNeverWrites(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "notes", "cli.py")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("import sys\n\ndef main():\n    print('hi')\n    return 0\n"), 0o644)
	before := fileHash(t, p)
	info, _ := os.Stat(p)
	diff, add, del, isNew, err := PreviewChange(root, "edit", map[string]any{"file_path": "notes/cli.py", "old_string": "print('hi')", "new_string": "print('hello')"})
	if err != nil || add != 1 || del != 1 || isNew {
		t.Fatalf("got +%d -%d new=%v err=%v", add, del, isNew, err)
	}
	if !strings.Contains(diff, "-4     print('hi')") || !strings.Contains(diff, "+4     print('hello')") || !strings.Contains(diff, " 3 def main():") {
		t.Fatalf("the diff numbers its lines:\n%s", diff)
	}
	if fileHash(t, p) != before {
		t.Fatal("the preview changed the file")
	}
	if after, _ := os.Stat(p); !after.ModTime().Equal(info.ModTime()) {
		t.Fatal("the preview wrote the file")
	}
}

func TestPreviewChangeOfWritesAndMisses(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.txt")
	os.WriteFile(p, []byte("one\r\ntwo\r\n"), 0o644)
	before := fileHash(t, p)

	diff, add, del, isNew, err := PreviewChange(root, "write_file", map[string]any{"file_path": "a.txt", "content": "one\r\nthree\r\n"})
	if err != nil || add != 1 || del != 1 || isNew || strings.Contains(diff, "\r") {
		t.Fatalf("a write over a file: +%d -%d new=%v err=%v %q", add, del, isNew, err, diff)
	}
	_, add, _, isNew, err = PreviewChange(root, "write_file", map[string]any{"file_path": "b.py", "content": "x = 1\ny = 2\n"})
	if err != nil || !isNew || add != 2 {
		t.Fatalf("a new file: +%d new=%v err=%v", add, isNew, err)
	}
	if _, err := os.Stat(filepath.Join(root, "b.py")); err == nil {
		t.Fatal("the preview created the file")
	}
	_, add, _, isNew, err = PreviewChange(root, "edit", map[string]any{"file_path": "c.py", "old_string": "", "new_string": "a\nb\nc\n"})
	if err != nil || !isNew || add != 3 {
		t.Fatalf("an edit that creates a file: +%d new=%v err=%v", add, isNew, err)
	}
	if _, _, _, _, err := PreviewChange(root, "edit", map[string]any{"file_path": "a.txt", "old_string": "four", "new_string": "five"}); err == nil {
		t.Fatal("an edit that would miss gives its error")
	}
	edits := []any{map[string]any{"old_string": "one", "new_string": "1"}, map[string]any{"old_string": "two", "new_string": "2"}}
	if _, add, del, _, err := PreviewChange(root, "edit", map[string]any{"file_path": "a.txt", "edits": edits}); err != nil || add != 2 || del != 2 {
		t.Fatalf("several edits apply in order: +%d -%d err=%v", add, del, err)
	}
	if fileHash(t, p) != before {
		t.Fatal("a preview changed the file")
	}
	if _, _, _, _, err := PreviewChange(root, "run_shell_command", map[string]any{"command": "ls"}); err == nil {
		t.Fatal("a tool that changes no file has no preview")
	}
}
