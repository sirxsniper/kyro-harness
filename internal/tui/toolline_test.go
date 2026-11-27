package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func askEvent(q string) agent.Event {
	return agent.Event{Kind: agent.EvToolEnd, Tool: "ask_user", Summary: q, Display: "→ Real list numbers"}
}

// Exit codes keep their colour, without a mark: the line's own mark says
// whether the call worked.
func TestExitCodesWithoutMarks(t *testing.T) {
	inColour(t)
	for _, c := range []struct{ in, want string }{{"exit 0 · 0.2s", "exit 0 · 0.2s"}, {"exit 1 · 0.4s", "exit 1 · 0.4s"}, {"+3 -1", "+3 −1"}} {
		got := colourCounts(c.in)
		if ansi.Strip(got) != c.want {
			t.Errorf("%q: %q", c.in, ansi.Strip(got))
		}
	}
	if got := colourCounts("exit 1"); !strings.Contains(got, sgrOf(sBad)+"exit 1") {
		t.Errorf("a failing exit is red: %q", got)
	}
}

// The tasks and workflow mark is one cell wide, as every other mark is.
func TestToolMarksLineUp(t *testing.T) {
	for _, tool := range []string{"todo_write", "workflow", "write_file", "read_file", "run_shell_command"} {
		if icon, _ := toolLook(tool); ansi.StringWidth(icon) != 1 {
			t.Errorf("%s: %q is %d cells", tool, icon, ansi.StringWidth(icon))
		}
	}
}

// A search shows its pattern once, as typed, and the count stays at 80.
func TestSearchLine(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 0; i < 81; i++ {
		b.WriteString("def test_x():\n    pass\n")
	}
	os.WriteFile(filepath.Join(root, "test_notes.py"), []byte(b.String()), 0o644)
	args := map[string]any{"pattern": `def test_|class \w+Test`, "path": "test_notes.py"}
	r := tools.GrepSearch{}.Run(t.Context(), &tools.Env{Root: root, State: tools.NewState()}, args)
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "grep_search", Summary: agent.Summarise("grep_search", args), Display: r.Display}
	if got := ansi.Strip(renderToolEnd(e, 160, false)); got != `  ◇ Search      “def test_|class \w+Test” in test_notes.py · 81 matches` {
		t.Fatalf("%q", got)
	}
	if got := ansi.Strip(renderToolEnd(e, 80, false)); !strings.HasSuffix(got, "· 81 matches") {
		t.Fatalf("at 80: %q", got)
	}
}

func TestDoneDividerKeepsTheRunsTime(t *testing.T) {
	d := ansi.Strip(phaseDivider("final_checks → done · 9m 52s", 100))
	if !strings.HasPrefix(d, "── ✓ Final checks ── ✓ Done · 9m 52s ─") || ansi.StringWidth(d) > 100 {
		t.Fatalf("%q", d)
	}
	if d := ansi.Strip(phaseDivider("build → review", 80)); !strings.HasPrefix(d, "── ✓ Build ── ● Review ─") {
		t.Fatalf("%q", d)
	}
	if phaseDivider("nonsense → done · 1s", 80) != "" {
		t.Fatal("an unknown phase is not a divider")
	}
}
