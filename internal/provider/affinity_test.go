package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A conversation's id goes in x-session-affinity, the one such header Kyro
// sends, on the chat and on a dropped stream picked up again. A request
// that names no conversation, and a side request (512 tokens or fewer),
// send none.
func TestSessionAffinityHeader(t *testing.T) {
	quickWaits(t)
	var mu sync.Mutex
	var got []http.Header
	drop := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Clone())
		d := drop
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if r.Method == http.MethodPost && d {
			w.Header().Set("X-Kyro-Stream-Id", "s9")
			fmt.Fprint(w, "id: 1\ndata: {\"choices\":[{\"delta\":{\"content\":\"O\"}}]}\n\n")
			return
		}
		fmt.Fprint(w, "id: 2\ndata: {\"choices\":[{\"delta\":{\"content\":\"K\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := keptClient(srv.URL + "/v1")
	ask := func(r Request) []http.Header {
		t.Helper()
		mu.Lock()
		got = nil
		mu.Unlock()
		r.Model, r.Messages = "m", []Message{{Role: "user", Content: "hi"}}
		if _, err := c.Stream(context.Background(), r, nil); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		return got
	}
	h := ask(Request{Session: "kyro-0a1b2c", MaxTokens: 32768})
	if len(h) != 1 || h[0].Get("x-session-affinity") != "kyro-0a1b2c" {
		t.Fatalf("chat: %v", h)
	}
	for _, other := range []string{"x-llm-flow-id", "x-claude-code-session-id", "x-session-id", "x-grok-conv-id", "x-grok-session-id"} {
		if h[0].Get(other) != "" {
			t.Errorf("%s sent as well", other)
		}
	}
	if h := ask(Request{}); h[0].Get("x-session-affinity") != "" {
		t.Fatalf("no conversation, yet: %q", h[0].Get("x-session-affinity"))
	}
	for _, n := range []int{1, 16, 512} {
		if h := ask(Request{Session: "kyro-0a1b2c", MaxTokens: n}); h[0].Get("x-session-affinity") != "" {
			t.Fatalf("a side request of %d tokens named the conversation", n)
		}
	}
	if h := ask(Request{Session: "kyro-0a1b2c", MaxTokens: 513}); h[0].Get("x-session-affinity") != "kyro-0a1b2c" {
		t.Fatal("513 tokens is no side request")
	}
	mu.Lock()
	drop = true
	mu.Unlock()
	h = ask(Request{Session: "kyro-0a1b2c:explorer-1", Helper: true})
	if len(h) != 2 || h[1].Get("Last-Event-ID") != "1" {
		t.Fatalf("the dropped stream was not picked up: %v", h)
	}
	for i, x := range h {
		if x.Get("x-session-affinity") != "kyro-0a1b2c:explorer-1" {
			t.Errorf("request %d: %q", i, x.Get("x-session-affinity"))
		}
	}
}

// Only printable ASCII goes in the header, at most 500 characters, and
// never to Anthropic, whose SDK sends its own headers.
func TestSessionAffinityValue(t *testing.T) {
	c := New("http://127.0.0.1:1/v1", "")
	if got := c.affinity(Request{Session: " kyro-1:the éxplorer\tnew\n "}); got != "kyro-1:the--xplorer-new" {
		t.Fatalf("%q", got)
	}
	if got := c.affinity(Request{Session: strings.Repeat("a", 600)}); len(got) != 500 {
		t.Fatalf("%d characters", len(got))
	}
	a := NewKind(KindAnthropic, "https://api.anthropic.com/v1", "k")
	if got := a.affinity(Request{Session: "kyro-1"}); got != "" {
		t.Fatalf("to Anthropic: %q", got)
	}
}
