package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// diffScreen is a screen on a folder where two turns changed files: the
// first one file, the latest every kind of change there is.
func diffScreen(t *testing.T) (m *model, write func(name, text string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	write = func(name, text string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var code []string
	for i := 1; i <= 90; i++ {
		code = append(code, fmt.Sprintf("\tline%d := \"value %d\"", i, i))
	}
	program := func() string { return "package main\n\nfunc main() {\n" + strings.Join(code, "\n") + "\n}\n" }
	write("main.go", program())
	write("gone.txt", "a\nb\n")
	write("docs/old name.md", strings.Repeat("the same words\n", 20))
	write("logo.bin", "\x00\x01\x02")
	st := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	turn := func(text string, work func()) {
		t.Helper()
		id, err := st.Take(context.Background(), text)
		if err != nil {
			t.Fatal(err)
		}
		log.Event(review.Kind, review.Event{Op: review.Start, Snap: id, Text: text})
		work()
		cs, tree, err := st.ChangesTo(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		log.Event(review.Kind, review.Event{Op: review.End, Snap: id, Tree: tree, Files: len(cs)})
	}
	turn("write the notes", func() { write("notes.txt", "first\n") })
	turn("change everything there is to change", func() {
		code[4], code[60] = "\tline5 := \"another value\"", "\tline61 := \"changed too\""
		write("main.go", program())
		write("internal/some/quite/deep/folder/with a long name.go", "package folder\n")
		write("logo.bin", "\x00\x01\x03\x04")
		write("big.txt", strings.Repeat("one more line\n", 5000))
		os.Remove(filepath.Join(root, "gone.txt"))
		os.Rename(filepath.Join(root, "docs", "old name.md"), filepath.Join(root, "docs", "new name.md"))
	})
	a := agent.New(agent.Config{
		Root: root, Main: agent.Model{Provider: "fake", Client: provider.New("http://127.0.0.1:1", ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: st, Log: log,
	}, NewBridge())
	a.LoadMessages(nil)
	m = newModel(Options{Agent: a, Root: root, Settings: &config.Settings{}})
	m.width, m.height = 150, 40
	return m, write
}

// press sends keys to the review screen and does what they ask for.
func pressDiff(m *model, keys ...string) {
	named := map[string]tea.KeyType{"esc": tea.KeyEsc, "enter": tea.KeyEnter, "right": tea.KeyRight, "up": tea.KeyUp, "end": tea.KeyEnd}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if kind, ok := named[k]; ok {
			msg = tea.KeyMsg{Type: kind}
		}
		diffCmds(m, m.keyWork(msg))
		if m.work != nil {
			m.viewWork()
		}
	}
}

// diffCmds runs a command's parts that read a change; the rest are the
// terminal's.
func diffCmds(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			diffCmds(m, c)
		}
	case funcMsg:
		diffCmds(m, msg(m))
	}
}

func TestDiffShowsThisTurn(t *testing.T) {
	m, _ := diffScreen(t)
	diffCmds(m, m.slash("/diff"))
	if m.work == nil || m.work.diff == nil {
		t.Fatal("/diff opens its screen")
	}
	d := m.work.diff
	see := func() string { return ansiStrip(m.viewWork()) }
	v := see()
	for _, want := range []string{"DIFF", "this turn · 6 files", "change everything there is to change", "FILES", "1/6", "esc back"} {
		if !strings.Contains(v, want) {
			t.Fatalf("%q is missing:\n%s", want, v)
		}
	}
	if strings.Contains(v, "notes.txt") {
		t.Fatalf("the first turn's file is not this turn's:\n%s", v)
	}
	want := map[string][]string{
		"big.txt":          {"new file", "+5000", "more changed lines are not shown here", "one more line"},
		"docs/new name.md": {"moved from docs/old name.md", "Its contents are the same."},
		"gone.txt":         {"deleted", "−2"},
		"internal/some/quite/deep/folder/with a long name.go": {"new file", "package folder"},
		"logo.bin": {"binary", "what is in it is not shown"},
		"main.go":  {"changed · +2 −2", "▸ change 1 of 2 · line 5", "another value", "change 2 of 2 · line 61 · func main()"},
	}
	for i, f := range d.read.Files {
		v := see()
		for _, w := range want[f.Path] {
			if !strings.Contains(v, w) {
				t.Errorf("%s: %q is missing:\n%s", f.Path, w, v)
			}
		}
		if len(want[f.Path]) == 0 || !strings.Contains(v, fmt.Sprintf("%d/6", i+1)) {
			t.Errorf("%s: not expected, or not the one chosen:\n%s", f.Path, v)
		}
		pressDiff(m, "right")
	}
	if d.note == "" || d.sel != 5 {
		t.Fatalf("past the last file it stays and says so: %d %q", d.sel, d.note)
	}
	// From part to part, also into the file before.
	pressDiff(m, "n")
	if d.hunk != 1 || !strings.Contains(see(), "▸ change 2 of 2") {
		t.Fatalf("n goes to the next change:\n%s", see())
	}
	pressDiff(m, "n")
	if d.note == "" || d.hunk != 1 {
		t.Fatalf("after the last change it says so: %q", d.note)
	}
	pressDiff(m, "p", "p")
	if d.read.Files[d.sel].Path != "logo.bin" || d.note != "" {
		t.Fatalf("p goes back into the file before: %s %q", d.read.Files[d.sel].Path, d.note)
	}
	pressDiff(m, "esc")
	if m.work != nil {
		t.Fatal("esc goes back to the conversation")
	}
}

// Every size it can be opened in shows whole rows, no wider than the
// window, for each file and each choice.
func TestDiffFitsTheWindow(t *testing.T) {
	m, _ := diffScreen(t)
	diffCmds(m, m.slash("/diff"))
	for _, size := range [][2]int{{200, 60}, {150, 40}, {100, 30}, {80, 24}, {79, 24}, {60, 30}, {60, 20}, {50, 16}} {
		m.width, m.height = size[0], size[1]
		check := func(what string) {
			t.Helper()
			v := m.viewWork()
			lines := strings.Split(v, "\n")
			if len(lines) != size[1] {
				t.Errorf("%v %s: %d rows", size, what, len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w >= size[0] {
					t.Errorf("%v %s: row %d is %d wide: %q", size, what, i, w, ansiStrip(l))
				}
			}
			if last := ansiStrip(lines[len(lines)-1]); !strings.HasSuffix(last, "esc back") && m.work.diff.note == "" {
				t.Errorf("%v %s: the keys do not say how to go back: %q", size, what, last)
			}
			if m.work.diff.paneH < 4 {
				t.Errorf("%v %s: only %d rows for the changes", size, what, m.work.diff.paneH)
			}
		}
		pressDiff(m, "t")
		for i := range m.work.diff.read.Files {
			check(fmt.Sprint("file ", i))
			pressDiff(m, "end")
			check(fmt.Sprint("end of file ", i))
			pressDiff(m, "right")
		}
		pressDiff(m, "e")
		check("turns")
		pressDiff(m, "s")
		check("session")
		pressDiff(m, "u")
		check("uncommitted")
	}
}

func TestDiffSwitchesWhatIsShown(t *testing.T) {
	m, write := diffScreen(t)
	diffCmds(m, m.slash("/diff earlier"))
	see := func() string { return ansiStrip(m.viewWork()) }
	if v := see(); !strings.Contains(v, "TURNS") || !strings.Contains(v, "write the notes") || !strings.Contains(v, "Enter shows what this turn changed.") {
		t.Fatalf("the turns to choose from:\n%s", v)
	}
	pressDiff(m, "enter")
	if v := see(); !strings.Contains(v, "an earlier turn · 1 file +1") || !strings.Contains(v, "notes.txt") || strings.Contains(v, "main.go") {
		t.Fatalf("the earlier turn:\n%s", v)
	}
	pressDiff(m, "e", "up", "esc")
	if v := see(); !strings.Contains(v, "an earlier turn") || !strings.Contains(v, "FILES") {
		t.Fatalf("esc in the turns goes back to the files:\n%s", v)
	}
	write("mine.txt", "the user's own\n")
	pressDiff(m, "s")
	if v := see(); !strings.Contains(v, "this session · 7 files") || strings.Contains(v, "mine.txt") {
		t.Fatalf("the session, without the user's own file:\n%s", v)
	}
	pressDiff(m, "u")
	if v := see(); !strings.Contains(v, "not committed yet") || !strings.Contains(v, "s the whole session") {
		t.Fatalf("a folder without git says so:\n%s", v)
	}
	pressDiff(m, "t")
	if v := see(); !strings.Contains(v, "this turn · 6 files") {
		t.Fatalf("back to this turn:\n%s", v)
	}
	pressDiff(m, "esc")
	if m.slash("/diff nonsense"); m.work != nil || !strings.Contains(printedPlain(m), "does not know “nonsense”") {
		t.Fatalf("a word it does not know:\n%s", printedPlain(m))
	}
}

// An answer that comes after the screen was closed, or after another one
// was asked for, is dropped.
func TestDiffDropsALateAnswer(t *testing.T) {
	m, _ := diffScreen(t)
	m.work = &workView{diff: &diffView{rowsAt: -1, stop: func() {}}}
	d := m.work.diff
	first := m.showDiff(review.OneTurn, 0)
	second := m.showDiff(review.OneTurn, 1)
	diffCmds(m, second)
	diffCmds(m, first)
	if d.loading || len(d.read.Files) != 6 {
		t.Fatalf("the first reading took the second's place: %+v", d.read)
	}
	late := m.showDiff(review.WholeSession, 0)
	m.keyWork(tea.KeyMsg{Type: tea.KeyEsc})
	diffCmds(m, late)
	if m.work != nil || len(d.read.Files) != 0 {
		t.Fatal("a closed screen takes no answer")
	}
}

func TestDiffTakesTheMouse(t *testing.T) {
	m, _ := diffScreen(t)
	diffCmds(m, m.slash("/diff"))
	for _, width := range []int{120, 60} {
		m.width = width
		pressDiff(m, "t")
		d := m.work.diff
		row := func(name string) int {
			for y, l := range strings.Split(ansiStrip(m.viewWork()), "\n") {
				if y >= d.listTop && strings.Contains(l, name) {
					return y
				}
			}
			t.Fatalf("%s is not listed:\n%s", name, ansiStrip(m.viewWork()))
			return 0
		}
		mouse := func(x, y int, b tea.MouseButton) {
			diffCmds(m, m.mouseWork(tea.MouseMsg{X: x, Y: y, Button: b, Action: tea.MouseActionPress}))
			m.viewWork()
		}
		mouse(5, row("gone.txt"), tea.MouseButtonLeft)
		if d.read.Files[d.sel].Path != "gone.txt" {
			t.Fatalf("%d: a click shows the file, not %s", width, d.read.Files[d.sel].Path)
		}
		mouse(5, d.listTop+1, tea.MouseButtonWheelUp)
		if d.sel != 1 {
			t.Fatalf("%d: the wheel over the list goes to the file before: %d", width, d.sel)
		}
		mouse(5, d.listTop+1, tea.MouseButtonWheelUp)
		mouse(width-10, 25, tea.MouseButtonWheelDown)
		if d.sel != 0 || d.top != 3 {
			t.Fatalf("%d: the wheel over the changes scrolls them: file %d, row %d", width, d.sel, d.top)
		}
	}
}

// A page of the console gets the change as text; no screen opens here.
func TestDiffAnswersAPage(t *testing.T) {
	m, _ := diffScreen(t)
	run := func(word string) {
		t.Helper()
		res := &rcResult{id: "x"}
		m.rc.cmd.res = res
		cmd := m.rcRun(rcCmdMsg{Type: "run_command", ID: "x", Name: "diff", Args: word}, res)
		m.rc.cmd.res = nil
		if res.refused || res.wait {
			t.Fatalf("/diff %s is answered at once: %+v", word, res)
		}
		diffCmds(m, cmd)
	}
	last := func() string {
		text := ""
		for _, it := range m.mirror().Items() {
			if it.Kind == "command_output" {
				text = fmt.Sprint(it.Fields["text"])
			}
		}
		return text
	}
	run("session")
	if m.work != nil {
		t.Fatal("a page's /diff opens nothing on this screen")
	}
	if got := last(); !strings.Contains(got, "Changes: this session · 7 files") {
		t.Fatalf("the page's answer:\n%.600s", got)
	}
	if p := printedPlain(m); !strings.Contains(p, "The console asked what changed (this session)") || strings.Contains(p, "one more line") {
		t.Fatalf("this screen says it in a line:\n%.600s", p)
	}
	run("uncommitted")
	if p := printedPlain(m); !strings.Contains(p, "git") {
		t.Fatalf("why there is nothing is said:\n%s", p)
	}
	// An earlier turn is chosen on the page.
	run("earlier")
	if m.pick == nil || len(m.pick.items) != 2 || m.work != nil {
		t.Fatal("the turns come as a question the page can answer")
	}
	pick := m.pick
	m.pick = nil
	m.rc.cmd.res = &rcResult{id: "y"}
	cmd := pick.onPick(pick.items[1])
	m.rc.cmd.res = nil
	diffCmds(m, cmd)
	got := last()
	for _, want := range []string{"Changes: an earlier turn · 1 file +1", "“write the notes”", "A notes.txt +1", "+++ b/notes.txt", "+first"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q is missing:\n%s", want, got)
		}
	}
}

// With no snapshots, /diff says why instead of an empty screen.
func TestDiffWithoutSnapshots(t *testing.T) {
	m, _ := rcModel(t, nil)
	diffCmds(m, m.slash("/diff"))
	if v := ansiStrip(m.viewWork()); !strings.Contains(v, "Snapshots are off here") || !strings.Contains(v, "u what is not committed yet") {
		t.Fatalf("%s", v)
	}
}
