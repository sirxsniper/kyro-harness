package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// unreadFile writes a file the session has not read with read_file, as
// after a cat in the shell.
func unreadFile(t *testing.T, content string) (*Env, string) {
	t.Helper()
	env := newEnv(t)
	p := filepath.Join(env.Root, "f.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return env, p
}

const staleText = "f.txt was not read with read_file, and old_string does not match it exactly: read it with read_file before editing it. Kyro tracks reads only through read_file (what cat, sed or grep printed in the shell does not count)"

// An edit of a file never read with read_file goes ahead when its text is in
// the file exactly, once; it changes only what the model quoted.
func TestExactEditOfAnUnreadFile(t *testing.T) {
	env, p := unreadFile(t, "a = 1\nb = 2\n")
	r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "b = 2", "new_string": "b = 3"})
	if b, _ := os.ReadFile(p); r.IsError || string(b) != "a = 1\nb = 3\n" {
		t.Fatalf("%+v %q", r, b)
	}
	if !env.State.Unverified() {
		t.Fatal("the edit is a change")
	}
	// It stays unread: a whole-file write is still refused, and so is a
	// loose edit.
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "already exists; read it with read_file before replacing it (cat in the shell does not count)") {
		t.Fatalf("write after an exact edit: %s", r.Content)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "a = 1   \nb = 3", "new_string": "a = 0"}); !r.IsError || r.Content != staleText {
		t.Fatalf("a loose edit after an exact one: %s", r.Content)
	}
	// Several exact edits apply together.
	r = run(t, env, Edit{}, map[string]any{"file_path": p, "edits": []any{
		map[string]any{"old_string": "a = 1", "new_string": "a = 10"},
		map[string]any{"old_string": "b = 3", "new_string": "b = 30"},
	}})
	if b, _ := os.ReadFile(p); r.IsError || string(b) != "a = 10\nb = 30\n" {
		t.Fatalf("%+v %q", r, b)
	}
}

func TestLooseEditsOfAnUnreadFileAreRefused(t *testing.T) {
	cases := []struct {
		name, file string
		args       map[string]any
	}{
		{"typographic quotes", "say(“hi”)\n", map[string]any{"old_string": `say("hi")`, "new_string": "say(1)"}},
		{"spaces at line ends", "a := 1   \nb := 2\n", map[string]any{"old_string": "a := 1\nb := 2", "new_string": "c"}},
		{"two places", "return 1\nreturn 1\n", map[string]any{"old_string": "return 1", "new_string": "return 2"}},
		{"replace_all", "x = 1\nx = 1\n", map[string]any{"old_string": "x = 1", "new_string": "x = 2", "replace_all": true}},
		{"replace_all of one place", "y = 1\n", map[string]any{"old_string": "y = 1", "new_string": "y = 2", "replace_all": true}},
		{"not there", "z = 1\n", map[string]any{"old_string": "w = 1", "new_string": "w = 2"}},
		{"one of several edits", "p = 1\nq = 1\nq = 1\n", map[string]any{"edits": []any{
			map[string]any{"old_string": "p = 1", "new_string": "p = 2"},
			map[string]any{"old_string": "q = 1", "new_string": "q = 2"},
		}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env, p := unreadFile(t, c.file)
			c.args["file_path"] = p
			r := run(t, env, Edit{}, c.args)
			if b, _ := os.ReadFile(p); !r.IsError || r.Content != staleText || string(b) != c.file {
				t.Fatalf("%+v %q", r, b)
			}
			if env.State.Unverified() {
				t.Fatal("a refused edit is no change")
			}
		})
	}
}

// A later edit whose text an earlier edit of the call changed is named so,
// read or not.
func TestEarlierEditMissOfAnUnreadFile(t *testing.T) {
	env, p := unreadFile(t, "alpha\nbeta\n")
	r := run(t, env, Edit{}, map[string]any{"file_path": p, "edits": []any{
		map[string]any{"old_string": "alpha\nbeta", "new_string": "ab"},
		map[string]any{"old_string": "beta", "new_string": "B"},
	}})
	if b, _ := os.ReadFile(p); !r.IsError || r.Content != "edit 2 of 2: its text was changed by an earlier edit of this call. Nothing was changed." || string(b) != "alpha\nbeta\n" {
		t.Fatalf("%+v %q", r, b)
	}
}

// After read_file the loose matches work again.
func TestReadFileLiftsTheExactRule(t *testing.T) {
	env, p := unreadFile(t, "say(“hi”)\n")
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": `say("hi")`, "new_string": "say(1)"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "x\n"}); r.IsError {
		t.Fatalf("a file read and then edited may be replaced: %s", r.Content)
	}
}

// A formatter that runs after an exact edit of an unread file does not make
// it count as read.
func TestFormatterKeepsAnUnreadFileUnread(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt is not installed")
	}
	env := newEnv(t)
	env.Format = true
	p := filepath.Join(env.Root, "a.go")
	os.WriteFile(p, []byte("package a\nfunc  F( ) {}\n"), 0o644)
	if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func  F( ) {}", "new_string": "func  G( ) {}"}); r.IsError || !strings.Contains(r.Content, "Formatted with gofmt") {
		t.Fatalf("%+v", r)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "package a\n"}); !r.IsError {
		t.Fatalf("the formatted file stays unread: %s", r.Content)
	}
}

func TestFileToolDescriptionsSayCatDoesNotCount(t *testing.T) {
	for _, d := range []string{WriteFile{}.Description(), Edit{}.Description()} {
		if !strings.Contains(d, "cat") || !strings.Contains(d, "does not count") {
			t.Errorf("%q", d)
		}
	}
	edits := Edit{}.Schema()["properties"].(map[string]any)["edits"].(map[string]any)["description"].(string)
	if !strings.Contains(edits, "the one file named by file_path") || !strings.Contains(edits, "leave those out") {
		t.Errorf("%q", edits)
	}
}

// An edit whose path names no file, and no folder of the project, is told
// which file was read or changed last: the path it most likely meant.
func TestEditOfAMissingFileNamesTheLastFile(t *testing.T) {
	env := newEnv(t)
	edit := func(path string) string {
		t.Helper()
		r := run(t, env, Edit{}, map[string]any{"file_path": path, "edits": []any{
			map[string]any{"old_string": "a", "new_string": "b"},
			map[string]any{"old_string": "c", "new_string": "d"},
		}})
		if !r.IsError {
			t.Fatalf("%s: %s", path, r.Content)
		}
		return r.Content
	}
	if got := edit("unused"); got != "unused does not exist: give the path of the file to change." {
		t.Fatalf("nothing read yet: %s", got)
	}
	os.MkdirAll(filepath.Join(env.Root, "notes"), 0o755)
	os.WriteFile(filepath.Join(env.Root, "notes", "cli.py"), []byte("a = 1\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "README.md"), []byte("c\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "README.md"})
	run(t, env, ReadFile{}, map[string]any{"file_path": "notes/cli.py"})
	if got := edit("unused"); got != "unused does not exist: give the path of the file to change (the file you read last is notes/cli.py)." {
		t.Fatalf("after a read: %s", got)
	}
	if got := edit(filepath.ToSlash(env.Root) + "/unused"); got != "unused does not exist: give the path of the file to change (the file you read last is notes/cli.py)." {
		t.Fatalf("a full path into the root: %s", got)
	}
	if got := edit("gone/x.py"); got != "gone/x.py does not exist: give the path of the file to change (the file you read last is notes/cli.py)." {
		t.Fatalf("a folder that is not there: %s", got)
	}
	if got := edit("notes/cl.py"); got != "notes/cl.py does not exist: give the path of the file to change." {
		t.Fatalf("a wrong name in a real folder: %s", got)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": "README.md", "old_string": "c", "new_string": "e"}); r.IsError {
		t.Fatal(r.Content)
	}
	if got := edit("unused"); got != "unused does not exist: give the path of the file to change (the file you changed last is README.md)." {
		t.Fatalf("after an edit: %s", got)
	}
	os.Remove(filepath.Join(env.Root, "README.md"))
	if got := edit("unused"); got != "unused does not exist: give the path of the file to change." {
		t.Fatalf("the last file is gone: %s", got)
	}
}

// A builder shares the main agent's state, but each is told only of the
// file it read or changed itself.
func TestLastFileHintIsEachAgentsOwn(t *testing.T) {
	env := newEnv(t)
	builder := *env
	builder.Sub, builder.Owner = "builder", "builder#1"
	os.WriteFile(filepath.Join(env.Root, "main.go"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "city.js"), []byte("c\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "main.go"})
	run(t, &builder, ReadFile{}, map[string]any{"file_path": "city.js"})
	edit := func(env *Env) string {
		t.Helper()
		return run(t, env, Edit{}, map[string]any{"file_path": "unused", "old_string": "a", "new_string": "b"}).Content
	}
	if got := edit(env); got != "unused does not exist: give the path of the file to change (the file you read last is main.go)." {
		t.Fatalf("the main agent: %s", got)
	}
	if got := edit(&builder); got != "unused does not exist: give the path of the file to change (the file you read last is city.js)." {
		t.Fatalf("the builder: %s", got)
	}
	second := *env
	second.Sub, second.Owner = "builder", "builder#2"
	if got := edit(&second); got != "unused does not exist: give the path of the file to change." {
		t.Fatalf("another builder that read nothing: %s", got)
	}
}

// A folder is the same folder whatever way its path is written.
func TestSameDir(t *testing.T) {
	root := t.TempDir()
	if !sameDir(root, root+string(filepath.Separator)) || !sameDir(root, filepath.Join(root, "web", "..")) {
		t.Fatal("the root written another way")
	}
	if sameDir(root, filepath.Join(root, "web")) || sameDir(filepath.Join(root, "web"), root) {
		t.Fatal("a folder and the one above it")
	}
}
