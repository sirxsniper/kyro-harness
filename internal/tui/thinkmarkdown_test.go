package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const thought = "The store keeps `tags` as a list; untag calls **remove**.\n\n\n- so duplicates stay\n- and the test expects rc 1\n\n```python\nnote['tags'].remove(word)\n```\n"

func TestThoughtsDrawInlineMarkdown(t *testing.T) {
	out := ansi.Strip(thinkBlock(thought, 80))
	rows := strings.Split(out, "\n")
	gaps := 0
	for _, r := range rows {
		if r == "  ┊" {
			gaps++
		}
	}
	if strings.Contains(out, "**") || strings.Contains(out, "`") || gaps != 2 {
		t.Fatalf("%d gap rows:\n%s", gaps, out)
	}
	if rows[1] != "  ┊" || rows[2] != "  ┊ • so duplicates stay" {
		t.Fatalf("one gap row for the two blank lines, then the list:\n%s", out)
	}
	// The open thought while it streams is drawn the same way.
	m := thinkingModel(t)
	m.height = 45
	m.reason.open = true
	m.reason.text.WriteString(thought)
	live := ansi.Strip(m.reasonLive(80))
	if strings.Contains(live, "**") || strings.Contains(live, "```") || strings.Count(live, "\n  ┊\n") != 2 {
		t.Fatalf("live:\n%s", live)
	}
}

func TestThoughtLineStyles(t *testing.T) {
	inColour(t)
	line := thinkLine("check `go vet` and **all** of it", 80)
	if !strings.Contains(line, sgrOf(sDim.Bold(true))+"all") || !strings.Contains(line, "go") || strings.Contains(ansi.Strip(line), "`") {
		t.Fatalf("%q", line)
	}
	if !strings.Contains(line, sgrOf(sDim.Italic(true))+"check") {
		t.Fatalf("the body stays dim and italic: %q", line)
	}
}

func TestThoughtBoldHoldsCodeAndItalic(t *testing.T) {
	inColour(t)
	line := thinkLine("**Checking `render.go` first**", 80)
	if plain := ansi.Strip(line); plain != "  ┊ Checking render.go first" {
		t.Fatalf("%q", plain)
	}
	code := sgrOf(lipgloss.NewStyle().Foreground(cCyan).Faint(true))
	if !strings.Contains(line, code+"render.go") || !strings.Contains(line, sgrOf(sDim.Bold(true))+"Checking") {
		t.Fatalf("code in bold: %q", line)
	}
	line = thinkLine("**Note: *this* matters** and **bold *it* bold**", 80)
	if plain := ansi.Strip(line); plain != "  ┊ Note: this matters and bold it bold" {
		t.Fatalf("%q", plain)
	}
	if !strings.Contains(line, sgrOf(sDim.Bold(true).Italic(true))+"this") {
		t.Fatalf("italic in bold: %q", line)
	}
	// A star inside code does not end the bold text around it: the marks
	// go and the code keeps its stars as typed.
	for _, c := range []struct{ in, want, code, after string }{
		{"**Look at `func (m *model) View()`**", "  ┊ Look at func (m *model) View()", "(m", "Look"},
		{"**Check `**kwargs` handling**", "  ┊ Check **kwargs handling", "**kwargs", "handling"},
		{"**run `ls *.go` now**", "  ┊ run ls *.go now", "*.go", "now"},
	} {
		line := thinkLine(c.in, 100)
		if plain := ansi.Strip(line); plain != c.want {
			t.Errorf("%q: got %q, want %q", c.in, plain, c.want)
		}
		if !strings.Contains(line, code+c.code) || !strings.Contains(line, sgrOf(sDim.Bold(true))+c.after) {
			t.Errorf("%q: code in bold: %q", c.in, line)
		}
	}
}

// Italic text in a thought loses its stars and is drawn upright in the
// italic body; the stars of a glob or a sum stay as typed.
func TestThoughtItalicIsDrawnUpright(t *testing.T) {
	inColour(t)
	code := sgrOf(lipgloss.NewStyle().Foreground(cCyan).Faint(true))
	for _, c := range []struct{ in, want, upright, code string }{
		{"M is a position in the *displayed* list", "  ┊ M is a position in the displayed list", "displayed", ""},
		{"only reorder the *unpinned* notes, then run `go vet`", "  ┊ only reorder the unpinned notes, then run go vet", "unpinned", "go"},
		{"*see `cfg.go`* first", "  ┊ see cfg.go first", "see", "cfg.go"},
		{"check `*p` and *this*", "  ┊ check *p and this", "this", "*p"},
		{"**bold** then *it*", "  ┊ bold then it", "it", ""},
		{"*first* and **b**", "  ┊ first and b", "first", ""},
		{"- *one* thing", "  ┊ • one thing", "one", ""},
		{"**Check `**kwargs`** and *this*", "  ┊ Check **kwargs and this", "this", "**kwargs"},
		{"Match *.go and *.py files", "  ┊ Match *.go and *.py files", "", ""},
		{"2 * 3 * 4 is 24", "  ┊ 2 * 3 * 4 is 24", "", ""},
		{"a*b*c stays", "  ┊ a*b*c stays", "", ""},
		{"the *a **b** c* end", "  ┊ the a b c end", "a", ""},
		{"*a **b** c*", "  ┊ a b c", "a", ""},
		{"*see **`cfg.go`** first*", "  ┊ see cfg.go first", "see", "cfg.go"},
		{"*x **a *b* c** y*", "  ┊ x a b c y", "x", ""},
	} {
		line := thinkLine(c.in, 100)
		if plain := ansi.Strip(line); plain != c.want {
			t.Errorf("%q: got %q, want %q", c.in, plain, c.want)
		}
		if c.upright != "" && (!strings.Contains(line, sgrOf(sDim)+c.upright) || strings.Contains(line, sgrOf(sDim.Italic(true))+c.upright)) {
			t.Errorf("%q: %q is not upright: %q", c.in, c.upright, line)
		}
		if c.code != "" && !strings.Contains(line, code+c.code) {
			t.Errorf("%q: %q is not code: %q", c.in, c.code, line)
		}
	}
	// Bold text inside italic text is drawn bold and upright.
	bold := sgrOf(sDim.Bold(true))
	for _, in := range []string{"the *a **b** c* end", "*a **b** c*"} {
		if line := thinkLine(in, 100); !strings.Contains(line, bold+"b") || strings.Contains(line, sgrOf(sDim.Bold(true).Italic(true))+"b") {
			t.Errorf("%q: b is not bold and upright: %q", in, line)
		}
	}
	if line := thinkLine("*x **a *b* c** y*", 100); !strings.Contains(line, bold+"a") || !strings.Contains(line, sgrOf(sDim.Bold(true).Italic(true))+"b") {
		t.Errorf("italic inside bold inside italic: %q", line)
	}
	// The rest of the line stays dim and italic.
	if line := thinkLine("the *displayed* list", 80); !strings.Contains(line, sgrOf(sDim.Italic(true))+"list") {
		t.Fatalf("%q", line)
	}
}

// Drawing a thought's marks takes away stars and backticks only, whatever
// mix of them a line holds.
func TestThoughtMarksKeepTheText(t *testing.T) {
	alphabet := []byte{'*', '`', 'a', ' '}
	plain := func(s string) string {
		s = strings.NewReplacer("*", "", "`", "").Replace(s)
		return strings.Join(strings.Fields(s), " ")
	}
	var walk func(line []byte)
	walk = func(line []byte) {
		if len(line) > 0 {
			in := "x " + string(line)
			got := strings.TrimPrefix(ansi.Strip(thinkLine(in, 100)), "  ┊ ")
			if plain(got) != plain(in) {
				t.Fatalf("%q: drawn as %q", in, got)
			}
		}
		if len(line) == 7 {
			return
		}
		for _, c := range alphabet {
			walk(append(line, c))
		}
	}
	walk(nil)
}
