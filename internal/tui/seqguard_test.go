package tui

import (
	"fmt"
	"regexp"
	"strconv"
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
		"[12;40R[12;4",
		"[I",
		"[O",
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
	for _, s := range []string{"<3", "[x]", "a;b", "12;40", "M", "[", "<", "]", "rgb:1d1d", "[A", "4;25M", "[1;2]", "[1;", "[1;2}", "[2;3@"} {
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

// Text that only looks like a cut sequence, typed straight after a dropped
// piece, still goes in once the piece has ended, and a key that does not
// end a CSI as a report would ends nothing.
func TestTextAfterPieceTyped(t *testing.T) {
	m := thinkingModel(t)
	guardClock(m)
	m.Update(letters("[<65;54;25M[<65;5"))
	m.Update(letters("]"))
	if v := m.ta.Value(); v != "]" {
		t.Fatalf("] after a cut report: %q", v)
	}
}

// The reader gives a turn's Esc on its own, then the wheel report or focus
// report that came straight after it. The Esc stops the turn.
func TestEscBeforeReportStopsTurn(t *testing.T) {
	reports := []tea.Msg{
		tea.MouseMsg{X: 53, Y: 24, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown},
		tea.BlurMsg{},
		tea.FocusMsg{},
	}
	for _, r := range reports {
		m := thinkingModel(t)
		m.running, m.agentTurn, m.turnID = true, true, 1
		stopped := false
		m.cancel = func() { stopped = true }
		m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m.Update(r)
		m.Update(r)
		m.Update(heldKeyMsg{id: m.guard.heldID})
		if !stopped || !m.stopping {
			t.Fatalf("Esc then %T: the turn goes on", r)
		}
		if m.ta.Value() != "" {
			t.Fatalf("Esc then %T typed %q", r, m.ta.Value())
		}
	}
}

// ESC ESC and a piece, as alt+esc and letters: the first ESC was the Esc
// key, so it stops the turn, and the piece is dropped.
func TestAltEscWithPiece(t *testing.T) {
	for _, p := range []string{"[<65;54;25M", "[O", "[I", "[12;40R", "[<65;5", "]11;rgb:1d1d/1d1d/1d1d"} {
		m := thinkingModel(t)
		guardClock(m)
		m.running, m.agentTurn, m.turnID = true, true, 1
		stopped := false
		m.cancel = func() { stopped = true }
		m.Update(tea.KeyMsg{Type: tea.KeyEsc, Alt: true})
		m.Update(letters(p))
		m.Update(heldKeyMsg{id: m.guard.heldID})
		if !stopped || !m.stopping {
			t.Fatalf("alt+esc and %q: the turn goes on", p)
		}
		if v := m.ta.Value(); v != "" {
			t.Fatalf("alt+esc and %q typed %q", p, v)
		}
	}
	// alt+esc on its own waits like Esc, then acts as itself; a key after
	// it that is not a piece is typed.
	m := thinkingModel(t)
	m.Update(tea.KeyMsg{Type: tea.KeyEsc, Alt: true})
	if m.guard.held == nil {
		t.Fatal("alt+esc waits for what follows")
	}
	m.Update(letters("x"))
	if m.guard.held != nil || m.ta.Value() != "x" {
		t.Fatalf("alt+esc then x: held %v, input %q", m.guard.held != nil, m.ta.Value())
	}
}

// alt+[ or alt+] and a piece, as the reader gives a sequence cut just after
// its ESC [ or ESC ]: the piece is dropped and nothing else happens. The
// turn goes on, a box stays open, a command being written is kept, and two
// such pieces never count as Esc Esc.
func TestAltBracketPieceChangesNothing(t *testing.T) {
	pieces := [][]tea.Msg{
		{altLetter("["), letters("<65;54;25M")},
		{altLetter("["), letters("<65;5"), letters("4;25M")},
		{altLetter("["), letters("12;40R")},
		{altLetter("]"), letters("11;rgb:1d1d/1d1d/1d1d"), tea.KeyMsg{Type: tea.KeyCtrlG}},
		{altLetter("]"), letters("11;rgb:1d1d/1d1d/1d1d"), altLetter(`\`)},
	}
	for _, st := range guardStates {
		for _, p := range pieces {
			m := thinkingModel(t)
			clock := guardClock(m)
			check := st.setup(t, m)
			for i := 0; i < 2; i++ { // twice, as Esc Esc would be
				for _, msg := range p {
					m.Update(msg)
					*clock = clock.Add(10 * time.Millisecond)
				}
				m.Update(heldKeyMsg{id: m.guard.heldID})
			}
			if what := check(); what != "" {
				t.Errorf("%s, %v: %s", st.name, p, what)
			}
		}
	}
}

// A focus report cut after its ESC [ comes as alt+[ and then I or O.
func TestCutFocusReportDropped(t *testing.T) {
	for _, body := range []string{"I", "O"} {
		m := thinkingModel(t)
		guardClock(m)
		typeIn(m, "fix it")
		m.Update(altLetter("["))
		m.Update(letters(body))
		m.Update(heldKeyMsg{id: m.guard.heldID})
		if v := m.ta.Value(); v != "fix it" {
			t.Errorf("alt+[ and %s: input %q", body, v)
		}
	}
	// Other letters after alt+[ are typed as they are.
	m := thinkingModel(t)
	m.Update(altLetter("["))
	m.Update(letters("x"))
	if v := m.ta.Value(); v != "[x" {
		t.Fatalf("alt+[ and x: %q", v)
	}
}

// The background colour answer cut inside its number: alt+], 1 or 11, and
// the rest later. None of it is typed and the end acts as nothing.
func TestColourAnswerCutInItsNumber(t *testing.T) {
	for _, c := range [][2]string{{"1", "1;rgb:1d1d/1d1d/1d1d"}, {"11", ";rgb:1d1d/1d1d/1d1d"}, {"11;", "rgb:1d1d/1d1d/1d1d"}} {
		for _, end := range []tea.KeyMsg{{Type: tea.KeyCtrlG}, altLetter(`\`)} {
			m := thinkingModel(t)
			clock := guardClock(m)
			typeIn(m, "fix it")
			m.Update(altLetter("]"))
			m.Update(letters(c[0]))
			*clock = clock.Add(50 * time.Millisecond)
			m.Update(letters(c[1]))
			m.Update(end)
			m.Update(heldKeyMsg{id: m.guard.heldID})
			if v := m.ta.Value(); v != "fix it" || m.guard.open != 0 {
				t.Errorf("%q then %q then %s: input %q, open %q", c[0], c[1], end, v, m.guard.open)
			}
		}
	}
	// The rest on its own, its number gone: dropped too.
	m := thinkingModel(t)
	m.Update(letters(";rgb:1d1d/1d1d/1d1d"))
	if v := m.ta.Value(); v != "" {
		t.Fatalf("the rest on its own: %q", v)
	}
}

// The background colour answer cut between the ESC and the \ of the ESC \
// that ends it: the Esc waits for the \ and both go, so the turn goes on and
// nothing is typed.
func TestColourAnswerCutInItsEnd(t *testing.T) {
	start := func() (*model, *time.Time, *bool) {
		m := thinkingModel(t)
		clock := guardClock(m)
		typeIn(m, "fix it")
		m.running, m.agentTurn, m.turnID = true, true, 1
		stopped := false
		m.cancel = func() { stopped = true }
		m.Update(altLetter("]"))
		m.Update(letters("11;rgb:1d1d/1d1d/1d1d"))
		m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		*clock = clock.Add(50 * time.Millisecond)
		return m, clock, &stopped
	}
	m, _, stopped := start()
	m.Update(heldKeyMsg{id: m.guard.heldID - 1}) // a release from before
	m.Update(letters(`\`))
	m.Update(heldKeyMsg{id: m.guard.heldID})
	if v := m.ta.Value(); v != "fix it" || *stopped || m.guard.held != nil || m.guard.open != 0 {
		t.Fatalf("the \\ after the Esc: input %q, stopped %v", v, *stopped)
	}
	// Letters typed straight after the \ go in.
	m, _, _ = start()
	m.Update(letters(`\ ok`))
	if v := m.ta.Value(); v != "fix it ok" {
		t.Fatalf("letters after the \\: %q", v)
	}
	// The turn ending while the Esc waits does not let it act.
	m, _, stopped = start()
	m.Update(turnDoneMsg{id: 1})
	m.Update(letters(`\`))
	if *stopped || m.ta.Value() != "fix it" {
		t.Fatalf("the turn ended under the Esc: stopped %v, input %q", *stopped, m.ta.Value())
	}
	// No \ comes: the Esc was the Esc key and acts once it has waited, and
	// a \ typed after that is typed.
	m, clock, stopped := start()
	m.Update(heldKeyMsg{id: m.guard.heldID})
	if !*stopped {
		t.Fatal("an Esc with no \\ after it stops the turn")
	}
	*clock = clock.Add(fragTail)
	m.Update(letters(`\`))
	if v := m.ta.Value(); v != `fix it\` {
		t.Fatalf("a \\ typed later: %q", v)
	}
	// An Esc then a key that is not the \: the Esc acts, then the key.
	m, _, stopped = start()
	m.Update(letters("x"))
	if !*stopped || m.ta.Value() != "fix itx" {
		t.Fatalf("Esc then x: stopped %v, input %q", *stopped, m.ta.Value())
	}
}

// guardStates are the screens a piece must leave as they were: a running
// turn with text in the input, a command being written, the choices box
// and a permission box. Each setup returns what changed, or "".
var guardStates = []struct {
	name  string
	setup func(t *testing.T, m *model) func() string
}{
	{"a running turn", func(t *testing.T, m *model) func() string {
		typeIn(m, "fix it")
		m.running, m.agentTurn, m.turnID = true, true, 1
		stopped := false
		m.cancel = func() { stopped = true }
		return func() string {
			if stopped || m.stopping {
				return "the turn stopped"
			}
			if v := m.ta.Value(); v != "fix it" {
				return fmt.Sprintf("input %q", v)
			}
			return ""
		}
	}},
	{"a command", func(t *testing.T, m *model) func() string {
		typeIn(m, "/goa")
		return func() string {
			if v := m.ta.Value(); v != "/goa" {
				return fmt.Sprintf("input %q", v)
			}
			if !m.escAt.IsZero() {
				return "an Esc counted towards Esc Esc"
			}
			if m.pick != nil {
				return "a list opened"
			}
			return ""
		}
	}},
	{"the choices", func(t *testing.T, m *model) func() string {
		m.running, m.agentTurn, m.turnID = true, true, 1
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which?", Options: []string{"A", "B"}, Recommended: -1}})
		m.Update(turnDoneMsg{id: 1})
		if m.ask == nil {
			t.Fatal("the choices are open")
		}
		return func() string {
			if m.ask == nil {
				return "the choices closed"
			}
			if v := m.ta.Value(); v != "" {
				return fmt.Sprintf("input %q", v)
			}
			return ""
		}
	}},
	{"a permission box", func(t *testing.T, m *model) func() string {
		m.running, m.agentTurn, m.turnID = true, true, 1
		reply := make(chan agent.PermissionAnswer, 1)
		m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}}, reply: reply})
		if m.perm == nil {
			t.Fatal("the box is open")
		}
		return func() string {
			select {
			case ans := <-reply:
				return fmt.Sprintf("the box was answered: %+v", ans)
			default:
			}
			if m.perm == nil {
				return "the box closed"
			}
			return ""
		}
	}},
}

// sentAlone is what the input reader sends for b read on its own, once it
// stops waiting for more: whole reports as themselves, a sequence b starts
// but does not end as its ESC read as a key (Esc, alt+[ or alt+]) and then
// letters, BEL as ctrl+g and ESC \ as alt+\. Answers the screen never takes
// as keys, a cursor position or a whole OSC string, give nothing here.
func sentAlone(b string) []tea.Msg {
	var out []tea.Msg
	for b != "" {
		if m := wholeMouse.FindStringSubmatch(b); m != nil {
			ev, ok := wheelEvent(m)
			if !ok {
				x, _ := strconv.Atoi(m[2])
				y, _ := strconv.Atoi(m[3])
				ev = tea.MouseEvent{X: x - 1, Y: y - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
				if m[4] == "m" {
					ev.Action = tea.MouseActionRelease
				}
			}
			out = append(out, tea.MouseMsg(ev))
			b = b[len(m[0]):]
			continue
		}
		switch {
		case b == "\x1b":
			out = append(out, tea.KeyMsg{Type: tea.KeyEsc})
			b = ""
		case strings.HasPrefix(b, "\x1b\\"):
			out = append(out, altLetter(`\`))
			b = b[2:]
		case strings.HasPrefix(b, "\x1b[I"):
			out = append(out, tea.FocusMsg{})
			b = b[3:]
		case strings.HasPrefix(b, "\x1b[O"):
			out = append(out, tea.BlurMsg{})
			b = b[3:]
		case wholeCSI.MatchString(b):
			b = b[len(wholeCSI.FindString(b)):]
		case wholeOSC.MatchString(b):
			b = b[len(wholeOSC.FindString(b)):]
		case strings.HasPrefix(b, "\x1b[") || strings.HasPrefix(b, "\x1b]"):
			out = append(out, altLetter(b[1:2]))
			b = b[2:]
		case b[0] == '\a':
			out = append(out, tea.KeyMsg{Type: tea.KeyCtrlG})
			b = b[1:]
		default:
			n := strings.IndexAny(b, "\x1b\a")
			if n < 0 {
				n = len(b)
			}
			out = append(out, letters(b[:n]))
			b = b[n:]
		}
	}
	return out
}

var (
	wholeMouse = regexp.MustCompile(`^\x1b\[<(\d+);(\d+);(\d+)([Mm])`)
	wholeCSI   = regexp.MustCompile(`^\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)
	wholeOSC   = regexp.MustCompile(`^\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

// cutSequences are what a terminal sends Kyro: wheel reports, alone and
// piled up, a button release, a cursor position, focus reports and the
// background colour answer ended both ways.
var cutSequences = map[string]string{
	"wheel":          "\x1b[<65;54;25M",
	"three wheels":   strings.Repeat("\x1b[<65;54;25M", 3),
	"release":        "\x1b[<0;10;5m",
	"cursor":         "\x1b[12;40R",
	"focus":          "\x1b[I",
	"blur":           "\x1b[O",
	"colour, BEL":    "\x1b]11;rgb:1d1d/1d1d/1d1d\a",
	"colour, ESC \\": "\x1b]11;rgb:1d1d/1d1d/1d1d\x1b\\",
}

// Every one of those cut at every point, with the rest coming after the
// reader stopped waiting for it (it then sends what it has as it is, and
// the rest on its own): nothing is typed, and no Esc, alt+[ or alt+]
// stops a turn, closes a box, clears a command or counts towards Esc Esc.
// What is typed afterwards goes in.
func TestLateRestChangesNothing(t *testing.T) {
	for name, seq := range cutSequences {
		for k := 1; k < len(seq); k++ {
			for _, st := range guardStates {
				m := thinkingModel(t)
				clock := guardClock(m)
				check := st.setup(t, m)
				for _, msg := range sentAlone(seq[:k]) {
					m.Update(msg)
				}
				// The rest comes 10 ms after the reader's wait ran out.
				*clock = clock.Add(10 * time.Millisecond)
				for _, msg := range sentAlone(seq[k:]) {
					m.Update(msg)
				}
				m.Update(heldKeyMsg{id: m.guard.heldID})
				if what := check(); what != "" {
					t.Errorf("%s cut at %d, %s: %s", name, k, st.name, what)
				}
				if st.name == "a running turn" {
					*clock = clock.Add(time.Second)
					typeIn(m, " now")
					if v := m.ta.Value(); v != "fix it now" {
						t.Errorf("%s cut at %d: typing after it: %q", name, k, v)
					}
				}
			}
		}
	}
}

// Each of those cut straight after its ESC [ or ESC ]: the reader sends
// alt+[ or alt+] on its own once its wait runs out, and the body comes 30
// to 150 ms later. The held key's release fires when its timer would, and
// the bracket waits as long as the rest of any piece may take, so the body
// still finds it: nothing is typed, and nothing stops, closes or clears.
func TestLateBodyAfterBracket(t *testing.T) {
	for name, seq := range cutSequences {
		for _, late := range []time.Duration{30, 70, 120, 150} {
			late *= time.Millisecond
			for _, st := range guardStates {
				m := thinkingModel(t)
				clock := guardClock(m)
				check := st.setup(t, m)
				for _, msg := range sentAlone(seq[:2]) {
					m.Update(msg)
				}
				held := m.guard.held
				if held == nil || held.Type != tea.KeyRunes {
					t.Fatalf("%s cut after %q: the bracket waits", name, seq[:2])
				}
				*clock = clock.Add(late)
				if late >= holdFor(*held) {
					m.Update(heldKeyMsg{id: m.guard.heldID})
				}
				for _, msg := range sentAlone(seq[2:]) {
					m.Update(msg)
				}
				m.Update(heldKeyMsg{id: m.guard.heldID})
				if what := check(); what != "" {
					t.Errorf("%s, body %v after the bracket, %s: %s", name, late, st.name, what)
				}
				if st.name == "a running turn" {
					*clock = clock.Add(time.Second)
					typeIn(m, " now")
					if v := m.ta.Value(); v != "fix it now" {
						t.Errorf("%s, body %v after the bracket: typing after it: %q", name, late, v)
					}
				}
			}
		}
	}
}

// A turn ending or a box opening while alt+[ or alt+] waits does not let
// it act early, so a body that comes after is still dropped; a bracket
// that was typed goes into the message once the wait is over, the box
// that just opened sending typing there.
func TestBracketWaitsThroughTurnEnd(t *testing.T) {
	for _, c := range []struct{ bracket, body string }{{"[", "12;40R"}, {"[", "I"}, {"]", "11;rgb:1d1d/1d1d/1d1d"}} {
		m := thinkingModel(t)
		guardClock(m)
		typeIn(m, "fix it")
		m.running, m.agentTurn, m.turnID = true, true, 1
		m.Update(altLetter(c.bracket))
		m.Update(turnDoneMsg{id: 1})
		if m.guard.held == nil {
			t.Fatalf("alt+%s acted when the turn ended", c.bracket)
		}
		m.Update(letters(c.body))
		m.Update(heldKeyMsg{id: m.guard.heldID})
		if v := m.ta.Value(); v != "fix it" {
			t.Errorf("alt+%s, the turn ending, then %q: input %q", c.bracket, c.body, v)
		}
	}

	m, bc := holdModel(t)
	guardClock(m)
	typeIn(m, "fix it")
	m.Update(altLetter("["))
	reply := openPush(m, bc)
	if m.guard.held == nil {
		t.Fatal("alt+[ acted when the box opened")
	}
	bc.add(fragTail)
	m.Update(heldKeyMsg{id: m.guard.heldID})
	select {
	case ans := <-reply:
		t.Fatalf("alt+[ answered the box: %+v", ans)
	default:
	}
	if m.perm == nil || m.ta.Value() != "fix it[" {
		t.Fatalf("a real alt+[ while a box opens: box open %v, input %q", m.perm != nil, m.ta.Value())
	}
}
