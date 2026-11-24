package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A model whose name says nothing about its family still gets its reasoning
// back on the next call once the server has streamed it in reasoning_content.
func TestReasoningSentBackWhenServerStreamsIt(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		bodies = append(bodies, m)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"think first"}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "")
	res, err := c.Stream(context.Background(), Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reasoning != "think first" {
		t.Fatalf("reasoning = %q", res.Reasoning)
	}
	msgs := []Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "ok", ReasoningContent: res.Reasoning}, {Role: "user", Content: "again"}}
	if _, err := c.Stream(context.Background(), Request{Model: "kyro", Messages: msgs}, nil); err != nil {
		t.Fatal(err)
	}
	sent := bodies[1]["messages"].([]any)[1].(map[string]any)
	if sent["reasoning_content"] != "think first" {
		t.Fatalf("assistant message sent without its reasoning: %v", sent)
	}
}

// A server that never streams reasoning_content gets none back.
func TestReasoningNotSentToServerWithoutTheField(t *testing.T) {
	var last map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &last)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "")
	msgs := []Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "ok", ReasoningContent: "old"}, {Role: "user", Content: "again"}}
	for range 2 {
		if _, err := c.Stream(context.Background(), Request{Model: "gpt", Messages: msgs}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := last["messages"].([]any)[1].(map[string]any)["reasoning_content"]; ok {
		t.Fatalf("reasoning_content sent to a server that never used it")
	}
}
