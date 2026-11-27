package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const wideTable = "| Phase | Agent | What it did | Time | Tokens | Result | Notes |\n" +
	"|---|---|---|---|---|---|---|\n" +
	"| Plan | main | wrote the plan file and the smoke check script | 3m 31s | 88k | approved | one review round with eight findings |\n" +
	"| Build | builder | store and CLI tags, 31 tests, README | 1m 50s | 515k | passed | none |"

func TestWideTableFitsTheColumn(t *testing.T) {
	var words []string
	for _, l := range strings.Split(wideTable, "\n") {
		if !isTableRule(l) {
			words = append(words, strings.Fields(strings.ReplaceAll(l, "|", " "))...)
		}
	}
	for _, w := range []int{80, 120} {
		out := renderMarkdown(wideTable, w, true)
		plain := ansi.Strip(out)
		if strings.Contains(plain, "| Phase") || !strings.Contains(plain, "─┼─") {
			t.Fatalf("%d: not drawn as a table:\n%s", w, plain)
		}
		for _, r := range strings.Split(out, "\n") {
			if ansi.StringWidth(r) > w {
				t.Fatalf("%d: a row is %d wide: %q", w, ansi.StringWidth(r), ansi.Strip(r))
			}
		}
		for _, word := range words {
			if !strings.Contains(plain, word) {
				t.Fatalf("%d: %q is missing:\n%s", w, word, plain)
			}
		}
	}
	// Rows over several lines are kept apart by a rule.
	if n := strings.Count(ansi.Strip(renderMarkdown(wideTable, 80, true)), "─┼─"); n < 2 {
		t.Fatalf("one rule under the header and one between the rows, got %d", n)
	}
}

func TestTableColumnAlignment(t *testing.T) {
	lines := strings.Split("| File | Lines | Status |\n|------|------:|:------:|\n| a.go | 813 | ok |\n| b.go | 2446 | changed |", "\n")
	rows := strings.Split(ansi.Strip(renderTable(lines, 60)), "\n")
	r1, r2 := rows[2], rows[3]
	if strings.Index(r1, "813")+3 != strings.Index(r2, "2446")+4 {
		t.Fatalf("the number column is not right-aligned:\n%s\n%s", r1, r2)
	}
	ok, ch := strings.Index(r1, "ok"), strings.Index(r2, "changed")
	if ok-ch != 2 { // "ok" in the middle of "changed"
		t.Fatalf("the status column is not centred:\n%s\n%s", r1, r2)
	}
}

func TestTableTooWideForColumnsIsStacked(t *testing.T) {
	head := "| " + strings.Repeat("Heading | ", 8)
	rule := "|" + strings.Repeat("---|", 8)
	row := "| " + strings.Repeat("abcdefghijklmnop | ", 8)
	out := ansi.Strip(renderTable([]string{head, rule, row, row}, 40))
	if wide := ansi.Strip(renderTable([]string{head, rule, row}, 60)); !strings.Contains(wide, "Heading: abcdefghijklmnop · Heading: abcdefghijklmnop") {
		t.Fatalf("pairs that fit share a line:\n%s", wide)
	}
	if !strings.Contains(out, "Heading: abcdefghijklmnop\nHeading: abcdefghijklmnop") || strings.Count(out, "Heading: abcdefghijklmnop") != 16 {
		t.Fatalf("not stacked:\n%s", out)
	}
	for _, r := range strings.Split(out, "\n") {
		if ansi.StringWidth(r) > 40 {
			t.Fatalf("a row is too wide: %q", r)
		}
	}
}
