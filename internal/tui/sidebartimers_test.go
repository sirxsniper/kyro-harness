package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// The sidebar's git state and the header's machine are refreshed when
// something may have changed them and while the user looks, each by a
// process of its own, not on a short timer forever: git is asked once at
// the start, after a tool that writes (once for a run of them), at the end
// of a turn and when the focus comes back, else every minute; a look that
// falls during a turn with nothing changed, or while the window has lost
// the focus, is skipped; the machine is not sampled while the window has
// lost the focus, and the GPU is asked only where it is shown.
func TestSidebarRefreshRestsWhileIdleAndAway(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.fullStart()
	if !m.fr.gitAsking || !m.fr.hwArmed {
		t.Fatal("the full window starts by asking git and sampling the machine")
	}
	answer := func() {
		t.Helper()
		m.Update(gitMsg(gitState{branch: "main", dirty: 1, read: true}))
	}
	soon := func() bool { return !m.fr.gitDue.IsZero() && time.Until(m.fr.gitDue) <= gitAfterTool }
	idle := func() bool { return !m.fr.gitDue.IsZero() && time.Until(m.fr.gitDue) > gitIdle-5*time.Second }
	answer()
	if m.fr.gitAsking || !idle() {
		t.Fatalf("after the answer the next look is the idle one, a minute away: asking %v, due in %v", m.fr.gitAsking, time.Until(m.fr.gitDue))
	}

	// A tool that only reads changes nothing; one that writes brings the
	// look forward, once for a run of them.
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "a.go"}))
	if m.fr.gitWanted || !idle() {
		t.Fatal("a read brought the look forward")
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "a.go"}))
	gen := m.fr.gitGen
	if !m.fr.gitWanted || !soon() {
		t.Fatalf("a write brings the look forward: wanted %v, due in %v", m.fr.gitWanted, time.Until(m.fr.gitDue))
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "b.go"}))
	if m.fr.gitGen != gen {
		t.Fatal("a second change arms a second look")
	}
	m.Update(gitDueMsg{gen - 1})
	if m.fr.gitAsking {
		t.Fatal("a look that was put off asks git")
	}

	// During a turn the look is taken when files changed, and skipped
	// otherwise: the turn's end asks.
	m.running = true
	m.Update(gitDueMsg{gen})
	if !m.fr.gitAsking || m.fr.gitWanted || !m.fr.gitDue.IsZero() {
		t.Fatal("the look due after a write is taken during the turn")
	}
	answer()
	m.fr.gitDue = time.Now() // as when the idle look falls due
	m.Update(gitDueMsg{m.fr.gitGen})
	if m.fr.gitAsking || !idle() {
		t.Fatal("a look with nothing changed during a turn is put off to the next idle one")
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "c.go"}))
	gen = m.fr.gitGen
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	if !m.fr.gitAsking || m.fr.gitGen == gen || !m.fr.gitDue.IsZero() {
		t.Fatal("the turn's end asks git, and puts off the look armed after the write")
	}
	m.Update(gitDueMsg{gen})
	if m.fr.gitAgain {
		t.Fatal("the look put off asks again")
	}
	// Asked while git is being asked: once more, as soon as it answers.
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	if !m.fr.gitAgain {
		t.Fatal("a second request waits for the answer")
	}
	answer()
	if !m.fr.gitAsking || m.fr.gitAgain {
		t.Fatal("the answer asks again, once")
	}
	answer()
	if m.fr.gitAsking || !idle() {
		t.Fatal("then the idle look")
	}
	m.running = false

	// Away, nothing is asked or sampled; the focus coming back asks both
	// at once.
	m.Update(tea.BlurMsg{})
	m.fr.gitDue = time.Now()
	m.Update(gitDueMsg{m.fr.gitGen})
	if m.fr.gitAsking || !idle() {
		t.Fatal("a look due while away asks git")
	}
	m.Update(hwMsg(hwInfo{CPU: "x"}))
	if m.fr.hwArmed || m.hw.CPU != "x" {
		t.Fatal("a sample in while away arms the next")
	}
	// Remote control's page shows the machine wherever the user is: with
	// it on, the machine is sampled while the window has lost the focus
	// too.
	m.rc.link = &remote.Link{}
	m.Update(hwMsg(hwInfo{CPU: "x"}))
	if !m.fr.hwArmed || !m.gpuShown() {
		t.Fatal("a sample in while away with remote control on arms the next, with the GPU")
	}
	m.rc.link, m.fr.hwArmed = nil, false
	m.Update(tea.FocusMsg{})
	if !m.fr.gitAsking || !m.fr.hwArmed {
		t.Fatal("the focus back asks git and samples the machine")
	}
	m.Update(tea.FocusMsg{})
	answer()
	if m.fr.gitAsking || !idle() {
		t.Fatal("the focus kept asks nothing more")
	}
	m.Update(hwMsg(hwInfo{CPU: "y"}))
	if !m.fr.hwArmed {
		t.Fatal("a sample in while looking arms the next")
	}

	// The GPU is asked where its figures are shown: a window with the
	// header, or remote control's page; not a window too short for the
	// header, nor the classic screen.
	m.View()
	if !m.gpuShown() {
		t.Fatal("160x45 shows the header")
	}
	short := fullModel(t, 100, 8)
	short.View()
	if short.gpuShown() {
		t.Fatalf("a window of 8 rows has no header: %d rows of the bottom area", short.fv.footRows)
	}
	if memoryModel(t).gpuShown() {
		t.Fatal("the classic screen shows no machine")
	}
	if gitIdle != 60*time.Second || hwEvery != 2*time.Second || gpuEvery != 10*time.Second || gitAfterTool != 3*time.Second {
		t.Fatalf("the timers: git %v, after a tool %v, machine %v, GPU %v", gitIdle, gitAfterTool, hwEvery, gpuEvery)
	}
}

// A conversation cleared for another (/new, /resume, /fork) asks git at
// once in the full window: the sidebar's changed files and git state are
// the new conversation's, not the last one's until the next idle look.
func TestClearedConversationAsksGit(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.fullStart()
	m.Update(gitMsg(gitState{branch: "main", read: true}))
	if m.fr.gitAsking {
		t.Fatal("git is being asked before the conversation is cleared")
	}
	if m.clearConversation() == nil || !m.fr.gitAsking {
		t.Fatal("the cleared conversation did not ask git")
	}
	c := memoryModel(t)
	if c.clearConversation() != nil || c.fr.gitAsking {
		t.Fatal("the classic screen asked git")
	}
}

// nvidia-smi is asked only when the GPU is shown, and then every gpuEvery.
func TestGPUAskedOnlyWhenShown(t *testing.T) {
	s := &hwSampler{}
	s.sample(false)
	if !s.gpuAt.IsZero() {
		t.Fatal("the GPU was asked with nothing showing it")
	}
	s.sample(true)
	at := s.gpuAt
	if at.IsZero() {
		t.Fatal("the GPU was not asked")
	}
	s.sample(true)
	if s.gpuAt != at {
		t.Fatal("the GPU was asked again at once")
	}
}
