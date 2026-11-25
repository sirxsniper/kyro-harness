package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// try_checks reports each exit code where it was asked to run: the project,
// a clean copy of the last commit, or a copy in the scratch folder; it
// verifies nothing.
func TestTryChecks(t *testing.T) {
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
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("committed\n"), 0o644)
	git("add", "a.txt")
	git("commit", "-q", "-m", "one")
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("changed\n"), 0o644)

	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"grep -q changed a.txt", "grep -q committed a.txt"}})
	if r.IsError || !strings.Contains(r.Content, "In the project: 1 of 2 checks exited 0") || !strings.Contains(r.Content, "exit 1  grep -q committed a.txt") || r.Display != "1 of 2 exited 0 · the project" {
		t.Fatalf("project: %+v", r)
	}
	r = run(t, env, TryChecks{}, map[string]any{"checks": []any{"grep -q committed a.txt"}, "where": "head"})
	if r.IsError || !strings.Contains(r.Content, "In a clean copy of the last commit: 1 of 1 check exited 0") {
		t.Fatalf("head: %+v", r)
	}
	copyDir := filepath.Join(ScratchDir(env), "copy")
	os.MkdirAll(copyDir, 0o755)
	os.WriteFile(filepath.Join(copyDir, "a.txt"), []byte("patched\n"), 0o644)
	r = run(t, env, TryChecks{}, map[string]any{"checks": "[\"grep -q patched a.txt\"]", "where": "$KYRO_TMP/copy"})
	if r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("copy: %+v", r)
	}
	if r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"true"}, "where": env.Root}); !r.IsError || !strings.Contains(r.Content, "is not") {
		t.Fatalf("outside the scratch folder: %+v", r)
	}
	if env.State.PassedSince(time.Time{}) {
		t.Fatal("try_checks proves nothing")
	}
}
