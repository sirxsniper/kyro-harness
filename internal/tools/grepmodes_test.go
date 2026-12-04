package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// eachEngine runs a test with ripgrep, where it is installed, and with
// Kyro's own search, which is used where it is not.
func eachEngine(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	t.Run("own", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		test(t)
	})
	t.Run("ripgrep", func(t *testing.T) {
		if _, err := exec.LookPath("rg"); err != nil {
			t.Skip("ripgrep is not installed")
		}
		test(t)
	})
}

func grepEnv(t *testing.T, files map[string]string) *Env {
	t.Helper()
	env := newEnv(t)
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(env.Root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func TestGrepLiteralFindsCodeAsWritten(t *testing.T) {
	eachEngine(t, func(t *testing.T) {
		env := grepEnv(t, map[string]string{"a.go": "x := a.b(1)\ny := axb(2)\n"})
		r := run(t, env, GrepSearch{}, map[string]any{"pattern": "a.b(", "literal": true})
		if r.IsError || !strings.Contains(r.Content, "1: x := a.b(1)") || strings.Contains(r.Content, "axb") {
			t.Fatalf("%+v", r)
		}
		if strings.Contains(r.Content, badPatternNote) {
			t.Fatalf("a literal search needs no note: %q", r.Content)
		}
	})
}

func TestGrepBadRegexIsSearchedAsText(t *testing.T) {
	eachEngine(t, func(t *testing.T) {
		env := grepEnv(t, map[string]string{"a.go": "call(x\nother\n"})
		r := run(t, env, GrepSearch{}, map[string]any{"pattern": "call("})
		if r.IsError || !strings.HasPrefix(r.Content, badPatternNote+"\n") || !strings.Contains(r.Content, "1: call(x") {
			t.Fatalf("%+v", r)
		}
		if r.Display != "1 match · as plain text" {
			t.Fatalf("display %q", r.Display)
		}
		r = run(t, env, GrepSearch{}, map[string]any{"pattern": "nowhere("})
		if r.IsError || !strings.HasPrefix(r.Content, "No matches for nowhere(") || !strings.HasSuffix(r.Content, badPatternNote) {
			t.Fatalf("%+v", r)
		}
	})
}

func TestGrepCaseModes(t *testing.T) {
	eachEngine(t, func(t *testing.T) {
		env := grepEnv(t, map[string]string{"a.txt": "Name here\n-name there\n"})
		for _, c := range []struct {
			pattern, mode string
			want          []string
		}{
			{"name", "", []string{"1: Name here", "2: -name there"}},
			{"Name", "", []string{"1: Name here"}},
			{"Name", "smart", []string{"1: Name here"}},
			{"name", "sensitive", []string{"2: -name there"}},
			{"Name", "insensitive", []string{"1: Name here", "2: -name there"}},
			{`\Sname`, "", []string{"2: -name there"}}, // \S is a class, not a capital
		} {
			args := map[string]any{"pattern": c.pattern}
			if c.mode != "" {
				args["case"] = c.mode
			}
			r := run(t, env, GrepSearch{}, args)
			want := "a.txt\n  " + strings.Join(c.want, "\n  ")
			if r.IsError || r.Content != want {
				t.Errorf("%q case %q: %q, want %q", c.pattern, c.mode, r.Content, want)
			}
		}
	})
}

func TestGrepContextLines(t *testing.T) {
	eachEngine(t, func(t *testing.T) {
		env := grepEnv(t, map[string]string{
			"a.txt": "one\ntwo hit\nthree\nfour\nfive\nsix hit\nseven hit\neight\n",
			"b.txt": "zero\nhit again\n",
		})
		r := run(t, env, GrepSearch{}, map[string]any{"pattern": "hit", "context": 1, "glob": "a.txt"})
		want := "a.txt\n  1- one\n  2: two hit\n  3- three\n  --\n  5- five\n  6: six hit\n  7: seven hit\n  8- eight"
		if r.IsError || r.Content != want || r.Display != "3 matches" {
			t.Fatalf("%q (%s)\nwant %q", r.Content, r.Display, want)
		}
		r = run(t, env, GrepSearch{}, map[string]any{"pattern": "hit", "context": 9, "glob": "b.txt"})
		if r.IsError || r.Content != "b.txt\n  1- zero\n  2: hit again" {
			t.Fatalf("context above 5 is 5: %q", r.Content)
		}
		// The limit counts hits, not the lines around them.
		r = run(t, env, GrepSearch{}, map[string]any{"pattern": "hit", "context": 2, "limit": 2, "glob": "a.txt"})
		if r.IsError || strings.Count(r.Content, ": ") != 2 || !strings.Contains(r.Content, "[stopped at 2 matches") {
			t.Fatalf("%q", r.Content)
		}
		r = run(t, env, GrepSearch{}, map[string]any{"pattern": "hit", "context": 0, "glob": "a.txt"})
		if r.IsError || strings.Contains(r.Content, "- ") || strings.Contains(r.Content, "--") {
			t.Fatalf("no context: %q", r.Content)
		}
	})
}

func TestGrepGroupsLinesAroundHits(t *testing.T) {
	got := groupByFile([]string{"a.go\x001-x", "a.go:2:y", "--", "a.go\x009-z", "a.go:10:w", "--", "b.go:1:v"})
	want := "a.go\n  1- x\n  2: y\n  --\n  9- z\n  10: w\nb.go\n  1: v"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}

func TestGrepOwnSearchKeepsZeroBytesOutOfLines(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	env := grepEnv(t, map[string]string{"img.dat": "header line\nsecond\x00\x00 IHDR thing\nthird\n"})
	r := run(t, env, GrepSearch{}, map[string]any{"pattern": "IHDR"})
	if r.IsError || r.Display != "1 match" || r.Content != "img.dat\n  2: second\uFFFD\uFFFD IHDR thing" {
		t.Fatalf("%+v", r)
	}
	r = run(t, env, GrepSearch{}, map[string]any{"pattern": "third", "context": 1})
	if r.IsError || r.Display != "1 match" || r.Content != "img.dat\n  2- second\uFFFD\uFFFD IHDR thing\n  3: third" {
		t.Fatalf("%+v", r)
	}
}
