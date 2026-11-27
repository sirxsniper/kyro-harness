package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Each planted bug runs in a copy that no check has run in: nothing the
// unchanged run wrote (a marker, compiled bytecode) is in it, so a stale
// build can never hide a planted change.
func TestVariantsStartFromAnUntouchedCopy(t *testing.T) {
	env, _ := variantRepo(t)
	// The check fails wherever it has run before.
	check := `test ! -e .ran && touch .ran && sh test.sh`
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": []any{
		map[string]any{"name": "comment", "file_path": "calc.sh", "old_string": "# adds", "new_string": "# sums"},
		map[string]any{"name": "minus", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
	}})
	if r.IsError || r.Display != "2 planted · 1 caught · 1 survived" || !strings.Contains(r.Content, "SURVIVED  comment") || !strings.Contains(r.Content, "caught    minus") {
		t.Fatalf("a planted copy holds what the unchanged run wrote: %+v", r)
	}
	// The kept copy is the one the unchanged run used, and only it is left.
	copies, _ := filepath.Glob(filepath.Join(ScratchDir(env), CopyName+"-*"))
	if len(copies) != 1 || !strings.Contains(r.Content, " is at "+copies[0]+".") {
		t.Fatalf("copies left %v:\n%s", copies, r.Content)
	}
	if _, err := os.Stat(filepath.Join(copies[0], ".ran")); err != nil {
		t.Fatalf("the kept copy is where the unchanged run was: %v", err)
	}
}

// A same-size change to Python source, made within the second the unchanged
// run compiled it, is still caught: the planted copy has no bytecode to
// reuse.
func TestVariantsCatchASameSizePythonChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checks are shell commands")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 here")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "calc.py"), []byte("def add(a, b):\n    return a + b\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "test_calc.py"), []byte("import calc\nassert calc.add(2, 3) == 5, 'add(2, 3) != 5'\n"), 0o644)
	gitIn(t, env.Root, "init", "-q")
	gitIn(t, env.Root, "add", ".")
	gitIn(t, env.Root, "commit", "-q", "-m", "one")
	for i := 0; i < 3; i++ {
		r := run(t, env, TryChecks{}, map[string]any{"checks": []any{py + " test_calc.py"}, "variants": []any{
			map[string]any{"name": "minus", "file_path": "calc.py", "old_string": "a + b", "new_string": "a - b"},
		}})
		if r.IsError || r.Display != "1 planted · 1 caught · 0 survived" || !strings.Contains(r.Content, "AssertionError") {
			t.Fatalf("run %d: %+v", i+1, r)
		}
	}
	if _, err := os.Stat(filepath.Join(env.Root, "__pycache__")); err == nil {
		t.Fatal("the project was run in")
	}
}
