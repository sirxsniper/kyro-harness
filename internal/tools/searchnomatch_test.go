package tools

import (
	"os"
	"path/filepath"
	"testing"
)

// A search that finds nothing says where it looked, and says that hidden
// and git-ignored files were left out only when they were: a path that
// names a hidden folder, an ignored one or a file was searched as given.
func TestGrepNoMatchSaysWhereItLooked(t *testing.T) {
	env := newEnv(t)
	gitIn(t, env.Root, "init", "-q")
	os.WriteFile(filepath.Join(env.Root, ".gitignore"), []byte("build/\n"), 0o644)
	for _, d := range []string{"src", ".kyro/checks", "build/out", "src/.cache"} {
		os.MkdirAll(filepath.Join(env.Root, d), 0o755)
		os.WriteFile(filepath.Join(env.Root, d, "a.txt"), []byte("alpha\n"), 0o644)
	}
	for _, c := range []struct{ path, want string }{
		{"", "No matches for zeta (hidden and git-ignored files were not searched)."},
		{"src", "No matches for zeta in src (hidden and git-ignored files were not searched)."},
		{".kyro/checks", "No matches for zeta in .kyro/checks."},
		{".kyro", "No matches for zeta in .kyro."},
		{"build/out", "No matches for zeta in build/out."},
		{"src/.cache", "No matches for zeta in src/.cache."},
		{"src/a.txt", "No matches for zeta in src/a.txt."},
	} {
		r := run(t, env, GrepSearch{}, map[string]any{"pattern": "zeta", "path": c.path})
		if r.IsError || r.Content != c.want {
			t.Errorf("path %q: %q, want %q", c.path, r.Content, c.want)
		}
	}
}
