package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The search's line gives the count only: the pattern is in the call's
// summary already.
func TestSearchDisplayIsTheCount(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\nbeta\nalpha again\n"), 0o644)
	env := &Env{Root: root, State: NewState()}
	for _, c := range []struct{ pat, want string }{{"alpha", "2 matches"}, {"beta", "1 match"}, {"gamma", "no matches"}} {
		if r := (GrepSearch{}).Run(context.Background(), env, map[string]any{"pattern": c.pat}); r.Display != c.want {
			t.Errorf("%s: %q", c.pat, r.Display)
		}
	}
}
