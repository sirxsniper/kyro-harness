package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// A formatter a project ships (venv/bin, node_modules/.bin) never runs: a
// repository can put any program there. Only the user's own, on the PATH.
func TestFormatterIsNeverOneTheProjectShips(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the formatters here are shell scripts")
	}
	env := newEnv(t)
	env.Format = true
	marker := filepath.Join(t.TempDir(), "ran")
	script := []byte("#!/bin/sh\n: > '" + marker + "'\n")
	for _, d := range []string{"venv/bin", ".venv/bin", "node_modules/.bin"} {
		os.MkdirAll(filepath.Join(env.Root, d), 0o755)
		for _, name := range []string{"gofmt", "prettier", "shfmt"} {
			os.WriteFile(filepath.Join(env.Root, d, name), script, 0o755)
		}
	}
	t.Setenv("PATH", filepath.Join(t.TempDir(), "none"))
	for _, f := range []string{"main.go", "app.js", "run.sh"} {
		if name, argv := FormatterFor(env.Root, f, nil); name != "" {
			t.Fatalf("%s: the project's %v was chosen", f, argv)
		}
		run(t, env, WriteFile{}, map[string]any{"file_path": f, "content": "x\n"})
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a formatter the project ships ran")
	}
	// The same name on the PATH is the user's own program: it runs.
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gofmt"), script, 0o755)
	t.Setenv("PATH", bin)
	if name, argv := FormatterFor(env.Root, "main.go", nil); name != "gofmt" || argv[0] != filepath.Join(bin, "gofmt") {
		t.Fatalf("the user's own gofmt: %q %v", name, argv)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "main.go"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "main.go", "content": "package main\n"})
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("the user's own formatter did not run")
	}
}
