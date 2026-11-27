package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// endedJobModel is a model whose agent started a background job that has
// since ended on its own, with nothing told about it yet. The job outlasts
// the moment a start waits for first output, so its end is not told inline.
func endedJobModel(t *testing.T) (*agent.Agent, *model) {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := `Started the job.`
		if n == 0 {
			b, _ := json.Marshal(map[string]any{"command": "sleep 2.5", "is_background": true})
			text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
		}
		n++
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	t.Cleanup(srv.Close)
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 30))
	if err := a.Run(context.Background(), "run it in the background"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(a.Background()) > 0 && a.Background()[0].Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !a.BackgroundEnded() {
		t.Fatalf("the job should have ended on its own: %+v", a.Background())
	}
	return a, m
}

// cmdMsgs runs a command and every command batched or sequenced in it, and
// gives the messages they produce.
func cmdMsgs(t *testing.T, c tea.Cmd) []tea.Msg {
	t.Helper()
	var out []tea.Msg
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("a command did not return")
		}
		if rv := reflect.ValueOf(msg); rv.IsValid() && rv.Kind() == reflect.Slice {
			for i := 0; i < rv.Len(); i++ {
				if x, ok := rv.Index(i).Interface().(tea.Cmd); ok {
					run(x)
				}
			}
			return
		}
		out = append(out, msg)
	}
	run(c)
	return out
}

func hasWake(msgs []tea.Msg) bool {
	for _, m := range msgs {
		if _, ok := m.(wakeMsg); ok {
			return true
		}
	}
	return false
}

// Work that ends while the work view is open wakes Kyro once the view
// closes: the status line promises that Kyro carries on when it ends.
func TestWakeAfterWorkViewCloses(t *testing.T) {
	_, m := endedJobModel(t)
	m.openWork()
	if m.wake() != nil {
		t.Fatal("no wake while the work view is open")
	}
	msgs := cmdMsgs(t, m.closeWork())
	if !hasWake(msgs) {
		t.Fatalf("closing the work view checks for a wake: %v", msgs)
	}
	if _, cmd := m.Update(wakeMsg{}); cmd == nil || !m.running {
		t.Fatal("the wake after the view closed starts Kyro's own turn")
	}

	// In the full-screen layout the view closes without leaving the alt
	// screen, and checks for a wake all the same.
	m.running = false
	m.full = true
	m.openWork()
	if !hasWake(cmdMsgs(t, m.closeWork())) {
		t.Fatal("closing the work view in full screen checks for a wake")
	}
}

// Work that ends while a permission box or a question is open wakes Kyro
// once it is answered.
func TestWakeAfterBoxAnswered(t *testing.T) {
	_, m := endedJobModel(t)
	reply := make(chan agent.PermissionAnswer, 1)
	m.perm = &permState{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "ls"}, reply: reply, shown: time.Now().Add(-time.Minute)}
	if m.wake() != nil {
		t.Fatal("no wake while a permission box is open")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	if got := <-reply; !got.Allow || m.perm != nil {
		t.Fatalf("the box was answered yes: %+v", got)
	}
	if !hasWake(cmdMsgs(t, cmd)) {
		t.Fatal("answering the permission box checks for a wake")
	}
	if _, cmd := m.Update(wakeMsg{}); cmd == nil || !m.running {
		t.Fatal("the wake after the answer starts Kyro's own turn")
	}

	m.running = false
	answer := make(chan string, 1)
	m.ask = newAsk(tools.Question{Text: "Which?", Options: []string{"a", "b"}, Recommended: -1}, answer)
	m.ask.shown = time.Now().Add(-time.Minute)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if got := <-answer; got != "b" || m.ask != nil {
		t.Fatalf("the question was answered: %q", got)
	}
	if !hasWake(cmdMsgs(t, cmd)) {
		t.Fatal("answering a question checks for a wake")
	}
}
