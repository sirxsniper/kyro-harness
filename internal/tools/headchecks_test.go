package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// try_checks at head runs the project's check scripts, which are untracked
// while the plan is written and so missing from the last commit: each run
// copies them in as they are in the project, links left out.
func TestTryChecksHeadHasTheCheckScripts(t *testing.T) {
	env := newEnv(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", env.Root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	checks := filepath.Join(env.Root, ".kyro", "checks")
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(checks, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(checks, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("committed\n"), 0o644)
	write("committed.sh", "exit 0\n", 0o644)
	git("add", "a.txt", ".kyro/checks/committed.sh")
	git("commit", "-q", "-m", "one")
	write("fails.sh", "exit 1\n", 0o644)
	write("sub/passes.sh", "#!/bin/sh\nexit 0\n", 0o755)
	write("committed.sh", "exit 3\n", 0o644) // the project's version is the one agreed
	outside := filepath.Join(t.TempDir(), "outside.sh")
	os.WriteFile(outside, []byte("exit 0\n"), 0o755)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(checks, "link.sh")); err != nil {
			t.Fatal(err)
		}
	}

	r := run(t, env, TryChecks{}, map[string]any{"where": "head", "checks": []any{
		"sh .kyro/checks/fails.sh", "sh .kyro/checks/sub/passes.sh", "sh .kyro/checks/committed.sh", "grep -q committed a.txt",
	}})
	if r.IsError || strings.Contains(strings.ToLower(r.Content), "open") {
		t.Fatalf("the scripts are in the copy: %+v", r)
	}
	for _, want := range []string{"exit 1  sh .kyro/checks/fails.sh", "exit 0  sh .kyro/checks/sub/passes.sh", "exit 3  sh .kyro/checks/committed.sh", "exit 0  grep -q committed a.txt"} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("missing %q in:\n%s", want, r.Content)
		}
	}
	head := filepath.Join(ScratchDir(env), HeadCopyName, ".kyro", "checks")
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(head, "sub", "passes.sh")); err != nil || fi.Mode().Perm()&0o100 == 0 {
			t.Fatalf("the mode is kept: %v %v", fi, err)
		}
		if _, err := os.Lstat(filepath.Join(head, "link.sh")); err == nil {
			t.Fatal("a link is not copied")
		}
	}

	// The copy of the commit is reused; the scripts follow the project.
	os.Remove(filepath.Join(checks, "fails.sh"))
	r = run(t, env, TryChecks{}, map[string]any{"where": "head", "checks": []any{"test ! -e .kyro/checks/fails.sh", "test -e .kyro/checks/committed.sh"}})
	if r.IsError || !strings.Contains(r.Content, "2 of 2 checks exited 0") {
		t.Fatalf("a script deleted from the project is gone from the copy: %+v", r)
	}
}
