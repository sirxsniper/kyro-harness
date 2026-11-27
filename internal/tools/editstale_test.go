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

const staleText = "read f.txt with read_file before editing it: Kyro tracks reads only through read_file (what cat, sed or grep printed in the shell does not count), and old_string does not match the file exactly"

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
	for _, d := range []string{ReadFile{}.Description(), WriteFile{}.Description(), Edit{}.Description()} {
		if !strings.Contains(d, "cat") || !strings.Contains(d, "does not count") {
			t.Errorf("%q", d)
		}
	}
	edits := Edit{}.Schema()["properties"].(map[string]any)["edits"].(map[string]any)["description"].(string)
	if !strings.Contains(edits, "the one file named by file_path") || !strings.Contains(edits, "leave those out") {
		t.Errorf("%q", edits)
	}
}
