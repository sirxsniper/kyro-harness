package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// The box's rows come from the same word wrap the textarea draws with: for
// every kind of line, with the cursor at its end, they agree.
func TestInputRowsMatchTheTextarea(t *testing.T) {
	m := memoryModel(t)
	lines := []string{
		"",
		"short",
		"plain words that wrap over a few rows of the input box as they are typed in",
		strings.Repeat("x", 75) + " and then some words after a word longer than the width",
		"一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十",
		"mixed 中文 and English words, 中文字符 here and there, 漢字 again and again",
		"trailing spaces      ",
		strings.Repeat("ab ", 40),
		strings.Repeat("y", 20),
		strings.Repeat("y", 19) + " ",
	}
	for _, w := range []int{20, 21, 37, 60, 92, 152} {
		m.ta.SetWidth(w)
		for _, l := range lines {
			m.ta.SetValue(l)
			m.ta.CursorEnd()
			if got, want := taRows(l, m.ta.Width()), m.ta.LineInfo().Height; got != want {
				t.Errorf("width %d, %q: %d rows, the textarea has %d", w, l, got, want)
			}
		}
	}
}

// A long one-line message shows all of its rows, from its first word.
func TestLongOneLineMessageShowsEveryRow(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(100, 30))
	text := "Firstword " + strings.Repeat("and more words ", 20)
	text = text[:300]
	m.setInput([]rune(text), len([]rune(text)))
	if h := m.ta.Height(); h < 3 {
		t.Fatalf("a 300-character line at width 100 is %d rows tall", h)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Firstword") {
		t.Fatalf("the box hides the first row:\n%s", v)
	}
}

// The box grows and shrinks with the window, and its text sits two columns
// inside the frame on each side.
func TestInputRowsFollowTheWidth(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(160, 45))
	if w := m.ta.Width(); w != 152 {
		t.Fatalf("the text is %d wide at 160 columns, want 152", w)
	}
	text := strings.Repeat("word ", 50) // 250 characters
	m.setInput([]rune(text), len([]rune(text)))
	wide := m.ta.Height()
	m.Update(teaSize(80, 24))
	if m.ta.Width() != 72 {
		t.Fatalf("the text is %d wide at 80 columns, want 72", m.ta.Width())
	}
	if narrow := m.ta.Height(); narrow <= wide {
		t.Fatalf("narrower window, same height: %d then %d rows", wide, narrow)
	}
	m.Update(teaSize(20, 10))
	if m.ta.Width() != 20 || m.ta.Height() != inputRows {
		t.Fatalf("at the narrowest: width %d, %d rows", m.ta.Width(), m.ta.Height())
	}
}

// A message kept in the box because no model answers keeps the height it
// needs, with the cursor at its end, whether no server is set up or the
// server still does not answer.
func TestKeptMessageKeepsItsRows(t *testing.T) {
	text := strings.TrimSpace(strings.Repeat("a message that waits for the model server ", 10))
	for _, reconnect := range []bool{false, true} {
		m := memoryModel(t)
		m.Update(teaSize(100, 30))
		m.a.SetModel(agent.Model{})
		if reconnect {
			m.o.Settings.Providers = []config.Provider{{Name: "local"}}
			m.o.Reconnect = func() (agent.Model, error) { return agent.Model{}, errors.New("local does not answer") }
		}
		m.setInput([]rune(text), len([]rune(text)))
		before := m.ta.Height()
		if before < 4 {
			t.Fatalf("the message should take 4 rows, it takes %d", before)
		}
		m.Update(press1(tea.KeyEnter))
		if m.ta.Value() != text {
			t.Fatalf("reconnect %v: the message is not kept: %q", reconnect, m.ta.Value())
		}
		if h := m.ta.Height(); h != before {
			t.Fatalf("reconnect %v: the kept message is %d rows tall, was %d", reconnect, h, before)
		}
		if m.cursorOffset() != len([]rune(text)) {
			t.Fatalf("reconnect %v: the cursor is at %d, not the end", reconnect, m.cursorOffset())
		}
		if v := ansi.Strip(m.ta.View()); !strings.HasPrefix(v, "a message that waits") {
			t.Fatalf("reconnect %v: the box shows\n%s", reconnect, v)
		}
	}
}
