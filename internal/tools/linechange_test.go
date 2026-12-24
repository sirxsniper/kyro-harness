package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// benchFile is a Go file of about 600 lines with declarations to place a
// change in.
func benchFile() string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"fmt\"\n\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "// handle%d does step %d.\nfunc handle%d(x int) int {\n\tif x < %d {\n\t\treturn x + %d\n\t}\n\tfor i := 0; i < x; i++ {\n\t\tx += i\n\t}\n\tfmt.Println(x)\n\treturn x\n}\n\n", i, i, i, i, i)
	}
	return b.String()
}

// One diff serves everything an edit's result says of the change: the
// counts, the diff, the lines shown and the place. The edit of three
// places in a 600-line file runs it once (it ran it four times).
func BenchmarkEditResult(b *testing.B) {
	root := b.TempDir()
	env := &Env{Root: root, State: NewState(), TmpDir: b.TempDir(), MemDir: filepath.Join(b.TempDir(), "mem")}
	p := filepath.Join(root, "main.go")
	src := benchFile()
	edits := []any{
		map[string]any{"old_string": "\tif x < 7 {\n\t\treturn x + 7\n", "new_string": "\tif x <= 7 {\n\t\treturn x + 7 + 1\n"},
		map[string]any{"old_string": "// handle30 does step 30.", "new_string": "// handle30 does step 30, with care."},
		map[string]any{"old_string": "\tfmt.Println(x)\n\treturn x\n}\n\n// handle55", "new_string": "\treturn x\n}\n\n// handle55"},
	}
	back := []any{
		map[string]any{"old_string": "\tif x <= 7 {\n\t\treturn x + 7 + 1\n", "new_string": "\tif x < 7 {\n\t\treturn x + 7\n"},
		map[string]any{"old_string": "// handle30 does step 30, with care.", "new_string": "// handle30 does step 30."},
		map[string]any{"old_string": "\treturn x\n}\n\n// handle55", "new_string": "\tfmt.Println(x)\n\treturn x\n}\n\n// handle55"},
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		b.Fatal(err)
	}
	ReadFile{}.Run(context.Background(), env, map[string]any{"file_path": p})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		list := edits
		if i%2 == 1 {
			list = back
		}
		r := Edit{}.Run(context.Background(), env, map[string]any{"file_path": p, "edits": list})
		if r.IsError {
			b.Fatal(r.Content)
		}
	}
}

// BenchmarkWriteResult replaces a 600-line file whole with three lines
// changed.
func BenchmarkWriteResult(b *testing.B) {
	root := b.TempDir()
	env := &Env{Root: root, State: NewState(), TmpDir: b.TempDir(), MemDir: filepath.Join(b.TempDir(), "mem")}
	p := filepath.Join(root, "main.go")
	src := benchFile()
	other := strings.Replace(strings.Replace(src, "return x + 7\n", "return x + 8\n", 1), "// handle30 does step 30.", "// handle30 does step thirty.", 1)
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		b.Fatal(err)
	}
	ReadFile{}.Run(context.Background(), env, map[string]any{"file_path": p})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		content := other
		if i%2 == 1 {
			content = src
		}
		r := WriteFile{}.Run(context.Background(), env, map[string]any{"file_path": p, "content": content})
		if r.IsError {
			b.Fatal(r.Content)
		}
	}
}

// The shared diff gives the same answers as the functions it replaced,
// each run on its own.
func TestLineChangeMatchesTheSeparateDiffs(t *testing.T) {
	src := benchFile()
	now := strings.Replace(strings.Replace(src, "return x + 7\n", "return x + 8\n\tx--\n", 1), "// handle30 does step 30.\n", "", 1)
	old, cur := []byte(src), []byte(now)
	c := newLineChange(old, cur)
	if add, del := c.counts(); fmt.Sprint(add, del) != fmt.Sprint(diffCountsSlow(old, cur)) {
		t.Fatalf("counts %d %d", add, del)
	}
	if got, want := c.diff(diffContext), lineDiff(old, cur, diffContext); got != want {
		t.Fatalf("diff:\n%s\nwant:\n%s", got, want)
	}
	if got, want := c.preview(), previewDiff(old, cur); got != want {
		t.Fatalf("preview:\n%s\nwant:\n%s", got, want)
	}
	text, shown := c.edited()
	wantText, wantShown := editedLines(old, cur)
	if text != wantText || fmt.Sprint(shown) != fmt.Sprint(wantShown) {
		t.Fatalf("edited: %q %v", text, shown)
	}
	if got, want := c.place("main.go"), Place("main.go", old, cur); got != want || got == "" {
		t.Fatalf("place %q, want %q", got, want)
	}
	// A change too large for the longest common subsequence has no place,
	// as before, and still counts.
	var big strings.Builder
	for i := 0; i < 700; i++ {
		fmt.Fprintf(&big, "line %d\n", i)
	}
	var other strings.Builder
	for i := 0; i < 700; i++ {
		fmt.Fprintf(&other, "other %d\n", i)
	}
	bc := newLineChange([]byte(big.String()), []byte(other.String()))
	if !bc.big || bc.place("x.go") != "" || Place("x.go", []byte(big.String()), []byte(other.String())) != "" {
		t.Fatal("a huge change has no place")
	}
	if add, del := bc.counts(); add != 700 || del != 700 {
		t.Fatalf("counts %d %d", add, del)
	}
}

// The diff work of one edit's result, as it was (four diffs: the counts,
// the diff shown, the lines shown, the place) and as it is (one shared).
func BenchmarkDiffPassesSeparate(b *testing.B) {
	old, now := benchChange()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		diffCountsSlow(old, now)
		lineDiff(old, now, diffContext)
		editedLines(old, now)
		Place("main.go", old, now)
	}
}

func BenchmarkDiffPassesShared(b *testing.B) {
	old, now := benchChange()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		c := newLineChange(old, now)
		c.counts()
		c.diff(diffContext)
		c.edited()
		c.place("main.go")
	}
}

// benchChange is the 600-line file and the same with three places changed.
func benchChange() (old, now []byte) {
	src := benchFile()
	cur := strings.Replace(src, "\tif x < 7 {\n\t\treturn x + 7\n", "\tif x <= 7 {\n\t\treturn x + 7 + 1\n", 1)
	cur = strings.Replace(cur, "// handle30 does step 30.", "// handle30 does step 30, with care.", 1)
	cur = strings.Replace(cur, "\tfmt.Println(x)\n\treturn x\n}\n\n// handle55", "\treturn x\n}\n\n// handle55", 1)
	return []byte(src), []byte(cur)
}

// diffCountsSlow counts as diffCounts did, from a diff of its own.
func diffCountsSlow(a, b []byte) (add, del int) {
	for _, o := range diffOps(splitLines(a), splitLines(b)) {
		switch o.kind {
		case '+':
			add++
		case '-':
			del++
		}
	}
	return add, del
}
