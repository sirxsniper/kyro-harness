package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// viewerText is every row of the output the viewer holds, read by paging
// from its top to its end, as plain text.
func viewerText(m *model) string {
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	var b strings.Builder
	for i := 0; i < 500; i++ {
		rows := viewerRows(m)
		for j := range rows {
			rows[j] = strings.TrimPrefix(rows[j], " ") // the margin
		}
		b.WriteString(strings.Join(rows[:len(rows)-1], "\n") + "\n")
		ov := m.work.out
		if ov.top >= ov.total-ov.h {
			b.WriteString(rows[len(rows)-1] + "\n")
			break
		}
		ov.scrollBy(ov.h - 1)
	}
	return b.String()
}

// A failed command with one line on stdout and a long stderr, run by the
// shell tool itself: the viewer and c give the whole of it, laid out as an
// output that was not cut, without the shell's advice to the model.
func TestOutputViewerShowsAFailedCommandAsItRan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command is written for sh")
	}
	env := &tools.Env{Root: t.TempDir(), State: tools.NewState(), TmpDir: t.TempDir()}
	res := tools.RunShell{}.Run(context.Background(), env, map[string]any{
		"command": `echo built ok; i=1; while [ $i -le 2000 ]; do echo "warning $i: unused variable" >&2; i=$((i+1)); done; exit 2`,
	})
	if !strings.Contains(res.Content, "[output was long; the full text is in ") || !strings.Contains(res.Content, "The command failed.") {
		t.Fatalf("the shell cuts the output and adds its notes:\n%s", res.Content[len(res.Content)-400:])
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "make", Display: res.Display, IsError: true, Output: res.Content}

	var warnings strings.Builder
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&warnings, "warning %d: unused variable\n", i)
	}
	want := "exit_code: 2\nstdout:\nbuilt ok\nstderr:\n" + strings.TrimRight(warnings.String(), "\n")
	if got := rawOutput(&e); got != want {
		t.Fatalf("c copies the whole output as it ran:\n%.300s\n…\n%s", got, got[max(len(got)-300, 0):])
	}

	m := fullModel(t, 120, 40)
	m.onEvent(e)
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	text := viewerText(m)
	for _, gone := range []string{"The command failed.", "--- stderr ---", "[output was long", "characters cut"} {
		if strings.Contains(text, gone) {
			t.Fatalf("the viewer does not show %q:\n%s", gone, text[max(len(text)-400, 0):])
		}
	}
	for _, kept := range []string{"stdout:\nbuilt ok\nstderr:\nwarning 1: unused", "warning 1500: unused variable", "warning 2000: unused variable"} {
		if !strings.Contains(text, kept) {
			t.Fatalf("the viewer shows %q:\n%.400s", kept, text)
		}
	}
}

// Only the shell's own last lines are its notes: the same words printed by
// the command stay, a timeout keeps its time, and a note about a forgotten
// secret goes. With its file gone, the note that names it stays.
func TestOutputViewerDropsOnlyTheShellsNotes(t *testing.T) {
	out := "exit_code: 1\nstdout:\nThe command failed. (printed by the build script)\n" +
		"[output was long; the full text is in /nowhere/output-1.txt]\n" +
		"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n" +
		"KYRO_SECRET_1 is not held any more: Kyro forgets the passwords and keys typed into the chat when a session closes. Ask the user to give it again.\n"
	e := agent.Event{Tool: "run_shell_command", Output: out}
	want := "exit_code: 1\nstdout:\nThe command failed. (printed by the build script)\n[output was long; the full text is in /nowhere/output-1.txt]"
	if got := rawOutput(&e); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	e.Output = "exit_code: -1\nstdout:\nwaiting for the server\nThe command timed out after 2m0s. If it needs longer, run it again with a longer timeout (at most 600); if it is meant to keep running, use is_background.\n"
	if got := rawOutput(&e); got != "exit_code: -1\nstdout:\nwaiting for the server\n(timed out after 2m0s)" {
		t.Fatalf("a timeout keeps its time: %q", got)
	}
	e.Tool = "read_file"
	e.Output = "1\tThe command failed. Read the error above.\n"
	if got := rawOutput(&e); got != strings.TrimRight(e.Output, "\n") {
		t.Fatalf("other tools' output is kept as it is: %q", got)
	}
}

// A changed line too long for the viewer goes on to ↳ rows on its band:
// the whole of it is shown and no row is cut.
func TestOutputViewerWrapsLongChangedLines(t *testing.T) {
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	long := "Each note keeps its tags in a sorted list; " + strings.Repeat("tag adds a word once and untag removes every copy of it, ", 4) + "and list shows them END-OF-THE-ADDED-LINE"
	old := "Each note keeps its tags in a list; " + strings.Repeat("the old text went on about it at length too, ", 5) + "END-OF-THE-REMOVED-LINE"
	same := "Unchanged: " + strings.Repeat("a long line around the change, ", 8) + "END-OF-THE-CONTEXT-LINE"
	diff := "-3 " + old + "\n+3 " + long + "\n 4 " + same + "\n+5 short"
	m := fullModel(t, 120, 40)
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/plans/notes-tags.md", Display: "+2 -1", Diff: diff, Output: "Replaced .kyro/plans/notes-tags.md."})
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	W := m.width - 1
	for i, l := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(l); w > W {
			t.Fatalf("row %d is %d wide, more than %d", i, w, W)
		}
	}
	rows := viewerRows(m)
	joined := ""
	for _, r := range rows {
		if strings.HasSuffix(r, "…") {
			t.Fatalf("a changed line is cut instead of wrapped: %q", r)
		}
		if i := strings.Index(r, "↳ "); i >= 0 {
			joined += r[i+len("↳ "):]
			if strings.TrimSpace(r[:i]) != "│" {
				t.Fatalf("a row that goes on has no number: %q", r)
			}
		} else {
			joined += "\n" + r
		}
	}
	for _, end := range []string{"END-OF-THE-ADDED-LINE", "END-OF-THE-REMOVED-LINE", "END-OF-THE-CONTEXT-LINE"} {
		if !strings.Contains(joined, end) {
			t.Fatalf("the end of each long line is shown (%s):\n%s", end, strings.Join(rows, "\n"))
		}
	}
	if !strings.Contains(strings.ReplaceAll(joined, " ", ""), strings.ReplaceAll(long, " ", "")) {
		t.Fatalf("the added line is shown whole, in order:\n%s", joined)
	}
	// The rows that go on keep the band of the line they belong to.
	var added []string
	for _, l := range strings.Split(m.View(), "\n") {
		p := ansi.Strip(l)
		if strings.Contains(p, "+ Each note") || strings.Contains(p, "↳ ") && strings.Contains(p, "untag") {
			added = append(added, l)
		}
	}
	// The band's background colour, however the row's text is coloured.
	band := regexp.MustCompile(`48;2;\d+;\d+;\d+`).FindString(sAdd.Render("x"))
	if band == "" || len(added) < 2 {
		t.Fatalf("the added line takes more than one row, on a band %q: %d", band, len(added))
	}
	for _, l := range added {
		if !strings.Contains(l, band) {
			t.Fatalf("a row of the added line is on its band: %q", l)
		}
	}
}

// A changed line is cut after a space where it can be, never into pieces
// wider than their room, and the pieces join up to the line.
func TestSplitCellsKeepsWordsWhole(t *testing.T) {
	text := "untag removes every copy of it, 表表表表表表 and list shows them " + strings.Repeat("x", 40) + " \xff end"
	parts := splitCells(text, 20, 12)
	if strings.Join(parts, "") != text {
		t.Fatalf("the pieces join up to the line: %q", parts)
	}
	for i, p := range parts {
		room := 12
		if i == 0 {
			room = 20
		}
		if w := ansi.StringWidth(p); w > room || w == 0 {
			t.Fatalf("piece %d is %d cells, room %d: %q", i, w, room, p)
		}
	}
	if parts[0] != "untag removes every " {
		t.Fatalf("the first piece ends after a word: %q", parts[0])
	}
	if got := splitCells("表表", 1, 1); strings.Join(got, "") != "表表" || len(got) != 2 {
		t.Fatalf("a character wider than the room still goes on: %q", got)
	}
}

// failingCheck is a check's output of n lines, each saying which it is.
func failingCheck(n int, name string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s line %d: assertion failed in test_tags\n", name, i)
	}
	return b.String()
}

// verify's cut output of a failing check is read back from its file, in
// the place of that check's cut lines; a file that does not start with the
// lines shown is not read.
func TestOutputViewerReadsACutCheckWhole(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cut := func(s string, n int) string { c, _ := tools.Cap(s, n); return strings.TrimSpace(c) }
	unit, smoke := failingCheck(400, "unit"), failingCheck(300, "unit") // the same first lines
	fu, fs := write("output-1.txt", unit), write("output-2.txt", smoke+"smoke ends here\n")
	out := "FAIL  python3 -m unittest -q  (4.2s)\n" + cut(unit, 6000) + "\n[output cut; the whole output is in " + fu + "]\n\n" +
		"FAIL  bash .kyro/checks/tags-smoke.sh  (1.1s)\n" + cut(smoke+"smoke ends here\n", 6000) + "\n[output cut; the whole output is in " + fs + "]\n\n" +
		"PASS  go vet ./...  (0.3s)\n\nVerify failed. Fix the failures above, then run verify again."
	want := "FAIL  python3 -m unittest -q  (4.2s)\n" + strings.TrimSpace(unit) + "\n\n" +
		"FAIL  bash .kyro/checks/tags-smoke.sh  (1.1s)\n" + strings.TrimSpace(smoke+"smoke ends here") + "\n\n" +
		"PASS  go vet ./...  (0.3s)\n\nVerify failed. Fix the failures above, then run verify again."
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", IsError: true, Output: out}
	if got := rawOutput(&e); got != want {
		t.Fatalf("each check's output is read whole from its own file:\n%s", got)
	}

	// try_checks indents a check's output under its line, and a timeout
	// adds a line of advice before it.
	tr := failingCheck(200, "slow")
	ft := write("output-3.txt", strings.TrimSpace(tr))
	indent := func(s string) string { return "    " + strings.ReplaceAll(s, "\n", "\n    ") }
	out = "stopped after 2m (timeout)  bash slow.sh\n" + indent("run it again with a longer timeout, at most 600") + "\n" +
		indent(cut(tr, 1500)+"\n[output cut; the whole output is in "+ft+"]") + "\nexit 0  go vet ./...  (0.3s)"
	want = "stopped after 2m (timeout)  bash slow.sh\n" + indent("run it again with a longer timeout, at most 600") + "\n" +
		indent(strings.TrimSpace(tr)) + "\nexit 0  go vet ./...  (0.3s)"
	e = agent.Event{Kind: agent.EvToolEnd, Tool: "try_checks", Output: out}
	if got := rawOutput(&e); got != want {
		t.Fatalf("an indented check output is read whole, indented:\n%s", got)
	}

	// A check that ends its lines with \r\n, or rewrites a progress line
	// with \r: the result shows what it printed, the file holds it as a
	// terminal leaves it.
	crlf := strings.ReplaceAll(unit, "\n", "\r\n")
	progress := "collecting 10%\rcollecting 100%\r\n" + crlf
	for i, raw := range []string{crlf, progress} {
		f := write(fmt.Sprintf("output-%d.txt", 10+i), tools.TerminalText(raw))
		out = "FAIL  python3 -m unittest -q  (4.2s)\r\n" + cut(raw, 6000) + "\n[output cut; the whole output is in " + f + "]\n\nVerify failed."
		want = "FAIL  python3 -m unittest -q  (4.2s)\n" + strings.TrimSpace(tools.TerminalText(raw)) + "\n\nVerify failed."
		e = agent.Event{Kind: agent.EvToolEnd, Tool: "verify", IsError: true, Output: out}
		if got := rawOutput(&e); got != want {
			t.Fatalf("case %d: a check's output with \\r is read whole, and copied without it:\n%.400s", i, got)
		}
		indented := "exit 1  python3 -m unittest -q  (4.2s)\n" + indent(cut(strings.TrimSpace(raw), 1500)+"\n[output cut; the whole output is in "+f+"]") + "\nexit 0  go vet ./...  (0.3s)"
		want = "exit 1  python3 -m unittest -q  (4.2s)\n" + indent(strings.TrimSpace(tools.TerminalText(raw))) + "\nexit 0  go vet ./...  (0.3s)"
		e = agent.Event{Kind: agent.EvToolEnd, Tool: "try_checks", Output: indented}
		if got := rawOutput(&e); got != want {
			t.Fatalf("case %d: try_checks' output with \\r is read whole, indented:\n%.400s", i, got)
		}
	}

	other := write("output-4.txt", "a different log altogether\n"+unit)
	out = "FAIL  python3 -m unittest -q  (4.2s)\n" + cut(unit, 6000) + "\n[output cut; the whole output is in " + other + "]\n"
	e = agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Output: out}
	if got := rawOutput(&e); got != strings.TrimRight(out, "\n") {
		t.Fatalf("a file that is not this check's output is not read:\n%s", got)
	}

	// In the viewer, the end of the long failure can be reached.
	m := fullModel(t, 120, 40)
	e.Output = "FAIL  python3 -m unittest -q  (4.2s)\n" + cut(unit, 6000) + "\n[output cut; the whole output is in " + fu + "]\n\nVerify failed."
	m.onEvent(e)
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if text := viewerText(m); !strings.Contains(text, "unit line 250: assertion") || strings.Contains(text, "characters cut") {
		t.Fatalf("the viewer shows the check's whole output:\n%.500s", text)
	}
}
