package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// shownRows is what the input box shows, a string per row, trailing spaces
// cut.
func shownRows(m *model) []string {
	rows := strings.Split(strings.TrimSuffix(ansi.Strip(m.ta.View()), "\n"), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

// rowsToShow is what a box of h rows must show of text with the cursor at
// its end: all of it from its first row, or, for a message taller than the
// box, its last h rows. ref draws the whole text in a box tall enough.
func rowsToShow(ref *model, text string, width, h int) []string {
	ref.ta.SetWidth(width)
	ref.ta.SetHeight(500)
	ref.ta.SetValue(text)
	all := shownRows(ref)[:textRows(text, width)]
	if len(all) > h {
		all = all[len(all)-h:]
	}
	return all
}

// boxCheck compares what the box shows with what it must show, after each
// key.
func boxCheck(t *testing.T, ref, m *model, step string) {
	t.Helper()
	got := shownRows(m)
	want := rowsToShow(ref, m.ta.Value(), m.ta.Width(), m.ta.Height())
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s: a box of %d rows shows\n%q\nwant\n%q", step, m.ta.Height(), got, want)
	}
}

// A long message typed a key at a time shows from its first word while the
// box grows, with no blank row under it; from ten rows on it shows the rows
// down to the cursor.
func TestTypedMessageShowsFromItsFirstWord(t *testing.T) {
	ref := memoryModel(t)
	text := ("Firstword " + strings.Repeat("and more words ", 30))[:300]
	for _, cols := range []int{100, 60, 40} {
		m := memoryModel(t)
		m.Update(teaSize(cols, 30))
		grown := 0
		for i, r := range text {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			boxCheck(t, ref, m, fmt.Sprintf("%d columns, %d characters", cols, i+1))
			if first := shownRows(m)[0]; m.ta.Height() < inputRows && (first == "" || !strings.HasPrefix(text, first)) {
				t.Fatalf("%d columns, %d characters: the box of %d rows starts at %q", cols, i+1, m.ta.Height(), first)
			}
			grown = max(grown, m.ta.Height())
		}
		if grown < 4 {
			t.Fatalf("%d columns: the box grew to %d rows only", cols, grown)
		}
		// A wider window seats the text again from its first row.
		m.Update(teaSize(160, 45))
		boxCheck(t, ref, m, fmt.Sprintf("%d columns, then 160", cols))
	}
}

// Lines made with ctrl+j show from the first, one under another, and the
// box shows the last ten once there are more; taking them away again with
// backspace leaves no blank row.
func TestNewLinesShowFromTheFirstLine(t *testing.T) {
	ref := memoryModel(t)
	m := memoryModel(t)
	m.Update(teaSize(100, 30))
	for i := 1; i <= 14; i++ {
		if i > 1 {
			m.Update(press1(tea.KeyCtrlJ))
			boxCheck(t, ref, m, fmt.Sprintf("new line %d", i))
		}
		for _, r := range fmt.Sprintf("line %d", i) {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			boxCheck(t, ref, m, fmt.Sprintf("line %d", i))
		}
		if h := m.ta.Height(); h < inputRows && shownRows(m)[0] != "line 1" {
			t.Fatalf("%d lines: the box starts at %q", i, shownRows(m)[0])
		}
	}
	// A short paste at full height still shows the cursor's row.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\npasted 1\npasted 2"), Paste: true})
	boxCheck(t, ref, m, "a paste at full height")
	for n := 0; m.ta.Value() != ""; n++ {
		m.Update(press1(tea.KeyBackspace))
		boxCheck(t, ref, m, fmt.Sprintf("backspace %d", n+1))
	}
	if m.ta.Height() != 1 {
		t.Fatalf("the empty box is %d rows tall", m.ta.Height())
	}
}
