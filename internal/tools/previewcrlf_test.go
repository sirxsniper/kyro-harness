package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A write over a file with Windows line ends previews the lines it really
// changes: the content comes without carriage returns, and the write keeps
// the file's.
func TestPreviewOfAWriteKeepsWindowsLineEnds(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Root, "x.txt")
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	old := strings.Join(lines, "\r\n") + "\r\n"
	os.WriteFile(p, []byte(old), 0o644)
	lines[5] = "line six"
	content := strings.Join(lines, "\n") + "\n"
	args := map[string]any{"file_path": "x.txt", "content": content}

	diff, add, del, isNew, err := PreviewChange(env.Root, "write_file", args)
	if err != nil || add != 1 || del != 1 || isNew {
		t.Fatalf("preview +%d -%d new=%v err=%v", add, del, isNew, err)
	}
	if !strings.Contains(diff, "-6 line 6") || !strings.Contains(diff, "+6 line six") || strings.Contains(diff, "line 20") {
		t.Fatalf("preview diff:\n%s", diff)
	}

	run(t, env, ReadFile{}, map[string]any{"file_path": "x.txt"})
	if r := run(t, env, WriteFile{}, args); r.IsError {
		t.Fatalf("write: %s", r.Content)
	}
	now, _ := os.ReadFile(p)
	if wa, wd := DiffCounts([]byte(old), now); wa != add || wd != del {
		t.Fatalf("the write changed +%d -%d, the preview said +%d -%d", wa, wd, add, del)
	}
	if want := strings.ReplaceAll(content, "\n", "\r\n"); string(now) != want {
		t.Fatalf("written %q", now)
	}
}
