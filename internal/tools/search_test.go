package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// grepFiles runs the search without ripgrep and lists the files with a
// match, relative to base.
func grepFiles(t *testing.T, base, glob string) []string {
	t.Helper()
	lines, err := nativeGrep(context.Background(), grepQuery{pat: "secret"}, base, glob, 100)
	if err != nil {
		t.Fatalf("grep %s %q: %v", base, glob, err)
	}
	var files []string
	for _, l := range lines {
		drive := len(filepath.VolumeName(l)) // the ":" of C: ends no name
		f := l[:drive+strings.Index(l[drive:], ":")]
		if rel, err := filepath.Rel(base, f); err == nil && rel != "." {
			f = filepath.ToSlash(rel)
		}
		if !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	return files
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Without ripgrep, grep_search leaves out what ripgrep leaves out by
// default: hidden files and folders, and links.
func TestGrepFallbackSkipsHiddenFilesAndLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	home := t.TempDir()
	writeFiles(t, home, map[string]string{
		".ssh/id_ed25519":  "-----BEGIN OPENSSH PRIVATE KEY-----\nsecret key\n",
		".aws/credentials": "aws_secret_access_key=secret\n",
		".netrc":           "password secret\n",
		"notes.txt":        "a secret plan\n",
	})
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"private.txt": "secret outside\n"})
	os.Symlink(filepath.Join(outside, "private.txt"), filepath.Join(home, "link.txt"))
	os.Symlink(outside, filepath.Join(home, "linkdir"))

	for _, c := range []struct {
		base, glob string
		want       []string
	}{
		{home, "", []string{"notes.txt"}},
		{home, "id_*", nil},
		{home, "*", []string{"notes.txt"}},
		// A glob that names hidden files or folders, or a search of a
		// hidden folder itself, reaches them.
		{home, ".ssh/*", []string{".ssh/id_ed25519"}},
		{home, ".netrc", []string{".netrc"}},
		{filepath.Join(home, ".aws"), "", []string{"credentials"}},
		// A path given as a link is searched, under the name it was given.
		{filepath.Join(home, "linkdir"), "", []string{"private.txt"}},
		{filepath.Join(home, "link.txt"), "", []string{filepath.Join(home, "link.txt")}},
	} {
		if got := grepFiles(t, c.base, c.glob); !slices.Equal(got, c.want) {
			t.Errorf("grep %s glob %q: got %q, want %q", c.base, c.glob, got, c.want)
		}
	}
}

// Ignore files count as ripgrep counts them: .gitignore in a git repository
// (the rules of the folders above the search too), .ignore everywhere.
func TestGrepFallbackFollowsIgnoreFiles(t *testing.T) {
	proj := t.TempDir()
	os.Mkdir(filepath.Join(proj, ".git"), 0o755)
	writeFiles(t, proj, map[string]string{
		".git/info/exclude": "excluded.txt\n",
		".gitignore":        "# built\n*.log\n!keep.log\nbuild/\n/top.txt\n",
		"a.log":             "secret\n",
		"keep.log":          "secret\n",
		"build/out.txt":     "secret\n",
		"top.txt":           "secret\n",
		"excluded.txt":      "secret\n",
		"main.go":           "// secret\n",
		"sub/top.txt":       "secret\n",
		"sub/.gitignore":    "local.txt\n",
		"sub/local.txt":     "secret\n",
		"sub/build":         "a file called build: secret\n",
	})
	if got, want := grepFiles(t, proj, ""), []string{"keep.log", "main.go", "sub/build", "sub/top.txt"}; !slices.Equal(got, want) {
		t.Errorf("in a repository: got %q, want %q", got, want)
	}
	if got, want := grepFiles(t, filepath.Join(proj, "sub"), ""), []string{"build", "top.txt"}; !slices.Equal(got, want) {
		t.Errorf("a folder inside a repository: got %q, want %q", got, want)
	}
	// A file named in the search is searched, ignored or not.
	if got := grepFiles(t, filepath.Join(proj, "a.log"), ""); len(got) != 1 {
		t.Errorf("an ignored file searched itself: %q", got)
	}

	plain := t.TempDir()
	writeFiles(t, plain, map[string]string{
		".gitignore": "x.txt\n",
		".ignore":    "y.txt\n",
		"x.txt":      "secret\n",
		"y.txt":      "secret\n",
	})
	if got, want := grepFiles(t, plain, ""), []string{"x.txt"}; !slices.Equal(got, want) {
		t.Errorf("outside a repository: got %q, want %q", got, want)
	}
}

// In a git worktree .git is a file: the repository's info/exclude counts
// there too, and the file itself is not one of the project's.
func TestGrepFallbackInAGitWorktree(t *testing.T) {
	top := t.TempDir()
	proj, tree := filepath.Join(top, "proj"), filepath.Join(top, "tree")
	for _, gitdir := range []string{filepath.ToSlash(proj) + "/.git/worktrees/tree", "../proj/.git/worktrees/tree"} {
		writeFiles(t, top, map[string]string{
			"proj/.git/info/exclude":             "excluded.txt\n",
			"proj/.git/worktrees/tree/commondir": "../..\n",
			"tree/.git":                          "gitdir: " + gitdir + "\n",
			"tree/excluded.txt":                  "secret\n",
			"tree/main.go":                       "// secret\n",
		})
		if got, want := grepFiles(t, tree, ""), []string{"main.go"}; !slices.Equal(got, want) {
			t.Errorf("gitdir %s: got %q, want %q", gitdir, got, want)
		}
		if ig := newIgnorer(tree); !ig.ignored(filepath.Join(tree, ".git"), false) {
			t.Errorf("gitdir %s: the .git file counts as a file of the project", gitdir)
		}
	}
	if got := commonGit(proj); got != filepath.Join(proj, ".git") {
		t.Errorf("the repository itself: %s", got)
	}
}

func TestIgnorePatterns(t *testing.T) {
	cases := []struct {
		pattern, path string
		dir, want     bool
	}{
		{"*.log", "a.log", false, true},
		{"*.log", "deep/down/a.log", false, true},
		{"/top", "top", false, true},
		{"/top", "sub/top", false, false},
		{"doc/*.txt", "doc/a.txt", false, true},
		{"doc/*.txt", "doc/x/a.txt", false, false},
		{"doc/**/a.txt", "doc/x/y/a.txt", false, true},
		{"doc/**/a.txt", "doc/a.txt", false, true},
		{"**/cache", "x/cache", true, true},
		{"out/**", "out/a/b", false, true},
		{"out/**", "out", true, false},
		{"build/", "build", false, false},
		{"build/", "src/build", true, true},
		{"file[0-9].txt", "file7.txt", false, true},
		{"file[!0-9].txt", "file7.txt", false, false},
		{`\#hash`, "#hash", false, true},
		{"a?c", "a/c", false, false},
	}
	for _, c := range cases {
		rules := parseIgnore(c.pattern + "\n")
		got := false
		for _, r := range rules {
			if (!r.dirOnly || c.dir) && r.re.MatchString(c.path) {
				got = !r.negate
			}
		}
		if got != c.want {
			t.Errorf("%q on %q (folder %v): got %v, want %v", c.pattern, c.path, c.dir, got, c.want)
		}
	}
}

func TestSearchResultsGroupedByFile(t *testing.T) {
	got := groupByFile([]string{"a/b.go:3:func A() {}", "a/b.go:9:// A again", `C:\x\y.go:2:z`, "c.txt:1:one"})
	want := "a/b.go\n  3: func A() {}\n  9: // A again\nC:\\x\\y.go\n  2: z\nc.txt\n  1: one"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}
