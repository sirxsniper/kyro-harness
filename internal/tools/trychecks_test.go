package tools

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	if r.IsError || !strings.Contains(r.Content, "In the project: 1 of 2 checks exited 0") || !strings.Contains(r.Content, "exit 1  grep -q committed a.txt") || r.Display != "1 of 2 exited 0" {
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

// The clean copy of the last commit keeps the links that lead inside it and
// none that lead out, however they get there: a chain a -> ., b -> a/..,
// c -> b/.. where each looks inside by itself climbs one folder per link.
func TestHeadCopyLinksStayInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	dir := filepath.Join(t.TempDir(), "scratch", "head")
	os.MkdirAll(dir, 0o755)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	file := func(name, text string) {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(text))})
		tw.Write([]byte(text))
	}
	link := func(name, to string) {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: to})
	}
	file("README.md", "readme\n")
	file("pkg/a/main.go", "package a\n")
	link("pkg/a/README.md", "../../README.md")
	link("docs", "pkg/a")
	link("etc", "/etc")
	link("up", "../..")
	link("a", ".")
	prev := "a"
	for _, n := range []string{"b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		link(n, prev+"/..")
		prev = n
	}
	link("x", "y/..") // y comes later
	link("y", ".")
	link("docs/inner", "main.go") // inside a linked folder
	tw.Close()
	if err := extractTar(&buf, dir); err != nil {
		t.Fatal(err)
	}

	real, _ := filepath.EvalSymlinks(dir)
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		if to, err := filepath.EvalSymlinks(p); err == nil && to != real && !strings.HasPrefix(to, real+string(filepath.Separator)) {
			t.Errorf("%s leads out of the copy, to %s", Rel(dir, p), to)
		}
		return nil
	})
	for _, n := range []string{"pkg/a/README.md", "docs", "a", "y"} {
		if fi, err := os.Lstat(filepath.Join(dir, n)); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s leads inside the copy and must be kept", n)
		}
	}
	for _, n := range []string{"etc", "up", "b", "x", "docs/inner"} {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			t.Errorf("%s must not be made", n)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "docs", "README.md")); err != nil || string(b) != "readme\n" {
		t.Errorf("links through links inside the copy work: %q %v", b, err)
	}
}
