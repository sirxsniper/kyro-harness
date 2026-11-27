package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

var jumpWords = []string{"alpha", "bravo", "charlie", "delta", "echo"}

// exchangesModel is a full window holding five exchanges, each reply long
// enough to fill more than the window.
func exchangesModel(t *testing.T) *model {
	t.Helper()
	m := fullModel(t, 100, 30)
	var msgs []provider.Message
	for i, w := range jumpWords {
		ask := fmt.Sprintf("message %d: please look at %s", i+1, w)
		reply := fmt.Sprintf("Looked at the %d files.", i+1)
		msgs = append(msgs, provider.Message{Role: "user", Content: ask}, provider.Message{Role: "assistant", Content: reply})
		m.emit(func(w int) string { return renderUser(ask, w) })
		m.emit(func(w int) string { return renderLine(reply, true, false, w) })
		for j := 0; j < 40; j++ {
			n := j
			m.emit(func(int) string { return fmt.Sprintf("  detail line %d", n) })
		}
	}
	m.a.LoadMessages(msgs)
	m.View()
	return m
}

// topLine is the conversation's first row on screen, plain.
func topLine(m *model) string {
	v := strings.Split(ansi.Strip(m.View()), "\n")
	return v[len(v)-m.fv.shown-lipglossHeight(m.bottomArea())]
}

func lipglossHeight(s string) int { return strings.Count(strings.TrimRight(s, "\n"), "\n") + 1 }

func TestJumpBetweenYourMessages(t *testing.T) {
	m := exchangesModel(t)
	for i := len(jumpWords) - 1; i >= 0; i-- {
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlUp})
		if m.fv.follow || !strings.Contains(m.fv.lines[m.fv.top], promptMark) {
			t.Fatalf("ctrl+up lands on a message: top %d, follow %v", m.fv.top, m.fv.follow)
		}
		if got := ansi.Strip(m.fv.lines[m.fv.top]); !strings.Contains(got, jumpWords[i]) {
			t.Fatalf("step %d: %q, want the message about %s", len(jumpWords)-i, got, jumpWords[i])
		}
		if got := topLine(m); !strings.Contains(got, jumpWords[i]) {
			t.Fatalf("the message is the top row on screen: %q", got)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlUp})
	if !strings.Contains(ansi.Strip(m.fv.lines[m.fv.top]), "alpha") {
		t.Fatal("before the first message there is none to go to: it stays")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlDown})
	if !strings.Contains(ansi.Strip(m.fv.lines[m.fv.top]), "bravo") {
		t.Fatal("ctrl+down goes to the next message")
	}
	for i := 0; i < 5; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlDown})
	}
	if !m.fv.follow {
		t.Fatal("past the last message the view follows the end again")
	}

	// A key of the user's own does the same.
	m.keys = keyMap{"alt+k": "ctrl+up"}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k"), Alt: true})
	if m.fv.follow || !strings.Contains(ansi.Strip(m.fv.lines[m.fv.top]), "echo") {
		t.Fatal("a key bound to prev_message jumps too")
	}
}

// /search in the full window goes to the message and marks it for a
// moment, instead of printing it again.
func TestSearchGoesToTheMessage(t *testing.T) {
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	m := exchangesModel(t)
	before := len(m.printed)
	m.cmdSearch("charlie")
	if m.pick == nil || len(m.pick.items) != 1 {
		t.Fatal("one message holds the word")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.printed) != before {
		t.Fatal("nothing is printed again in the full window")
	}
	if m.fv.follow || !strings.Contains(ansi.Strip(m.fv.lines[m.fv.top]), "message 3: please look at charlie") {
		t.Fatalf("the view goes to the third message: top %d %q", m.fv.top, ansi.Strip(m.fv.lines[m.fv.top]))
	}
	if m.cv.flashLine != m.fv.top || !time.Now().Before(m.cv.flashUntil) || cmd == nil {
		t.Fatal("the message is on a band for a moment")
	}
	row := func(word string) string {
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(ansi.Strip(l), word) {
				return l
			}
		}
		return ""
	}
	l := row("charlie")
	if !strings.Contains(topLine(m), "charlie") {
		t.Fatalf("the message is the top row: %q", topLine(m))
	}
	// A message of the user's is on the info band, not its own band, with
	// an accent bar, and keeps its accent › and its bold.
	if !strings.Contains(l, sgr(lipgloss.NewStyle().Background(cInfoBG))) || !strings.HasPrefix(ansi.Strip(l), "▌› message 3") {
		t.Fatalf("the message is on the info band, an accent bar first: %q", l)
	}
	if !strings.Contains(l, sgr(lipgloss.NewStyle().Foreground(cAccent))) || !strings.Contains(l, "\x1b[1;") {
		t.Fatalf("the › keeps its accent and the message its bold: %q", l)
	}
	if lipgloss.Width(l) != m.width {
		t.Fatalf("the banded row is %d wide in a window of %d", lipgloss.Width(l), m.width)
	}

	// A reply is found at its ◆, on the selection band, its colours kept.
	m.cmdSearch("looked 2")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := ansi.Strip(m.fv.lines[m.fv.top]); !strings.HasPrefix(got, "◆ Looked at the 2 files.") {
		t.Fatalf("the reply's first line: %q", got)
	}
	l = row("Looked at the 2 files.")
	if !strings.Contains(l, sgr(lipgloss.NewStyle().Background(cSelBG))) || !strings.Contains(l, sgr(lipgloss.NewStyle().Foreground(cAccent))) {
		t.Fatalf("the reply is on the selection band, its ◆ in the accent: %q", l)
	}
	m.cv.flashUntil = time.Now()
	if l := row("Looked at the 2 files."); strings.Contains(l, sgr(lipgloss.NewStyle().Background(cSelBG))) {
		t.Fatalf("the band goes after its moment: %q", l)
	}
}

// sgr is the colour parameters a style sets, such as "48;2;19;38;90".
func sgr(s lipgloss.Style) string {
	probe := s.Render("\x00")
	return strings.TrimSuffix(strings.TrimPrefix(probe[:strings.Index(probe, "\x00")], "\x1b["), "m")
}

// The classic layout has its scrollback: the match is printed again.
func TestSearchPrintsAgainInTheClassicLayout(t *testing.T) {
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "look at charlie"}, {Role: "assistant", Content: "Done."}})
	before := len(m.printed)
	m.cmdSearch("charlie")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.printed) != before+1 || !strings.Contains(screenText(m), "look at charlie") {
		t.Fatal("the classic layout prints the match again")
	}
}
