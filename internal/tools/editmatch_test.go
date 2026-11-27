package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editFile(t *testing.T, content string, args map[string]any) (Result, string) {
	t.Helper()
	env := newEnv(t)
	p := filepath.Join(env.Root, "f.txt")
	os.WriteFile(p, []byte(content), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	args["file_path"] = p
	res := run(t, env, Edit{}, args)
	b, _ := os.ReadFile(p)
	return res, string(b)
}

func TestEditForgivesQuotesDashesSpacesAndLineEnds(t *testing.T) {
	cases := []struct{ name, file, old, nw, want string }{
		{"typographic quotes in the file", "say(“hello”) — ok\n", `say("hello") - ok`, `say("bye")`, "say(\"bye\")\n"},
		{"typographic quotes in old_string", "say(\"hello\")\n", "say(“hello”)", "say(1)", "say(1)\n"},
		{"a non-breaking space", "a = 1\n", "a = 1", "a = 2", "a = 2\n"},
		{"spaces at line ends", "func f() {   \n\treturn 1  \n}\n", "func f() {\n\treturn 1\n}", "func f() {\n\treturn 2\n}", "func f() {\n\treturn 2\n}\n"},
		{"Windows line ends", "one\r\ntwo\r\nthree\r\n", "one\ntwo\n", "uno\ndos\n", "uno\r\ndos\r\nthree\r\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, got := editFile(t, c.file, map[string]any{"old_string": c.old, "new_string": c.nw})
			if res.IsError || got != c.want {
				t.Fatalf("error=%v %q\nfile %q, want %q", res.IsError, res.Content, got, c.want)
			}
		})
	}
	// Exact matches say nothing more; loose ones say how they matched.
	res, _ := editFile(t, "x = “a”\n", map[string]any{"old_string": `x = "a"`, "new_string": `x = "b"`})
	if !strings.Contains(res.Content, "typographic") {
		t.Fatalf("a loose match must say so: %q", res.Content)
	}
}

func TestLooseMatchMustBeTheOnlyOne(t *testing.T) {
	res, got := editFile(t, "a = “x”\nb = 1\na = ”x”\n", map[string]any{"old_string": `a = "x"`, "new_string": "a = 2"})
	if !res.IsError || !strings.Contains(res.Content, "matches 2 places") || !strings.HasPrefix(got, "a = “x”") {
		t.Fatalf("two loose matches must refuse: %v %q", res.IsError, res.Content)
	}
}

func TestSeveralEditsAllOrNone(t *testing.T) {
	file := "alpha\nbeta\ngamma\n"
	res, got := editFile(t, file, map[string]any{"edits": []any{
		map[string]any{"old_string": "alpha", "new_string": "ALPHA"},
		map[string]any{"old_string": "gamma", "new_string": "GAMMA"},
	}})
	if res.IsError || got != "ALPHA\nbeta\nGAMMA\n" || !strings.Contains(res.Content, "2 replacements") {
		t.Fatalf("%v %q -> %q", res.IsError, res.Content, got)
	}
	// Given as JSON text, in order: the second sees the first's result.
	res, got = editFile(t, file, map[string]any{"edits": `[{"old_string":"alpha","new_string":"one"},{"old_string":"one\nbeta","new_string":"two"}]`})
	if res.IsError || got != "two\ngamma\n" {
		t.Fatalf("%v %q -> %q", res.IsError, res.Content, got)
	}
	// One fails: nothing changes, and the failing one is named.
	res, got = editFile(t, file, map[string]any{"edits": []any{
		map[string]any{"old_string": "alpha", "new_string": "ALPHA"},
		map[string]any{"old_string": "delta", "new_string": "DELTA"},
	}})
	if !res.IsError || got != file || !strings.Contains(res.Content, "edit 2 of 2") || !strings.Contains(res.Content, "Nothing was changed") {
		t.Fatalf("%v %q -> %q", res.IsError, res.Content, got)
	}
}

// In a file that is not UTF-8 (Latin-1 here), the replacement character the
// model sees stands for one byte: a loose match replaces just its text.
func TestLooseMatchInAFileThatIsNotUTF8(t *testing.T) {
	cases := []struct{ name, file, old, nw, want string }{
		{"a replacement character", "name = \"caf\xe9\"\nnext_line = 1\n", "name = \"caf�\"", "name = \"cafe\"", "name = \"cafe\"\nnext_line = 1\n"},
		{"at the end of the file", "x = \"\xe9\xe9\"", "x = \"��\"", "x = 1", "x = 1"},
		{"typographic quotes after a Latin-1 byte", "caf\xe9 ‘q’ = 1\nkeep_this_line()\n", "'q' = 1", "'q' = 2", "caf\xe9 'q' = 2\nkeep_this_line()\n"},
		{"typographic quotes at the end", "caf\xe9\xe9 x = “a”", `x = "a"`, `x = "b"`, "caf\xe9\xe9 x = \"b\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, got := editFile(t, c.file, map[string]any{"old_string": c.old, "new_string": c.nw})
			if res.IsError || got != c.want {
				t.Fatalf("error=%v %q\nfile %q, want %q", res.IsError, res.Content, got, c.want)
			}
		})
	}
}
