package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestLeakedThinkTagGoesToTheReasoning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"The user wants ok.\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\\n</thi\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"nk>\\n\\nok\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "ok" || !strings.Contains(res.Reasoning, "The user wants ok.") || strings.Contains(res.Content, "think") {
		t.Fatalf("content %q reasoning %q", res.Content, res.Reasoning)
	}
	for _, keep := range []string{"Use `</think>` to close it.", "```\n</think>\n```"} {
		if _, rest, ok := leakedThink(keep); ok || rest != keep {
			t.Errorf("%q: a tag in a sentence or code must stay", keep)
		}
	}
}
