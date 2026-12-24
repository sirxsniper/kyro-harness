package tools

import (
	"fmt"
	"strings"
	"testing"
)

// A change's diff shows three lines of context on each side of it, as git
// does; changes closer than that share their context and are one part,
// and parts further apart are kept apart by a "…" row.
func TestLineDiffShowsThreeLinesOfContext(t *testing.T) {
	var a []string
	for i := 1; i <= 40; i++ {
		a = append(a, fmt.Sprintf("line %d", i))
	}
	file := func(l []string) []byte { return []byte(strings.Join(l, "\n") + "\n") }
	b := append([]string(nil), a...)
	b[9], b[29] = "line ten", "line thirty"
	want := strings.Join([]string{
		" 7 line 7", " 8 line 8", " 9 line 9", "-10 line 10", "+10 line ten", " 11 line 11", " 12 line 12", " 13 line 13",
		" … ",
		" 27 line 27", " 28 line 28", " 29 line 29", "-30 line 30", "+30 line thirty", " 31 line 31", " 32 line 32", " 33 line 33",
	}, "\n")
	if got := lineDiff(file(a), file(b), diffContext); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// Six kept lines between two changes: they share their context.
	b = append([]string(nil), a...)
	b[9], b[16] = "line ten", "line seventeen"
	if got := lineDiff(file(a), file(b), diffContext); strings.Contains(got, "…") || !strings.Contains(got, " 13 line 13\n 14 line 14\n") {
		t.Fatalf("close changes are one part:\n%s", got)
	}
	// Seven: a "…" between them.
	b = append([]string(nil), a...)
	b[9], b[17] = "line ten", "line eighteen"
	if got := lineDiff(file(a), file(b), diffContext); strings.Count(got, " … \n") != 1 || strings.Contains(got, "line 14") {
		t.Fatalf("far changes are two parts:\n%s", got)
	}
}

// A file written over shows as the change it made to what was there, as an
// edit does: its line carries the lines added and removed, its diff is
// against the old file, and the model is told both. A file made says that
// every line of it is new.
func TestWriteShowsANewFileAndAChange(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, WriteFile{}, map[string]any{"file_path": "notes.txt", "content": "one\ntwo\nthree\n"})
	if r.IsError || r.Display != "notes.txt · new, +3 lines" || r.Content != "Created notes.txt (3 lines)." {
		t.Fatalf("new file: %+v", r)
	}
	if r.Diff != "+1 one\n+2 two\n+3 three" {
		t.Fatalf("a new file's diff is its lines: %q", r.Diff)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "notes.txt"})
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "notes.txt", "content": "one\n2\nthree\nfour\n"})
	if r.IsError || r.Display != "notes.txt  +2 -1" || r.Content != "Replaced notes.txt (4 lines, +2 -1)." {
		t.Fatalf("written over: %+v", r)
	}
	if r.Diff != " 1 one\n-2 two\n+2 2\n 3 three\n+4 four" {
		t.Fatalf("the diff is against what was there: %q", r.Diff)
	}
	if r.Change == nil || string(r.Change.Old) != "one\ntwo\nthree\n" {
		t.Fatalf("the change keeps the old file: %+v", r.Change)
	}
	// An edit that makes a file is a new file too.
	r = run(t, env, Edit{}, map[string]any{"file_path": "made.txt", "old_string": "", "new_string": "a\nb\n"})
	if r.IsError || r.Display != "made.txt · new, +2 lines" {
		t.Fatalf("edit making a file: %+v", r)
	}
}
