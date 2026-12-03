package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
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
