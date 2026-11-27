package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// headRepo makes a project with one commit and an untracked check script,
// runs try_checks at head once so the copy exists, and returns the project's
// script and the copy's folder.
func headRepo(t *testing.T) (*Env, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("links need extra rights on Windows")
	}
	env := newEnv(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", env.Root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("a\n"), 0o644)
	git("add", "a.txt")
	git("commit", "-q", "-m", "one")
	script := filepath.Join(env.Root, ".kyro", "checks", "c.sh")
	os.MkdirAll(filepath.Dir(script), 0o755)
	if err := os.WriteFile(script, []byte("exit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, env, TryChecks{}, map[string]any{"where": "head", "checks": []any{"sh .kyro/checks/c.sh"}}); r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("first run: %+v", r)
	}
	return env, script, filepath.Join(ScratchDir(env), HeadCopyName)
}

// afterRun runs try_checks at head again and checks that the project's
// script is still there and the copy holds it in a plain folder.
func afterRun(t *testing.T, env *Env, script, head string) {
	t.Helper()
	r := run(t, env, TryChecks{}, map[string]any{"where": "head", "checks": []any{"sh .kyro/checks/c.sh"}})
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("the project's check script is still there: %v", err)
	}
	if r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("the script runs in the copy: %+v", r)
	}
	for _, p := range []string{head, filepath.Join(head, ".kyro"), filepath.Join(head, ".kyro", "checks")} {
		if fi, err := os.Lstat(p); err != nil || fi.Mode().Type() != os.ModeDir {
			t.Fatalf("%s is a plain folder: %v %v", p, fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(head, ".kyro", "checks", "c.sh")); err != nil {
		t.Fatalf("the copy has the script: %v", err)
	}
}

// Commands run in the copy can turn its .kyro into a link to the project's
// own .kyro: the next run takes the link away, never what it leads to.
func TestTryChecksHeadKyroLinkedToTheProject(t *testing.T) {
	env, script, head := headRepo(t)
	kyro := filepath.Join(head, ".kyro")
	if err := os.RemoveAll(kyro); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(env.Root, ".kyro"), kyro); err != nil {
		t.Fatal(err)
	}
	afterRun(t, env, script, head)
}

// Nor is a folder anywhere else emptied or written to, whether the copy's
// .kyro or its checks folder leads there.
func TestTryChecksHeadLinksLeadingOutside(t *testing.T) {
	for _, linked := range []string{".kyro", filepath.Join(".kyro", "checks")} {
		env, script, head := headRepo(t)
		outside := t.TempDir()
		keep := filepath.Join(outside, "checks", "keep.txt")
		os.MkdirAll(filepath.Dir(keep), 0o755)
		os.WriteFile(keep, []byte("keep\n"), 0o644)
		p := filepath.Join(head, linked)
		os.RemoveAll(p)
		to := outside
		if linked != ".kyro" {
			to = filepath.Join(outside, "checks")
		}
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
		afterRun(t, env, script, head)
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s: the outside file is kept: %v", linked, err)
		}
		if _, err := os.Stat(filepath.Join(outside, "checks", "c.sh")); err == nil {
			t.Fatalf("%s: nothing is written outside", linked)
		}
	}
}

// A .kyro that has become a file is a folder again on the next run.
func TestTryChecksHeadKyroMadeAFile(t *testing.T) {
	env, script, head := headRepo(t)
	kyro := filepath.Join(head, ".kyro")
	os.RemoveAll(kyro)
	if err := os.WriteFile(kyro, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	afterRun(t, env, script, head)
}

// The copy itself swapped for a link to a folder that looks like a copy of
// the last commit is made again, and that folder is left as it was.
func TestTryChecksHeadCopyMadeALink(t *testing.T) {
	env, script, head := headRepo(t)
	mark, err := os.ReadFile(filepath.Join(head, ".kyro-head"))
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, ".kyro-head"), mark, 0o644)
	keep := filepath.Join(outside, ".kyro", "checks", "keep.txt")
	os.MkdirAll(filepath.Dir(keep), 0o755)
	os.WriteFile(keep, []byte("keep\n"), 0o644)
	os.RemoveAll(head)
	if err := os.Symlink(outside, head); err != nil {
		t.Fatal(err)
	}
	afterRun(t, env, script, head)
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the outside file is kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, ".kyro", "checks", "c.sh")); err == nil {
		t.Fatal("nothing is written outside")
	}
	if _, err := os.Stat(filepath.Join(head, "a.txt")); err != nil {
		t.Fatalf("the copy is made again from the commit: %v", err)
	}
}
