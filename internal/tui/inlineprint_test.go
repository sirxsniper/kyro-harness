package tui

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// inlineScreen is the renderer of the classic screen, a window w by h with
// the terminal's own scrollback, drawing into a model of the terminal: one
// that counts character by character, or with compose one that draws a
// cluster as one character.
func inlineScreen(w, h int, compose bool) (*tea.Frames, *vtTerm) {
	vt := newVT(w, h)
	vt.compose = compose
	f := tea.NewFrames(vt, w, h)
	f.Do(tea.ExitAltScreen())
	f.Do(tea.FillWindow())
	return f, vt
}

// boxView is an input box w wide and a status bar under it, as the classic
// screen draws them at the bottom.
func boxView(w int) string {
	return "╭" + strings.Repeat("─", w-2) + "╮\n│ input" + strings.Repeat(" ", w-8) + "│\n╰" + strings.Repeat("─", w-2) + "╯\nBYPASS 36% working"
}

// A line printed above the classic screen's view goes over the rows the
// view took. When the terminal draws it shorter than it was measured to
// (flags and joined emoji in a terminal that draws a cluster as one
// character, an emoji newer than a terminal's table), or it wraps, nothing
// of the view's old rows stays beside it or under it: no piece of the box's
// border or of the status bar goes into the scrollback with it.
func TestPrintedLinesLeaveNothingOfTheView(t *testing.T) {
	for _, c := range []struct {
		compose bool
		text    string
		pad     bool
	}{
		{true, "› Next: Flags 🇬🇧 🇯🇵 🇺🇸", true},
		{true, "› Looks good 👍🏽 ship it, the family 👨‍👩‍👧 too", true},
		{false, "› Next: shaking 🫨 bags 🫩 harp 🪉", true},
		{false, "› a line wider than the window wraps onto the next row and its last row is cleared too", false},
		{true, "› a line wider than the window wraps onto the next row and its last row is cleared too", false},
	} {
		t.Run(fmt.Sprintf("%v %s", c.compose, firstCells(c.text, 24)), func(t *testing.T) {
			const w, h = 60, 8
			f, vt := inlineScreen(w, h, c.compose)
			f.Do(tea.Println(strings.Repeat("earlier line\n", h))()) // a full window: the view is at its bottom
			f.Draw(boxView(w))
			line := c.text
			if c.pad {
				line += strings.Repeat(" ", w-tea.CellWidth(line)) // padded to the window, as renderUser pads
				if tea.CellWidth(line) != w || !tea.Uneven(line) {
					t.Fatalf("setup: %d cells, uneven %v", tea.CellWidth(line), tea.Uneven(line))
				}
			}
			f.Do(tea.Println(line)())
			f.Draw(boxView(w))
			rows := vt.screen()
			for i, row := range rows[:h-4] {
				if strings.ContainsAny(row, "─╮╯│") || strings.Contains(row, "working") {
					t.Fatalf("row %d keeps a piece of the view after the printed line: %q\n%s", i, strings.TrimRight(row, " "), strings.Join(rows, "\n"))
				}
			}
			if got := strings.TrimRight(rows[h-1], " "); got != "BYPASS 36% working" {
				t.Fatalf("the status bar is not on the bottom row: %q", got)
			}
		})
	}
}

// Before the printed lines fill the window, the classic screen's view sits
// on the bottom row after a line one terminal draws narrower than another:
// an emoji newer than a terminal's table, joined emoji. The line's rows are
// counted by the fewest cells terminals may draw it in, so the view is not
// padded a row short of the bottom, frame after frame and print after
// print; where the line takes more rows, the terminal's scroll puts the
// view on the bottom row.
func TestViewStaysOnTheBottomRowBeforeTheWindowFills(t *testing.T) {
	const w, h = 60, 20
	for _, line := range []string{
		strings.Repeat("x", 55) + "🫩🫩🫩",
		strings.Repeat("x", 50) + "👨\u200d👩\u200d👧\u200d👦👨\u200d👩\u200d👧\u200d👦👨\u200d👩\u200d👧\u200d👦",
	} {
		for _, compose := range []bool{false, true} {
			f, vt := inlineScreen(w, h, compose)
			f.Do(tea.Println("earlier line")())
			f.Draw(boxView(w))
			f.Do(tea.Println(line)())
			for i := 0; i < 5; i++ {
				f.Draw(boxView(w))
				f.Draw(boxView(w))
				rows := vt.screen()
				if got := strings.TrimRight(rows[h-1], " "); got != "BYPASS 36% working" {
					t.Fatalf("compose %v, %q, %d lines after it: the bottom row is %q:\n%s", compose, line, i, got, strings.Join(rows, "\n"))
				}
				f.Do(tea.Println("short line")())
			}
		}
	}
}

// On the classic screen, the user's message is printed above the input box
// padded to the window. In a terminal that draws a cluster as one character
// a skin tone or a flag makes it end short of the window: the input box's
// border it is printed over is erased first, on every row of the message.
func TestSentMessagePrintedCleanOnTheClassicScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	for _, text := range []string{"Looks good 👍🏽 ship it", strings.TrimSuffix(strings.Repeat("Ship it 🇬🇧\n", 14), "\n")} {
		const w, h = 80, 30
		m := memoryModel(t)
		m.Update(teaSize(w, h))
		f, vt := inlineScreen(w, h, true)
		do := func(cmd tea.Cmd) {
			if cmd == nil {
				return
			}
			if msg := cmd(); msg != nil {
				f.Do(msg)
			}
		}
		f.Draw(m.View())
		for i := 0; i < 40; i++ {
			do(m.emit(static(fmt.Sprintf("  earlier line %d", i))))
			f.Draw(m.View())
		}
		m.ta.SetValue(text)
		m.fitInput()
		f.Draw(m.View())
		m.ta.SetValue("")
		m.fitInput()
		do(m.emit(func(w int) string { return renderUser(text, w) }))
		f.Draw(m.View())
		for i, row := range vt.screen() {
			if strings.Contains(row, "Ship it") || strings.Contains(row, "ship it") {
				if strings.ContainsAny(row, "─╮╯│") {
					t.Fatalf("%q: row %d keeps the input box's border after the message: %q", firstCells(text, 20), i, strings.TrimRight(row, " "))
				}
			}
		}
	}
}

// lockedVT is a model of the terminal a running program writes to from its
// own goroutines, read by the test between frames.
type lockedVT struct {
	mu sync.Mutex
	vt *vtTerm
}

func (l *lockedVT) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.vt.Write(p)
}

func (l *lockedVT) screen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.vt.screen()
}

// editorRun has the terminal a while as an editor does (ctrl+g,
// /instructions): on the alternate screen, which puts the normal screen and
// the cursor back as they were when it ends.
type editorRun struct{ out io.Writer }

func (e *editorRun) Run() error {
	if _, err := io.WriteString(e.out, "\x1b[?1049h\x1b[2J\x1b[Hthe editor"); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	_, err := io.WriteString(e.out, "\x1b[?1049l")
	return err
}
func (e *editorRun) SetStdin(io.Reader)    {}
func (e *editorRun) SetStdout(w io.Writer) { e.out = w }
func (e *editorRun) SetStderr(io.Writer)   {}

// printingEditor has the terminal a while as an editor does that writes
// on the normal screen: emacsclient prints "Waiting for Emacs..." and a new
// line, and vim or nano write there too in a terminal with no alternate
// screen. The new line scrolls the window a row.
type printingEditor struct{ out io.Writer }

func (e *printingEditor) Run() error {
	if _, err := io.WriteString(e.out, "Waiting for Emacs..."); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	_, err := io.WriteString(e.out, "\n")
	return err
}
func (e *printingEditor) SetStdin(io.Reader)    {}
func (e *printingEditor) SetStdout(w io.Writer) { e.out = w }
func (e *printingEditor) SetStderr(io.Writer)   {}

type editorBackMsg struct{}

// classicBottom is the classic screen's bottom area under what is printed
// above it. As the editor hands the terminal back it carries out what
// handBack gives, the model's part, then tells the test.
type classicBottom struct {
	w        int
	back     chan struct{}
	handBack func() tea.Cmd
}

func (c classicBottom) Init() tea.Cmd { return nil }

func (c classicBottom) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(editorBackMsg); ok {
		var cmd tea.Cmd
		if c.handBack != nil {
			cmd = c.handBack()
		}
		return c, tea.Sequence(cmd, func() tea.Msg {
			close(c.back)
			return nil
		})
	}
	return c, nil
}

func (c classicBottom) View() string { return tea.FillPoint + "\n" + boxView(c.w) }

// When the editor hands the terminal back, the classic screen shows what
// it showed before: the conversation above one input box and the status
// bar on the bottom row, not the old box left above a new one with the
// conversation pushed out of the window. An editor on the alternate screen
// puts the window back itself, and the renderer keeps the rows the view
// took, so no frame scrolls it (checked without the model's redraw). One
// that wrote on the normal screen scrolled it, and the model redraws the
// conversation (mouseBack).
func TestEditorHandsTheClassicScreenBack(t *testing.T) {
	const w, h = 80, 20
	for _, c := range []struct {
		name   string
		editor tea.ExecCommand
		lines  int
		redraw bool
	}{
		{"alternate screen", &editorRun{}, 8, false},
		{"normal screen", &printingEditor{}, 30, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := &lockedVT{vt: newVT(w, h)}
			back := make(chan struct{})
			var said []string
			for i := range c.lines {
				said = append(said, fmt.Sprintf("conversation line %d", i))
			}
			bottom := classicBottom{w: w, back: back}
			if c.redraw {
				m := memoryModel(t)
				m.full, m.work = false, nil
				m.width, m.height = w, h
				m.printed = nil
				for _, l := range said {
					m.emit(static(l))
				}
				bottom.handBack = func() tea.Cmd { return m.mouseBack(nil) }
			}
			p := tea.NewProgram(bottom, tea.WithInput(&bytes.Buffer{}), tea.WithOutput(out))
			old := termWrite
			termWrite = func(s string) { p.Raw(s) }
			t.Cleanup(func() { termWrite = old })
			done := make(chan error, 1)
			go func() {
				_, err := p.Run()
				done <- err
			}()
			// settle waits for the status bar on the bottom row, then for the
			// frames after it (60 a second).
			settle := func() {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
					if strings.TrimRight(out.screen()[h-1], " ") == "BYPASS 36% working" {
						break
					}
				}
				time.Sleep(100 * time.Millisecond)
			}
			p.Send(tea.WindowSizeMsg{Width: w, Height: h})
			p.Send(tea.FillWindow())
			p.Println(strings.Join(said, "\n"))
			settle()
			before := out.screen()
			first := fmt.Sprintf("conversation line %d", max(c.lines-(h-4), 0))
			if !strings.Contains(before[0], first) || strings.TrimRight(before[h-1], " ") != "BYPASS 36% working" {
				t.Fatalf("setup: the window shows:\n%s", strings.Join(before, "\n"))
			}
			p.Send(tea.Exec(c.editor, func(error) tea.Msg { return editorBackMsg{} })())
			select {
			case <-back:
			case <-time.After(5 * time.Second):
				t.Fatal("the editor did not hand the terminal back")
			}
			time.Sleep(50 * time.Millisecond)
			settle()
			after := out.screen()
			p.Quit()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if strings.Join(after, "\n") != strings.Join(before, "\n") {
				t.Fatalf("the window after the editor:\n%s\n\nbefore it:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
			}
		})
	}
}

// When the window gets shorter and keeps its width, the terminal keeps its
// bottom row and the rows above the new top go into its scrollback. With
// the / menu open at 80 columns while Kyro works, the view fills the
// window, so those rows are the view's: the reply being written and the
// workflow panel's border. The classic screen is redrawn, so the scrollback
// holds only what was printed: after the window grew in between too, and
// as the work view closes when the window got shorter while it was open.
func TestShorterWindowLeavesNoViewInTheScrollback(t *testing.T) {
	const w, h = 80, 24
	m := frameScene(t, w, h, "/Users/sam/Downloads/NexusOS")
	m.full = false
	m.drawnWidth, m.drawnHeight = w, h
	f, vt := inlineScreen(w, h, false)
	old := termWrite
	termWrite = func(s string) { vt.Write([]byte(s)) }
	t.Cleanup(func() { termWrite = old })
	run := func(cmd tea.Cmd) {
		for _, l := range cmdTree(t, cmd, nil) {
			if l.msg != nil {
				f.Do(l.msg)
			}
		}
		f.Draw(m.View())
	}
	run(m.emit(m.header))
	for i := range 40 {
		run(m.emit(static(fmt.Sprintf("  earlier line %d", i))))
	}
	m.setMode(permission.Full)
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Build a game", Phase: "build", Started: now, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
	m.a.State().Todos = []tools.Todo{{Content: "Add the units", Status: "in_progress", Started: now}}
	m.running, m.agentTurn, m.started, m.turnStart = true, true, now, now
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Looking at the units now"}))
	run(m.flushPrints)
	m.ta.SetValue("/")
	m.panelAt = time.Time{}
	f.Draw(m.View())
	f.Draw(m.View())
	if rows := viewRows(m.view()); rows < h {
		t.Fatalf("setup: the view takes %d rows of the window's %d", rows, h)
	}

	vt.shorten(h - 2)
	f.Do(teaSize(w, h-2))
	_, cmd := m.Update(teaSize(w, h-2))
	m.ta.SetValue("")
	m.fitInput()
	f.Draw(m.View())
	if cmd == nil {
		t.Fatal("a shorter window is not redrawn")
	}
	_, redraw := m.Update(cmd())
	run(redraw)
	for i, row := range vt.history {
		if strings.Contains(row, "Looking at the units") || strings.Contains(row, "╭") {
			t.Errorf("scrollback row %d holds a row of the view: %q", i, strings.TrimRight(row, " "))
		}
	}
	if !strings.Contains(strings.Join(vt.history, "\n"), "earlier line 0") {
		t.Errorf("the redrawn conversation is not in the scrollback:\n%s", strings.Join(vt.history, "\n"))
	}

	// Taller again, which redraws nothing, then as short as the last
	// redraw: redrawn all the same.
	m.Update(teaSize(w, h))
	if _, cmd = m.Update(teaSize(w, h-2)); cmd == nil {
		t.Fatal("a window shorter again is not redrawn")
	}
	if _, redraw = m.Update(cmd()); redraw == nil {
		t.Error("a window shorter again, as short as the last redraw, is not redrawn")
	}
	run(redraw)

	// Shorter, then the work view opens before the redraw is due: the
	// redraw waits for the view to close. On the alternate screen it would
	// print nothing, and what was printed while the view was open would be
	// lost with the conversation in the scrollback.
	vt.shorten(h - 3)
	f.Do(teaSize(w, h-3))
	_, cmd = m.Update(teaSize(w, h-3))
	f.Draw(m.View())
	m.openWork()
	f.Do(tea.EnterAltScreen())
	onAltScreen(m)
	f.Draw(m.View())
	run(m.emit(static("  a line while the work view was open")))
	_, redraw = m.Update(cmd())
	run(redraw)
	closing := m.closeWork()
	f.Do(tea.ExitAltScreen())
	run(closing)
	if !strings.Contains(strings.Join(vt.screen(), "\n"), "a line while the work view was open") {
		t.Errorf("the line printed while the work view was open is not shown:\n%s", strings.Join(vt.screen(), "\n"))
	}
	for i, row := range vt.history {
		if strings.Contains(row, "Looking at the units") || strings.Contains(row, "╭") {
			t.Errorf("scrollback row %d holds a row of the view after the work view closed: %q", i, strings.TrimRight(row, " "))
		}
	}
	if !strings.Contains(strings.Join(vt.history, "\n"), "earlier line 0") {
		t.Errorf("the conversation is not in the scrollback after the work view closed:\n%s", strings.Join(vt.history, "\n"))
	}

	// Shorter while the work view is open: redrawn as the view closes.
	m.openWork()
	onAltScreen(m)
	m.Update(teaSize(w, h-4))
	cleared := false
	termWrite = func(s string) { cleared = cleared || strings.Contains(s, "\x1b[3J") }
	cmdTree(t, m.closeWork(), nil)
	if !cleared {
		t.Error("the conversation is not redrawn as the work view closes in a shorter window")
	}
}
