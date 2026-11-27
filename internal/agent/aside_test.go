package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestAsideAnswersAndLeavesTheConversation(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"The retry loop is in client.go.", "It is client.go.\n<next>fix it</next>"}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "where is the retry loop?"); err != nil {
		t.Fatal(err)
	}
	before := a.Messages()
	ans, err := a.Aside(context.Background(), "which file again?")
	if err != nil || ans != "It is client.go." {
		t.Fatalf("%q %v", ans, err)
	}
	if len(a.Messages()) != len(before) {
		t.Fatal("the side question and its answer stay out of the conversation")
	}
	req := seen[len(seen)-1]
	for i := range before {
		if fmt.Sprint(req[i+1]) != fmt.Sprint(before[i]) {
			t.Fatalf("message %d differs: the side question must go after the conversation as it is", i)
		}
	}
	if !strings.Contains(fmt.Sprint(req[len(req)-1].Content), "which file again?") {
		t.Fatal("the question is last")
	}
}

func TestUnattendedConversationsTakeTurns(t *testing.T) {
	a := New(Config{Root: t.TempDir(), Conv: "bench-a", Unattended: true}, &recUI{})
	if a.convID() != "bench-a" || a.priority() {
		t.Fatalf("an unattended conversation has its own name and no priority: %q %v", a.convID(), a.priority())
	}
	b := New(Config{Root: t.TempDir()}, &recUI{})
	if b.convID() != "main" || !b.priority() {
		t.Fatal("the main conversation goes first")
	}
}

// /btw while a tool runs: the reply's call has no result yet, so the side
// question goes after the last whole exchange, never after a lone call.
func TestAsideWhileToolsRun(t *testing.T) {
	var mu sync.Mutex
	var reqs [][]provider.Message
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		reqs = append(reqs, body.Messages)
		i := n
		n++
		mu.Unlock()
		reply := "Done."
		if i == 0 {
			reply = call("run_shell_command", map[string]string{"command": "sleep 1"})
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "run it") }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		m := a.Messages()
		if len(m) > 0 && m[len(m)-1].Role == "assistant" && len(m[len(m)-1].ToolCalls) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the tool never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := a.Aside(context.Background(), "what are you doing?"); err != nil {
		t.Fatal(err)
	}
	<-done
	mu.Lock()
	defer mu.Unlock()
	for _, msgs := range reqs {
		for i := 0; i+1 < len(msgs); i++ {
			if msgs[i].Role == "assistant" && len(msgs[i].ToolCalls) > 0 && msgs[i+1].Role != "tool" {
				t.Fatalf("a request has a tool call followed by a %q message, not its result", msgs[i+1].Role)
			}
		}
	}
}

// Of a reply with two calls, one result in: the reply is left out too.
func TestWholeExchanges(t *testing.T) {
	calls := []provider.ToolCall{{ID: "1"}, {ID: "2"}}
	msgs := []provider.Message{{Role: "user", Content: "go"}, {Role: "assistant", ToolCalls: calls}, {Role: "tool", ToolCallID: "1"}}
	if got := wholeExchanges(msgs); len(got) != 1 {
		t.Fatalf("kept %d messages", len(got))
	}
	msgs = append(msgs, provider.Message{Role: "tool", ToolCallID: "2"})
	if got := wholeExchanges(msgs); len(got) != 4 {
		t.Fatalf("a whole exchange is kept: %d messages", len(got))
	}
	plain := []provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "Hello."}}
	if got := wholeExchanges(plain); len(got) != 2 {
		t.Fatalf("a plain reply is kept: %d messages", len(got))
	}
}

// A side question, a picture description or a compaction between turns is
// one call: it ends its lease on the server at once, so an agent waiting
// for its turn goes straight away.
func TestOneOffCallsEndTheirLease(t *testing.T) {
	old := provider.Lease
	provider.Lease = time.Hour
	t.Cleanup(func() { provider.Lease = old })
	for _, what := range []string{"aside", "picture", "compact"} {
		t.Run(what, func(t *testing.T) {
			var seen [][]provider.Message
			srv := fakeSized(t, nil, &seen)
			defer srv.Close()
			a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
			a.msgs = []provider.Message{
				{Role: "user", Content: "first"}, {Role: "assistant", Content: strings.Repeat("a long answer ", 3000)},
				{Role: "user", Content: "second"}, {Role: "assistant", Content: strings.Repeat("another one ", 3000)},
				{Role: "user", Content: "third"}, {Role: "assistant", Content: "ok"},
			}
			var err error
			switch what {
			case "aside":
				_, err = a.Aside(context.Background(), "which file?")
			case "picture":
				a.cfg.Vision = &Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "v"}}
				_, err = a.describe(context.Background(), tools.Image{MIME: "image/png", Data: []byte{1}, Note: "shot.png"})
			case "compact":
				err = a.Compact(context.Background(), "")
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, err = provider.New(srv.URL, "").Complete(ctx, provider.Request{Model: "m", Messages: []provider.Message{{Role: "user", Content: "hi"}},
				Conv: "reviewer-1", ConvLabel: "the reviewer"})
			if err != nil {
				t.Fatalf("the waiting agent did not go: %v", err)
			}
		})
	}
}
