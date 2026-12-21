package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// kyro -c on a console model whose name says nothing of its family: its row
// says it thinks, so the very first request sends the earlier replies'
// thinking back byte for byte (the console's note in it too), under the
// session's own id, the same as before it was closed.
func TestContinueSendsEarlierThinkingFromTheFirstRequest(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	var mu sync.Mutex
	var bodies []map[string]any
	var ids []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
				map[string]any{"id": "nova", "loaded": true, "context_length": 524288, "reasoning": true, "supports_reasoning": true,
					"reasoning_levels": []any{map[string]any{"level": "off", "value": "none"}, map[string]any{"level": "high", "value": "high"}}},
				map[string]any{"id": "plain", "loaded": false, "context_length": 32768},
			}})
		case "/v1/chat/completions":
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			json.Unmarshal(b, &body)
			mu.Lock()
			bodies = append(bodies, body)
			ids = append(ids, r.Header.Get("x-session-affinity"))
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"model\":\"nova\",\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &config.Settings{Providers: []config.Provider{{Name: "console", Kind: provider.KindOpenAI, BaseURL: srv.URL + "/v1"}}}
	m, err := connectModel(s, config.ModelRef{Provider: "console", Model: "nova"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Client.SendReasoning {
		t.Fatal("a model whose row says it thinks: its reasoning is not sent back from the first call")
	}
	if p, err := connectModel(s, config.ModelRef{Provider: "console", Model: "plain"}); err != nil || p.Client.SendReasoning {
		t.Fatalf("a model whose row says nothing of thinking: %v %v", err, p.Client.SendReasoning)
	}

	dir := t.TempDir()
	log, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	thinking := "\u2060Switching to Nova (Kyro is loaded).\nNova is ready after 58 s.\u2060\n\n  The user wants the files.\n\n"
	log.Message(provider.Message{Role: "user", Content: "list the files"})
	log.Message(provider.Message{Role: "assistant", Content: "a.py", ReasoningContent: thinking})
	before := log.ID()
	log.Close()

	o, err := openLast(dir)
	if err != nil || o.log == nil {
		t.Fatal(err)
	}
	defer o.log.Close()
	a := agent.New(agent.Config{Root: t.TempDir(), Main: m, Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: o.log}, &headlessUI{quiet: true})
	a.LoadMessages(o.resumed)
	if err := a.Run(context.Background(), "and the tests?"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) == 0 {
		t.Fatal("no request")
	}
	var sent any
	for _, x := range bodies[0]["messages"].([]any) {
		if msg := x.(map[string]any); msg["role"] == "assistant" {
			sent = msg["reasoning_content"]
		}
	}
	if sent != thinking {
		t.Fatalf("the first request sent the earlier thinking as %q, want %q", sent, thinking)
	}
	if ids[0] == "" || ids[0] != before {
		t.Fatalf("session id %q, before it was closed %q", ids[0], before)
	}
	if _, sent := bodies[0]["reasoning_effort"]; sent {
		t.Fatalf("no level was picked, yet %v was sent", bodies[0]["reasoning_effort"])
	}
}

// A model whose row says nothing of thinking, on a server that streams the
// reasoning in its own reasoning_content field, gets it back from the
// next request on, and the session log records that once. kyro -c, on a
// new connection, then sends the earlier reasoning from its very first
// request, whether the model is connected before the session opens or
// after: the prompt starts as it did before the session was closed. A log
// that recorded it for another model does not.
func TestContinueKeepsTheReasoningField(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
				map[string]any{"id": "plain", "loaded": true, "context_length": 32768},
			}})
		case "/v1/chat/completions":
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			json.Unmarshal(b, &body)
			mu.Lock()
			bodies = append(bodies, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Looking at it.\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &config.Settings{Providers: []config.Provider{{Name: "local", Kind: provider.KindOpenAI, BaseURL: srv.URL + "/v1"}}}
	connect := func() agent.Model {
		t.Helper()
		m, err := connectModel(s, config.ModelRef{Provider: "local", Model: "plain"})
		if err != nil || m.Client.SendReasoning {
			t.Fatalf("a model whose row says nothing of thinking: %v %v", err, m.Client.SendReasoning)
		}
		return m
	}
	// sentBack is the earlier reasoning each request since from carried.
	sentBack := func(from int) []int {
		mu.Lock()
		defer mu.Unlock()
		var n []int
		for _, b := range bodies[from:] {
			c := 0
			for _, x := range b["messages"].([]any) {
				if msg := x.(map[string]any); msg["role"] == "assistant" && msg["reasoning_content"] == "Looking at it." {
					c++
				}
			}
			n = append(n, c)
		}
		return n
	}

	dir := t.TempDir()
	log, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := agent.New(agent.Config{Root: t.TempDir(), Main: connect(), Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log}, &headlessUI{quiet: true})
	for _, q := range []string{"first", "second"} {
		if err := a.Run(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	if got := sentBack(0); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("before closing, the earlier reasoning went back %v times", got)
	}
	log.Close()
	if n := len(session.Events(log.Path, "reasoning_field")); n != 1 || !session.HasReasoningField(log.Path, "plain") {
		t.Fatalf("the log recorded it %d times", n)
	}

	for _, later := range []bool{false, true} {
		o, err := openLast(dir)
		if err != nil || o.log == nil {
			t.Fatal(err)
		}
		cfg := agent.Config{Root: t.TempDir(), Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: o.log}
		if !later {
			cfg.Main = connect() // a headless run connects first
		}
		b := agent.New(cfg, &headlessUI{quiet: true})
		b.LoadMessages(o.resumed)
		if later {
			b.SetModel(connect()) // the screen connects once it is open
		}
		mu.Lock()
		from := len(bodies)
		mu.Unlock()
		if err := b.Run(context.Background(), "again"); err != nil {
			t.Fatal(err)
		}
		if got := sentBack(from); len(got) != 1 || got[0] < 2 {
			t.Fatalf("connected later %v: the first request after reopening sent the earlier reasoning back %v times", later, got)
		}
		o.log.Close()
	}
	if n := len(session.Events(log.Path, "reasoning_field")); n != 1 {
		t.Fatalf("reopening recorded it again: %d", n)
	}

	// Recorded for another model: the first request leaves it out.
	other, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other.ReasoningField("another")
	msgs, _ := session.Load(log.Path)
	c := agent.New(agent.Config{Root: t.TempDir(), Main: connect(), Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: other}, &headlessUI{quiet: true})
	c.LoadMessages(msgs)
	mu.Lock()
	from := len(bodies)
	mu.Unlock()
	if err := c.Run(context.Background(), "once more"); err != nil {
		t.Fatal(err)
	}
	if got := sentBack(from); len(got) != 1 || got[0] != 0 {
		t.Fatalf("a log that recorded another model: sent back %v", got)
	}
	other.Close()
}
