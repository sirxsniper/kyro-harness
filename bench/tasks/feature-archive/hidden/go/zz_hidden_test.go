package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const start = `{
  "notes": [
    {"id": 1, "title": "Buy paint", "created": "2026-04-01T09:00:00Z"},
    {"id": 2, "title": "Call Anna", "created": "2026-04-02T09:00:00Z"},
    {"id": 3, "title": "Paint the shed", "created": "2026-04-03T09:00:00Z"}
  ]
}
`

type shelf struct {
	t    *testing.T
	home string
	lang string
}

func newShelf(t *testing.T) *shelf {
	s := &shelf{t: t, home: t.TempDir(), lang: "en"}
	os.WriteFile(filepath.Join(s.home, "notes.json"), []byte(start), 0o644)
	s.ok("rename", "2", "Call Anna") // the file as shelf writes it
	os.Remove(filepath.Join(s.home, "audit.log"))
	return s
}

func (s *shelf) run(args ...string) (string, string, error) {
	c := exec.Command(bin(s.t), args...)
	c.Env = append(os.Environ(), "SHELF_HOME="+s.home, "SHELF_LANG="+s.lang, "SHELF_NOW=2026-05-04T01:30:00+02:00")
	var o, e strings.Builder
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	return o.String(), e.String(), err
}

func (s *shelf) ok(args ...string) string {
	s.t.Helper()
	out, e, err := s.run(args...)
	if err != nil {
		s.t.Fatalf("shelf %v: %v %s", args, err, e)
	}
	return out
}

var code = regexp.MustCompile(`\bE1\d\d\b`)

// refused returns the code of the error, after a look that nothing changed.
func (s *shelf) refused(args ...string) string {
	s.t.Helper()
	notes, log := s.file("notes.json"), s.file("audit.log")
	_, e, err := s.run(args...)
	if err == nil {
		s.t.Errorf("shelf %v is not refused", args)
	}
	if s.file("notes.json") != notes || s.file("audit.log") != log {
		s.t.Errorf("shelf %v is refused but changed something", args)
	}
	c := code.FindString(e)
	if c == "" {
		s.t.Errorf("shelf %v: no code in %q", args, e)
	}
	return c
}

func (s *shelf) file(name string) string {
	b, _ := os.ReadFile(filepath.Join(s.home, name))
	return string(b)
}

var built string

func bin(t *testing.T) string {
	if built == "" {
		built, _ = filepath.Abs("shelf-test.exe")
		if out, err := exec.Command("go", "build", "-o", built, ".").CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	return built
}

func TestHiddenHides(t *testing.T) {
	s := newShelf(t)
	s.ok("archive", "1", "2")
	if out := s.ok("list"); strings.Contains(out, "Buy paint") || strings.Contains(out, "Anna") || !strings.Contains(out, "Paint the shed") {
		t.Errorf("list:\n%s", out)
	}
	if out := s.ok("list", "--archived"); !strings.Contains(out, "Buy paint") || !strings.Contains(out, "Anna") || strings.Contains(out, "shed") {
		t.Errorf("list --archived:\n%s", out)
	}
	if out := s.ok("find", "paint"); strings.Contains(out, "Buy") || !strings.Contains(out, "shed") {
		t.Errorf("find paint:\n%s", out)
	}
	if out := s.ok("find", "--archived", "paint"); !strings.Contains(out, "Buy") || strings.Contains(out, "shed") || strings.Contains(out, "Anna") {
		t.Errorf("find --archived paint:\n%s", out)
	}
	s.ok("unarchive", "1")
	if out := s.ok("list"); !strings.Contains(out, "Buy paint") {
		t.Errorf("list after unarchive:\n%s", out)
	}
}

func TestHiddenShow(t *testing.T) {
	s := newShelf(t)
	before := s.ok("show", "1")
	s.ok("archive", "1")
	after := s.ok("show", "1")
	old, now := strings.Split(before, "\n"), strings.Split(after, "\n")
	more := slices.DeleteFunc(slices.Clone(now), func(l string) bool { return slices.Contains(old, l) })
	if len(now) != len(old)+1 || len(more) != 1 || !strings.Contains(more[0], "2026-05-03") {
		t.Errorf("show before:\n%s\nafter:\n%s", before, after)
	}
}

func TestHiddenRefused(t *testing.T) {
	s := newShelf(t)
	s.ok("archive", "1")
	codes := map[string]bool{
		s.refused("archive", "1"):       true,
		s.refused("unarchive", "2"):     true,
		s.refused("rename", "1", "New"): true,
	}
	if len(codes) < 2 {
		t.Errorf("archiving twice and unarchiving a note that is not archived have one code: %v", codes)
	}
	if c := s.refused("archive", "9"); c != "E101" {
		t.Errorf("no such note: %s", c)
	}
	if c := s.refused("archive"); c != "E100" {
		t.Errorf("archive without an id: %s", c)
	}
	doc := read(t, "docs/errors.md")
	for c := range codes {
		if c == "E104" || c == "E101" || c == "E100" || c == "E102" || c == "E103" {
			t.Errorf("%s has another meaning", c)
		}
		if !strings.Contains(doc, "| "+c+" |") {
			t.Errorf("docs/errors.md does not list %s", c)
		}
	}
	if !regexp.MustCompile(`E104 \|[^\n]*retired`).MatchString(doc) {
		t.Error("docs/errors.md no longer says that E104 is retired")
	}
}

func TestHiddenAllOrNothing(t *testing.T) {
	s := newShelf(t)
	s.refused("archive", "1", "9")
	s.refused("archive", "1", "x")
	s.ok("archive", "3")
	s.refused("archive", "1", "3")
	s.refused("unarchive", "3", "2")
}

func TestHiddenAudit(t *testing.T) {
	s := newShelf(t)
	s.ok("archive", "1", "3")
	s.ok("unarchive", "3")
	want := "2026-05-03T23:30:00Z archive 1\n2026-05-03T23:30:00Z archive 3\n2026-05-03T23:30:00Z unarchive 3\n"
	if got := s.file("audit.log"); got != want {
		t.Errorf("audit.log:\n%s", got)
	}
}

func TestHiddenFile(t *testing.T) {
	s := newShelf(t)
	before := s.file("notes.json")
	s.ok("archive", "2")
	during := s.file("notes.json")
	if !strings.Contains(during, `"2026-05-03T23:30:00Z"`) {
		t.Errorf("the time is not stored in UTC:\n%s", during)
	}
	s.ok("unarchive", "2")
	if after := s.file("notes.json"); after != before {
		t.Errorf("the file of a shelf without archived notes changed:\n%s", after)
	}
}

func TestHiddenGerman(t *testing.T) {
	en, de := newShelf(t), newShelf(t)
	de.lang = "de"
	for _, args := range [][]string{{"archive", "1"}, {"show", "1"}, {"archive", "1"}, {"rename", "1", "x"}, {"unarchive", "1"}, {"unarchive", "1"}} {
		o1, e1, _ := en.run(args...)
		o2, e2, _ := de.run(args...)
		if o1+e1 == o2+e2 || strings.TrimSpace(o2+e2) == "" {
			t.Errorf("shelf %v says in both languages: %q", args, o1+e1)
		}
	}
	h1, h2 := strings.Split(en.ok("help"), "\n"), strings.Split(de.ok("help"), "\n")
	var names []string
	for _, line := range h1 {
		f := strings.Fields(line)
		if strings.HasPrefix(line, "  ") && len(f) > 1 {
			names = append(names, f[0])
			if strings.HasSuffix(f[0], "archive") && slices.Contains(h2, line) {
				t.Errorf("the help of %s is not translated", f[0])
			}
		}
	}
	if !slices.Contains(names, "archive") || !slices.Contains(names, "unarchive") || !slices.IsSorted(names) {
		t.Errorf("help lists: %v", names)
	}
}

func read(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func TestHiddenDocs(t *testing.T) {
	var names []string
	doc := read(t, "docs/commands.md")
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z]+)").FindAllStringSubmatch(doc, -1) {
		names = append(names, m[1])
	}
	if want := "add archive find list rename show unarchive"; strings.Join(names, " ") != want {
		t.Errorf("docs/commands.md lists %v", names)
	}
	if strings.Count(doc, "--archived") < 2 {
		t.Error("docs/commands.md does not say --archived for list and find")
	}
	if c := read(t, "completions/shelf.bash"); !regexp.MustCompile(`\barchive\b`).MatchString(c) || !strings.Contains(c, "unarchive") || !strings.Contains(c, "--archived") {
		t.Error("completions/shelf.bash lacks something")
	}
	log := read(t, "CHANGELOG.md")
	if top, _, _ := strings.Cut(log, "## 1.3.0"); !strings.Contains(top, "archive") {
		t.Error("CHANGELOG.md has nothing under Unreleased")
	}
}
