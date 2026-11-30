package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// pressEsc presses Esc and lets it act, as it does once keyHold passes
// with nothing after it.
func pressEsc(m *model) {
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(heldKeyMsg{id: m.guard.heldID})
}

func letters(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func altLetter(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Alt: true}
}

// guardClock is a clock for the guard that moves only when told.
func guardClock(m *model) *time.Time {
	now := time.Now()
	m.guard.now = func() time.Time { return now }
	return &now
}

// The body of a sequence whose ESC went missing never goes into the input.
func TestSequencePiecesNeverTyped(t *testing.T) {
	pieces := []string{
		"[<65;54;25M",
		"<65;54;25M",
		"<65;54;25M<65;54;25M<64;54;25M",
		"[<0;10;5M[<0;10;5m",
		"[12;40R",
		"[1;5A",
		"]11;rgb:1d1d/1d1d/1d1d",
		"11;rgb:1d1d/1d1d/1d1d",
		"<65;5",
		"[<65;54;25M[<65;5",
	}
	for _, p := range pieces {
		m := thinkingModel(t)
		typeIn(m, "fix it")
		m.Update(letters(p))
		if v := m.ta.Value(); v != "fix it" {
			t.Errorf("%q went into the input: %q", p, v)
		}
	}
}

// Text that only looks like such a body is typed as it is.
func TestLookalikesStillTyped(t *testing.T) {
	m := thinkingModel(t)
	for _, s := range []string{"<3", "[x]", "a;b", "12;40", "M", "[", "<", "]", "rgb:1d1d", "[A", "4;25M"} {
		m.clearInput()
		m.Update(letters(s))
		if v := m.ta.Value(); v != s {
			t.Errorf("%q typed as %q", s, v)
		}
	}
}

// Pasted text is never changed, whatever it holds.
func TestPasteOfAPieceKept(t *testing.T) {
	m := thinkingModel(t)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("[<65;54;25M"), Paste: true})
	if v := m.ta.Value(); v != "[<65;54;25M" {
		t.Fatalf("the paste: %q", v)
	}
	// Straight after a held Esc too.
	m.clearInput()
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("<65;54;25M"), Paste: true})
	if v := m.ta.Value(); v != "<65;54;25M" {
		t.Fatalf("the paste after Esc: %q", v)
	}
}

// A wheel report that lost its ESC scrolls as it would have whole.
func TestWheelPieceScrolls(t *testing.T) {
	m := fullModel(t, 100, 30)
	for i := 0; i < 100; i++ {
		n := i
		m.emit(func(w int) string { return fmt.Sprintf("  row %03d", n) })
	}
	m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m.View()
	top := m.fv.top
	m.Update(letters("<65;54;25M<65;54;25M"))
	if m.fv.top != top+6 || m.ta.Value() != "" {
		t.Fatalf("two wheel reports scroll six rows: %d then %d, input %q", top, m.fv.top, m.ta.Value())
	}
	m.Update(letters("[<64;54;25M"))
	if m.fv.top != top+3 || m.ta.Value() != "" {
		t.Fatalf("a wheel up scrolls back: %d then %d, input %q", top, m.fv.top, m.ta.Value())
	}
}

// A report cut in two, as the reader gives it when the rest comes too
// late: alt+[, the start, then the rest.
func TestCutReportDropped(t *testing.T) {
	m := thinkingModel(t)
	clock := guardClock(m)
	typeIn(m, "fix it")
	m.Update(altLetter("["))
	m.Update(letters("<65;5"))
	*clock = clock.Add(60 * time.Millisecond)
	m.Update(letters("4;25M"))
	if v := m.ta.Value(); v != "fix it" {
		t.Fatalf("a cut report went into the input: %q", v)
	}
	// What is typed after it goes in.
	*clock = clock.Add(time.Second)
	typeIn(m, " now")
	if v := m.ta.Value(); v != "fix it now" {
		t.Fatalf("typing after it: %q", v)
	}
	// The rest followed by typed letters in one go: the letters go in.
	m.Update(altLetter("["))
	m.Update(letters("<65;54;2"))
	m.Update(letters("5M please"))
	if v := m.ta.Value(); v != "fix it now please" {
		t.Fatalf("the letters after the rest: %q", v)
	}
	// Its rest after too long is typed: it may be anything.
	m.clearInput()
	m.Update(altLetter("["))
	m.Update(letters("<65;5"))
	*clock = clock.Add(fragTail + time.Millisecond)
	m.Update(letters("4x"))
	if v := m.ta.Value(); v != "4x" {
		t.Fatalf("letters long after a dropped piece: %q", v)
	}
}

// alt+[ and alt+] on their own still act once keyHold passes, and before
// a key that is not such a piece.
func TestAltBracketStillActs(t *testing.T) {
	m := thinkingModel(t)
	m.Update(altLetter("["))
	if m.ta.Value() != "" {
		t.Fatal("alt+[ waits for what follows")
	}
	m.Update(heldKeyMsg{id: m.guard.heldID})
	m.Update(altLetter("]"))
	m.Update(letters("a"))
	if v := m.ta.Value(); v != "[]a" {
		t.Fatalf("alt+[ then alt+] then a: %q", v)
	}
	// A stale release does nothing.
	m.Update(heldKeyMsg{id: m.guard.heldID - 1})
	if v := m.ta.Value(); v != "[]a" {
		t.Fatalf("after a stale release: %q", v)
	}
}

// A late answer to the background colour question, as the reader gave it
// before it knew OSC strings: alt+], the body, then BEL (ctrl+g) or ESC \
// (alt+\). Nothing is typed and ctrl+g does nothing.
func TestLateColourAnswerDropped(t *testing.T) {
	editorNote := func(m *model) bool {
		return strings.Contains(strings.Join(printedText(m), "\n"), "open the editor when it finishes")
	}
	for _, end := range []tea.KeyMsg{{Type: tea.KeyCtrlG}, altLetter(`\`)} {
		m := thinkingModel(t)
		guardClock(m)
		typeIn(m, "hi")
		m.running = true // ctrl+g then says the editor waits, so it shows when ctrl+g acts
		m.Update(altLetter("]"))
		m.Update(letters("11;rgb:1d1d/1d1d/1d1d"))
		m.Update(end)
		if v := m.ta.Value(); v != "hi" || m.guard.open != 0 || editorNote(m) {
			t.Fatalf("%s: input %q, open %q, ctrl+g acted %v", end, v, m.guard.open, editorNote(m))
		}
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
		if !editorNote(m) {
			t.Fatalf("%s: a ctrl+g after the answer ended acts", end)
		}
	}
}

// Esc straight followed by a piece stops nothing, closes nothing, clears
// nothing; a real Esc still stops the turn.
func TestEscWithPieceStopsNothing(t *testing.T) {
	m := thinkingModel(t)
	m.running, m.agentTurn, m.turnID = true, true, 1
	stopped := false
	m.cancel = func() { stopped = true }
	for _, p := range []string{"[<65;54;25M", "[<65;5", "]11;rgb:1d1d/1d1d/1d1d", "[12;40R", "[A"} {
		m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m.Update(letters(p))
		m.Update(heldKeyMsg{id: m.guard.heldID})
		m.guard.open = 0
		if stopped || m.stopping {
			t.Fatalf("Esc and %q stopped the turn", p)
		}
		if m.ta.Value() != "" {
			t.Fatalf("Esc and %q typed %q", p, m.ta.Value())
		}
	}
	// A real Esc stops it, once nothing follows.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if stopped {
		t.Fatal("Esc waits keyHold for what follows")
	}
	m.Update(heldKeyMsg{id: m.guard.heldID})
	if !stopped || !m.stopping {
		t.Fatal("a real Esc stops the turn")
	}

	// Esc then a key that is not a piece: Esc acts first, then the key.
	m = thinkingModel(t)
	m.running, m.agentTurn, m.turnID = true, true, 1
	stopped = false
	m.cancel = func() { stopped = true }
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(letters("x"))
	if !stopped || m.ta.Value() != "x" {
		t.Fatalf("Esc then x: stopped=%v input %q", stopped, m.ta.Value())
	}

	// A box opening while Esc waits: Esc acts on what was there first.
	m = thinkingModel(t)
	m.running, m.agentTurn, m.turnID = true, true, 1
	stopped = false
	m.cancel = func() { stopped = true }
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(turnDoneMsg{id: 1})
	if !stopped {
		t.Fatal("Esc acts before the turn ends under it")
	}
}

// Esc with a piece does not clear a command being written or close a box.
func TestEscWithPieceKeepsInputAndBoxes(t *testing.T) {
	m := thinkingModel(t)
	typeIn(m, "/goa")
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(letters("[<65;54;25M"))
	if v := m.ta.Value(); v != "/goa" {
		t.Fatalf("Esc and a piece cleared the command: %q", v)
	}
	pressEsc(m)
	if v := m.ta.Value(); v != "" {
		t.Fatalf("a real Esc clears it: %q", v)
	}

	m.running, m.agentTurn, m.turnID = true, true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which?", Options: []string{"A", "B"}, Recommended: -1}})
	m.Update(turnDoneMsg{id: 1})
	if m.ask == nil {
		t.Fatal("the choices are open")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(letters("[<65;54;25M"))
	m.Update(heldKeyMsg{id: m.guard.heldID})
	if m.ask == nil {
		t.Fatal("Esc and a piece closed the choices")
	}
	pressEsc(m)
	if m.ask != nil {
		t.Fatal("a real Esc closes them")
	}
}
