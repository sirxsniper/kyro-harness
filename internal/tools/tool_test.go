package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRegistryRemove(t *testing.T) {
	r := NewRegistry(ReadFile{}, WriteFile{}, Edit{})
	r.Remove("write_file", "no_such_tool")
	if _, ok := r.Get("write_file"); ok {
		t.Fatal("removed")
	}
	all := r.All()
	if len(all) != 2 || all[0].Name() != "read_file" || all[1].Name() != "edit" {
		t.Fatalf("the rest keep their order: %v", all)
	}
}

// Long text is cut where a character starts, never inside one: what the
// model and the screen get stays valid UTF-8.
func TestCutsKeepCharactersWhole(t *testing.T) {
	for _, s := range []string{strings.Repeat("é", 3000), strings.Repeat("€", 2000), "a" + strings.Repeat("😀", 1000)} {
		for max := 100; max < 108; max++ {
			if out, cut := Cap(s, max); !cut || !utf8.ValidString(out) {
				t.Fatalf("Cap(%q…, %d) = %q", s[:8], max, out)
			}
		}
	}
	// Plain ASCII is cut as before.
	if out, _ := Cap(strings.Repeat("x", 100), 30); out != strings.Repeat("x", 20)+"\n\n[… 70 characters cut …]\n\n"+strings.Repeat("x", 10) {
		t.Fatalf("ASCII: %q", out)
	}
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{{"ab€", 3, "ab"}, {"ab€", 4, "ab"}, {"ab€", 5, "ab€"}, {"abc", 2, "ab"}, {"€", 0, ""}, {"ab\xff\xfe", 3, "ab\xff"}} {
		if got := cutBytes(c.s, c.n); got != c.want {
			t.Errorf("cutBytes(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
	if got := firstLine("€€€", 4); got != "€…" {
		t.Errorf("firstLine: %q", got)
	}

	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "long.txt"), []byte(strings.Repeat("a", 1999)+"€ end\n"), 0o644)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "long.txt"}); !utf8.ValidString(r.Content) || !strings.Contains(r.Content, "a [line cut]") {
		t.Fatalf("read_file: %q", r.Content[len(r.Content)-40:])
	}
	os.WriteFile(filepath.Join(env.Root, "wide.txt"), []byte(strings.Repeat("a", 399)+"€ end\n"), 0o644)
	lines, err := nativeGrep(context.Background(), grepQuery{pat: "end"}, env.Root, "wide.txt", 10)
	if err != nil || len(lines) != 1 || !utf8.ValidString(lines[0]) || !strings.HasSuffix(lines[0], "a…") {
		t.Fatalf("grep: %q %v", lines, err)
	}
}
