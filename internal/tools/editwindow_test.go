package tools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A miss shows where the text is: the file's lines where old_string would
// be, found by one of its lines, to copy it from.
func TestEditMissShowsWhereTheTextIs(t *testing.T) {
	file := "package a\n\nfunc total(price, qty int) int {\n\tsum := price * qty // before tax\n\treturn sum\n}\n"
	res, got := editFile(t, file, map[string]any{"old_string": "sum := price * qty\n\treturn sum", "new_string": "return price * qty"})
	want := "old_string was not found in f.txt. Its line \"sum := price * qty\" is at line 4; the file there reads:\n4\t\tsum := price * qty // before tax\n5\t\treturn sum\n\nCopy old_string from these lines."
	if !res.IsError || res.Content != want || got != file {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}
}

// When old_string's first line is in several places, its last line says
// where it is.
func TestEditMissFallsBackToTheLastLine(t *testing.T) {
	file := "if err != nil {\n\treturn err\n}\nif err != nil {\n\treturn fmt.Errorf(\"load: %w\", err)\n}\n"
	res, _ := editFile(t, file, map[string]any{"old_string": "if err != nil {\n    return fmt.Errorf(\"load: %w\", err)\n}", "new_string": "x"})
	want := " Its line \"return fmt.Errorf(\\\"load: %w\\\", err)\" is at line 5; the file there reads:\n4\tif err != nil {\n5\t\treturn fmt.Errorf(\"load: %w\", err)\n6\t}\n\nCopy old_string from these lines."
	if !res.IsError || !strings.HasSuffix(res.Content, want) {
		t.Fatalf("%q\nwant suffix %q", res.Content, want)
	}
}

// The window is at most 12 lines, and holds the line that was found.
func TestEditMissWindowIsShort(t *testing.T) {
	var file, old strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&file, "line number %d here\n", i)
		if i >= 5 && i <= 25 {
			fmt.Fprintf(&old, "line number %d there\n", i)
		}
	}
	old.WriteString("line number 25 here\n") // only the last line is in the file
	res, _ := editFile(t, file.String(), map[string]any{"old_string": old.String(), "new_string": "x"})
	if !res.IsError || !strings.Contains(res.Content, "is at line 25;") || !strings.Contains(res.Content, "\n14\tline number 14 here\n") || !strings.Contains(res.Content, "\n25\tline number 25 here\n") || strings.Contains(res.Content, "\n13\t") || strings.Contains(res.Content, "\n26\t") {
		t.Fatalf("%q", res.Content)
	}
}

func TestEditMissWithNothingOfIt(t *testing.T) {
	res, _ := editFile(t, "alpha\nbeta\n", map[string]any{"old_string": "something else entirely", "new_string": "x"})
	if !res.IsError || res.Content != "old_string was not found in f.txt. None of its lines is in the file as written: read the part you are changing again." {
		t.Fatalf("%q", res.Content)
	}
	// A line that is in several places says nothing about where.
	res, _ = editFile(t, "return nil\nreturn nil\n", map[string]any{"old_string": "return nil\nreturn errors.New(\"x\")", "new_string": "x"})
	if !res.IsError || res.Content != "old_string was not found in f.txt." {
		t.Fatalf("%q", res.Content)
	}
}

// A later edit of one call whose text an earlier one changed is named so.
func TestEditMissAfterAnEarlierEditOfTheCall(t *testing.T) {
	file := "alpha\nbeta\ngamma\n"
	res, got := editFile(t, file, map[string]any{"edits": []any{
		map[string]any{"old_string": "alpha\nbeta", "new_string": "ab"},
		map[string]any{"old_string": "beta", "new_string": "B"},
	}})
	if !res.IsError || res.Content != "edit 2 of 2: its text was changed by an earlier edit of this call. Nothing was changed." || got != file {
		t.Fatalf("%q -> %q", res.Content, got)
	}
}

// A small edit shows its lines as they are now, with a line around each
// change, so the next edit needs no read.
func TestEditShowsTheChangedLines(t *testing.T) {
	var file strings.Builder
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&file, "v%d = %d\n", i, i)
	}
	res, _ := editFile(t, file.String(), map[string]any{"old_string": "v5 = 5\n", "new_string": "v5 = 50\nv5b = 51\n"})
	if res.IsError || res.Content != "Edited f.txt (1 replacement).\n\nLines 4-7 now:\n4\tv4 = 4\n5\tv5 = 50\n6\tv5b = 51\n7\tv6 = 6" {
		t.Fatalf("%q", res.Content)
	}
	// Two changes far apart: each with its lines.
	res, _ = editFile(t, file.String(), map[string]any{"edits": []any{
		map[string]any{"old_string": "v1 = 1", "new_string": "v1 = 0"},
		map[string]any{"old_string": "v9 = 9", "new_string": "v9 = 0"},
	}})
	if res.IsError || res.Content != "Edited f.txt (2 replacements).\n\nLines 1-2 now:\n1\tv1 = 0\n2\tv2 = 2\n\nLines 8-10 now:\n8\tv8 = 8\n9\tv9 = 0\n10\tv10 = 10" {
		t.Fatalf("%q", res.Content)
	}
	// Lines removed: the lines around where they were.
	res, _ = editFile(t, file.String(), map[string]any{"old_string": "v3 = 3\nv4 = 4\n", "new_string": ""})
	if res.IsError || res.Content != "Edited f.txt (1 replacement).\n\nLines 2-3 now:\n2\tv2 = 2\n3\tv5 = 5" {
		t.Fatalf("%q", res.Content)
	}
}

// A large change gives only where it is.
func TestEditLargeChangeGivesItsRange(t *testing.T) {
	file := "head\n" + strings.Repeat("x = 1\n", 30) + "tail\n"
	res, _ := editFile(t, file, map[string]any{"old_string": "x = 1", "new_string": "x = 2", "replace_all": true})
	if res.IsError || res.Content != "Edited f.txt (30 replacements). (30 lines changed, lines 1-32; read_file them to see them)" {
		t.Fatalf("%q", res.Content)
	}
}

// After a formatter changes the layout, the lines the result shows are the
// file as it left it, so the model is told to read again only the lines it
// changed that are not shown.
func TestFormatterNoteGivesItsLines(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt is not installed")
	}
	env := newEnv(t)
	env.Format = true
	p := filepath.Join(env.Root, "a.go")
	shown := "Formatted with gofmt, which changed its layout; the lines above are as it left them."
	os.WriteFile(p, []byte("package a\n\nfunc F() {}\n\nfunc  G( ) {}\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	res := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func  G( ) {}", "new_string": "func  H( ) {}"})
	if res.IsError || !strings.HasSuffix(res.Content, "\n5\tfunc H() {}\n\n"+shown) || strings.Contains(res.Content, "again") {
		t.Fatalf("%q", res.Content)
	}
	shownAsOnDisk(t, res.Content, p)

	// A change the formatter lays out again, lines and all: the lines shown
	// are the file as the formatter left it, before its note.
	os.WriteFile(p, []byte("package a\n\nfunc F() {}\n\nfunc G() {}\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	res = run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func G() {}", "new_string": "func  H( ) {\n\n\n\tx:=1\n\t_ = x\n}"})
	want := "Edited a.go (1 replacement).\n\nLines 4-9 now:\n4\t\n5\tfunc H() {\n6\t\n7\t\tx := 1\n8\t\t_ = x\n9\t}\n\n" + shown
	if res.IsError || res.Content != want {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}
	shownAsOnDisk(t, res.Content, p)

	// A line the formatter put back as it was before the edit is not among
	// the lines shown: it is to be read again.
	file := "package a\n\nfunc F() {\n\tx := 1\n\t_ = x\n\t// a\n\t// b\n\t// c\n\t// d\n\ty := 2\n\t_ = y\n}\n"
	os.WriteFile(p, []byte(file), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	res = run(t, env, Edit{}, map[string]any{"file_path": p, "edits": []any{
		map[string]any{"old_string": "x := 1", "new_string": "x:=1"},
		map[string]any{"old_string": "y := 2", "new_string": "y := 3"},
	}})
	want = "Edited a.go (2 replacements).\n\nLines 9-11 now:\n9\t\t// d\n10\t\ty := 3\n11\t\t_ = y\n\nFormatted with gofmt, which changed its layout: read line 4 again before editing it."
	if res.IsError || res.Content != want {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}
	shownAsOnDisk(t, res.Content, p)

	// A large change shows only its range: the formatted lines are to be
	// read again.
	var body strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&body, "\tv%d := %d\n\t_ = v%d\n", i, i, i)
	}
	os.WriteFile(p, []byte("package a\n\nfunc F() {\n}\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	res = run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "func F() {\n}", "new_string": "func F() {\n" + body.String() + "\tz:=1\n\t_ = z\n}"})
	if res.IsError || !strings.Contains(res.Content, "read_file them to see them)") || !strings.HasSuffix(res.Content, "Formatted with gofmt, which changed its layout: read line 44 again before editing it.") {
		t.Fatalf("%q", res.Content)
	}

	// write_file shows no lines: the note still says which to read.
	res = run(t, env, WriteFile{}, map[string]any{"file_path": filepath.Join(env.Root, "b.go"), "content": "package a\n\nfunc  K( ) {}\n"})
	if res.IsError || !strings.HasSuffix(res.Content, "Formatted with gofmt, which changed its layout: read line 3 again before editing it.") {
		t.Fatalf("%q", res.Content)
	}
}

// shownAsOnDisk checks that each numbered line an edit result shows is
// that line of the file at p.
func shownAsOnDisk(t *testing.T, content, p string) {
	t.Helper()
	b, _ := os.ReadFile(p)
	lines := splitLines(b)
	shown := 0
	for _, l := range strings.Split(content, "\n") {
		num, text, ok := strings.Cut(l, "\t")
		n, err := strconv.Atoi(num)
		if !ok || err != nil {
			continue
		}
		shown++
		if n > len(lines) || lines[n-1] != text {
			t.Fatalf("line %d shown as %q; the file has %d lines:\n%s", n, text, len(lines), b)
		}
	}
	if shown == 0 {
		t.Fatalf("no lines shown: %q", content)
	}
}

// After earlier edits of the call, a miss numbers the lines as the file
// has them where those edits left them alone, as read_file numbers them.
// Where they changed those lines, it shows what they left, and says so.
func TestEditMissAfterEarlierEditsNumbersTheFile(t *testing.T) {
	file := "package a\n\nfunc total(price, qty int) int {\n\tsum := price * qty // before tax\n\treturn sum\n}\n"
	header := map[string]any{"old_string": "package a", "new_string": "package a\n\n// Totals."}
	miss := map[string]any{"old_string": "sum := price * qty\n\treturn sum", "new_string": "return price * qty"}
	res, got := editFile(t, file, map[string]any{"edits": []any{header, miss}})
	want := "edit 2 of 2: old_string was not found in f.txt. Its line \"sum := price * qty\" is at line 4; the file there reads:\n4\t\tsum := price * qty // before tax\n5\t\treturn sum\n\nCopy old_string from these lines. Nothing was changed."
	if !res.IsError || res.Content != want || got != file {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}
	// The same with Windows line ends.
	crlf := strings.ReplaceAll(file, "\n", "\r\n")
	res, _ = editFile(t, crlf, map[string]any{"edits": []any{header, miss}})
	if !res.IsError || res.Content != want {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}

	res, _ = editFile(t, file, map[string]any{"edits": []any{
		header,
		map[string]any{"old_string": "return sum\n}", "new_string": "return sum * 2\n}"},
		miss,
	}})
	want = "edit 3 of 3: old_string was not found in f.txt. After the earlier edits of this call, its line \"sum := price * qty\" is at line 6; the text there reads:\n6\t\tsum := price * qty // before tax\n7\t\treturn sum * 2\n\nCopy old_string from these lines. Nothing was changed."
	if !res.IsError || res.Content != want {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}

	res, _ = editFile(t, "alpha line one\nbeta\n", map[string]any{"edits": []any{
		map[string]any{"old_string": "alpha line one", "new_string": "first line"},
		map[string]any{"old_string": "alpha line one\nzeta", "new_string": "x"},
	}})
	want = "edit 2 of 2: old_string was not found in f.txt. None of its lines is in the text the earlier edits of this call left: read the part you are changing again. Nothing was changed."
	if !res.IsError || res.Content != want {
		t.Fatalf("%q\nwant %q", res.Content, want)
	}
}
