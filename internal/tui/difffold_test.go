package tui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// numbered is a kept diff row for line n of a file: " n x := n".
func numbered(n int) string { return fmt.Sprintf(" %d x := %d", n, n) }

// A change's block shows the first diffFold lines of its diff, then a row
// that says how many more there are and the key that shows them; the
// printed line keeps only those lines (slimTool), and the expanded output
// (ctrl+o) has them all.
func TestChangeFoldsAfterItsFirstLines(t *testing.T) {
	var rows []string
	for i := 1; i <= 30; i++ {
		rows = append(rows, numbered(i))
	}
	rows[10] = "-11 x := 11"
	rows = append(rows[:11], append([]string{"+11 x := eleven"}, rows[11:]...)...)
	e := edited("run.go", rows...)
	slim := slimTool(e)
	if slim.DiffMore != len(rows)-diffFold || strings.Count(slim.Diff, "\n") != diffFold-1 {
		t.Fatalf("the printed line keeps %d lines and leaves %d out", strings.Count(slim.Diff, "\n")+1, slim.DiffMore)
	}
	out := strings.Split(ansi.Strip(renderToolEnd(slim, 120, false)), "\n")
	// The head, diffFold rows, the fold row, and the block's own empty row.
	if len(out) != diffFold+3 || !strings.HasSuffix(out[diffFold+1], moreLines(len(rows)-diffFold)) {
		t.Fatalf("%d rows, the last %q", len(out), out[len(out)-2])
	}
	if !strings.Contains(out[0], "run.go") || !strings.Contains(out[0], "+1 −1") {
		t.Fatalf("the head names the file and its counts: %q", out[0])
	}
	if !strings.HasPrefix(out[11], "  │   11 − ") || !strings.HasPrefix(out[12], "  │   11 + ") {
		t.Fatalf("the changed rows: %q %q", out[11], out[12])
	}
	// Fewer lines than the fold: no fold row.
	short := edited("run.go", rows[:diffFold]...)
	if out := ansi.Strip(renderToolEnd(slimTool(short), 120, false)); strings.Contains(out, "more line") {
		t.Fatalf("a short diff is not folded: %q", out)
	}
	// Expanded: every line.
	if all := strings.Split(ansi.Strip(renderToolEnd(e, 120, true)), "\n"); len(all) != len(rows)+2 || strings.Contains(all[len(all)-2], "more line") {
		t.Fatalf("expanded: %d rows", len(all))
	}
	if drawn := outputRows(&e, 120); len(drawn) != len(rows) {
		t.Fatalf("ctrl+o draws every line: %d rows", len(drawn))
	}
}

// A new file's line says that every line of it is new, in green, and its
// block shows only its first newFileFold lines, as code with no band, then
// how many more there are.
func TestNewFileShowsItsFirstLinesFolded(t *testing.T) {
	inColour(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("+%d echo %d", i, i))
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "run.sh", Display: "run.sh · new, +30 lines", Diff: strings.Join(lines, "\n")}
	out := renderToolEnd(slimTool(e), 120, false)
	rows := strings.Split(ansi.Strip(out), "\n")
	if len(rows) != newFileFold+3 || !strings.HasSuffix(rows[newFileFold+1], moreLines(30-newFileFold)) {
		t.Fatalf("%d rows, the last %q", len(rows), rows[len(rows)-2])
	}
	if !strings.Contains(out, sgrOf(sOK)+"+30 lines") {
		t.Fatalf("the count is green: %q", rows[0])
	}
	if strings.Contains(out, "48;") || !strings.Contains(rows[1], "   1 ▎ echo 1") {
		t.Fatalf("a new file's lines are code, with no band: %q", rows[1])
	}
	// An edit that made the file is drawn the same way.
	e.Tool = "edit"
	if again := ansi.Strip(renderToolEnd(slimTool(e), 120, false)); !strings.Contains(again, "   1 ▎ echo 1") || !strings.Contains(again, moreLines(30-newFileFold)) {
		t.Fatalf("edit making a file: %q", again)
	}
}

// A file written over is a change like an edit: its line carries the
// lines added and removed, and its diff is against what was there, on
// bands, not the new file dumped.
func TestWrittenOverFileShowsItsChange(t *testing.T) {
	inColour(t)
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "notes.txt", Display: "notes.txt  +2 -1",
		Diff: " 1 one\n-2 two\n+2 2\n 3 three\n+4 four"}
	out := renderToolEnd(slimTool(e), 120, false)
	rows := strings.Split(ansi.Strip(out), "\n")
	if !strings.Contains(out, sgrOf(sOK)+"+2") || !strings.Contains(out, sgrOf(sBad)+"−1") {
		t.Fatalf("the counts in green and red: %q", rows[0])
	}
	if len(rows) != 7 || !strings.HasPrefix(rows[2], "  │    2 − two") || !strings.HasPrefix(rows[3], "  │    2 + 2") || !strings.HasPrefix(rows[5], "  │    4 + four") {
		t.Fatalf("the diff's rows: %q", rows)
	}
	if !strings.Contains(out, sgrOf(sDel.Foreground(cBad))+"   2 − ") || !strings.Contains(out, sgrOf(sAdd.Foreground(cOK))+"   2 + ") {
		t.Fatalf("removed on red, added on green: %q", out)
	}
}

// On a 16-colour terminal there are no bands: a removed line is drawn red
// and an added one green whole, as git draws a diff, in the conversation
// and on the ↳ rows of the output viewer, with the changed words reversed.
func TestSixteenColourDiffRowsTakeTheirSignsColour(t *testing.T) {
	withProfile(t, termenv.ANSI, true)
	look := diffLookFor("run.go", []string{" 10 total := price", "-11     return total + oldValue", "+11     return total + newValue", " 12 }"})
	del, add := look.row(1, 100), look.row(2, 100)
	for _, r := range []string{del, add} {
		if strings.Contains(r, "48;") || strings.Contains(r, "[4") || strings.Contains(r, ";4") {
			t.Fatalf("a band in 16 colours: %q", r)
		}
	}
	if !strings.Contains(del, "\x1b[91m    return total + ") || !strings.Contains(del, "\x1b[7;91moldValue") {
		t.Fatalf("the removed line red, its changed word reversed: %q", del)
	}
	if !strings.Contains(add, "\x1b[92m    return total + ") || !strings.Contains(add, "\x1b[7;92mnewValue") {
		t.Fatalf("the added line green, its changed word reversed: %q", add)
	}
	if kept := look.row(0, 100); strings.Contains(kept, "[91m") || strings.Contains(kept, "[92m") {
		t.Fatalf("a kept line is not coloured: %q", kept)
	}
	long := "+12     return fmt.Errorf(\"a long line that goes on past the edge of the output viewer at this width %d\", n)"
	wrapped := diffLookFor("run.go", []string{" 11 x", long}).wrapped(1, 60)
	if len(wrapped) < 2 || !strings.Contains(ansi.Strip(wrapped[1]), "↳") || !strings.Contains(wrapped[1], "[92m") || strings.Contains(wrapped[1], "[4") {
		t.Fatalf("the ↳ row of an added line is green: %q", wrapped)
	}
	// On a light terminal the plain colours, which read on white.
	withProfile(t, termenv.ANSI, false)
	if del := diffLookFor("run.go", []string{"-11     return nil", "+11     return 1"}).row(0, 100); !strings.Contains(del, "\x1b[31m    return ") {
		t.Fatalf("plain red on a light terminal: %q", del)
	}
}

// The colour profile in the terminals of Windows. The style library
// answers true colour for any console on Windows 10 build 14931 or later,
// whatever TERM says, so the console host, Windows Terminal and a ConPTY
// terminal (the Claude desktop app's terminal panel, VS Code) all draw the
// diff's bands; only NO_COLOR turns them off.
func TestDetectProfileInWindowsTerminals(t *testing.T) {
	noTmux := func() string { t.Error("tmux asked outside tmux"); return "" }
	console := "TERM is not set"
	if runtime.GOOS == "windows" {
		console = "Windows console"
	}
	cases := []struct {
		name string
		vars map[string]string
		env  termenv.Profile
		want termenv.Profile
		why  string
	}{
		{"the console host and Windows Terminal", map[string]string{}, termenv.TrueColor, termenv.TrueColor, "true colour (" + console + ")"},
		{"the Claude desktop app's terminal", map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "claude-desktop"}, termenv.TrueColor, termenv.TrueColor, "true colour (COLORTERM=truecolor)"},
		{"a ConPTY terminal that sets neither", map[string]string{"TERM_PROGRAM": "vscode"}, termenv.TrueColor, termenv.TrueColor, "true colour (" + console + ")"},
		{"NO_COLOR in the console", map[string]string{"NO_COLOR": "1"}, termenv.Ascii, termenv.Ascii, "no colour (NO_COLOR is set)"},
	}
	for _, c := range cases {
		p, why := detectProfile(fakeGetenv(c.vars), c.env, noTmux)
		if p != c.want || why != c.why {
			t.Errorf("%s: got %v %q, want %v %q", c.name, p, why, c.want, c.why)
		}
	}
}

// With no colours (NO_COLOR, a dumb terminal) the signs and the numbers
// alone tell the lines apart: nothing is coloured, nothing is lost.
func TestDiffWithoutColoursKeepsItsSigns(t *testing.T) {
	withProfile(t, termenv.Ascii, true)
	out := renderToolEnd(edited("run.go", " 10 func run() error {", "-11     return nil", "+11     return 1", " 12 }"), 100, false)
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("colours with NO_COLOR: %q", out)
	}
	rows := strings.Split(out, "\n")
	if len(rows) < 5 || !strings.HasPrefix(rows[2], "  │   11 −     return nil") || !strings.HasPrefix(rows[3], "  │   11 +     return 1") {
		t.Fatalf("rows: %q", rows)
	}
}

// In the full window a click on a block's fold row ("… 22 more lines ·
// ctrl+o") opens the output viewer on that block's output, as ctrl+o does
// for the newest; a click elsewhere in the block still selects.
func TestClickOnTheFoldRowOpensThatOutput(t *testing.T) {
	m := fullModel(t, 100, 30)
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("+%d x := %d", i, i))
	}
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "a.go", Display: "a.go · new, +40 lines", Diff: strings.Join(lines, "\n")})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "b.go", Display: "b.go · 12 lines"})
	m.View()
	fv := &m.fv
	at := -1
	for i := 0; i < fv.view.len(); i++ {
		if strings.Contains(ansi.Strip(fv.view.at(i)), "· ctrl+o") {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no fold row drawn")
	}
	y := fv.midTop + at - fv.top
	if y < fv.midTop || y >= fv.midTop+fv.shown {
		t.Fatalf("the fold row is off the screen: line %d, top %d, shown %d", at, fv.top, fv.shown)
	}
	m.mouseDown(6, y-1)
	if m.work != nil || !fv.sel.dragging {
		t.Fatal("a click on a code row selects")
	}
	m.mouseDown(6, y)
	if m.work == nil || m.work.out == nil {
		t.Fatal("the output viewer did not open")
	}
	ov := m.work.out
	if ov.list[ov.at].ev.Summary != "a.go" || ov.at != len(ov.list)-2 {
		t.Fatalf("opened on %q, %d of %d", ov.list[ov.at].ev.Summary, ov.at+1, len(ov.list))
	}
	if fv.sel.pressed || fv.sel.dragging {
		t.Fatal("the click selected something")
	}
	if rows := ov.rowsFor(90); len(rows) != 40 || !strings.Contains(ansi.Strip(rows[39]), "40 + x := 40") {
		t.Fatalf("the viewer shows every line on its band: %d rows, last %q", len(rows), rows[len(rows)-1])
	}
	// With a permission box open the click opens nothing, as ctrl+o opens
	// nothing then; it does not select either.
	m.closeWork()
	m.View()
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}}, reply: make(chan agent.PermissionAnswer, 1)})
	m.mouseDown(6, y)
	if m.work != nil {
		t.Fatal("the output viewer opened over the permission box")
	}
	m.perm = nil
}
