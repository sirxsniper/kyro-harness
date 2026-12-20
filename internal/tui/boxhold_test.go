package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func init() {
	// Tests answer boxes the moment they open, as TestMain has them do for
	// the settle time; the typing hold is tested on its own below.
	typingHold = 0
}

// testClock is the clock the boxes read in these tests: it moves only when
// a test moves it, so a busy machine cannot change what a test sees.
type testClock struct{ t time.Time }

func (c *testClock) now() time.Time      { return c.t }
func (c *testClock) add(d time.Duration) { c.t = c.t.Add(d) }

// holdModel is a model with the settle time and the typing hold as they are
// outside tests, on a test clock.
func holdModel(t *testing.T) (*model, *testClock) {
	settle, hold := boxSettle, typingHold
	boxSettle, typingHold = 600*time.Millisecond, 1500*time.Millisecond
	t.Cleanup(func() { boxSettle, typingHold = settle, hold })
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(160, 45))
	c := &testClock{t: time.Date(2026, 11, 27, 8, 50, 0, 0, time.UTC)}
	m.bx.now = c.now
	return m, c
}

// typeAt types s one key every gap, as a person does.
func typeAt(m *model, c *testClock, s string, gap time.Duration) {
	for _, r := range s {
		c.add(gap)
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == ' ' {
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		}
		m.Update(k)
	}
}

func keyAt(m *model, c *testClock, k tea.KeyType, gap time.Duration) {
	c.add(gap)
	m.Update(tea.KeyMsg{Type: k})
}

func openPush(m *model, c *testClock) chan agent.PermissionAnswer {
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}, Remember: "`git push`"}, reply: reply})
	m.perm.shown = c.now() // the box appears now, on the test clock
	return reply
}

// A box that opens in the middle of a sentence takes none of it: the "2"
// and the Enter of "fix the 2 tests" go into the message, not the box.
func TestTypingIntoAPermissionBoxKeepsTheMessage(t *testing.T) {
	m, c := holdModel(t)
	gap := 200 * time.Millisecond // five keys a second
	typeAt(m, c, "fix", gap)
	reply := openPush(m, c)
	typeAt(m, c, " the 2 tests", gap)
	keyAt(m, c, tea.KeyEnter, gap)
	select {
	case ans := <-reply:
		t.Fatalf("typing answered the box: %+v", ans)
	default:
	}
	if m.perm == nil || m.perm.taken || m.perm.sel != 0 || m.perm.typing {
		t.Fatalf("the box is untouched: %+v", m.perm)
	}
	if got := m.ta.Value(); got != "fix the 2 tests" {
		t.Fatalf("the whole sentence is kept in the message: %q", got)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "› fix the 2 tests  · kept in your message · the box answers when you stop typing") {
		t.Fatalf("the box shows where the typing went:\n%s", v)
	}

	// After a pause the box takes keys: j, j, Enter picks the third row.
	c.add(1600 * time.Millisecond)
	if strings.Contains(ansi.Strip(m.View()), "kept in your message") {
		t.Fatal("the held row goes once the typing stops")
	}
	if m.perm.taken {
		t.Fatal("drawing the box takes no key")
	}
	for _, k := range []string{"j", "j"} {
		c.add(100 * time.Millisecond)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	keyAt(m, c, tea.KeyEnter, 100*time.Millisecond)
	if m.perm == nil || m.perm.sel != 2 || !m.perm.typing || !m.perm.taken {
		t.Fatalf("j j enter picks the third row and the box is taken: %+v", m.perm)
	}
	// Taken, the box keeps its keys even while they come fast.
	typeAt(m, c, "no", 100*time.Millisecond)
	if m.perm.reason.text != "no" {
		t.Fatalf("the reason is typed into the box: %q", m.perm.reason.text)
	}
	keyAt(m, c, tea.KeyEnter, 100*time.Millisecond)
	select {
	case ans := <-reply:
		if ans.Allow || ans.Reason != "no" {
			t.Fatalf("answered no, with the reason: %+v", ans)
		}
	default:
		t.Fatal("Enter sends the reason")
	}
	if got := m.ta.Value(); got != "fix the 2 tests" {
		t.Fatalf("the message is still there after the box: %q", got)
	}
}

// ctrl+c is never held: it still stops what asked.
func TestCtrlCReachesAHoldingBox(t *testing.T) {
	m, c := holdModel(t)
	typeAt(m, c, "fix", 200*time.Millisecond)
	reply := openPush(m, c)
	c.add(100 * time.Millisecond)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	select {
	case ans := <-reply:
		if ans.Allow {
			t.Fatalf("ctrl+c declines: %+v", ans)
		}
	default:
		t.Fatal("ctrl+c answers a box even while it holds")
	}

	// On a question, ctrl+c closes it unanswered, and the rest of the
	// sentence still goes into the message: no letter is lost and no digit
	// picks a choice.
	m.ta.SetValue("")
	gap := 200 * time.Millisecond
	typeAt(m, c, "fix", gap)
	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it", "Drop it"}, Recommended: 0}, reply: ans})
	m.ask.shown = c.now()
	c.add(700 * time.Millisecond) // past the settle time, still held by the typing
	if !m.holding() {
		t.Fatal("the question holds while the sentence is being typed")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	typeAt(m, c, " the 2", gap)
	select {
	case got := <-ans:
		if got != tools.NoAnswer {
			t.Fatalf("ctrl+c leaves the question unanswered: %q", got)
		}
	default:
		t.Fatal("ctrl+c closes a question even while it holds")
	}
	if m.ask != nil || m.ta.Value() != "fix the 2" {
		t.Fatalf("the question is closed and the typing kept in the message: %v %q", m.ask != nil, m.ta.Value())
	}

	// During a turn it stops the turn too, as on a permission box.
	m.running, m.agentTurn = true, true
	cancelled := false
	m.cancel = func() { cancelled = true }
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}, Recommended: 0}, reply: ans})
	m.ask.shown = c.now()
	c.add(100 * time.Millisecond)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if got := <-ans; got != tools.NoAnswer || !cancelled || !m.stopping || m.ask != nil {
		t.Fatalf("ctrl+c on a question during a turn stops it: %q cancelled=%v stopping=%v", got, cancelled, m.stopping)
	}
}

// A draft left in the input from before is not being typed: a box that
// opens over it keeps keys out for the settle time without the held row,
// and the row comes only once someone types.
func TestADraftNotBeingTypedShowsNoHeldRow(t *testing.T) {
	m, c := holdModel(t)
	m.ta.SetValue("an old draft")
	reply := openPush(m, c)
	for _, after := range []time.Duration{0, 300 * time.Millisecond} {
		c.add(after)
		if !m.holding() {
			t.Fatal("the box keeps keys out for the settle time")
		}
		if v := ansi.Strip(m.View()); strings.Contains(v, "kept in your message") {
			t.Fatalf("no held row for a draft nobody is typing:\n%s", v)
		}
	}
	typeAt(m, c, "s", 100*time.Millisecond)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "› an old drafts  · kept in your message") {
		t.Fatalf("typing into the draft while the box holds shows the row:\n%s", v)
	}
	m.ta.SetValue("an old draft")
	c.add(1600 * time.Millisecond)
	pressEsc(m)
	<-reply

	m.bx.lastTyped = time.Time{}
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}, Recommended: 0}, reply: make(chan string, 1)})
	m.ask.shown = c.now()
	if v := ansi.Strip(m.View()); !m.holding() || strings.Contains(v, "kept in your message") {
		t.Fatalf("a question over a draft holds for the settle time with no held row:\n%s", v)
	}
}

// A question box holds the same way.
func TestTypingIntoAnAskBoxKeepsTheMessage(t *testing.T) {
	m, c := holdModel(t)
	gap := 200 * time.Millisecond
	typeAt(m, c, "fix", gap)
	reply := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it", "Drop it"}, Recommended: 0}, reply: reply})
	m.ask.shown = c.now()
	typeAt(m, c, " the 2 tests", gap)
	keyAt(m, c, tea.KeyEnter, gap)
	select {
	case ans := <-reply:
		t.Fatalf("typing answered the question: %q", ans)
	default:
	}
	if m.ask == nil || m.ask.taken || m.ask.sel != 0 || m.ta.Value() != "fix the 2 tests" {
		t.Fatalf("the question is untouched and the message whole: %+v %q", m.ask, m.ta.Value())
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "kept in your message") {
		t.Fatalf("the question shows where the typing went:\n%s", v)
	}
	c.add(1600 * time.Millisecond)
	for _, k := range []string{"j", "j"} {
		c.add(100 * time.Millisecond)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	keyAt(m, c, tea.KeyEnter, 100*time.Millisecond)
	select {
	case ans := <-reply:
		if ans != "Drop it" {
			t.Fatalf("j j enter picks the third choice: %q", ans)
		}
	default:
		t.Fatal("after the pause the keys answer the question")
	}
}

// The arrows stop at the first and last rows instead of going round.
func TestBoxArrowsStopAtTheEnds(t *testing.T) {
	m := thinkingModel(t)
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}}, reply: reply})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if m.perm.sel != 0 {
		t.Fatalf("k on the first row stays there: %d", m.perm.sel)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.perm.sel != 0 {
		t.Fatalf("up on the first row stays there: %d", m.perm.sel)
	}
	for range 5 {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if m.perm.sel != 2 {
		t.Fatalf("down stops on the last row: %d", m.perm.sel)
	}
	pressEsc(m)

	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which?", Options: []string{"A", "B"}, Recommended: 0}, reply: ans})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if m.ask.sel != 0 {
		t.Fatalf("k on the first choice stays there: %d", m.ask.sel)
	}
	for range 5 {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	}
	if m.ask.sel != 2 {
		t.Fatalf("j stops on Something else: %d", m.ask.sel)
	}
}

// A long message held under a box costs a frame no more than a short one:
// the held row shows its end, cut in one pass, so the screen keeps up with
// the keys at 203x52 with 10,000 characters in the message.
func TestALongHeldMessageDrawsQuickly(t *testing.T) {
	m, c := holdModel(t)
	m.Update(teaSize(203, 52))
	typeAt(m, c, "fix", 200*time.Millisecond)
	openPush(m, c)
	long := strings.Repeat("abcdé 漢字 ⚠\ufe0f ", 1000)
	m.ta.SetValue(long)
	typeAt(m, c, "the end", 200*time.Millisecond)
	if !m.holding() {
		t.Fatal("the box holds while the message is typed")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "⚠\ufe0f the end  · kept in your message") {
		t.Fatalf("the held row shows the end of the message:\n%s", v)
	}
	best := time.Hour
	for range 3 {
		start := time.Now()
		m.View()
		best = min(best, time.Since(start))
	}
	if best > 50*time.Millisecond {
		t.Fatalf("a frame with a 10,000-character message held took %v", best)
	}
}
