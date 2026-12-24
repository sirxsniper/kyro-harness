package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// read_file shows no Windows line ends, so write_file gets content without
// them: a file that has them keeps them, and only the line that changed
// differs.
func TestWriteFileKeepsWindowsLineEnds(t *testing.T) {
	env := newEnv(t)
	var crlf, content strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&crlf, "line %d\r\n", i)
		if i == 20 {
			content.WriteString("line twenty\n")
		} else {
			fmt.Fprintf(&content, "line %d\n", i)
		}
	}
	p := filepath.Join(env.Root, "x.txt")
	os.WriteFile(p, []byte(crlf.String()), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "x.txt"})
	r := run(t, env, WriteFile{}, map[string]any{"file_path": "x.txt", "content": content.String()})
	if r.IsError || r.Content != "Replaced x.txt (40 lines, +1 -1)." || r.Display != "x.txt  +1 -1" {
		t.Fatalf("%+v", r)
	}
	b, _ := os.ReadFile(p)
	if strings.Count(string(b), "\r\n") != 40 || !strings.Contains(string(b), "line twenty\r\n") {
		t.Fatalf("the file lost its line ends: %q", b)
	}
	if add, del := DiffCounts([]byte(crlf.String()), b); add != 1 || del != 1 {
		t.Fatalf("diff +%d -%d, want +1 -1", add, del)
	}
	if add, del := DiffCounts(r.Change.Old, r.Change.New); add != 1 || del != 1 {
		t.Fatalf("the change shown is +%d -%d", add, del)
	}

	// A file with plain line ends stays so, and so does content that has
	// its own \r.
	os.WriteFile(p, []byte("a\nb\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "x.txt"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "x.txt", "content": "a\nc\n"})
	if b, _ := os.ReadFile(p); string(b) != "a\nc\n" {
		t.Fatalf("a plain file: %q", b)
	}
	os.WriteFile(p, []byte("a\r\nb\r\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "x.txt"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "x.txt", "content": "a\r\nc\n"})
	if b, _ := os.ReadFile(p); string(b) != "a\r\nc\n" {
		t.Fatalf("content with its own line ends is written as given: %q", b)
	}
	// A new file has plain line ends.
	run(t, env, WriteFile{}, map[string]any{"file_path": "new.txt", "content": "a\nb\n"})
	if b, _ := os.ReadFile(filepath.Join(env.Root, "new.txt")); string(b) != "a\nb\n" {
		t.Fatalf("a new file: %q", b)
	}
}
