package tools

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
)

func TestEditAndWriteShowProblems(t *testing.T) {
	env := newEnv(t)
	var asked []string
	answer := func(string) (string, int) { return "gopls reports 1 problem:\na.go:3:9 error: undefined: x", 1 }
	env.Diagnose = func(ctx context.Context, path string) (string, int) {
		asked = append(asked, path)
		return answer(path)
	}
	p := filepath.Join(env.Root, "a.go")

	r := run(t, env, WriteFile{}, map[string]any{"file_path": "a.go", "content": "package a\n\nvar y = x\n"})
	if r.IsError || !strings.HasSuffix(r.Content, "\n\ngopls reports 1 problem:\na.go:3:9 error: undefined: x\nFix the ones your change caused before going on.") || r.Display != "a.go · new, +3 lines · 1 problem" {
		t.Fatalf("write: %+v", r)
	}
	if len(asked) != 1 || asked[0] != p {
		t.Fatalf("diagnose asked for %v", asked)
	}

	answer = func(string) (string, int) { return "gopls reports no errors or warnings in a.go.", 0 }
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "var y = x", "new_string": "var y = 1"})
	if r.IsError || !strings.HasSuffix(r.Content, "\n\ngopls reports no errors or warnings in a.go.") || r.Display != "a.go  +1 -1 · no problems" {
		t.Fatalf("edit: %+v", r)
	}

	answer = func(string) (string, int) { return "3 problems", 3 }
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "var y = 1", "new_string": "var y = 2"})
	if r.Display != "a.go  +1 -1 · 3 problems" {
		t.Fatalf("plural: %q", r.Display)
	}

	// No answer from the server: the result stays as it was.
	answer = func(string) (string, int) { return "", -1 }
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "var y = 2", "new_string": "var y = 3"})
	if r.Content != "Edited a.go (1 replacement).\n\nLines 2-3 now:\n2\t\n3\tvar y = 3" || r.Display != "a.go  +1 -1" {
		t.Fatalf("no answer: %+v", r)
	}

	// A failed edit never asks.
	n := len(asked)
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "not there", "new_string": "x"})
	if !r.IsError || len(asked) != n {
		t.Fatalf("failed edit: %+v, asked %d times", r, len(asked)-n)
	}

	// Without a language server nothing changes.
	env.Diagnose = nil
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "var y = 3", "new_string": "var y = 4"})
	if r.Content != "Edited a.go (1 replacement).\n\nLines 2-3 now:\n2\t\n3\tvar y = 4" || r.Display != "a.go  +1 -1" {
		t.Fatalf("no server: %+v", r)
	}
}

func TestReadWarmsTheLanguageServer(t *testing.T) {
	env := newEnv(t)
	var warmed []string
	env.Warm = func(p string) { warmed = append(warmed, p) }
	p := filepath.Join(env.Root, "a.go")
	os.WriteFile(p, []byte("package a\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "a.go"})
	if len(warmed) != 1 || warmed[0] != p {
		t.Fatalf("warmed %v", warmed)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "missing.go"})
	if len(warmed) != 1 {
		t.Fatal("a failed read must not warm")
	}
}

func TestLSPToolArguments(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "a.go"), []byte("package a\n"), 0o644)
	os.MkdirAll(filepath.Join(env.Root, "dir"), 0o755)

	if r := run(t, env, LSP{}, map[string]any{"action": "hover", "file_path": "a.go", "line": 1}); !r.IsError || !strings.Contains(r.Content, "no language server") {
		t.Fatalf("no server: %+v", r)
	}

	var got lsp.Query
	reply := lsp.Answer{Text: "a.go:1:9: package a", Count: 1}
	var replyErr error
	env.Code = func(ctx context.Context, q lsp.Query) (lsp.Answer, error) {
		got = q
		return reply, replyErr
	}
	bad := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"action": "rename", "file_path": "a.go"}, "action must be one of"},
		{map[string]any{"action": "symbols"}, "file_path is required"},
		{map[string]any{"action": "symbols", "file_path": "nope.go"}, "nope.go does not exist"},
		{map[string]any{"action": "symbols", "file_path": "dir"}, "is a folder"},
		{map[string]any{"action": "definition", "file_path": "a.go"}, "needs line and column"},
		{map[string]any{"action": "hover", "file_path": "a.go", "line": -2}, "1-based"},
	}
	for _, b := range bad {
		r := run(t, env, LSP{}, b.args)
		if !r.IsError || !strings.Contains(r.Content, b.want) {
			t.Errorf("%v: want %q, got %+v", b.args, b.want, r)
		}
	}

	// Numbers may arrive as JSON numbers or strings; action is case-blind.
	r := run(t, env, LSP{}, map[string]any{"action": " Definition", "file_path": "a.go", "line": float64(1), "column": "9"})
	if r.IsError || got.Action != "definition" || got.Line != 1 || got.Column != 9 || got.Path != filepath.Join(env.Root, "a.go") {
		t.Fatalf("definition: %+v %+v", r, got)
	}
	if r.Content != reply.Text || r.Display != "1 location" {
		t.Fatalf("result: %+v", r)
	}

	r = run(t, env, LSP{}, map[string]any{"action": "references", "file_path": "a.go", "symbol": " Server.Run "})
	if r.IsError || got.Symbol != "Server.Run" || got.Line != 0 {
		t.Fatalf("symbol: %+v %+v", r, got)
	}
	reply = lsp.Answer{Text: "a.go has no problems", Count: 0}
	if r = run(t, env, LSP{}, map[string]any{"action": "diagnostics", "file_path": "a.go"}); r.Display != "no problems" {
		t.Fatalf("diagnostics: %+v", r)
	}
	reply = lsp.Answer{Text: "list", Count: 12}
	if r = run(t, env, LSP{}, map[string]any{"action": "symbols", "file_path": "a.go"}); r.Display != "12 symbols" {
		t.Fatalf("symbols: %+v", r)
	}
	// The tool line says "hover a.go:1" already; the result only says it
	// found something.
	reply = lsp.Answer{Text: "func main()", Count: 1}
	if r = run(t, env, LSP{}, map[string]any{"action": "hover", "file_path": "a.go", "line": 1}); r.Display != "shown" {
		t.Fatalf("hover: %+v", r)
	}
	reply = lsp.Answer{Text: "", Count: 0}
	if r = run(t, env, LSP{}, map[string]any{"action": "hover", "file_path": "a.go", "line": 1}); r.Display != "nothing to show" {
		t.Fatalf("hover with nothing: %+v", r)
	}
	replyErr = errors.New("gopls is still starting; try again in a moment")
	if r = run(t, env, LSP{}, map[string]any{"action": "symbols", "file_path": "a.go"}); !r.IsError || r.Content != replyErr.Error() {
		t.Fatalf("error: %+v", r)
	}
}

// TestEditShowsGoplsError edits a Go file into a type error through the edit
// tool with a real gopls, when it is installed.
func TestEditShowsGoplsError(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls is not installed")
	}
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "go.mod"), []byte("module example.com/edit\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "main.go"), []byte("package main\n\nfunc count() int { return 1 }\n\nfunc main() { _ = count() }\n"), 0o644)
	m := lsp.NewManager(env.Root, lsp.Options{})
	defer m.Stop()
	env.Diagnose, env.Warm, env.Code = m.Diagnose, m.Warm, m.Query

	run(t, env, ReadFile{}, map[string]any{"file_path": "main.go"}) // starts gopls in the background
	deadline := time.Now().Add(30 * time.Second)
	for len(m.Running()) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	// Give a cold gopls time to load the module before the edit.
	if a, err := m.Query(context.Background(), lsp.Query{Action: "diagnostics", Path: filepath.Join(env.Root, "main.go")}); err != nil || a.Count != 0 {
		t.Fatalf("before the edit: %+v %v", a, err)
	}

	r := run(t, env, Edit{}, map[string]any{"file_path": "main.go", "old_string": "return 1", "new_string": `return "one"`})
	t.Logf("%s\n%s", r.Display, r.Content)
	if r.IsError || !strings.Contains(r.Content, "main.go:3:27 error: cannot use \"one\"") || !strings.HasSuffix(r.Display, "· 1 problem") {
		t.Fatalf("edit: %+v", r)
	}
	r = run(t, env, Edit{}, map[string]any{"file_path": "main.go", "old_string": `return "one"`, "new_string": "return 1"})
	if r.IsError || !strings.HasSuffix(r.Display, "· no problems") {
		t.Fatalf("fix: %+v", r)
	}
}

func TestReadRefusesBinaryWithNoNULInTheFirstLine(t *testing.T) {
	env := newEnv(t)
	// A first line of plain bytes, then data with NUL bytes, as in many
	// compressed or random files.
	b := append([]byte("\xff\xfe\x81 header\n"), bytes.Repeat([]byte{0x9c, 0x00, 0xe3, '\n'}, 500)...)
	os.WriteFile(filepath.Join(env.Root, "blob.dat"), b, 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "blob.dat"})
	if !r.IsError || !strings.Contains(r.Content, "binary") {
		t.Fatalf("binary data must not be sent as text: %.120q", r.Content)
	}
	os.WriteFile(filepath.Join(env.Root, "ok.txt"), []byte("one\ntwo\n"), 0o644)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "ok.txt"}); r.IsError || !strings.Contains(r.Content, "two") {
		t.Fatalf("text: %+v", r)
	}
}
