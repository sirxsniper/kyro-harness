package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// mapProject writes the files of a project and returns its environment.
func mapProject(t *testing.T, files map[string]string) *Env {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		putFile(t, root, name, text)
	}
	return &Env{Root: root, State: NewState()}
}

func putFile(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mapOf(t *testing.T, env *Env, args map[string]any) string {
	t.Helper()
	r := RepoMap{}.Run(context.Background(), env, args)
	if r.IsError {
		t.Fatalf("repo_map: %s", r.Content)
	}
	return r.Content
}

// mapFiles are the files a map shows, in its order.
func mapFiles(text string) []string {
	var out []string
	for i, l := range strings.Split(text, "\n") {
		if i > 0 && l != "" && l[0] != ' ' && l[0] != '[' {
			name, _, _ := strings.Cut(l, " (used by")
			out = append(out, name)
		}
	}
	return out
}

func TestRepoMapReadsEachLanguage(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string // ends of lines of the map
		not       []string
	}{
		{"a.go", `package a

// Box holds.
type Box[T any] struct {
	n int
}

type Reader interface {
	Read(p []byte) (int, error)
}

func (b *Box[T]) Put(v T,
	at int) error { return nil }
`, []string{"type Box[T any] struct", "func (b *Box[T]) Put(v T, at int) error"}, []string{"return"}},
		{"a.ts", `import x from './x';
// function no() {}
export class Store<T> extends Base {
  private n = 0;
  async load(id: string,
    all = false): Promise<T> {
    if (id) { return go(); }
  }
}
export interface Row { a: string }
function plain(a, b) {}
`, []string{"export class Store<T> extends Base", "async load(id: string, all = false): Promise<T>", "export interface Row", "function plain(a, b)"}, []string{"if (", "no()"}},
		{"a.py", `"""
def no(): pass
"""
class Box(Base):
    def put(self, v,
            at=0) -> int:
        return 1

    async def get(self): ...

def free(a: dict[str, int]) -> None:
    pass
`, []string{"class Box(Base)", "def put(self, v, at=0) -> int", "async def get(self)", "def free(a: dict[str, int]) -> None"}, []string{"return", "no()"}},
		{"a.rs", `pub struct Tank { n: u8 }
impl Tank {
    pub fn fill(&mut self, n: u8) -> bool {
        true
    }
}
pub trait Flow {
    fn go(&self);
}
pub fn run<'a>(x: &'a str) -> &'a str { x }
`, []string{"pub struct Tank", "pub fn fill(&mut self, n: u8) -> bool", "pub trait Flow", "fn go(&self)", "pub fn run<'a>(x: &'a str) -> &'a str"}, []string{"true"}},
		{"a.cpp", `#include "a.h"
/* int no(void) {} */
class Pump : public Base {
public:
    ~Pump();
    int run(int a, int b) const;
};
int Pump::run(int a, int b) const {
    return go(a);
}
void tidy(void)
{
}
`, []string{"class Pump : public Base", "int Pump::run(int a, int b) const", "void tidy(void)"}, []string{"return", "no("}},
		{"a.php", `<?php
namespace App;
# function no() {}
final class Cart extends Base
{
    public function add(Item $i, int $n = 1): void
    {
    }
}
function helper($a) { }
`, []string{"final class Cart extends Base", "public function add(Item $i, int $n = 1): void", "function helper($a)"}, []string{"no()"}},
		{"A.java", `package a;
public class Cart extends Base {
    private int n;
    public List<Item> items(int from) throws IOException {
        return null;
    }
}
`, []string{"public class Cart extends Base", "public List<Item> items(int from) throws IOException"}, []string{"return"}},
		{"A.cs", `namespace Shop;

public sealed class Cart : ICart
{
    public int Count { get; set; }
    public async Task<int> AddAsync(Item item)
    {
        return 1;
    }
}
`, []string{"public sealed class Cart : ICart", "public async Task<int> AddAsync(Item item)"}, []string{"return"}},
	} {
		text := mapOf(t, mapProject(t, map[string]string{c.name: c.src}), nil)
		for _, w := range c.want {
			if !strings.Contains(text+"\n", ": "+w+"\n") {
				t.Errorf("%s: no line %q in\n%s", c.name, w, text)
			}
		}
		for _, n := range c.not {
			if strings.Contains(text, n) {
				t.Errorf("%s: %q does not belong in\n%s", c.name, n, text)
			}
		}
	}
}

// The files other code uses most come first. Copies of other projects' code
// count for little, and a common name is no use of a file nothing names.
func TestRepoMapRanksByUse(t *testing.T) {
	files := map[string]string{
		"go.mod":            "module x\n",
		"core/core.go":      "package core\n\nfunc Load() {}\n\nfunc Save() {}\n",
		"far/far.go":        "package far\n\nfunc Close() {}\n",
		"vendor/dep/dep.go": "package dep\n\nfunc Dep() {}\n",
	}
	for i := range 6 {
		files[fmt.Sprintf("use%d/u.go", i)] = fmt.Sprintf("package use%d\n\nfunc U%d() { core.Load(); core.Save(); f.Close() }\n", i, i)
		files[fmt.Sprintf("vendor/dep/d%d.go", i)] = fmt.Sprintf("package dep\n\nfunc D%d() { Dep() }\n", i)
	}
	text := mapOf(t, mapProject(t, files), nil)
	got := mapFiles(text)
	if len(got) == 0 || got[0] != "core/core.go" {
		t.Fatalf("core is used by all:\n%s", text)
	}
	at := func(name string) int {
		for i, f := range got {
			if f == name {
				return i
			}
		}
		return len(got)
	}
	if at("vendor/dep/dep.go") < at("core/core.go") {
		t.Fatalf("copied code comes after the project's own:\n%s", text)
	}
}

func TestRepoMapFocus(t *testing.T) {
	env := mapProject(t, map[string]string{
		"core/core.go": "package core\n\nfunc Load() {}\n\ntype Store struct{}\n\nfunc (s *Store) Put() {}\n",
		"a/a.go":       "package a\n\nfunc A() { core.Load() }\n",
		"b/b.go":       "package b\n\nfunc B() { var s core.Store }\n",
		"c/c.go":       "package c\n\nfunc C() { a.A() }\n",
		"notes.txt":    "words",
		".env.go":      "package x\n",
	})
	for focus, first := range map[string]string{
		"core.Store": "core/core.go",
		"Store":      "core/core.go",
		"a/a.go":     "a/a.go",
		"./b":        "b/b.go",
		"c/":         "c/c.go",
	} {
		text := mapOf(t, env, map[string]any{"focus": focus})
		if got := mapFiles(text); len(got) == 0 || got[0] != first {
			t.Errorf("focus %s: %v, want %s first\n%s", focus, got, first, text)
		}
	}
	if text := mapOf(t, env, map[string]any{"focus": "zebra"}); !strings.Contains(text, "zebra") || len(mapFiles(text)) != 4 {
		t.Errorf("a focus found nowhere is said, with the whole map:\n%s", text)
	}
	for _, focus := range []string{t.TempDir(), "..", ".env.go"} {
		if r := (RepoMap{}).Run(context.Background(), env, map[string]any{"focus": focus}); !r.IsError {
			t.Errorf("focus %s is refused: %+v", focus, r)
		}
	}
}

// The map leaves out what a search leaves out, and what may not be read
// without asking. It says how many of those there are, never their names.
func TestRepoMapLeavesOut(t *testing.T) {
	env := mapProject(t, map[string]string{
		".gitignore": "gen/\n", ".git/HEAD": "x",
		"a.go": "package a\n\nfunc A() {}\n", "gen/g.go": "package gen\n\nfunc Gen() {}\n",
		".hid/h.go": "package h\n\nfunc Hid() {}\n", "node_modules/m/i.js": "function mod() {}\n",
		"private/p.go": "package p\n\nfunc Priv() {}\n", "asked/q.go": "package q\n\nfunc Asked() {}\n",
		"big.py": "x = 1\n" + strings.Repeat("# text\n", mapFileMax/7+10),
	})
	c := &permission.Checker{Mode: permission.Full, Root: env.Root, Home: t.TempDir(), Rules: permission.Rules{
		Allow: []string{"repo_map", "read_file"}, Deny: []string{"read_file(private/**)"}, Ask: []string{"grep_search(asked/*)"}}}
	env.MayRead = c.FileReads
	text := mapOf(t, env, nil)
	if got := strings.Join(mapFiles(text), " "); got != "a.go" {
		t.Fatalf("only a.go is on the map: %s\n%s", got, text)
	}
	if !strings.Contains(text, "2 files") || strings.Contains(text, "private") || strings.Contains(text, "asked/") {
		t.Fatalf("what is left out is said, without its name:\n%s", text)
	}
	// A rule that goes, or comes, counts on the next map.
	c.Rules.Deny = nil
	if text := mapOf(t, env, nil); !strings.Contains(text, "private/p.go") {
		t.Fatalf("the rule is gone:\n%s", text)
	}
	c.Rules.Deny = []string{"read_file"}
	if text := mapOf(t, env, nil); len(mapFiles(text)) != 0 || strings.Contains(text, "func ") {
		t.Fatalf("no file may be read:\n%s", text)
	}
}

func TestRepoMapSize(t *testing.T) {
	files := map[string]string{}
	for i := range 80 {
		files[fmt.Sprintf("p%02d/f.go", i)] = fmt.Sprintf("package p%02d\n\nfunc First%d(ctx context.Context, name string) error { return nil }\n\nfunc Second%d() {}\n", i, i, i)
	}
	env := mapProject(t, files)
	last := 0
	for _, n := range []int{1, 500, 1500} {
		text := mapOf(t, env, map[string]any{"tokens": float64(n)})
		shown := len(mapFiles(text))
		if limit := max(n, 200)*3 + 300; len(text) > limit || shown <= last {
			t.Errorf("%d tokens: %d characters, %d files after %d\n%s", n, len(text), shown, last, text)
		}
		if !strings.Contains(text, "less used file") {
			t.Errorf("%d tokens: what is left out is said\n%s", n, text)
		}
		last = shown
	}
}

// A file is read again only when its time or size changed, and one that is
// gone is forgotten.
func TestRepoMapReadsOnlyWhatChanged(t *testing.T) {
	env := mapProject(t, map[string]string{"a.go": "package a\n\nfunc One() {}\n", "b.go": "package a\n\nfunc Two() {}\n"})
	mapOf(t, env, nil)
	putFile(t, env.Root, "a.go", "package a\n\nfunc Three() {}\n")
	// Same size and time, other text: taken as unchanged, so not read again.
	b := filepath.Join(env.Root, "b.go")
	fi, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, env.Root, "b.go", "package a\n\nfunc Owt() {}\n")
	if err := os.Chtimes(b, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if text := mapOf(t, env, nil); !strings.Contains(text, "func Three()") || strings.Contains(text, "func One()") || !strings.Contains(text, "func Two()") {
		t.Fatalf("only the changed file is read again:\n%s", text)
	}
	os.Remove(b)
	if text := mapOf(t, env, nil); strings.Contains(text, "b.go") {
		t.Fatalf("a file that is gone is off the map:\n%s", text)
	}
}

func TestRepoMapStopsOnHugeProjects(t *testing.T) {
	defer func(n int, d time.Duration) { mapMaxFiles, mapReadTime = n, d }(mapMaxFiles, mapReadTime)
	mapMaxFiles = 5
	files := map[string]string{}
	for i := range 9 {
		files[fmt.Sprintf("d%d/f.go", i)] = fmt.Sprintf("package d\n\nfunc F%d() {}\n", i)
	}
	env := mapProject(t, files)
	if text := mapOf(t, env, nil); len(mapFiles(text)) != 5 || !strings.Contains(text, "first 5") {
		t.Fatalf("the cap is said:\n%s", text)
	}
	mapReadTime = -1
	putFile(t, env.Root, "d0/f.go", "package d\n\nfunc Changed() {}\n")
	if text := mapOf(t, env, nil); !strings.Contains(text, "in time") {
		t.Fatalf("what there was no time for is said:\n%s", text)
	}
}

func TestRepoMapWithNothingToShow(t *testing.T) {
	env := mapProject(t, map[string]string{"notes.md": "# x\n"})
	if text := mapOf(t, env, nil); !strings.HasPrefix(text, "No code to map") {
		t.Fatalf("a project with no code:\n%s", text)
	}
}

// A server that already runs says what a file defines. Go never needs one,
// and no answer leaves the map as it was read.
func TestRepoMapAsksARunningServer(t *testing.T) {
	env := mapProject(t, map[string]string{"a.py": "class Box:\n    def put(self): pass\n\nlate = make()\n", "b.py": "def other(): pass\n", "c.go": "package c\n\nfunc C() {}\n"})
	var asked []string
	env.Symbols = func(_ context.Context, path string) []lsp.Symbol {
		asked = append(asked, filepath.Base(path))
		if filepath.Base(path) != "a.py" {
			return nil
		}
		at := func(line int) lsp.Range { return lsp.Range{Start: lsp.Position{Line: line}} }
		return []lsp.Symbol{{Name: "Box", Kind: 5, Range: at(0)}, {Name: "late", Kind: 12, Range: at(3)}, {Name: "gone", Kind: 12, Range: at(99)}}
	}
	text := mapOf(t, env, nil)
	if !strings.Contains(text, "late = make()") || !strings.Contains(text, "def other()") || strings.Contains(text, "gone") {
		t.Fatalf("the server's answer is used where there is one:\n%s", text)
	}
	for _, a := range asked {
		if a == "c.go" {
			t.Fatal("Go is read without a server")
		}
	}
}
