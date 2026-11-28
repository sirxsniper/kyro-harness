package tools

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
)

// The reason a file operation failed leaves out the path the system gives
// with it, which on Windows is the native form with backslashes: the
// message names the file already, in the model's form.
func TestSysReasonLeavesOutThePath(t *testing.T) {
	native := `C:\Users\x\notes\missing.js`
	why := errors.New("The system cannot find the file specified.")
	cases := []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "CreateFile", Path: native, Err: why}, why.Error()},
		{&os.LinkError{Op: "rename", Old: native, New: `C:\Users\x\notes\b.js`, Err: why}, why.Error()},
		{errors.New("disk full"), "disk full"},
	}
	for _, c := range cases {
		if got := sysReason(c.err); got != c.want {
			t.Errorf("sysReason(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	root := `D:\test`
	p := "C:/Users/x/notes/missing.js"
	r := cannotRead(root, p, &fs.PathError{Op: "CreateFile", Path: native, Err: why})
	if want := Rel(root, p) + " cannot be read: The system cannot find the file specified."; !r.IsError || r.Content != want || strings.Contains(r.Content, `\`) {
		t.Fatalf("read: %q, want %q", r.Content, want)
	}
	if r := cannotRead(root, p, &fs.PathError{Op: "CreateFile", Path: native, Err: fs.ErrNotExist}); r.Content != Rel(root, p)+" does not exist" {
		t.Fatalf("a missing file: %q", r.Content)
	}
	if r := cannotWrite(root, p, &fs.PathError{Op: "open", Path: native, Err: errors.New("Access is denied.")}); r.Content != Rel(root, p)+" cannot be written: Access is denied." {
		t.Fatalf("write: %q", r.Content)
	}
}

// A file tool that fails starts with the file's path and names it once,
// relative inside the project; the system's own copy of it is left out.
func TestFileToolFailuresNameThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	env := &Env{Root: root, State: NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	env.Code = func(context.Context, lsp.Query) (lsp.Answer, error) { return lsp.Answer{}, nil }
	outside := filepath.Join(home, "notes", "missing.js")
	cases := []struct {
		tool Tool
		args map[string]any
		want string
	}{
		{ReadFile{}, map[string]any{"file_path": "src/missing.js"}, "src/missing.js does not exist"},
		{ReadFile{}, map[string]any{"file_path": outside}, filepath.ToSlash(outside) + " does not exist"},
		{LSP{}, map[string]any{"action": "symbols", "file_path": "src/missing.go"}, "src/missing.go does not exist"},
		{GrepSearch{}, map[string]any{"pattern": "tick", "path": "src/nope"}, "src/nope does not exist; give a folder"},
	}
	for _, c := range cases {
		r := run(t, env, c.tool, c.args)
		if !r.IsError || !strings.HasPrefix(r.Content, c.want) {
			t.Errorf("%s: %q, want it to start %q", c.tool.Name(), r.Content, c.want)
		}
		name := filepath.Base(str(c.args, "file_path") + str(c.args, "path"))
		if strings.Count(r.Content, name) != 1 || strings.Contains(r.Content, filepath.Join(root, "src")) {
			t.Errorf("%s: the path once, relative in the project: %q", c.tool.Name(), r.Content)
		}
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // a read-only folder still takes a write there
	}
	ro := filepath.Join(home, "ro")
	os.MkdirAll(ro, 0o755)
	os.Chmod(ro, 0o555)
	defer os.Chmod(ro, 0o755)
	for _, p := range []string{filepath.Join(ro, "x.js"), filepath.Join(ro, "sub", "x.js")} {
		r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "x\n"})
		want := filepath.ToSlash(p) + " cannot be written: "
		if !r.IsError || !strings.HasPrefix(r.Content, want) || !strings.HasSuffix(r.Content, "permission denied") || strings.Count(r.Content, "x.js") != 1 {
			t.Errorf("write: %q, want it to start %q and end with the system's reason", r.Content, want)
		}
	}
}
