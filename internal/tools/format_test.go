package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatAfterEdit(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt is not installed")
	}
	env := newEnv(t)
	p := filepath.Join(env.Root, "a.go")
	// Off: the file stays as written.
	res := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "package a\nfunc  F( ) {}\n"})
	if b, _ := os.ReadFile(p); string(b) != "package a\nfunc  F( ) {}\n" || res.IsError {
		t.Fatalf("off: %q", b)
	}
	env.Format = true
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	res = run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func  F( ) {}", "new_string": "func  G( ) {}"})
	b, _ := os.ReadFile(p)
	if res.IsError || string(b) != "package a\n\nfunc G() {}\n" {
		t.Fatalf("on: %v %q -> %q", res.IsError, res.Content, b)
	}
	if !strings.Contains(res.Content, "Formatted with gofmt") || !strings.Contains(res.Display, "gofmt") {
		t.Fatalf("the model is told: %q %q", res.Content, res.Display)
	}
	// The formatted file counts as read: the next edit is not refused.
	res = run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func G() {}", "new_string": "func H() {}"})
	if res.IsError {
		t.Fatalf("next edit: %q", res.Content)
	}
	// A user's own formatter for an extension.
	env.Formatters = map[string]string{".txt": "tr a-z A-Z < {file} > {file}.up && mv {file}.up {file}"}
	tp := filepath.Join(env.Root, "it's.txt")
	run(t, env, WriteFile{}, map[string]any{"file_path": tp, "content": "shout\n"})
	if b, _ := os.ReadFile(tp); string(b) != "SHOUT\n" {
		t.Fatalf("the user's own formatter, through the shell, path quoted: %q", b)
	}
	if name, _ := FormatterFor(env.Root, "x.unknown", nil); name != "" {
		t.Fatal("no formatter for an unknown kind of file")
	}
}
