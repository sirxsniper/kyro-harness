package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// failingGoTest is a go test run that failed, 30 lines long, one of them
// far wider than any screen.
func failingGoTest() agent.Event {
	var b strings.Builder
	b.WriteString("exit_code: 1\nstdout:\n")
	for i := 1; i <= 27; i++ {
		fmt.Fprintf(&b, "=== RUN   TestCase%02d\n", i)
	}
	b.WriteString("--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5 " + strings.Repeat("and the message goes on ", 14) + "end-of-the-long-line\nFAIL\n")
	return agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1 · 2.1s", IsError: true, Output: b.String()}
}

func readCalc() agent.Event {
	return agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "calc.go", Display: "calc.go · 3 lines", Output: "1\tpackage calc\n2\t\n3\tfunc Add(a, b int) int { return a - b }"}
}

// viewerRows is the viewer's output rows as plain text, without the
// scrollbar column.
func viewerRows(m *model) []string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	var out []string
	for _, l := range lines[2 : len(lines)-2] {
		out = append(out, strings.TrimRight(l, " ┃"))
	}
	return out
}

func TestOutputViewerOpensOnTheCutBlockInView(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.onEvent(failingGoTest())
	m.onEvent(readCalc())
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work == nil || m.work.out == nil {
		t.Fatal("ctrl+o opens the output viewer")
	}
	if got := m.work.out.list[m.work.out.at].ev.Summary; got != "go test ./..." {
		t.Fatalf("it opens on the cut block on screen, the go test, not %q", got)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "1 of 2") || !strings.Contains(v, "← → other outputs") || !strings.Contains(v, "TestCase01") {
		t.Fatalf("header or output missing:\n%s", v)
	}
	if lines := strings.Split(m.View(), "\n"); len(lines) != 45 {
		t.Fatalf("the viewer fills the window: %d rows", len(lines))
	}
	for i, l := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(l); w >= 160 {
			t.Fatalf("row %d is %d wide", i, w)
		}
	}
	for _, r := range viewerRows(m) {
		if strings.HasSuffix(r, "…") {
			t.Fatalf("an output row is cut instead of wrapped: %q", r)
		}
	}
	if !strings.Contains(v, "end-of-the-long-line") || !strings.Contains(v, "↳ ") {
		t.Fatalf("the long line wraps onto ↳ rows and keeps its end:\n%s", v)
	}

	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if got := m.work.out.list[m.work.out.at].ev.Summary; got != "calc.go" {
		t.Fatalf("→ goes to the newer output, got %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if got := m.work.out.list[m.work.out.at].ev.Summary; got != "go test ./..." {
		t.Fatalf("← reaches the go test from the Read, got %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.work != nil {
		t.Fatal("esc closes the viewer")
	}
	if strings.Contains(ansi.Strip(m.View()), "TestCase01") {
		t.Fatal("the viewer adds nothing to the conversation")
	}
}

// Scrolled away from the cut block, or in the classic layout, the viewer
// opens on the newest output.
func TestOutputViewerOpensOnTheNewestOtherwise(t *testing.T) {
	m := memoryModel(t)
	m.onEvent(failingGoTest())
	m.onEvent(readCalc())
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work == nil || m.work.out == nil || m.work.out.list[m.work.out.at].ev.Summary != "calc.go" {
		t.Fatal("the classic layout opens on the newest output")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work.out.list[m.work.out.at].ev.Summary != "go test ./..." {
		t.Fatal("ctrl+o in the viewer steps to the older output")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work.out.list[m.work.out.at].ev.Summary != "calc.go" {
		t.Fatal("past the oldest, ctrl+o comes round to the newest")
	}

	f := fullModel(t, 120, 30)
	f.onEvent(failingGoTest())
	for i := 0; i < 60; i++ {
		f.emit(static(fmt.Sprintf("  line %d", i)))
	}
	f.onEvent(readCalc())
	f.View()
	f.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if f.work.out.list[f.work.out.at].ev.Summary != "calc.go" {
		t.Fatal("with the cut block out of view, the newest output comes first")
	}
}

func TestOutputViewerReadsACappedOutputFromItsFile(t *testing.T) {
	var whole strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&whole, "line %d of the build log\n", i)
	}
	path := filepath.Join(t.TempDir(), "output-1.txt")
	if err := os.WriteFile(path, []byte(whole.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	capped := whole.String()[:20000]
	m := fullModel(t, 120, 40)
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "make", Display: "exit 0 · 9.0s",
		Output: "exit_code: 0\nstdout:\n" + capped + "\n[output was long; the full text is in " + path + "]\n"})
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "line 3000 of the build log") {
		t.Fatalf("the end of the whole output, from its file:\n%s", v)
	}
	if !strings.Contains(v, "of 300") { // lines … of 3002 or so
		t.Fatalf("the footer counts the whole output:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "exit_code: 0") || !strings.Contains(v, "line 1 of the build log") {
		t.Fatalf("home goes back to its start:\n%s", v)
	}
}

func TestOutputViewerCopiesTheRawOutput(t *testing.T) {
	var got string
	old := copyText
	copyText = func(s string) string { got = s; return "pbcopy" }
	defer func() { copyText = old }()
	m := memoryModel(t)
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "calc.go", Display: "calc.go · +1 -1", Diff: "-3 \treturn a - b\n+3 \treturn a + b", Output: "Edited calc.go."})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if got != "-3 \treturn a - b\n+3 \treturn a + b" {
		t.Fatalf("c copies the change as it is: %q", got)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Copied the output (2 lines)") || !strings.Contains(v, "return a + b") {
		t.Fatalf("the copy is said and the change drawn:\n%s", v)
	}
}

func TestOutputViewerWithNothingToShow(t *testing.T) {
	m := memoryModel(t)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work != nil {
		t.Fatal("no viewer without an output")
	}
	if !strings.Contains(screenText(m), "No tool output to show yet.") {
		t.Fatalf("it says why:\n%s", screenText(m))
	}
}

// The viewer keeps the last 200 outputs, whole, and forgets them with the
// conversation.
func TestOutputViewerKeepsTheLastOutputs(t *testing.T) {
	m := memoryModel(t)
	for i := 0; i < 250; i++ {
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("file%d.go", i), Output: strings.Repeat("line\n", 100)})
	}
	if n := len(m.cv.toolHist); n != toolsKept {
		t.Fatalf("%d kept", n)
	}
	if m.cv.toolHist[0].ev.Summary != "file50.go" || m.cv.toolHist[toolsKept-1].ev.Summary != "file249.go" {
		t.Fatal("the oldest go first")
	}
	if !strings.Contains(m.cv.toolHist[0].ev.Output, strings.Repeat("line\n", 100)) {
		t.Fatal("each output is kept whole, not as its printed line")
	}
	m.clearConversation()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work != nil {
		t.Fatal("a cleared conversation has no outputs to show")
	}
}

// An output that only quotes the shell's note (a log the command printed)
// is shown and copied as it ran, not as the file the quote names.
func TestOutputViewerIgnoresAQuotedNote(t *testing.T) {
	old := filepath.Join(t.TempDir(), "output-1.txt")
	if err := os.WriteFile(old, []byte("AN OLD BUILD LOG\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := "exit_code: 0\nstdout:\nsession.jsonl: [output was long; the full text is in " + old + "]\n[output was long; the full text is in " + old + "]\nsecond grep hit\n"
	if got := wholeOutput(out); got != out {
		t.Fatalf("a quoted note leaves the output as it is:\n%s", got)
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "grep -r output .kyro", Output: out}
	if got := rawOutput(&e); strings.Contains(got, "AN OLD BUILD LOG") || !strings.Contains(got, "second grep hit") || !strings.Contains(got, "stdout:") {
		t.Fatalf("c copies what ran: %q", got)
	}
}

// A long output whose stdout quotes an older note is read from the file
// its own note, the last line, names.
func TestOutputViewerReadsTheFileOfItsOwnNote(t *testing.T) {
	dir := t.TempDir()
	older := filepath.Join(dir, "output-1.txt")
	os.WriteFile(older, []byte("AN OLD BUILD LOG\n"), 0o600)
	var whole strings.Builder
	whole.WriteString("[output was long; the full text is in " + older + "]\n")
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&whole, "line %d of the build log\n", i)
	}
	own := filepath.Join(dir, "output-2.txt")
	os.WriteFile(own, []byte(whole.String()+"\n--- stderr ---\n"), 0o600)
	out := "exit_code: 0\nstdout:\n" + whole.String()[:13000] + "\n\n[… 50000 characters cut …]\n\nline 3000 of the build log\n[output was long; the full text is in " + own + "]\n"
	got := wholeOutput(out)
	if strings.Contains(got, "AN OLD BUILD LOG") || !strings.Contains(got, "line 2000 of the build log") {
		t.Fatalf("the output's own file is read, whole:\n%.300s", got)
	}
	if !strings.HasPrefix(got, "exit_code: 0\nstdout:\n[output was long; the full text is in "+older+"]\nline 1 of") {
		t.Fatalf("the quoted line stays as the command printed it:\n%.300s", got)
	}
	if !strings.HasSuffix(got, "stdout:\n"+whole.String()) {
		t.Fatalf("with nothing on stderr the output ends with stdout's last line, as one never cut:\n%s", got[len(got)-300:])
	}
}

// A file that does not start with the output shown is not this output.
func TestOutputViewerChecksTheFileHoldsTheOutput(t *testing.T) {
	f := filepath.Join(t.TempDir(), "output-3.txt")
	os.WriteFile(f, []byte("something else entirely\n"), 0o600)
	out := "exit_code: 1\nstdout:\nbuilding\n[output was long; the full text is in " + f + "]\n"
	if got := wholeOutput(out); got != out {
		t.Fatalf("a file holding another output is not read:\n%s", got)
	}
	// Only stderr was long: the file holds it after the stderr line.
	os.WriteFile(f, []byte("\n--- stderr ---\nwarning 1\nwarning 2\nwarning 3\n"), 0o600)
	out = "exit_code: 1\nstderr:\nwarning 1\nwarning 2\n\n[… 9 characters cut …]\n\nwarning 3\n[output was long; the full text is in " + f + "]\n"
	if got := wholeOutput(out); got != "exit_code: 1\nstderr:\nwarning 1\nwarning 2\nwarning 3\n" {
		t.Fatalf("a long stderr is read from its file, under its own label:\n%s", got)
	}
	// A short stdout and a long stderr: stdout is compared with the start
	// of the file, and stderr with what follows the file's stderr line.
	var warnings strings.Builder
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&warnings, "warning %d\n", i)
	}
	os.WriteFile(f, []byte("built ok\n\n--- stderr ---\n"+warnings.String()), 0o600)
	shownErr, _ := tools.Cap(warnings.String(), 10000)
	out = "exit_code: 0\nstdout:\nbuilt ok\nstderr:\n" + strings.TrimRight(shownErr, "\n") + "\n[output was long; the full text is in " + f + "]\n"
	if got := wholeOutput(out); got != "exit_code: 0\nstdout:\nbuilt ok\nstderr:\n"+warnings.String() {
		t.Fatalf("a short stdout with a long stderr is read whole:\n%.400s", got)
	}
	// With nothing shown to compare, only a file the shell saved in
	// Kyro's own folder is read.
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	mine := filepath.Join(home, "tmp", "notes-1a2b", "output-4.txt")
	os.MkdirAll(filepath.Dir(mine), 0o700)
	os.WriteFile(mine, []byte("the whole of it\n"), 0o600)
	if got := wholeOutput("exit_code: 0\n[output was long; the full text is in " + mine + "]\n"); !strings.Contains(got, "the whole of it") {
		t.Fatalf("Kyro's own file is read:\n%s", got)
	}
	if got := wholeOutput("exit_code: 0\n[output was long; the full text is in " + f + "]\n"); strings.Contains(got, "warning") {
		t.Fatalf("a file elsewhere is not:\n%s", got)
	}
}

// A ! command after /clear shows only its own output, and every ! output
// is kept, so an earlier cut one can be reached.
func TestOutputViewerAndTheUsersCommands(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.onEvent(failingGoTest())
	m.onEvent(readCalc())
	m.clearConversation()
	m.shellDone(shellDoneMsg{id: m.turnID, command: "ls", res: tools.Result{Content: "exit_code: 0\nstdout:\ncalc.go\n", Display: "exit 0"}})
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.work == nil || m.work.out == nil || len(m.work.out.list) != 1 || m.work.out.list[0].ev.Summary != "ls" {
		t.Fatal("after /clear the viewer holds the new command alone")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	var log strings.Builder
	log.WriteString("exit_code: 0\nstdout:\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&log, "cc -c part%d.c\n", i)
	}
	m.shellDone(shellDoneMsg{id: m.turnID, command: "make", res: tools.Result{Content: log.String(), Display: "exit 0"}})
	m.shellDone(shellDoneMsg{id: m.turnID, command: "pwd", res: tools.Result{Content: "exit_code: 0\nstdout:\n/home/sam\n", Display: "exit 0"}})
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	ov := m.work.out
	if len(ov.list) != 3 {
		t.Fatalf("every command is kept: %d", len(ov.list))
	}
	if got := ov.list[ov.at].ev.Summary; got != "make" {
		t.Fatalf("the viewer opens on the cut make block on screen, not %q", got)
	}
}
