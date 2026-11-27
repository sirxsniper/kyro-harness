package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A reviewer, critic or explorer writes throwaway scripts under $KYRO_TMP
// with write_file and edit, and nothing anywhere else: their work changes
// nothing in the project, and leaves it as verified as it was.
func TestReadOnlyRolesWriteOnlyScratch(t *testing.T) {
	for _, role := range []string{"reviewer", "critic", "explorer"} {
		env := newEnv(t)
		env.Sub = role
		env.State.MarkVerified("tree", "checks passed")
		p := filepath.Join(ScratchDir(env), "p.py")
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "print(1)\n"}); r.IsError {
			t.Fatalf("%s: scratch write: %s", role, r.Content)
		}
		if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "print(1)", "new_string": "print(2)"}); r.IsError {
			t.Fatalf("%s: scratch edit: %s", role, r.Content)
		}
		if b, _ := os.ReadFile(p); string(b) != "print(2)\n" {
			t.Fatalf("%s: %q", role, b)
		}
		if env.State.Unverified() || len(env.State.ChangedFiles()) != 0 {
			t.Fatalf("%s: scratch writes changed the proof: %v", role, env.State.ChangedFiles())
		}

		want := "the " + role + " changes nothing in the project; write throwaway files under $KYRO_TMP"
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": "notes/x.py", "content": "x\n"}); !r.IsError || r.Content != want {
			t.Fatalf("%s: a project write: %+v", role, r)
		}
		os.WriteFile(filepath.Join(env.Root, "a.py"), []byte("x = 1\n"), 0o644)
		run(t, env, ReadFile{}, map[string]any{"file_path": "a.py"})
		if r := run(t, env, Edit{}, map[string]any{"file_path": "a.py", "old_string": "x = 1", "new_string": "x = 2"}); !r.IsError || r.Content != want {
			t.Fatalf("%s: a project edit: %+v", role, r)
		}
		if r := run(t, env, Edit{}, map[string]any{"file_path": "new.py", "old_string": "", "new_string": "x\n"}); !r.IsError || r.Content != want {
			t.Fatalf("%s: a new project file through edit: %+v", role, r)
		}
		link := filepath.Join(ScratchDir(env), "proj")
		if err := os.Symlink(env.Root, link); err != nil {
			t.Skipf("no links here: %v", err)
		}
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": filepath.Join(link, "b.py"), "content": "x\n"}); !r.IsError || r.Content != want {
			t.Fatalf("%s: through a scratch link into the project: %+v", role, r)
		}
		if _, err := os.Stat(filepath.Join(env.Root, "b.py")); err == nil || !strings.Contains(want, role) {
			t.Fatalf("%s: the project file was written", role)
		}
		if b, _ := os.ReadFile(filepath.Join(env.Root, "a.py")); string(b) != "x = 1\n" || env.State.Unverified() {
			t.Fatalf("%s: the project changed", role)
		}
	}
	// Other agents write the project as before.
	env := newEnv(t)
	env.Sub = "builder"
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "a.py", "content": "x\n"}); r.IsError || !env.State.Unverified() {
		t.Fatalf("a builder: %+v", r)
	}
}
