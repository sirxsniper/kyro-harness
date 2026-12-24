package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A path is shown in one form: relative inside the project, and elsewhere
// with forward slashes and the home folder as ~.
func TestShowPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "code", "city")
	other := t.TempDir()
	cases := []struct{ in, want string }{
		{"", ""},
		{"src/app.js", "src/app.js"},
		{"./src/app.js", "src/app.js"},
		{filepath.Join(root, "src", "app.js"), "src/app.js"},
		{filepath.Join(home, ".kyro", "tmp", "probe-sim.js"), "~/.kyro/tmp/probe-sim.js"},
		{"~/.kyro/tmp/probe-sim.js", "~/.kyro/tmp/probe-sim.js"},
		{home, "~"},
		{filepath.Join(root, "..", "notes.md"), "~/code/notes.md"},
		{filepath.Join(other, "x.go"), filepath.ToSlash(filepath.Join(other, "x.go"))},
	}
	for _, c := range cases {
		if got := ShowPath(root, c.in); got != c.want {
			t.Errorf("ShowPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// A name that only starts with two dots is inside.
	if got := ShowPath(root, "..config"); got != "..config" {
		t.Errorf("a name starting with dots: %q", got)
	}
}

// What the file tools show starts with the path in that form, so the line
// on screen can give it once; the model is still told the full path.
func TestFileToolsShowThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	env := &Env{Root: root, State: NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	p := filepath.Join(ScratchDir(env), "probe-sim.js")
	r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "a\nb\n"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	if want := "~/.kyro/tmp/scratch/probe-sim.js · new, +2 lines"; r.Display != want {
		t.Fatalf("write display: %q, want %q", r.Display, want)
	}
	if !strings.Contains(r.Content, filepath.ToSlash(p)) {
		t.Fatalf("the model gets the full path: %q", r.Content)
	}
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": p}); !strings.HasPrefix(r.Display, "~/.kyro/tmp/scratch/probe-sim.js · ") {
		t.Fatalf("read display: %q", r.Display)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "b", "new_string": "c"}); !strings.HasPrefix(r.Display, "~/.kyro/tmp/scratch/probe-sim.js  +1 -1") {
		t.Fatalf("edit display: %q", r.Display)
	}
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": filepath.Dir(p)}); !strings.HasPrefix(r.Display, "~/.kyro/tmp/scratch · folder") {
		t.Fatalf("folder display: %q", r.Display)
	}
	in := filepath.Join(root, "sim.js")
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": in, "content": "x\n"}); r.Display != "sim.js · new, +1 line" {
		t.Fatalf("a project file stays relative: %q", r.Display)
	}
}
