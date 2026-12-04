package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// drawnInFull reports whether the next frame is drawn in full, and draws
// it.
func drawnInFull(m *model) bool { return strings.HasPrefix(m.View(), tea.PaintAll) }

// The screen is drawn in full when its layout changes, every ten seconds
// while Kyro works, and at once on ctrl+l; an unchanged screen at rest is
// never drawn in full again.
func TestRepaintRules(t *testing.T) {
	m := fullModel(t, 160, 45)
	now := time.Now()
	m.paint.clock = func() time.Time { return now }
	drawnInFull(m) // the first frame
	if drawnInFull(m) {
		t.Fatal("an unchanged screen at rest is drawn in full again")
	}

	m.running = true
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when the working line comes")
	}
	now = now.Add(9 * time.Second)
	if drawnInFull(m) {
		t.Fatal("drawn in full before ten seconds of work")
	}
	now = now.Add(time.Second)
	if !drawnInFull(m) {
		t.Fatal("not drawn in full after ten seconds of work")
	}
	if drawnInFull(m) {
		t.Fatal("drawn in full twice in a row")
	}
	now = now.Add(10 * time.Second)
	if !drawnInFull(m) {
		t.Fatal("not drawn in full ten seconds after the last time")
	}
	m.running = false
	drawnInFull(m) // the working line goes
	now = now.Add(time.Minute)
	if drawnInFull(m) {
		t.Fatal("drawn in full while nothing is working")
	}

	// An agent at work counts as working; a workflow with nothing running
	// does not.
	m.a.State().Workflow = &tools.Workflow{Goal: "tags", Phase: "build", PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
	now = now.Add(10 * time.Second)
	if drawnInFull(m) {
		t.Fatal("drawn in full for a workflow with nothing running")
	}
	agents := []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true}}
	old := backgroundOf
	defer func() { backgroundOf = old }()
	backgroundOf = func(*agent.Agent) []tools.BackgroundItem { return agents }
	now = now.Add(10 * time.Second)
	if !drawnInFull(m) {
		t.Fatal("not drawn in full while a workflow's agent works")
	}
	backgroundOf = old
	m.a.State().Workflow = nil

	// The bottom area grows and shrinks.
	m.ta.SetValue("one\ntwo\nthree")
	m.fitInput()
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when the bottom area grows")
	}
	if drawnInFull(m) {
		t.Fatal("drawn in full again with the bottom area as it was")
	}
	m.ta.SetValue("")
	m.fitInput()
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when the bottom area shrinks")
	}

	// A box opens and closes.
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build"}, reply: make(chan agent.PermissionAnswer, 1)})
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when a box opens")
	}
	m.perm = nil
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when a box closes")
	}
	m.Update(askMsg{q: tools.Question{Text: "Which?", Options: []string{"a", "b"}, Recommended: -1}, reply: make(chan string, 1)})
	if !drawnInFull(m) {
		t.Fatal("not drawn in full when a question opens")
	}

	// ctrl+l, with the question still open, then by the user's own key.
	drawnInFull(m)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if !drawnInFull(m) {
		t.Fatal("ctrl+l with a box open does not draw the screen in full")
	}
	if m.ask == nil {
		t.Fatal("ctrl+l answered the question")
	}
	m.ask = nil
	drawnInFull(m)
	m.keys = keyMap{"ctrl+r": "ctrl+l"}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	if !drawnInFull(m) {
		t.Fatal("the key bound to redraw does not draw the screen in full")
	}
}

// A workflow keeps its step when its turn is stopped with Esc or ends on
// an error, with nothing running after it: the screen is no longer drawn
// in full every ten seconds, as it is not at rest.
func TestStoppedWorkflowIsNotRedrawn(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(m *model)
	}{
		{"stopped with Esc", func(m *model) {
			m.Update(tea.KeyMsg{Type: tea.KeyEsc})
			m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
			m.Update(turnDoneMsg{id: m.turnID})
		}},
		{"ended on an error", func(m *model) {
			m.Update(turnDoneMsg{id: m.turnID, err: fmt.Errorf("provider: 529 overloaded")})
		}},
	} {
		m := fullModel(t, 203, 52)
		now := time.Now()
		m.paint.clock = func() time.Time { return now }
		m.a.State().Workflow = &tools.Workflow{Goal: "tags", Phase: "build", Started: now, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
		m.running, m.started, m.turnStart = true, now, now
		m.View()
		c.end(m)
		m.View()
		if m.running || !m.a.State().WorkflowActive() {
			t.Fatalf("%s: setup: running %v, workflow in its step %v", c.name, m.running, m.a.State().WorkflowActive())
		}
		full := 0
		for range 60 { // ten minutes at rest, a frame every ten seconds
			now = now.Add(10 * time.Second)
			if drawnInFull(m) {
				full++
			}
		}
		if full > 0 {
			t.Errorf("%s: drawn in full %d times in ten minutes with nothing running", c.name, full)
		}
	}
}

// While a permission box or a question waits for the user's answer, the
// turn or the agent that asked waits for it. The screen is not drawn in
// full every ten seconds then, so what the user selects in the box (the
// command, to copy it before allowing it) stays selected, with an agent at
// work beside it too. The box closing draws it in full, and the work after
// it every ten seconds again.
func TestNotRedrawnWhileWaitingForAnswer(t *testing.T) {
	builder := tools.BackgroundItem{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true}
	perm := func(sub string) func(m *model) {
		return func(m *model) {
			m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build", Sub: sub}, reply: make(chan agent.PermissionAnswer, 1)})
		}
	}
	for _, c := range []struct {
		name    string
		agents  []tools.BackgroundItem
		running bool
		open    func(m *model)
	}{
		{"the turn's permission box", nil, true, perm("")},
		{"a question", nil, true, func(m *model) {
			m.Update(askMsg{q: tools.Question{Text: "Which?", Options: []string{"a", "b"}, Recommended: -1}, reply: make(chan string, 1)})
		}},
		{"an agent's permission box", []tools.BackgroundItem{builder}, false, perm("builder")},
		{"the turn's box with an agent at work", []tools.BackgroundItem{builder}, true, perm("")},
	} {
		t.Run(c.name, func(t *testing.T) {
			old := backgroundOf
			t.Cleanup(func() { backgroundOf = old })
			backgroundOf = func(*agent.Agent) []tools.BackgroundItem { return c.agents }
			m := fullModel(t, 203, 52)
			now := time.Now()
			m.paint.clock = func() time.Time { return now }
			m.running, m.agentTurn, m.started, m.turnStart = c.running, c.running, now, now
			drawnInFull(m)
			c.open(m)
			if !drawnInFull(m) {
				t.Fatal("not drawn in full when the box opens")
			}
			full := 0
			for range 6 { // a minute waiting, a frame every ten seconds
				now = now.Add(10 * time.Second)
				m.Update(tickMsg{})
				if drawnInFull(m) {
					full++
				}
			}
			if full > 0 {
				t.Errorf("drawn in full %d times in a minute waiting for the user's answer", full)
			}
			m.perm, m.ask = nil, nil
			if !drawnInFull(m) {
				t.Fatal("not drawn in full when the box closes")
			}
			now = now.Add(10 * time.Second)
			if !drawnInFull(m) {
				t.Fatal("not drawn in full ten seconds into the work after the answer")
			}
		})
	}
}

// ctrl+l works the conversation, the header and the sidebar out afresh,
// not only the terminal's rows.
func TestCtrlLWorksTheScreenOutAgain(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.emit(static("  a line"))
	m.View()
	m.fv.headAt, m.sideAt = time.Now(), time.Now()
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if m.fv.width != 0 || !m.fv.headAt.IsZero() || !m.sideAt.IsZero() {
		t.Fatalf("ctrl+l keeps what was worked out: width %d, header at %v, sidebar at %v", m.fv.width, m.fv.headAt, m.sideAt)
	}
	if !strings.Contains(ansi.Strip(m.View()), "a line") {
		t.Fatal("the conversation is gone after ctrl+l")
	}
}

// ctrl+l is in /help and in /hotkeys.
func TestCtrlLListed(t *testing.T) {
	m := fullModel(t, 160, 45)
	help := ansi.Strip(m.helpBlock()(160))
	if !strings.Contains(help, "ctrl+l") || !strings.Contains(help, "redraw the whole screen at once") {
		t.Fatalf("/help leaves out ctrl+l:\n%s", help)
	}
	found := false
	for _, a := range keyActions {
		if a.def == "ctrl+l" && strings.Contains(a.what, "redraw the whole screen") {
			found = true
		}
	}
	if !found {
		t.Fatal("/hotkeys leaves out ctrl+l")
	}
}

// Whatever left the window out of step with the frames (here two rows it
// scrolled under the renderer), it stays wrong while the frames do not
// change, and the next frame drawn in full puts it right: ctrl+l, a box
// opening, the bottom area growing, or ten seconds of work.
func TestScreenRepairsItself(t *testing.T) {
	for _, c := range []struct {
		name string
		act  func(m *model, now *time.Time)
	}{
		{"ctrl+l", func(m *model, _ *time.Time) { m.Update(tea.KeyMsg{Type: tea.KeyCtrlL}) }},
		{"a box opens", func(m *model, _ *time.Time) {
			m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build"}, reply: make(chan agent.PermissionAnswer, 1)})
		}},
		{"the bottom area grows", func(m *model, _ *time.Time) { m.ta.SetValue("one\ntwo"); m.fitInput() }},
		{"ten seconds of work", func(m *model, now *time.Time) { *now = now.Add(repaintEvery) }},
	} {
		d := newDriftRun(t, 203, 52, false, true)
		m := d.m
		now := time.Now()
		m.paint.clock = func() time.Time { return now }
		m.running, m.started = true, now
		for i := 0; i < 30; i++ {
			m.emit(static("  line " + strings.Repeat("·", i)))
		}
		draw := func() []string {
			v := m.View()
			d.f.Draw(v)
			return strings.Split(v, "\n")
		}
		draw()
		lines := draw()
		d.vt.Write([]byte("\x1b[52;1H\n\n")) // written past the renderer
		lines = draw()
		if same(d.expected(lines), d.vt.screen()) {
			t.Fatalf("%s: the scrolled window shows the frame before anything is done", c.name)
		}
		c.act(m, &now)
		lines = draw()
		if want, got := d.expected(lines), d.vt.screen(); !same(want, got) {
			t.Errorf("%s: the window is still out of step:\n%s", c.name, firstDiff(want, got))
		}
	}
}

func same(a, b []string) bool { return firstDiff(a, b) == "" }

func firstDiff(want, got []string) string {
	for i := range want {
		if i >= len(got) || want[i] != got[i] {
			g := ""
			if i < len(got) {
				g = got[i]
			}
			return fmt.Sprintf("row %d\n  frame:  %s\n  window: %s", i, strings.TrimRight(want[i], " "), strings.TrimRight(g, " "))
		}
	}
	return ""
}

// A frame drawn in full sets the terminal back first and writes every row;
// in synchronised output each frame comes whole; what is written for the
// terminal itself goes between frames; nothing that moves the cursor off
// its row reaches the terminal.
func TestRendererFrames(t *testing.T) {
	var out strings.Builder
	f := tea.NewFrames(&out, 40, 4)
	f.SyncOutput()
	f.Draw("one\ntwo\nthree\nfour")
	out.Reset()
	f.Draw("one\ntwo\nthree\nfour!")
	if s := out.String(); strings.Contains(s, "one") || !strings.Contains(s, "four!") {
		t.Fatalf("an ordinary frame writes only the row that changed: %q", s)
	}
	if s := out.String(); !strings.HasPrefix(s, "\x1b[?2026h") || !strings.HasSuffix(s, "\x1b[?2026l") {
		t.Fatalf("a frame is not drawn in synchronised output: %q", s)
	}
	out.Reset()
	f.Draw(tea.PaintAll + "one\ntwo\nthree\nfour!")
	s := out.String()
	for _, want := range []string{"\x1b[0m\x1b(B\x1b[r\x1b[?6l", "one", "two", "three", "four!"} {
		if !strings.Contains(s, want) {
			t.Fatalf("a frame drawn in full lacks %q: %q", want, s)
		}
	}
	if strings.Contains(s, "paint-all") {
		t.Fatal("the mark is drawn")
	}
	out.Reset()
	f.Do(tea.Raw("\a")())
	if out.String() != "\a" {
		t.Fatalf("a sequence for the terminal: %q", out.String())
	}
	out.Reset()
	f.Draw("one\tx\x0cy\x1b[2J\x1b[5B\x1bDz \xff\u0085 \x1b[31mred\x1b[0m\ntwo\nthree\nfour!")
	s = out.String()
	for _, bad := range []string{"\t", "\x0c", "\x1b[2J", "\x1b[5B", "\x1bD", "\xff", "\u0085"} {
		if strings.Contains(s, bad) {
			t.Fatalf("%q reached the terminal: %q", bad, s)
		}
	}
	if !strings.Contains(s, "onexyz \ufffd \x1b[31mred\x1b[0m") {
		t.Fatalf("the text and its colours: %q", s)
	}
}
