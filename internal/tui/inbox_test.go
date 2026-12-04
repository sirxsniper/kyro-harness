package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// What is typed while Kyro works goes to it at its next step, not to a
// queue for the end of the turn; a shell run or compaction still queues.
func TestTypingDuringATurnReachesKyro(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.running, m.agentTurn = true, true
	m.ta.SetValue("also add a README line")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := a.TakeInbox(); got != "also add a README line" || len(m.queued) != 0 {
		t.Fatalf("inbox %q, queued %q", got, m.queued)
	}
	m.agentTurn = false // a shell command runs
	m.ta.SetValue("next")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.queued) != 1 || a.TakeInbox() != "" {
		t.Fatalf("queued %q", m.queued)
	}
}

// Kyro does not wake by itself after the user stopped it, nor while a turn,
// a question or the work view is open.
func TestWakeHoldsBack(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.noWake = true
	if m.wake() != nil || m.running {
		t.Fatal("after Esc it waits for the user")
	}
	m.noWake = false
	if m.wake() != nil {
		t.Fatal("nothing ended, no model: no turn")
	}
	// Sending a message clears the hold.
	m.noWake = true
	m.ta.SetValue("hi")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.noWake {
		t.Fatal("the user's message lets Kyro carry on again")
	}
}

// A background job is chosen with a click and stopped with s pressed twice;
// a single s only asks.
func TestWorkViewClickAndStop(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := `Started the job.`
		if n == 0 {
			b, _ := json.Marshal(map[string]any{"command": "sleep 30", "is_background": true})
			text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
		}
		n++
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
	}, NewBridge())
	if err := a.Run(context.Background(), "run it in the background"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, it := range a.Background() {
			a.StopBackground(it.ID)
		}
	}()
	if bg := a.Background(); len(bg) != 1 || !bg[0].Running {
		t.Fatalf("a running job: %+v", bg)
	}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 30))
	m.openWork()
	onAltScreen(m)
	m.View()
	// Click the job's row in the sidebar.
	row := -1
	for i, it := range m.work.rows {
		if it == 0 {
			row = i
		}
	}
	if row < 0 {
		t.Fatalf("rows: %v", m.work.rows)
	}
	m.Update(tea.MouseMsg{X: 5, Y: row + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.work.sel != 0 {
		t.Fatal("the click chose it")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Stop job 1?") || !a.Background()[0].Running {
		t.Fatalf("one s only asks:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if m.work.confirm != 0 {
		t.Fatal("another key keeps it running")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	deadline := time.Now().Add(5 * time.Second)
	for a.Background()[0].Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if it := a.Background()[0]; it.Running || it.StoppedBy != "the user" {
		t.Fatalf("s twice stops it: %+v", it)
	}
}

func TestChangedLine(t *testing.T) {
	cs := []snapshot.Change{{Path: "notes/cli.py", Added: 12, Removed: 3}, {Path: "test_notes.py", Added: 20}, {Path: "logo.png", Binary: true}}
	if got := ansi.Strip(changedLine(cs, "", 120)); got != "Changed 3 files · notes/cli.py +12 −3 · test_notes.py +20 · logo.png binary" {
		t.Fatal(got)
	}
	if got := ansi.Strip(changedLine(cs, "", 50)); got != "Changed 3 files · notes/cli.py +12 −3 · and 2 more" {
		t.Fatal(got)
	}
	if changedLine(nil, "", 80) != "" {
		t.Fatal("nothing changed: no line")
	}
}

// A line emitted while the screen is being redrawn waits for the redraw and
// comes after everything before it, never above it.
func TestLineDuringRedrawComesAfterIt(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width, m.height = 80, 24
	m.emit(static("first"))
	m.flushPrints()
	m.reflow()
	m.emit(static("answered"))
	if msg := m.flushPrints(); msg != nil {
		t.Fatal("nothing is printed on its own while the redraw is on its way")
	}
	msg := m.reprint("first")()
	if got := fmt.Sprint(msg); !strings.Contains(got, "first\nanswered") {
		t.Fatalf("the redraw then the new line: %q", got)
	}
	m.emit(static("after"))
	if m.flushPrints() == nil {
		t.Fatal("after the redraw lines print again")
	}
}

// Esc mid-reply: the half line streamed so far, then why it stopped, then
// the turn's closing line, in that order and once each.
func TestStoppedTurnEndsInOrder(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.running, m.agentTurn, m.stopping = true, true, true
	m.turnID = 7
	m.toolCount = 2 // the closing line names them
	m.streamFeed("two hundred forty-one\ntwo hundred")
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	m.Update(turnDoneMsg{id: 7})
	var all []string
	for _, b := range m.printed {
		all = append(all, ansi.Strip(b(100)))
	}
	out := strings.Join(all, "\n")
	half, stopped, meta := strings.LastIndex(out, "two hundred"), strings.Index(out, "Stopped. Tell Kyro"), strings.Index(out, "tool calls")
	if half < 0 || stopped < 0 || meta < 0 || !(half < stopped && stopped < meta) {
		t.Fatalf("order (half %d, stopped %d, meta %d):\n%s", half, stopped, meta, out)
	}
	if strings.Count(out, "Stopped. Tell Kyro") != 1 {
		t.Fatalf("said once:\n%s", out)
	}
}

// Esc: the half line goes up before "Stopping…", and words still on their
// way are not drawn after it, so no word is split across lines.
func TestEscPrintsTheHalfLineFirst(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.running, m.agentTurn = true, true
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "one hundred and fif"}))
	m.stop()
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "ty\none hundred"}))
	var all []string
	for _, b := range m.printed {
		all = append(all, ansi.Strip(b(100)))
	}
	out := strings.Join(all, "\n")
	half, stopping := strings.Index(out, "one hundred and fif"), strings.Index(out, "Stopping…")
	if half < 0 || stopping < half || strings.Contains(out, "ty\n") {
		t.Fatalf("order:\n%s", out)
	}
}
