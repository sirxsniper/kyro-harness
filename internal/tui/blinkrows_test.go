package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The input's cursor is a cell drawn in reverse while it shows and a plain
// space while it is hidden. A row the screen breaks again (the textarea
// measured it narrower than terminals draw it) keeps the cursor's cell in
// both, so the input box is as tall whether the cursor shows or not: the
// rows above it stay where they are as it blinks, and the screen is not
// drawn in full on every blink.
func TestInputBoxKeepsItsHeightAsTheCursorBlinks(t *testing.T) {
	mixed := "Ship the " + zombieM + " units " + thumbs + thumbs + " and "
	for cells(mixed) < 72 {
		mixed += "x"
	}
	end := func(s string) int { return len([]rune(s)) }
	twoLines := strings.Repeat(thumbs, 18) + "\nand the next line"
	for _, c := range []struct {
		name string
		w, h int
		text string
		cur  int
	}{
		{"eighteen thumbs, the row exactly the room", 80, 30, strings.Repeat(thumbs, 18), end(strings.Repeat(thumbs, 18))},
		{"words and emoji, the row exactly the room", 80, 30, mixed, end(mixed)},
		{"the cursor at the end of the first of two lines", 80, 30, twoLines, end(strings.Repeat(thumbs, 18))},
		{"the cursor on a space in the row", 80, 30, mixed, end(mixed) - 5},
		{"forty-eight thumbs and abc", 203, 52, strings.Repeat(thumbs, 48) + "abc", end(strings.Repeat(thumbs, 48) + "abc")},
		{"thirty-seven thumbs and abcd", 160, 45, strings.Repeat(thumbs, 37) + "abcd", end(strings.Repeat(thumbs, 37) + "abcd")},
	} {
		d := newDriftRun(t, c.w, c.h, false, true)
		m := d.m
		m.ta.Focus()
		m.setInput([]rune(c.text), c.cur)
		m.dirty()
		m.View() // the box at its size: drawn in full once
		var rows int
		var screen string
		for i := range 8 {
			hidden := i%2 == 1
			m.ta.Cursor.Blink = hidden
			m.dirty()
			v := m.View()
			lines := strings.Split(v, "\n")
			if len(lines) != c.h {
				t.Errorf("%s at %dx%d, hidden %v: a frame of %d rows", c.name, c.w, c.h, hidden, len(lines))
			}
			if strings.HasPrefix(v, tea.PaintAll) {
				t.Errorf("%s at %dx%d: drawn in full as the cursor turned %s", c.name, c.w, c.h, map[bool]string{true: "off", false: "on"}[hidden])
			}
			if rev := inReverse(v); !hidden && (len(rev) != 1 || cells(rev[0]) != 1) {
				t.Errorf("%s at %dx%d: drawn in reverse with the cursor shown: %q, want the cursor's one cell", c.name, c.w, c.h, rev)
			} else if hidden && len(rev) != 0 {
				t.Errorf("%s at %dx%d: drawn in reverse with the cursor hidden: %q", c.name, c.w, c.h, rev)
			}
			plain := ansi.Strip(v)
			if i == 0 {
				rows, screen = m.fv.footRows, plain
				continue
			}
			if m.fv.footRows != rows {
				t.Errorf("%s at %dx%d: the bottom area is %d rows with the cursor %s, %d with it %s",
					c.name, c.w, c.h, rows, "shown", m.fv.footRows, map[bool]string{true: "hidden", false: "shown"}[hidden])
			}
			if plain != screen {
				t.Errorf("%s at %dx%d: the frame changed as the cursor blinked:\n%s\nthen\n%s", c.name, c.w, c.h, screen, plain)
				break
			}
		}
	}
}

// The drift test's one failure in the release run, at 160x45 in round 1's
// joined emoji ("8 rows, then 7 with the cursor hidden true, drawn in full
// true"), was Bypass's toast going, not the cursor. A turn runs in Bypass
// and the input ends on joined emoji, cut where the drift test cuts it:
// the bottom area is as tall with the cursor shown as hidden, and is not
// drawn in full as it blinks, while the toast shows, through each step of
// its fade and once it has gone. The toast's going is what takes a row
// away. It goes 4.9 s after Bypass turned on, and the drift run read the
// real clock for it, so once it went between two frames of a blink check;
// the run now has a clock of its own (driftRun.now).
func TestTheToastNotTheCursorChangesTheBottomArea(t *testing.T) {
	d := newDriftRun(t, 160, 45, false, false)
	m := d.m
	m.running, m.agentTurn, m.started, m.turnStart = true, true, time.Now(), time.Now()
	m.setMode(permission.Full)
	on := m.bp.toastAt
	life := toastFor + toastSteps*toastFadeAt
	for _, n := range []int{d.w/2 - 30, d.w/4 + 7, d.w - 50} {
		m.ta.SetValue(strings.Repeat("c", n) + strings.Repeat(zombieM, 60))
		m.fitInput()
		with := 0 // the bottom area's rows while the toast shows in full
		for _, at := range []time.Duration{0, toastFor, toastFor + toastFadeAt, toastFor + 2*toastFadeAt, life} {
			d.now = on.Add(at)
			d.draw(false)
			rows, step := m.fv.footRows, m.toastStep()
			for _, hidden := range []bool{true, false, true} {
				d.draw(hidden)
				if m.fv.footRows != rows || d.inFull {
					t.Errorf("%d c's, toast step %d: %d rows with the cursor shown, then %d with it hidden %v, drawn in full %v",
						n, step, rows, m.fv.footRows, hidden, d.inFull)
				}
			}
			switch {
			case at == 0:
				with = rows
			case step >= 0 && rows != with:
				t.Errorf("%d c's: %d rows at toast step %d, %d while it showed in full", n, rows, step, with)
			case step < 0 && rows != with-1:
				t.Errorf("%d c's: %d rows once the toast has gone, %d while it showed: its going takes its one row", n, rows, with)
			}
			if n == d.w/2-30 && step < 0 && (with != 8 || rows != 7) {
				t.Errorf("the release run's case: %d rows with the toast, %d without, want 8 and 7", with, rows)
			}
		}
	}
	if len(d.found) > 0 {
		t.Errorf("%d frames:%s", d.frames, d.report())
	}
}

// inReverse is the text a frame draws in reverse, each run up to the next
// reset or the end of its row.
func inReverse(frame string) []string {
	var out []string
	for _, row := range strings.Split(frame, "\n") {
		for {
			i := strings.Index(row, "\x1b[7m")
			if i < 0 {
				break
			}
			row = row[i+len("\x1b[7m"):]
			j := strings.Index(row, "\x1b[0m")
			if j < 0 {
				j = len(row)
			}
			out = append(out, ansi.Strip(row[:j]))
			row = row[j:]
		}
	}
	return out
}

// A row broken by cells starts each piece with the style set for its first
// character, so a style meant for one cell is drawn on that cell and not
// at the end of the row before it.
func TestHardCellsStartsAPieceWithItsStyle(t *testing.T) {
	got := hardCells("ab\x1b[7mc\x1b[0md", 2)
	want := []string{"ab", "\x1b[7mc\x1b[0md"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
	got = hardCells("ab\x1b[1m", 2)
	if want := []string{"ab\x1b[1m"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("a style at the end: got %q, want %q", got, want)
	}
}

// A row the field padded past the room keeps the cells it has with the
// cursor shown: the hidden cursor's space stays, the padding goes.
func TestTextRowsInKeepsTheHiddenCursor(t *testing.T) {
	row := strings.Repeat(thumbs, 3)
	view := row + " " + strings.Repeat(" ", 6)
	shown := row + "\x1b[7m \x1b[0m" + strings.Repeat(" ", 6)
	hidden, drawn := textRowsIn(view, shown, 12), textRowsIn(shown, "", 12)
	if h, d := strings.Count(hidden, "\n"), strings.Count(drawn, "\n"); h != d || h != 1 {
		t.Errorf("rows with the cursor hidden %q, shown %q", hidden, drawn)
	}
	if got := textRowsIn(view, "", 12); strings.Count(got, "\n") != 0 {
		t.Errorf("without the view as shown, every trailing space should go: %q", got)
	}
}
