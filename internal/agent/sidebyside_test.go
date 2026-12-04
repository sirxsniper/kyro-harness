package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// slowLook stands in for session_search: each call waits until want calls
// are running at once (or a while has passed), so calls run one after
// another never get there. It records the most that ran at once.
type slowLook struct {
	mu       sync.Mutex
	running  int
	most     int
	started  []string
	want     int
	wait     time.Duration
	hold     map[string]time.Duration // extra time a query takes once all are running
	before   func(q string)           // called as a call starts
	untilCtx bool                     // runs until it is stopped
}

func (*slowLook) Name() string        { return "session_search" }
func (*slowLook) Description() string { return "Search saved sessions." }
func (*slowLook) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}
}

func (s *slowLook) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	q := fmt.Sprint(args["query"])
	if s.before != nil {
		s.before(q)
	}
	s.mu.Lock()
	s.running++
	s.most = max(s.most, s.running)
	s.started = append(s.started, q)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running--
		s.mu.Unlock()
	}()
	if s.untilCtx {
		<-ctx.Done()
		return tools.Result{Content: "stopped " + q, IsError: true}
	}
	end := time.Now().Add(s.wait)
	for time.Now().Before(end) {
		s.mu.Lock()
		all := s.most >= s.want
		s.mu.Unlock()
		if all {
			break
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(s.hold[q])
	return tools.Result{Content: "found " + q}
}

func lookCall(q string) string { return call("session_search", map[string]string{"query": q}) }

// toolResults are the tool messages of the request after the calls, in order.
func toolResults(msgs []provider.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Role == "tool" {
			out = append(out, fmt.Sprint(m.Content))
		}
	}
	return out
}

func TestLookingCallsRunSideBySideInOrder(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		lookCall("q1") + lookCall("q2") + lookCall("q3") + lookCall("q4"),
		"Found them.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	// q1 ends last: its result still comes first.
	look := &slowLook{want: 4, wait: 3 * time.Second, hold: map[string]time.Duration{"q1": 150 * time.Millisecond}}
	a.reg.Add(look)
	start := time.Now()
	if err := a.Run(context.Background(), "find it"); err != nil {
		t.Fatal(err)
	}
	if look.most != 4 {
		t.Fatalf("the four calls ran %d at most at once, want 4", look.most)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %s: the calls waited for each other", took)
	}
	got := toolResults(seen[1])
	if len(got) != 4 {
		t.Fatalf("results: %q", got)
	}
	for i, r := range got {
		if !strings.HasPrefix(r, fmt.Sprintf("found q%d", i+1)) {
			t.Fatalf("result %d is %q, want q%d's: %q", i, r, i+1, got)
		}
	}
	// The screen shows the calls one after another, in call order.
	var rows []string
	ui.mu.Lock()
	for _, e := range ui.events {
		if e.Tool == "session_search" && (e.Kind == EvToolStart || e.Kind == EvToolEnd) {
			kind := "start"
			if e.Kind == EvToolEnd {
				kind = "end"
			}
			rows = append(rows, kind+" "+e.Summary)
		}
	}
	ui.mu.Unlock()
	var want []string
	for i := 1; i <= 4; i++ {
		s := SummariseIn(a.cfg.Root, "session_search", map[string]any{"query": fmt.Sprintf("q%d", i)})
		want = append(want, "start "+s, "end "+s)
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("screen:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
}

func TestAWriteEndsTheGroup(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		lookCall("q1") + lookCall("q2") +
			call("write_file", map[string]string{"file_path": "note.txt", "content": "hi"}) +
			lookCall("q3") + lookCall("q4") + lookCall("q5"),
		"Done.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Auto, &recUI{}, true)
	written := map[string]bool{}
	var mu sync.Mutex
	look := &slowLook{want: 2, wait: 2 * time.Second, before: func(q string) {
		_, err := os.Stat(filepath.Join(root, "note.txt"))
		mu.Lock()
		written[q] = err == nil
		mu.Unlock()
	}}
	a.reg.Add(look)
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if look.most < 2 || look.most > 3 {
		t.Fatalf("most at once %d", look.most)
	}
	if written["q1"] || written["q2"] || !written["q3"] || !written["q4"] || !written["q5"] {
		t.Fatalf("the write runs after the calls before it and before those after it: %v", written)
	}
	got := toolResults(seen[1])
	if len(got) != 6 || !strings.HasPrefix(got[0], "found q1") || !strings.HasPrefix(got[1], "found q2") ||
		!strings.HasPrefix(got[3], "found q3") || !strings.HasPrefix(got[5], "found q5") {
		t.Fatalf("results: %q", got)
	}
}

func TestEscStopsCallsSideBySide(t *testing.T) {
	var seen [][]provider.Message
	var calls string
	for i := 1; i <= 6; i++ {
		calls += lookCall(fmt.Sprintf("q%d", i))
	}
	srv := fakeQwen(t, []string{calls, "Stopped."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Auto, &recUI{}, true)
	look := &slowLook{untilCtx: true}
	a.reg.Add(look)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			look.mu.Lock()
			n := look.running
			look.mu.Unlock()
			if n == maxSideBySide {
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, "go") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Esc did not stop the calls")
	}
	if len(look.started) != maxSideBySide {
		t.Fatalf("started %v: at most %d at once, and none after Esc", look.started, maxSideBySide)
	}
	var results []string
	for _, m := range a.Messages() {
		if m.Role == "tool" {
			results = append(results, fmt.Sprint(m.Content))
		}
	}
	if len(results) != 6 || !strings.Contains(results[0], "stopped q1") || results[4] != stoppedNote || results[5] != stoppedNote {
		t.Fatalf("results: %q", results)
	}
}

func TestOnlyLookingCallsAllowedWithoutAskingGroup(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	tc := func(name, args string) provider.ToolCall {
		return provider.ToolCall{ID: name, Function: provider.FuncCall{Name: name, Arguments: args}}
	}
	read := tc("read_file", `{"file_path":"a.go"}`)
	for _, c := range []struct {
		calls []provider.ToolCall
		want  int
	}{
		{[]provider.ToolCall{read, tc("grep_search", `{"pattern":"x"}`), tc("glob", `{"pattern":"*.go"}`)}, 3},
		{[]provider.ToolCall{read, tc("ask_user", `{"question":"which?"}`), read}, 1},
		{[]provider.ToolCall{read, tc("approve_plan", `{}`), read}, 1},
		{[]provider.ToolCall{read, tc("workflow", `{"action":"status"}`), read}, 1},
		{[]provider.ToolCall{read, tc("verify", `{}`), read}, 1},
		{[]provider.ToolCall{read, tc("agent", `{"task":"look"}`), read}, 1},
		{[]provider.ToolCall{read, tc("run_shell_command", `{"command":"ls"}`), read}, 1},
		{[]provider.ToolCall{read, tc("edit", `{"file_path":"a.go"}`), read}, 1},
		{[]provider.ToolCall{read, tc("read_file", `{"file_path":`), read}, 1},        // not valid JSON
		{[]provider.ToolCall{read, tc("read_file", `{"file_path":".env"}`), read}, 1}, // asks first
	} {
		if got := a.lookingCalls(c.calls); got != c.want {
			t.Errorf("%s then %s: %d, want %d", c.calls[0].Function.Name, c.calls[1].Function.Name, got, c.want)
		}
	}
	// Where the user approves each fetch, fetches run one at a time.
	a.checker.Mode = permission.Ask
	fetch := tc("web_fetch", `{"url":"http://127.0.0.1:1/"}`)
	if got := a.lookingCalls([]provider.ToolCall{fetch, fetch}); got != 0 {
		t.Fatalf("fetches that ask: %d", got)
	}
}
