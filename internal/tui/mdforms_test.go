package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestQuotesWrapAndKeepEveryWord(t *testing.T) {
	q := "> **Note:** " + strings.Repeat("a quote with `code` in it that runs on ", 8)
	out := renderLine(q, false, false, 80)
	plain := ansi.Strip(out)
	for _, r := range strings.Split(out, "\n") {
		if ansi.StringWidth(r) > 80 {
			t.Fatalf("a quote row is %d wide: %q", ansi.StringWidth(r), ansi.Strip(r))
		}
		if !strings.HasPrefix(ansi.Strip(r), "  │ ") {
			t.Fatalf("a quote row without its bar: %q", ansi.Strip(r))
		}
	}
	if got, want := strings.Count(plain, "code in it"), 8; got != want || strings.Contains(plain, "**") || strings.Contains(plain, "`") {
		t.Fatalf("quote:\n%s", plain)
	}
}

func TestHeadingsByLevel(t *testing.T) {
	inColour(t)
	h1 := renderLine("# Release `v2` notes", false, false, 80)
	if p := strings.Split(ansi.Strip(h1), "\n"); len(p) != 2 || p[0] != "  Release v2 notes" || strings.TrimSpace(p[1]) != strings.Repeat("━", len("Release v2 notes")) {
		t.Fatalf("h1: %q", p)
	}
	accent, text := sgrOf(sAccent.Bold(true)), sgrOf(lipgloss.NewStyle().Foreground(cText).Bold(true))
	if h2 := renderLine("## Goal", false, false, 80); !strings.Contains(h2, accent) || strings.Contains(ansi.Strip(h2), "━") {
		t.Fatalf("h2: %q", h2)
	}
	if h3 := renderLine("### Steps", false, false, 80); !strings.Contains(h3, text) || strings.Contains(h3, accent) {
		t.Fatalf("h3: %q", h3)
	}
	// Code in a heading keeps its own colour inside the heading's.
	if !strings.Contains(h1, sgrOf(sCode)+"v2") {
		t.Fatalf("code in a heading: %q", h1)
	}
}

func TestInlineForms(t *testing.T) {
	inColour(t)
	cases := []struct{ in, want string }{
		{"- [ ] write the test", "□ write the test"},
		{"- [x] fix the bug", "✓ fix the bug"},
		{"it was ~~wrong~~ right", "it was wrong right"},
		{"keep __init__ and __pycache__ as typed", "keep __init__ and __pycache__ as typed"},
		{"see https://go.dev/doc/effective_go.", "see https://go.dev/doc/effective_go."},
		{"[the docs](https://go.dev/doc)", "the docs (https://go.dev/doc)"},
		{"Open **https://example.com/docs** now", "Open https://example.com/docs now"},
		{"See *https://example.com*.", "See https://example.com."},
		{"Was ~~https://old.example.com~~ before", "Was https://old.example.com before"},
		{"[the `tags` docs](https://go.dev/doc)", "the tags docs (https://go.dev/doc)"},
		{"at https://go.dev`x`", "at https://go.devx"},
		{"~~`old.go` is gone~~", "old.go is gone"},
		{"**bold *it* bold**", "bold it bold"},
		{"**Note: *this* matters**", "Note: this matters"},
		{"***Do* not push**", "Do not push"},
		{"**a** and **b**", "a and b"},
		{"***both***", "both"},
		{"match *.go and *.py files", "match *.go and *.py files"},
	}
	for _, c := range cases {
		if got := ansi.Strip(inline(c.in)); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	// A bare address is drawn as a link, without the full stop after it.
	if got := inline("see https://go.dev/doc/effective_go."); !strings.Contains(got, sgrOf(sLinkTxt)+"https://go.dev/doc/effective_go\x1b[0m.") {
		t.Errorf("bare address: %q", got)
	}
	if got := inline("~~gone~~"); !strings.Contains(got, sgrOf(sDim.Strikethrough(true))+"gone") {
		t.Errorf("strikethrough: %q", got)
	}
	// Code and addresses in struck text keep their own colours, and the
	// strike stays on over them.
	strike := sgrOf(sDim.Strikethrough(true))
	if got := inline("~~see `old.go` at https://old.example.com~~"); !strings.HasPrefix(got, strike) ||
		!strings.Contains(got, sgrOf(sLinkTxt)) || !strings.Contains(got, sgrOf(sCode)+"old.go\x1b[0m"+strike) {
		t.Errorf("struck code and address: %q", got)
	}
	// Code in a link's text is drawn as code.
	if got := inline("[the `tags` docs](https://go.dev/doc)"); !strings.Contains(got, sgrOf(sCode)+"tags") {
		t.Errorf("code in a link: %q", got)
	}
	// An address in bold is drawn as a link inside bold text, the bold
	// holding to its end.
	if got := inline("Open **https://example.com/docs** now"); !strings.Contains(got, sgrOf(sBold)+sgrOf(sLinkTxt)+"https://example.com/docs\x1b[0m") {
		t.Errorf("bold address: %q", got)
	}
	// The text after an address or code inside bold or italic text is still
	// drawn bold or italic.
	bold, italic := sgrOf(sBold), sgrOf(lipgloss.NewStyle().Italic(true))
	for _, c := range []struct{ in, plain, on, after string }{
		{"**see https://x.com now**", "see https://x.com now", bold, " now"},
		{"**a `b` c**", "a b c", bold, " c"},
		{"*see https://x.com now*", "see https://x.com now", italic, " now"},
		{"*a `b` c*", "a b c", italic, " c"},
		{"*a **b** c*", "a b c", italic, " c"},
		{"**a ~~b~~ c**", "a b c", bold, " c"},
		{"**bold *it* bold**", "bold it bold", bold, " bold"},
	} {
		if got := inline(c.in); ansi.Strip(got) != c.plain || !strings.Contains(got, "\x1b[0m"+c.on+c.after+"\x1b[0m") {
			t.Errorf("%q: %q", c.in, got)
		}
	}
	// Italic text inside bold is drawn italic inside the bold, and two bold
	// spans on a line stay two.
	if got := inline("**bold *it* bold**"); !strings.HasPrefix(got, bold+"bold ") || !strings.Contains(got, italic+"it\x1b[0m") {
		t.Errorf("italic in bold: %q", got)
	}
	if got := inline("**a** and **b**"); strings.Count(got, bold) != 2 || !strings.Contains(got, "\x1b[0m and ") {
		t.Errorf("two bold spans: %q", got)
	}
	if got := ansi.Strip(renderMarkdown("**Do *not* push the branch.**", 80, true)); strings.Contains(got, "*") || !strings.Contains(got, "Do not push the branch.") {
		t.Errorf("a bold reply line with italic in it: %q", got)
	}
	// A reply line wrapped over rows keeps the bold on the rows after an
	// address.
	wrapped := strings.Split(renderLine("**Open https://localhost:8080 in your browser and sign in as admin.**", false, false, 40), "\n")
	if len(wrapped) < 2 {
		t.Fatalf("wrapped bold rows: %q", wrapped)
	}
	for _, r := range wrapped {
		if !strings.Contains(r, bold) {
			t.Errorf("a row without bold: %q", r)
		}
	}
	// A task item's text hangs under its first word, as a bullet's does.
	rows := strings.Split(ansi.Strip(renderLine("- [ ] "+strings.Repeat("word ", 20), false, false, 40)), "\n")
	if len(rows) < 2 || !strings.HasPrefix(rows[1], "    word") {
		t.Errorf("task item rows: %q", rows)
	}
}

func TestProseWrapsAt110OnWideScreens(t *testing.T) {
	text := strings.Repeat("A long paragraph of reply prose that goes on. ", 12) + "\n\n- " + strings.Repeat("list words ", 30) +
		"\n\n> " + strings.Repeat("quoted words ", 30) + "\n\n```\n" + strings.Repeat("x", 180) + "\n```"
	out := renderMarkdown(text, 200, true)
	wide := false
	for _, r := range strings.Split(out, "\n") {
		w := ansi.StringWidth(r)
		if strings.Contains(ansi.Strip(r), "xxxx") {
			wide = wide || w > 112 // code keeps the full width
			continue
		}
		if w > 112 {
			t.Fatalf("a prose row is %d wide: %q", w, ansi.Strip(r))
		}
	}
	if !wide {
		t.Fatal("a code row should use the full width")
	}
}
