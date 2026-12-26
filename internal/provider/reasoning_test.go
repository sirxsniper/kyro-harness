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

// A model's row that says it thinks has its reasoning sent back from the
// first call: supports_reasoning, "reasoning": true, capabilities.reasoning,
// a list of levels or reasoning.supported_efforts. The model's name decides
// nothing.
func TestReasoningBackFromTheModelsRow(t *testing.T) {
	rows := map[string]bool{
		`{"id":"nova","supports_reasoning":true}`:                                                           true,
		`{"id":"nova","reasoning":true}`:                                                                    true,
		`{"id":"nova","capabilities":{"reasoning":true}}`:                                                   true,
		`{"id":"nova","capabilities":["tools","reasoning"]}`:                                                true,
		`{"id":"nova","reasoning_levels":[{"level":"off","value":"none"},{"level":"high","value":"high"}]}`: true,
		`{"id":"nova","supported_reasoning_levels":[{"effort":"low"}]}`:                                     true,
		`{"id":"m","reasoning":{"supported_efforts":["max","low"]}}`:                                        true,
		`{"id":"m-reasoner-think"}`:                                                                         false,
		`{"id":"dgpp","reasoning":{"in_content":false}}`:                                                    true,
		`{"id":"nova"}`: false,
		`{"id":"nova","supports_reasoning":false,"reasoning":false}`:      false,
		`{"id":"gpt-4o","capabilities":{"reasoning":false,"tools":true}}`: false,
	}
	for row, want := range rows {
		var d map[string]any
		if err := json.Unmarshal([]byte(row), &d); err != nil {
			t.Fatal(err)
		}
		if got := ReasoningBack(parseModel(d)); got != want {
			t.Errorf("%s: %v, want %v", row, got, want)
		}
	}
}

// Kyro's console's own card: the levels it lists (not capabilities.effort,
// which lists every level), a model that thinks, and Ultracode needing
// thinking on.
func TestConsoleCard(t *testing.T) {
	var d map[string]any
	json.Unmarshal([]byte(`{"id":"nova","object":"model","loaded":true,"context_length":524288,"reasoning":true,"supports_reasoning":true,
		"capabilities":{"vision":true,"tools":true,"reasoning":true,"effort":{"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}},
		"reasoning_levels":[{"level":"off","value":"none"},{"level":"low","value":"low"},{"level":"high","value":"high"},{"level":"xhigh","value":"xhigh"}],
		"supported_reasoning_levels":[{"effort":"none"},{"effort":"low"},{"effort":"high"},{"effort":"xhigh"}],
		"default_reasoning_level":"high",
		"controls":{"filters":{"type":"toggle","field":"filters","default":true,"available":false},
			"ultracode":{"type":"toggle","field":"ultracode","default":false,"available":true,"needs_thinking":true},
			"reasoning":{"type":"select","field":"reasoning_effort","available":true,"default":"high","options":["none","low","high","xhigh"]}}}`), &d)
	m := parseModel(d)
	if got := strings.Join(m.EffortLevels, ","); got != "none,low,high,xhigh" {
		t.Fatalf("levels %q", got)
	}
	if !m.Reasons || !ReasoningBack(m) {
		t.Fatalf("a model that thinks: %+v", m)
	}
	if !m.Controls["ultracode"].NeedsThinking || m.Controls["filters"].NeedsThinking {
		t.Fatalf("controls: %+v", m.Controls)
	}
	for effort, off := range map[string]bool{"none": true, "off": true, "disabled": true, "minimal": true, "false": true, "no_think": true, " None ": true, "low": false, "xhigh": false, "": false} {
		if ThinkingOff(effort) != off {
			t.Errorf("ThinkingOff(%q) = %v", effort, !off)
		}
	}
}

// A row that gives its levels only as the options of a select control for
// reasoning_effort lists them as the model's own: "off" is a label and
// dropped, as in the other lists, and the levels go least first. The
// control's default is the level the server uses; reasoning.default too,
// where reasoning is an object.
func TestLevelsFromTheReasoningControl(t *testing.T) {
	var d map[string]any
	json.Unmarshal([]byte(`{"id":"m","reasoning":true,
		"controls":{"reasoning":{"type":"select","field":"reasoning_effort","available":true,"default":"high","options":["xhigh","off","none","low","high"]}}}`), &d)
	m := parseModel(d)
	if got := strings.Join(m.EffortLevels, ","); got != "none,low,high,xhigh" || m.DefaultEffort != "high" || !ReasoningBack(m) {
		t.Fatalf("levels %q, default %q, %+v", got, m.DefaultEffort, m)
	}
	// Kyro's console fills capabilities.effort with every level: the
	// control's own options win over it.
	var c map[string]any
	json.Unmarshal([]byte(`{"id":"m","reasoning":true,
		"capabilities":{"effort":{"low":{"supported":true},"medium":{"supported":true},"max":{"supported":true}}},
		"controls":{"reasoning":{"type":"select","field":"reasoning_effort","available":true,"options":["none","low","high","xhigh"]}}}`), &c)
	if got := strings.Join(parseModel(c).EffortLevels, ","); got != "none,low,high,xhigh" {
		t.Fatalf("with capabilities.effort: %q", got)
	}
	var r map[string]any
	json.Unmarshal([]byte(`{"id":"m","reasoning":{"supported_efforts":["high","low"],"default":"low"}}`), &r)
	if m := parseModel(r); m.DefaultEffort != "low" {
		t.Fatalf("reasoning.default: %q", m.DefaultEffort)
	}
	var e map[string]any
	json.Unmarshal([]byte(`{"id":"m","reasoning":{"supported_efforts":["xhigh","high","low"],"default_effort":"xhigh"}}`), &e)
	if m := parseModel(e); m.DefaultEffort != "xhigh" {
		t.Fatalf("reasoning.default_effort: %q", m.DefaultEffort)
	}
}
