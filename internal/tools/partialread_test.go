package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A read of part of a file says which lines it read; a whole read says
// how many.
func TestPartialReadSaysWhichLines(t *testing.T) {
	env := newEnv(t)
	var b strings.Builder
	for i := 1; i <= 882; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	os.WriteFile(filepath.Join(env.Root, "test_notes.py"), []byte(b.String()), 0o644)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "test_notes.py · 882 lines"},
		{map[string]any{"offset": 686}, "test_notes.py · lines 687-882 of 882"},
		{map[string]any{"limit": 150}, "test_notes.py · lines 1-150 of 882"},
		{map[string]any{"offset": 10, "limit": 5}, "test_notes.py · lines 11-15 of 882"},
	} {
		c.args["file_path"] = "test_notes.py"
		if r := run(t, env, ReadFile{}, c.args); r.IsError || r.Display != c.want {
			t.Fatalf("%v: %q, want %q", c.args, r.Display, c.want)
		}
	}
}
