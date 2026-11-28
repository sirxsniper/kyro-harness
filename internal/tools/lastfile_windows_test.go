package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Case does not matter in a Windows path, so a drive or folder spelt with
// other case is the same folder.
func TestSameDirIgnoresCaseOnWindows(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{`C:\X`, `c:\x`, true},
		{`d:\test`, `D:/test`, true},
		{`D:\Test\City`, `d:/test/city/`, true},
		{`D:\test`, `D:\test\web`, false},
		{`D:\test`, `E:\test`, false},
	} {
		if got := sameDir(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: got %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// An edit of a missing file straight in the root is told of the last file
// however the root's drive and folders are spelt, and a wrong name in a
// real folder spelt with other case is not.
func TestLastFileHintIgnoresCaseOnWindows(t *testing.T) {
	env := newEnv(t)
	os.MkdirAll(filepath.Join(env.Root, "notes"), 0o755)
	os.WriteFile(filepath.Join(env.Root, "main.go"), []byte("a\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "main.go"})
	edit := func(path string) string {
		t.Helper()
		r := run(t, env, Edit{}, map[string]any{"file_path": path, "old_string": "a", "new_string": "b"})
		if !r.IsError {
			t.Fatalf("%s: %s", path, r.Content)
		}
		return r.Content
	}
	root := filepath.ToSlash(env.Root)
	for _, spelt := range []string{strings.ToLower(root), strings.ToUpper(root)} {
		if got := edit(spelt + "/unused"); got != "unused does not exist: give the path of the file to change (the file you read last is main.go)." {
			t.Errorf("%s: %s", spelt, got)
		}
		if got := edit(spelt + "/NOTES/cl.py"); got != "NOTES/cl.py does not exist: give the path of the file to change." {
			t.Errorf("%s, a real folder: %s", spelt, got)
		}
	}
}
