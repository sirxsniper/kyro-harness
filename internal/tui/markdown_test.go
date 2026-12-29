package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

const planText = "# Plan: tags for notes\n\n## Goal\n`notes tag N WORD` adds tag WORD to the note shown as N by `list`.\n\n" +
	"## Decisions\n- **Storage**: a note gets `\"tags\": [str, ...]`.\n- **Matching**: whole tag, exact.\n\n> Risk: the README snapshot may drift.\n\n" +
	"| Check | Proves |\n|---|---|\n| `python3 -m unittest -q` | the suite passes |\n\n```bash\npython3 -m unittest -q\n```\n"

// The plan box, history and a live reply draw the same text the same way;
// only the ◆ of a reply differs.
func TestOneMarkdownRenderer(t *testing.T) {
	w := 100
	reply, doc := renderMarkdown(planText, w, true), renderMarkdown(planText, w, false)
	r, d := strings.Split(reply, "\n"), strings.Split(doc, "\n")
	if len(r) != len(d) || !strings.HasPrefix(ansi.Strip(r[0]), "◆ ") || !strings.HasPrefix(ansi.Strip(d[0]), "  ") ||
		strings.TrimPrefix(ansi.Strip(r[0]), "◆ ") != strings.TrimPrefix(ansi.Strip(d[0]), "  ") {
		t.Fatalf("first rows: %q / %q", ansi.Strip(r[0]), ansi.Strip(d[0]))
	}
	if strings.Join(r[1:], "\n") != strings.Join(d[1:], "\n") {
		t.Fatalf("the rest differs:\n%s\n---\n%s", ansi.Strip(reply), ansi.Strip(doc))
	}
	// A live reply streams to exactly the same rows.
	m := &model{width: w}
	for i := 0; i < len(planText); i += 5 {
		m.streamFeed(planText[i:min(i+5, len(planText))])
	}
	m.streamFlush()
	var live []string
	for _, b := range m.printed {
		live = append(live, b(w))
	}
	if strings.Join(live, "\n") != reply {
		t.Fatalf("live:\n%s\n---\nwhole:\n%s", ansi.Strip(strings.Join(live, "\n")), ansi.Strip(reply))
	}
	// History draws the reply that way, and the plan box the document.
	hist := historyBlock([]provider.Message{{Role: "user", Content: "Plan tags."}, {Role: "assistant", Content: planText}}, true)(w)
	if !strings.Contains(hist, reply) {
		t.Fatalf("history:\n%s", ansi.Strip(hist))
	}
	box := ansi.Strip(renderShown("Plan", planText, w+4, false))
	for _, l := range strings.Split(ansi.Strip(doc), "\n") {
		if !strings.Contains(box, l) {
			t.Fatalf("the plan box lacks %q:\n%s", l, box)
		}
	}
	if strings.Contains(box, "◆") || strings.Contains(box, "|---|") || strings.Contains(box, "```") {
		t.Fatalf("plan box:\n%s", box)
	}
}

// /btw and the other documents draw tables as tables.
func TestDocumentsDrawTables(t *testing.T) {
	out := ansi.Strip(renderDoc("Answer:\n\n| a | b |\n|---|---|\n| 1 | 2 |\n", 60))
	if strings.Contains(out, "|---|") || !strings.Contains(out, "─┼─") || !strings.Contains(out, "1 │ 2") {
		t.Fatalf("%s", out)
	}
}

// A line that is only bold text reads as a heading, with a blank row above
// it, also when the bold text holds an italic word.
func TestBoldHeadingWithItalicKeepsItsSpace(t *testing.T) {
	for _, head := range []string{"**Next steps**", "**Next *steps***", "**Next *steps*:**"} {
		rows := strings.Split(ansi.Strip(renderMarkdown("Intro paragraph.\n"+head+"\nRun the tests.", 80, true)), "\n")
		if len(rows) != 4 || rows[0] != "◆ Intro paragraph." || strings.TrimSpace(rows[1]) != "" ||
			!strings.HasPrefix(strings.TrimSpace(rows[2]), "Next steps") || strings.Contains(rows[2], "*") {
			t.Errorf("%s:\n%s", head, strings.Join(rows, "\n"))
		}
	}
}
