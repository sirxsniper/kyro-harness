package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// variantRepo makes a git project with a shell function and a test of it,
// and returns its env and the check that runs the test. Each run of the
// check adds a line to $KYRO_TMP/runs.
func variantRepo(t *testing.T) (*Env, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the checks are shell scripts")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	env := newEnv(t)
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(env.Root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("calc.sh", "# adds two numbers\nadd() { echo $(( $1 + $2 )); }\n")
	write("test.sh", ". ./calc.sh\ngot=$(add 2 3)\n[ \"$got\" = 5 ] || { echo \"FAIL: add 2 3 gave $got, want 5\"; exit 1; }\necho ok\n")
	write(".gitignore", "build/\n")
	gitIn(t, env.Root, "init", "-q")
	gitIn(t, env.Root, "add", ".")
	gitIn(t, env.Root, "commit", "-q", "-m", "one")
	return env, `echo run >> "$KYRO_TMP/runs"; sh test.sh`
}

// treeHash is a digest of every file of the project but .git, with its
// path and mode.
func treeHash(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	var paths []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		paths = append(paths, p)
		return nil
	})
	sort.Strings(paths)
	for _, p := range paths {
		fi, _ := os.Lstat(p)
		h.Write([]byte(p + "\x00" + fi.Mode().String() + "\x00"))
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			h.Write(b)
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			to, _ := os.Readlink(p)
			h.Write([]byte(to))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func runsOf(t *testing.T, env *Env) int {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(ScratchDir(env), "runs"))
	return strings.Count(string(b), "run\n")
}

func TestVariantsCaughtAndSurvived(t *testing.T) {
	env, check := variantRepo(t)
	before := treeHash(t, env.Root)
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": []any{
		map[string]any{"name": "minus", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
		map[string]any{"name": "comment", "file_path": filepath.Join(env.Root, "calc.sh"), "old_string": "# adds", "new_string": "# sums"},
	}})
	if r.IsError {
		t.Fatal(r.Content)
	}
	for _, want := range []string{
		"In fresh copies of the project: 1 of 2 planted bugs caught. The project was not touched. This verifies nothing; verify does.",
		"caught    minus     " + check + " exit 1 · FAIL: add 2 3 gave -1, want 5\n",
		"SURVIVED  comment   the check exited 0: no check notices this change",
	} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("%q is not in:\n%s", want, r.Content)
		}
	}
	if r.Display != "2 planted · 1 caught · 1 survived" {
		t.Fatalf("display: %q", r.Display)
	}
	if got := treeHash(t, env.Root); got != before {
		t.Fatal("the project changed")
	}
	if n := runsOf(t, env); n != 3 {
		t.Fatalf("the check ran %d times, want once unchanged and once per bug", n)
	}
	// The unchanged copy is kept and named; the planted ones are gone.
	copies, _ := filepath.Glob(filepath.Join(ScratchDir(env), CopyName+"-*"))
	if len(copies) != 1 || !strings.Contains(r.Content, "The unchanged copy, where the check exited 0, is at "+copies[0]+".") {
		t.Fatalf("copies left %v:\n%s", copies, r.Content)
	}
	if b, _ := os.ReadFile(filepath.Join(copies[0], "calc.sh")); !strings.Contains(string(b), "$1 + $2") || !strings.Contains(string(b), "# adds") {
		t.Fatalf("the kept copy is unchanged: %s", b)
	}
}

// With no planted change the checks must pass, or no outcome would mean
// anything: the call stops before any bug is planted.
func TestVariantsNeedPassingChecksFirst(t *testing.T) {
	env, check := variantRepo(t)
	os.WriteFile(filepath.Join(env.Root, "calc.sh"), []byte("add() { echo 0; }\n"), 0o644)
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": []any{
		map[string]any{"name": "zero", "file_path": "calc.sh", "old_string": "echo 0", "new_string": "echo 1"},
	}})
	if !r.IsError || !strings.HasPrefix(r.Content, "the checks fail with no planted change: fix that first (output below).") || !strings.Contains(r.Content, "FAIL: add 2 3 gave 0") {
		t.Fatalf("a failing baseline: %+v", r)
	}
	if n := runsOf(t, env); n != 1 {
		t.Fatalf("the check ran %d times; only the unchanged copy may run", n)
	}
}

// Every variant is checked before anything runs.
func TestVariantsCheckedBeforeAnythingRuns(t *testing.T) {
	env, check := variantRepo(t)
	os.MkdirAll(filepath.Join(env.Root, "node_modules", "pkg"), 0o755)
	os.WriteFile(filepath.Join(env.Root, "node_modules", "pkg", "index.js"), []byte("module.exports = 1\n"), 0o644)
	link := filepath.Join(ScratchDir(env), "proj")
	if err := os.Symlink(env.Root, link); err != nil {
		t.Fatal(err)
	}
	before := treeHash(t, env.Root)
	good := map[string]any{"name": "ok", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 * $2"}
	for _, c := range []struct {
		v    map[string]any
		want string
	}{
		{map[string]any{"name": "twice", "file_path": "calc.sh", "old_string": "$", "new_string": "%"}, "variant twice: old_string is not in calc.sh exactly once"},
		{map[string]any{"name": "absent", "file_path": "calc.sh", "old_string": "nothing like this", "new_string": "x"}, "variant absent: old_string is not in calc.sh exactly once"},
		{map[string]any{"name": "dep", "file_path": "node_modules/pkg/index.js", "old_string": "1", "new_string": "2"}, "variant dep: node_modules/pkg/index.js leads out of the copy through a link"},
		{map[string]any{"name": "scratch", "file_path": filepath.Join(link, "calc.sh"), "old_string": "$1 + $2", "new_string": "$1 - $2"}, "is not a file inside the project"},
		{map[string]any{"name": "up", "file_path": "../calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"}, `without ".."`},
		{map[string]any{"name": "same", "file_path": "calc.sh", "old_string": "$1", "new_string": "$1"}, "nothing is planted"},
	} {
		r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": []any{good, c.v}})
		if !r.IsError || !strings.Contains(r.Content, c.want) || !strings.Contains(r.Content, "nothing was run") {
			t.Fatalf("%v: %+v", c.v["name"], r)
		}
	}
	if n := runsOf(t, env); n != 0 {
		t.Fatalf("a check ran %d times", n)
	}
	if got := treeHash(t, env.Root); got != before {
		t.Fatal("the project changed")
	}
	if copies, _ := filepath.Glob(filepath.Join(ScratchDir(env), CopyName+"-*")); len(copies) != 0 {
		t.Fatalf("refused calls leave no copy: %v", copies)
	}
	if r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "where": "head", "variants": []any{good}}); !r.IsError || !strings.Contains(r.Content, "leave where out") {
		t.Fatalf("variants elsewhere than a fresh copy: %+v", r)
	}
	many := []any{}
	for i := 0; i < 9; i++ {
		many = append(many, good)
	}
	if r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": many}); !r.IsError || !strings.Contains(r.Content, "at most 8") {
		t.Fatalf("nine variants: %+v", r)
	}
}

// A fresh copy holds what git lists, untracked check scripts included, and
// none of what it ignores, nor __pycache__ even where nothing ignores it;
// the dependency folders are reached through links. A tracked file is
// copied wherever it is, even in a folder named like a build folder.
func TestProjectCopyHoldsWhatGitLists(t *testing.T) {
	env, _ := variantRepo(t)
	for rel, text := range map[string]string{
		"internal/target/target.go":     "package target\n",
		".idea/runConfigurations/a.xml": "<a/>\n",
		"pkg/__pycache__/m.cpython.pyc": "tracked cache\n",
	} {
		p := filepath.Join(env.Root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	gitIn(t, env.Root, "add", ".")
	gitIn(t, env.Root, "commit", "-q", "-m", "two")
	for rel, text := range map[string]string{
		"target/debug/out":             "untracked build output\n",
		".kyro/checks/c.sh":            "exit 0\n",
		"notes.txt":                    "untracked\n",
		"build/out.bin":                "ignored\n",
		"__pycache__/calc.cpython.pyc": "cache\n",
		"node_modules/pkg/index.js":    "module.exports = 1\n",
	} {
		p := filepath.Join(env.Root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	os.Chmod(filepath.Join(env.Root, "test.sh"), 0o755)
	r := run(t, env, TryChecks{}, map[string]any{"where": "copy", "checks": []any{
		"test -x test.sh && test -f notes.txt && sh .kyro/checks/c.sh",
		"test ! -e build && test ! -e __pycache__ && test ! -e pkg/__pycache__ && test ! -e target",
		"test -L node_modules && test -f node_modules/pkg/index.js",
		"test -f internal/target/target.go && test -f .idea/runConfigurations/a.xml",
	}})
	if r.IsError || !strings.Contains(r.Content, "In a fresh copy of the project at ") || !strings.Contains(r.Content, ": 4 of 4 checks exited 0") {
		t.Fatalf("copy: %+v", r)
	}
	// Each call makes its own.
	run(t, env, TryChecks{}, map[string]any{"where": "copy", "checks": []any{"true"}})
	if copies, _ := filepath.Glob(filepath.Join(ScratchDir(env), CopyName+"-*")); len(copies) != 2 {
		t.Fatalf("two calls, two copies: %v", copies)
	}
}

// Outside a git repository the copy is every file but the folders search
// tools skip.
func TestProjectCopyWithoutGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checks are shell commands")
	}
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(env.Root, ".pytest_cache"), 0o755)
	os.WriteFile(filepath.Join(env.Root, ".pytest_cache", "x"), []byte("x\n"), 0o644)
	r := run(t, env, TryChecks{}, map[string]any{"where": "copy", "checks": []any{"test -f a.txt && test ! -e .pytest_cache"}})
	if r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("copy: %+v", r)
	}
}

// After 15 minutes no more planted bugs start, and Esc stops the rest:
// those not run say so, and none is counted as caught.
func TestVariantsBoundAndStop(t *testing.T) {
	env, check := variantRepo(t)
	variants := []any{
		map[string]any{"name": "a", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
		map[string]any{"name": "b", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 * $2"},
		map[string]any{"name": "c", "file_path": "calc.sh", "old_string": "# adds", "new_string": "# sums"},
	}
	// The clock reads the start, then once before each bug: the second
	// bug starts 16 minutes in.
	start := time.Now()
	reads := 0
	tryNow = func() time.Time {
		reads++
		if reads > 2 {
			return start.Add(16 * time.Minute)
		}
		return start
	}
	t.Cleanup(func() { tryNow = time.Now })
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{check}, "variants": variants})
	if r.IsError || !strings.Contains(r.Content, "caught    a   ") || strings.Count(r.Content, "not run   ") != 2 || !strings.Contains(r.Content, "its limit; plant it again in a call of its own") {
		t.Fatalf("bound: %+v", r)
	}
	if r.Display != "3 planted · 1 caught · 0 survived · 2 not run" {
		t.Fatalf("display: %q", r.Display)
	}
	tryNow = time.Now

	// Esc while the first planted bug's check runs.
	marker := filepath.Join(ScratchDir(env), "planted-running")
	slow := `if grep -q '\$1 - \$2' calc.sh; then touch "` + marker + `"; sleep 30; fi; sh test.sh`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Result, 1)
	go func() {
		done <- TryChecks{}.Run(ctx, env, map[string]any{"checks": []any{slow}, "variants": variants})
	}()
	deadline := time.Now().Add(time.Minute)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the planted bug's check never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	r = <-done
	if strings.Contains(r.Content, "caught ") || strings.Count(r.Content, "not run   ") != 3 || !strings.Contains(r.Content, "the call was stopped while its checks ran") {
		t.Fatalf("stopped: %+v", r)
	}
}

// A project inside a repository that ignores it (a home folder kept as a
// dotfiles repository, an ignored folder of another project) is copied as
// it is outside a repository: git lists nothing of it.
func TestProjectCopyInsideARepositoryThatIgnoresIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checks are shell scripts")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	home := t.TempDir()
	gitIn(t, home, "init", "-q")
	os.WriteFile(filepath.Join(home, ".gitignore"), []byte("*\n!.gitignore\n"), 0o644)
	root := filepath.Join(home, "code", "app")
	os.MkdirAll(filepath.Join(root, ".pytest_cache"), 0o755)
	os.WriteFile(filepath.Join(root, ".pytest_cache", "x"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(root, "calc.sh"), []byte("add() { echo $(( $1 + $2 )); }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "test.sh"), []byte(". ./calc.sh\ngot=$(add 2 3)\n[ \"$got\" = 5 ] || { echo \"FAIL: add 2 3 gave $got, want 5\"; exit 1; }\n"), 0o644)
	env := &Env{Root: root, State: NewState(), TmpDir: t.TempDir(), MemDir: filepath.Join(t.TempDir(), "mem")}
	before := treeHash(t, root)
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"sh test.sh"}, "variants": []any{
		map[string]any{"name": "minus", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
	}})
	if r.IsError || r.Display != "1 planted · 1 caught · 0 survived" || !strings.Contains(r.Content, "FAIL: add 2 3 gave -1, want 5") {
		t.Fatalf("variants: %+v", r)
	}
	r = run(t, env, TryChecks{}, map[string]any{"where": "copy", "checks": []any{"sh test.sh && test ! -e .pytest_cache"}})
	if r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("copy: %+v", r)
	}
	if got := treeHash(t, root); got != before {
		t.Fatal("the project changed")
	}
}
