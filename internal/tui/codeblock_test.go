package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// inColour draws in true colour for one test, so styles can be checked.
func inColour(t *testing.T) {
	t.Helper()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
}

// codeText is a code block's drawn rows with their gutters taken off.
func codeText(rows []string) string {
	var b strings.Builder
	for _, r := range rows {
		r = ansi.Strip(r)
		switch {
		case strings.HasPrefix(r, "  ▎ ↳ "):
			b.WriteString(strings.TrimPrefix(r, "  ▎ ↳ "))
		case strings.HasPrefix(r, "  ▎ "):
			b.WriteString(strings.TrimPrefix(r, "  ▎ "))
		}
	}
	return b.String()
}

func TestCodeLinesWrapWithoutLosingText(t *testing.T) {
	line := `	fmt.Printf("%d items in %s: %v\n", n, name, items) // ` + strings.Repeat("long comment words ", 9)
	for _, w := range []int{80, 120, 160} {
		out := renderMarkdown("```go\n"+line+"\n```", w, true)
		rows := strings.Split(out, "\n")
		for _, r := range rows {
			if ansi.StringWidth(r) > w {
				t.Fatalf("%d: a row is %d wide: %q", w, ansi.StringWidth(r), ansi.Strip(r))
			}
		}
		if got := ansi.Strip(rows[0]); got != "◆ ▎ go" {
			t.Fatalf("%d: label row %q", w, got)
		}
		if got := codeText(rows[1:]); got != untab(line) {
			t.Fatalf("%d: text lost:\n%q\n%q", w, got, untab(line))
		}
		if len(rows) < 3 || !strings.HasPrefix(ansi.Strip(rows[2]), "  ▎ ↳ ") {
			t.Fatalf("%d: a long line goes on with ↳: %q", w, ansi.Strip(out))
		}
	}
}

func TestCodeBlockLabelsAndNumbers(t *testing.T) {
	out := ansi.Strip(renderMarkdown("Two blocks:\n\n```\nplain\n```\n\n```python\nx = 1\n```\n", 80, true))
	if !strings.Contains(out, "  ▎ code\n") || !strings.Contains(out, "  ▎ python · 2\n") {
		t.Fatalf("labels: %q", out)
	}
	// A reply that opens with a code block has its mark on the label row.
	m := &model{width: 80}
	m.streamFeed("```sh\nls -la\n```\nDone.\n")
	m.streamFlush()
	got := printedText(m)
	if len(got) == 0 || got[0] != "◆ ▎ sh" {
		t.Fatalf("printed %q", got)
	}
}

func TestDiffBlockColours(t *testing.T) {
	inColour(t)
	out := strings.Split(renderMarkdown("```diff\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n same\n```", 80, false), "\n")
	want := []struct {
		text string
		st   lipgloss.Style
	}{{"--- a/x", sDim}, {"+++ b/x", sDim}, {"@@ -1 +1 @@", lipgloss.NewStyle().Foreground(cCyan)}, {"-old", sBad}, {"+new", sOK}, {" same", sLight}}
	for i, w := range want {
		row := out[i+1]
		if !strings.Contains(row, sgrOf(w.st)+w.text) {
			t.Errorf("%q is not drawn in its colour: %q", w.text, row)
		}
	}
}

func TestStringStaysColouredAcrossAWrap(t *testing.T) {
	inColour(t)
	line := `msg := "` + strings.Repeat("a", 150) + `"`
	rows := strings.Split(renderCode(line, "go", hlState{}, 80), "\n")
	if len(rows) < 2 {
		t.Fatalf("no wrap: %q", rows)
	}
	for _, r := range rows[1:] {
		if !strings.Contains(r, sgrOf(sOK)+"aaaa") {
			t.Fatalf("a wrapped string row is not string-coloured: %q", r)
		}
	}
}

func TestBlockCommentIsDimOnEveryLine(t *testing.T) {
	inColour(t)
	out := strings.Split(renderMarkdown("```c\n/* one\n   two\n   three */\nint x = 1;\n```", 80, false), "\n")
	dim := sgrOf(sDim.Italic(true))
	for _, i := range []int{1, 2, 3} {
		if !strings.Contains(out[i], dim) {
			t.Errorf("comment row %d is not dim: %q", i, out[i])
		}
	}
	if strings.Contains(out[4], dim) || !strings.Contains(out[4], sgrOf(lipgloss.NewStyle().Foreground(cPurple))+"int") {
		t.Errorf("the code after the comment: %q", out[4])
	}
}

func TestHighlightFamilies(t *testing.T) {
	kinds := func(line, lang string) map[string]hlKind {
		spans, _ := highlight(line, lang, hlState{})
		m := map[string]hlKind{}
		for _, s := range spans {
			m[strings.TrimSpace(s.text)] = s.kind
		}
		return m
	}
	py := kinds(`def f(x): return "s" + 42  # done`, "python")
	if py["def"] != hlKeyword || py[`"s"`] != hlString || py["42"] != hlNumber || py["# done"] != hlComment {
		t.Errorf("python: %v", py)
	}
	sh := kinds(`if [ "$X" = 1 ]; then echo 'a b'; fi # end`, "bash")
	if sh["if"] != hlKeyword || sh[`"$X"`] != hlString || sh["'a b'"] != hlString || sh["# end"] != hlComment {
		t.Errorf("shell: %v", sh)
	}
	js := kinds(`{"on": true, "n": -3}`, "json")
	if js[`"on"`] != hlString || js["true"] != hlKeyword || js["-3"] != hlNumber {
		t.Errorf("json: %v", js)
	}
	// A Python triple-quoted string runs on to the next line.
	_, st := highlight(`s = """first`, "python", hlState{})
	spans, st := highlight(`second""" + x`, "python", st)
	if st.open != "" || spans[0].text != `second"""` || spans[0].kind != hlString {
		t.Errorf("triple quote: %+v %+v", spans, st)
	}
	// An unknown language is drawn plain, whole.
	if spans, _ := highlight("anything at all", "brainfuck", hlState{}); len(spans) != 1 || spans[0].kind != hlPlain {
		t.Errorf("plain: %+v", spans)
	}
}
