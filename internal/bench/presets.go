package bench

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// A test is what /bench runs: a prompt sent as the user's message, in a
// fresh folder or in a copy of the project, and nothing more. The model is
// given no instructions of the test's own.
type Test struct {
	ID       string // what the history knows it by
	Name     string
	Category string
	Prompt   string
	// FromProject: the run works on a copy of the project's files, not in
	// an empty folder.
	FromProject bool
	// Source is "built-in", the file a test of the user's came from, or
	// "typed" for a prompt typed after /bench.
	Source string
	Slug   string // the run folder's short name
}

// Start values a test's front matter takes.
const (
	StartEmpty   = "empty"
	StartProject = "project"
)

// YourTests is the picker's heading over the user's own tests.
const YourTests = "Your tests"

//go:embed presets/*.md
var presetFiles embed.FS

// Presets are the ready-made tests, in the order the picker shows them.
func Presets() []Test {
	names, _ := fs.Glob(presetFiles, "presets/*.md")
	sort.Strings(names)
	var out []Test
	for _, n := range names {
		b, err := presetFiles.ReadFile(n)
		if err != nil {
			continue
		}
		stem := strings.TrimSuffix(path.Base(n), ".md")
		if i := strings.IndexByte(stem, '-'); i > 0 && strings.Trim(stem[:i], "0123456789") == "" {
			stem = stem[i+1:] // 01-landing-page: the number orders them
		}
		t, err := ParseTest(stem, b)
		if err != nil {
			continue
		}
		t.ID, t.Source, t.Slug = stem, "built-in", stem
		out = append(out, t)
	}
	return out
}

// ParseTest reads a test file: optional front matter (name, category,
// start), then the prompt. stem names it when the front matter does not.
func ParseTest(stem string, b []byte) (Test, error) {
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	t := Test{Name: nameFromStem(stem)}
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		head, body, found := strings.Cut(rest, "\n---")
		if found {
			if nl := strings.IndexByte(body, '\n'); nl >= 0 {
				body = body[nl+1:]
			} else {
				body = ""
			}
			for _, line := range strings.Split(head, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "name":
					if v != "" {
						t.Name = v
					}
				case "category":
					t.Category = v
				case "start":
					switch strings.ToLower(v) {
					case StartProject:
						t.FromProject = true
					case StartEmpty, "":
					default:
						return Test{}, fmt.Errorf("start is %q: it takes empty or project", v)
					}
				}
			}
			text = body
		}
	}
	t.Prompt = strings.TrimSpace(text)
	if t.Prompt == "" {
		return Test{}, fmt.Errorf("it has no prompt")
	}
	return t, nil
}

// UserTests are the user's own tests: the Markdown files in the project's
// .kyro/bench/ and in Kyro's own bench folder, the project's first. A file
// that cannot be read as a test is named in problems.
func UserTests(projectDir, homeDir string) (tests []Test, problems []string) {
	seen := map[string]bool{}
	for _, dir := range []string{projectDir, homeDir} {
		if dir == "" {
			continue
		}
		abs, err := filepath.Abs(dir)
		if err != nil || seen[abs] {
			continue
		}
		seen[abs] = true
		entries, err := os.ReadDir(abs)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(abs, e.Name())
			b, err := os.ReadFile(p)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", p, err))
				continue
			}
			stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			t, err := ParseTest(stem, b)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", p, err))
				continue
			}
			t.ID, t.Source, t.Slug = "file:"+p, p, Slug(t.Name)
			tests = append(tests, t)
		}
	}
	return tests, problems
}

// typedID starts the id of a test typed after /bench.
const typedID = "typed:"

// Typed is a test of a prompt typed after /bench: its name is the
// prompt's first line, cut short. The same words make the same test, so a
// second run compares with the first.
func Typed(prompt string) Test {
	prompt = strings.TrimSpace(prompt)
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(prompt), " ")))
	name := shortLine(prompt, 48)
	return Test{ID: typedID + hex.EncodeToString(sum[:6]), Name: name, Category: "Your prompt", Prompt: prompt, Source: "typed", Slug: Slug(prompt)}
}

// Slug is a short folder name from words: the first few, in lower case,
// joined by dashes ("landing-page").
func Slug(s string) string {
	var words []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	out := ""
	for _, w := range words {
		next := w
		if out != "" {
			next = out + "-" + w
		}
		if len(next) > 28 {
			if out == "" {
				out = w[:28]
			}
			break
		}
		out = next
	}
	if out == "" {
		return "test"
	}
	return out
}

// nameFromStem is a file's name as a test's: "api-health" is "Api health".
func nameFromStem(stem string) string {
	s := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(stem))
	if s == "" {
		return "Test"
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// shortLine is the first line of s, cut to n characters with "…".
func shortLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if r := []rune(s); len(r) > n {
		s = strings.TrimRight(string(r[:n-1]), " ,.;:") + "…"
	}
	return s
}
