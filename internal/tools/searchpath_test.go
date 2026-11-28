package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A search of a path that is not there is an error, not "no match".
func TestSearchOfAMissingPath(t *testing.T) {
	env := newEnv(t)
	want := "src/nope does not exist; give a folder or file in the project, or leave path out"
	if r := run(t, env, GrepSearch{}, map[string]any{"pattern": "x", "path": "src/nope"}); !r.IsError || r.Content != want {
		t.Fatalf("grep: %+v", r)
	}
	if r := run(t, env, Glob{}, map[string]any{"pattern": "*.go", "path": "src/nope"}); !r.IsError || r.Content != want {
		t.Fatalf("glob: %+v", r)
	}
	// Without a path, the project is searched as before.
	if r := run(t, env, Glob{}, map[string]any{"pattern": "*.go"}); r.IsError || r.Content != "No files match *.go" {
		t.Fatalf("glob of the project: %+v", r)
	}
}

func TestGrepNoMatchSaysWhatWasLeftOut(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("alpha\n"), 0o644)
	r := run(t, env, GrepSearch{}, map[string]any{"pattern": "zeta"})
	if r.IsError || r.Content != "No matches for zeta (hidden and git-ignored files were not searched)." {
		t.Fatalf("%+v", r)
	}
	d := GrepSearch{}.Description()
	if !strings.Contains(d, ".kyro") || !strings.Contains(d, "RE2") {
		t.Fatalf("%q", d)
	}
}

func TestReadPastTheEnd(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "a.txt", "offset": 3})
	if !r.IsError || r.Content != "a.txt has 3 lines; offset 3 is past the end (offset is 0-based)" {
		t.Fatalf("%+v", r)
	}
	if read, _ := env.State.ReadUnchanged(filepath.Join(env.Root, "a.txt")); read {
		t.Fatal("nothing was shown, so nothing was read")
	}
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "a.txt", "offset": 2}); r.IsError || r.Content != "3\tthree\n" {
		t.Fatalf("the last line: %+v", r)
	}
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("one\n"), 0o644)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "a.txt", "offset": 1}); !r.IsError || r.Content != "a.txt has 1 line; offset 1 is past the end (offset is 0-based)" {
		t.Fatalf("a file of one line: %+v", r)
	}
}
