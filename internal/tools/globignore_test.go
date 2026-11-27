package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAll(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// In a repository whose build output and coverage are git-ignored, glob
// finds the sources, not the hundreds of ignored files; hidden folders
// still match, and the ignored files come back when nothing else does.
func TestGlobLeavesOutIgnoredFiles(t *testing.T) {
	env := newEnv(t)
	files := map[string]string{
		".gitignore":               "dist/\ncoverage/\n",
		".github/workflows/ci.yml": "on: push\n",
	}
	for i := 0; i < 5; i++ {
		files[fmt.Sprintf("src/m%d.js", i)] = "x\n"
	}
	for i := 0; i < 150; i++ {
		files[fmt.Sprintf("dist/assets/b%d.js", i)] = "x\n"
		files[fmt.Sprintf("coverage/lcov/c%d.js", i)] = "x\n"
	}
	writeAll(t, env.Root, files)
	os.MkdirAll(filepath.Join(env.Root, ".git"), 0o755)

	r := run(t, env, Glob{}, map[string]any{"pattern": "**/*.js"})
	if r.IsError || r.Display != "**/*.js · 5 files" || strings.Contains(r.Content, "dist/") || strings.Contains(r.Content, "coverage/") {
		t.Fatalf("sources only: %+v", r)
	}
	if r := run(t, env, Glob{}, map[string]any{"pattern": "**/*.yml"}); !strings.Contains(r.Content, filepath.FromSlash(".github/workflows/ci.yml")) {
		t.Fatalf("hidden folders match: %+v", r)
	}
	r = run(t, env, Glob{}, map[string]any{"pattern": "dist/**/*.js"})
	if !strings.HasPrefix(r.Content, "No tracked files match; these git-ignored ones do:\n") || strings.Count(r.Content, filepath.FromSlash("dist/assets/b")) != 100 || !strings.Contains(r.Content, "[50 more not shown") {
		t.Fatalf("ignored files when nothing else matches: %+v", r)
	}
	if r.Display != "dist/**/*.js · 150 git-ignored files" {
		t.Fatalf("display: %q", r.Display)
	}
	if r := run(t, env, Glob{}, map[string]any{"pattern": "**/*.rs"}); r.Content != "No files match **/*.rs" {
		t.Fatalf("no match at all: %+v", r)
	}
	// Caches of Python and Gradle tools are skipped outside git too.
	writeAll(t, env.Root, map[string]string{".tox/py/x.py": "", ".mypy_cache/a.py": "", ".pytest_cache/b.py": "", ".ruff_cache/c.py": "", ".gradle/d.py": "", "app.py": ""})
	if r := run(t, env, Glob{}, map[string]any{"pattern": "**/*.py"}); r.Display != "**/*.py · 1 file" {
		t.Fatalf("caches: %+v", r)
	}
}

// read_file on a folder lists it, folders first, and marks nothing read.
func TestReadFileListsAFolder(t *testing.T) {
	env := newEnv(t)
	writeAll(t, env.Root, map[string]string{
		".gitignore":        "dist/\n*.log\n",
		"src/a.go":          "package a\n",
		"README.md":         strings.Repeat("x", 4200),
		"debug.log":         "x\n",
		"dist/out.js":       "x\n",
		"node_modules/x.js": "x\n",
		".github/ci.yml":    "x\n",
	})
	os.MkdirAll(filepath.Join(env.Root, ".git"), 0o755)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "."})
	if r.IsError {
		t.Fatal(r.Content)
	}
	want := "./ is a folder holding 4 entries:\n.github/\nsrc/\n.gitignore  12 B\nREADME.md  4.2 KB\n[4 left out: folders search tools skip, and git-ignored files]\n"
	if r.Content != want {
		t.Fatalf("got\n%s\nwant\n%s", r.Content, want)
	}
	if r.Display != ". · folder · 4 entries" {
		t.Fatalf("display %q", r.Display)
	}
	if read, _ := env.State.ReadUnchanged(filepath.Join(env.Root, "README.md")); read {
		t.Fatal("a listing reads no file")
	}
	many := map[string]string{}
	for i := 0; i < 230; i++ {
		many[fmt.Sprintf("big/f%03d.txt", i)] = ""
	}
	writeAll(t, env.Root, many)
	r = run(t, env, ReadFile{}, map[string]any{"file_path": "big"})
	if !strings.Contains(r.Content, "big/ is a folder holding 230 entries:") || !strings.Contains(r.Content, "f199.txt  0 B\n[30 more not shown; use glob]") || strings.Contains(r.Content, "f200.txt") {
		t.Fatalf("a big folder: %s", r.Content[len(r.Content)-200:])
	}
}
