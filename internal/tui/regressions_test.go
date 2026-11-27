package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBugTruncateQuadratic(t *testing.T) {
	s := strings.Repeat("word ", 2000) // 10k characters, a modest paste
	start := time.Now()
	_ = truncate(s, 60)
	t.Logf("truncate of 10k chars took %v", time.Since(start))
	s = strings.Repeat("word ", 8000) // 40k
	start = time.Now()
	_ = truncate(s, 60)
	t.Logf("truncate of 40k chars took %v", time.Since(start))
}

// The agent always sends EvTurnEnd before its turn's "done" when stopped.
// Then the messages waiting must still come back to the input box.
func TestBugStopAfterTurnEndSendsQueued(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn, m.stopping = true, true, true
	m.queued = []string{"then commit"}
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	m.Update(turnDoneMsg{id: m.turnID})
	if m.running || m.ta.Value() != "then commit" {
		t.Fatalf("stopped, but the queued message started a new turn: running=%v input=%q", m.running, m.ta.Value())
	}
}

// At 60 % context on a terminal 100-110 columns wide, the first status line
// loses the mode, the model and the context bar altogether.
func TestBugStatusLineOneVanishes(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(104, 40))
	os.MkdirAll(filepath.Join(m.o.Root, ".git"), 0o755)
	os.WriteFile(filepath.Join(m.o.Root, ".git", "HEAD"), []byte("ref: refs/heads/fix/login-retry\n"), 0o644)
	m.stats.Model = "Qwen3-Coder-30B-A3B-Instruct"
	m.stats.CtxMax, m.stats.CtxUsed, m.stats.CompactAt = 262144, 160000, 200000
	bar := ansi.Strip(m.statusBar())
	line1 := strings.Split(bar, "\n")[0]
	t.Logf("line1: %q", line1)
	if !strings.Contains(line1, "ASK") {
		t.Fatalf("the first status line lost the mode and model: %q", line1)
	}
}

// Reasoning cut off by Esc stays in the reasoning buffer and is merged into
// the next turn's thought (with the old start time).
func TestBugStoppedReasoningLeaksIntoNextTurn(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "old plan for the stopped turn. "}))
	m.stop()
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	m.Update(turnDoneMsg{id: m.turnID})
	// the next turn
	m.running, m.agentTurn = true, true
	m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "new plan"}))
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Hi\n"}))
	if m.reason.last != "new plan" {
		t.Fatalf("the new turn's thought holds the stopped one's: %q", m.reason.last)
	}
}

// /compact runs with context.Background(): Esc says "Stopping…" and, three
// seconds later, "Stopped.", but nothing can cancel the summary.
func TestBugCompactCannotBeStopped(t *testing.T) {
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: "one"}, {Role: "assistant", Content: "a"},
		{Role: "user", Content: "two"}, {Role: "assistant", Content: "b"},
	})
	m.slash("/compact")
	if !m.running {
		t.Fatal("compaction did not start")
	}
	if m.cancel == nil {
		t.Fatalf("a running /compact has no cancel: Esc cannot stop it")
	}
}

// /new keeps the last conversation's suggested next message in the empty box.
func TestBugNewConversationKeepsSuggestion(t *testing.T) {
	m := memoryModel(t)
	m.setSuggest("Run the tests and commit")
	m.newConversation()
	if m.suggest != "" || strings.Contains(m.ta.Placeholder, "Run the tests") {
		t.Fatalf("the old conversation's suggestion is still offered: %q", m.ta.Placeholder)
	}
}

// Stopping puts the waiting messages back by replacing what was being typed.
func TestBugStopOverwritesDraft(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn, m.stopping = true, true, true
	m.queued = []string{"then commit"}
	typeLine(m, "actually use the v2 API")
	m.Update(turnDoneMsg{id: m.turnID})
	if !strings.Contains(m.ta.Value(), "actually use the v2 API") {
		t.Fatalf("the message being typed was lost: %q", m.ta.Value())
	}
}

// A pane only a few columns wide: every block is drawn again at that width.
func TestBugTinyWidthRedrawPanics(t *testing.T) {
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "hello"}, {Role: "assistant", Content: "one\n\n---\n\ntwo"}})
	h := historyBlock(m.a.Messages())
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("drawing at width 3 panics: %v", r)
		}
	}()
	_ = h(3)
}

// Ctrl+C on a permission box cancels the turn without stopping it the way
// Esc does: the queued message then starts a new turn at once.
func TestBugCtrlCOnPermissionIsNoStop(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	cancelled := false
	m.cancel = func() { cancelled = true }
	m.queued = []string{"then commit"}
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build"}, reply: make(chan agent.PermissionAnswer, 1)})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !cancelled {
		t.Fatal("ctrl+c did not cancel")
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if m.running || m.ta.Value() != "then commit" {
		t.Fatalf("cancelled with ctrl+c, but the queued message started a new turn: running=%v input=%q noWake=%v", m.running, m.ta.Value(), m.noWake)
	}
}

// Digits typed after an offer of choices opened send that choice as the
// user's message.
func TestBugTypingIntoOfferSendsChoice(t *testing.T) {
	m := memoryModel(t)
	m.offer = &tools.Question{Text: "Next?", Options: []string{"Run the tests", "Commit", "Open a PR"}, Recommended: -1}
	m.openOffer()
	typeIn(m, "use 3 workers")
	if m.running {
		t.Fatalf("typing a message sent option 3 as the message: %q", m.sentInput.Text)
	}
}

// One long line of command output (a JSON reply, a minified file) makes the
// tool line take seconds to draw, on print and on every redraw.
func TestBugLongOutputLineDrawsSlowly(t *testing.T) {
	long := strings.Repeat(`{"id":12345,"name":"item"},`, 740) // ~20k characters, under the 20k cap
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "curl -s localhost:8080/api/items", Display: "exit 0", Output: "exit_code: 0\nstdout:\n" + long + "\n"}
	start := time.Now()
	_ = renderToolEnd(slimTool(e), 120, false)
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("drawing one tool line took %v", d)
	}
}

// /search finds the word in the lower-cased text and cuts the original at
// that byte offset: wrong in the middle of a character, and past the end
// when lower-casing made the text longer (Turkish İ).
func TestBugSearchSnippetOffset(t *testing.T) {
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: strings.Repeat("İ", 40) + " İSTANBUL deploy"},
		{Role: "assistant", Content: "ok"},
	})
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("/search panics: %v", r)
		}
	}()
	m.cmdSearch("deploy")
}

func TestBugSearchSnippetMidRune(t *testing.T) {
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: "a" + strings.Repeat("é", 20) + " deploy"},
		{Role: "assistant", Content: "ok"},
	})
	m.cmdSearch("deploy")
	if m.pick == nil {
		t.Fatal("nothing found")
	}
	if l := m.pick.items[0].Label; strings.ContainsRune(l, '�') {
		t.Fatalf("the snippet starts in the middle of a character: %q", l)
	}
}
