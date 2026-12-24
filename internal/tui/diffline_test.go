package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

func TestChangedLineTextKeepsTheTextColour(t *testing.T) {
	inColour(t)
	look := diffLookFor("", []string{"+41     notes = load(path)", "-42 note = notes[n]"})
	row := look.row(0, 120)
	text := sgrOf(lipgloss.NewStyle().Background(cAddBG).Foreground(cText))
	mark := sgrOf(lipgloss.NewStyle().Background(cAddBG).Foreground(cOK))
	if !strings.Contains(row, mark+"  41 + ") || !strings.Contains(row, text+"    notes = load(path)") {
		t.Fatalf("added line: %q", row)
	}
	del := look.row(1, 120)
	if !strings.Contains(del, sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cBad))+"  42 − ") ||
		!strings.Contains(del, sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cText))+"note = notes[n]") {
		t.Fatalf("removed line: %q", del)
	}
	// The band runs to the same edge whatever the sign's bytes.
	if a, d := lipgloss.Width(row), lipgloss.Width(del); a != 118 || d != 118 {
		t.Fatalf("band widths %d and %d", a, d)
	}
}

func TestNewFileIsCodeNotABand(t *testing.T) {
	inColour(t)
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "check.sh", Display: "check.sh · new, +3 lines",
		Diff: "+1 #!/bin/sh\n+2 \n+3 echo \"ok\" # done"}
	out := renderToolEnd(e, 100, false)
	if strings.Contains(out, "48;") {
		t.Fatalf("a new file has no band: %q", out)
	}
	plain := strings.Split(ansi.Strip(out), "\n")
	if len(plain) < 4 || plain[3] != `  │    3 ▎ echo "ok" # done` {
		t.Fatalf("rows: %q", plain)
	}
	if !strings.Contains(out, sgrOf(sOK)+`"ok"`) || !strings.Contains(out, sgrOf(sDim.Italic(true))+"# done") {
		t.Fatalf("not highlighted as shell: %q", out)
	}
	// One line that is not an addition makes it a change, on bands.
	e.Diff = " 1 #!/bin/sh\n+2 set -e"
	if out := renderToolEnd(e, 100, false); !strings.Contains(out, "48;") {
		t.Fatalf("a change keeps its bands: %q", out)
	}
}

func TestLongProseLineTakesTwoRows(t *testing.T) {
	long := "+13 - Storage: a note gets a list of tags, kept in the order they were added, and a tag given twice is stored once, so untag removes it in one call and list --tag finds it."
	md := diffLookFor("plan.md", []string{" 12 x", long}).row(1, 80)
	rows := strings.Split(md, "\n")
	if len(rows) != 2 {
		t.Fatalf("a .md line: %d rows", len(rows))
	}
	for _, r := range rows {
		if lipgloss.Width(r) > 78 {
			t.Fatalf("too wide: %q", ansi.Strip(r))
		}
	}
	if !strings.HasSuffix(strings.TrimRight(ansi.Strip(rows[1]), " "), "…") || !strings.HasPrefix(ansi.Strip(rows[1]), "  │        ") {
		t.Fatalf("second row: %q", ansi.Strip(rows[1]))
	}
	if py := diffLookFor("x.py", []string{" 12 x", long}).row(1, 80); strings.Contains(py, "\n") {
		t.Fatalf("code lines keep to one row: %q", ansi.Strip(py))
	}
}

// A long new file ends its diff with how many changed lines were left out;
// that line does not turn the file back into bands.
func TestLongNewFileIsCodeNotABand(t *testing.T) {
	inColour(t)
	var lines []string
	for i := 1; i <= 80; i++ {
		lines = append(lines, fmt.Sprintf("+%d echo \"step %d\"", i, i))
	}
	lines = append(lines, " … 2 more changed lines")
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/checks/tags.sh", Display: ".kyro/checks/tags.sh · new, +82 lines",
		Diff: strings.Join(lines, "\n")}
	if out := renderToolEnd(e, 120, true); strings.Contains(out, "48;") || !strings.Contains(ansi.Strip(out), "2 more changed lines") {
		t.Fatalf("the whole diff is on a band: %q", out)
	}
	if out := renderToolEnd(slimTool(e), 120, false); strings.Contains(out, "48;") {
		t.Fatalf("the cut diff is on a band: %q", out)
	}
}
