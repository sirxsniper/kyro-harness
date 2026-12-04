package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func screenText(m *model) string {
	var parts []string
	for _, b := range m.printed {
		parts = append(parts, ansi.Strip(b(100)))
	}
	return strings.Join(parts, "\n")
}

func TestNewClearsTheScreenAndTheConversation(t *testing.T) {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	a.LoadMessages([]provider.Message{{Role: "user", Content: "old question"}, {Role: "assistant", Content: "old answer"}})
	news := 0
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, Resumed: true, NewSession: func() error { news++; return nil }})
	m.Update(teaSize(100, 30))
	m.emit(historyBlock(a.Messages(), true))
	m.say("an old notice", "info")
	if !strings.Contains(screenText(m), "old question") {
		t.Fatal("the old conversation should be on screen first")
	}
	gen := m.idleGen
	if cmd := m.slash("/new"); cmd == nil {
		t.Fatal("/new redraws the screen")
	}
	out := screenText(m)
	for _, old := range []string{"old question", "old answer", "an old notice", "Reopened the last session"} {
		if strings.Contains(out, old) {
			t.Fatalf("%q is still on screen after /new:\n%s", old, out)
		}
	}
	if !strings.Contains(out, "Kyro Harness") || !strings.Contains(out, "New conversation. The last one is saved: /resume opens it.") {
		t.Fatalf("the start screen and the notice:\n%s", out)
	}
	if len(m.printed) != 2 || m.dropped != 0 || m.turnAt != nil || m.toolCount != 0 {
		t.Fatalf("screen state not cleared: %d blocks", len(m.printed))
	}
	if len(a.Messages()) != 0 || news != 1 || m.idleGen == gen {
		t.Fatalf("messages %d, new logs %d", len(a.Messages()), news)
	}
	if m.stats.CtxUsed != 0 {
		t.Fatalf("context shown: %d", m.stats.CtxUsed)
	}
}

func TestNewSaysWhichAgentsStoppedAndJobsGoOn(t *testing.T) {
	stopped := []tools.BackgroundItem{{Kind: tools.KindAgent, Running: true, Label: "reviewer: check the plan"}}
	if got := stoppedNote(stopped); got != " Stopped 1 agent that worked for it: reviewer: check the plan." {
		t.Fatal(got)
	}
	if stoppedNote(nil) != "" || jobsNote(nil) != "" {
		t.Fatal("nothing to say")
	}
	jobs := []tools.BackgroundItem{{Kind: tools.KindShell, Running: true}, {Kind: tools.KindShell, Running: true}, {Kind: tools.KindShell}}
	if got := jobsNote(jobs); got != " 2 jobs keep running: /jobs shows them." {
		t.Fatal(got)
	}
}

func TestResumeShowsOnlyTheReopenedConversation(t *testing.T) {
	dir := t.TempDir()
	l, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "saved question"})
	l.Message(provider.Message{Role: "assistant", Content: "saved answer"})
	l.Close()
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	a.LoadMessages([]provider.Message{{Role: "user", Content: "current question"}, {Role: "assistant", Content: "current answer"}})
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, SessionsDir: dir,
		Resume: func(path string) (string, error) {
			msgs, err := session.Load(path)
			a.Reset()
			a.LoadMessages(msgs)
			return "Reopened it.", err
		}})
	m.Update(teaSize(100, 30))
	m.emit(historyBlock(a.Messages(), true))
	m.cmdResume()
	if m.pick == nil || len(m.pick.items) != 1 {
		t.Fatal("the saved session is offered")
	}
	m.pick.onPick(m.pick.items[0])
	out := screenText(m)
	if strings.Contains(out, "current question") || !strings.Contains(out, "saved question") || !strings.Contains(out, "Reopened it.") {
		t.Fatalf("only the reopened conversation shows:\n%s", out)
	}
}
