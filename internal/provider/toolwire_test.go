package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// chatServer is a fake OpenAI-format server: /v1/models lists rows, and
// each chat request is answered with chunks (the JSON of each data line)
// and kept.
type chatServer struct {
	mu     sync.Mutex
	rows   []map[string]any
	chunks []string
	bodies []map[string]json.RawMessage
}

func (s *chatServer) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			s.mu.Lock()
			rows := s.rows
			s.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
		case "/v1/chat/completions":
			raw, _ := io.ReadAll(r.Body)
			var b map[string]json.RawMessage
			if err := json.Unmarshal(raw, &b); err != nil {
				t.Errorf("the body is not JSON: %v", err)
			}
			s.mu.Lock()
			s.bodies = append(s.bodies, b)
			chunks := s.chunks
			s.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			if len(chunks) == 0 {
				chunks = []string{`{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}
			}
			for _, c := range chunks {
				fmt.Fprintf(w, "data: %s\n\n", c)
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (s *chatServer) last(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) == 0 {
		t.Fatal("no chat request")
	}
	return s.bodies[len(s.bodies)-1]
}

// The tools a request carries: one with no schema at all, one whose
// properties are a list, a Go nil map or missing, and a plain one.
var oddTools = []ToolDef{
	{Type: "function", Function: FuncDef{Name: "no_schema", Description: "x"}},
	{Type: "function", Function: FuncDef{Name: "list_props", Parameters: map[string]any{"type": "object", "properties": []any{}}}},
	{Type: "function", Function: FuncDef{Name: "nil_props", Parameters: map[string]any{"type": "object", "properties": map[string]any(nil)}}},
	{Type: "function", Function: FuncDef{Name: "no_props", Parameters: map[string]any{"required": []any{}}}},
	{Type: "function", Function: FuncDef{Name: "read_file", Parameters: map[string]any{"type": "object", "properties": map[string]any{
		"file_path": map[string]any{"type": "string"}}, "required": []any{"file_path"}}}},
}

// checkToolBody checks what a request with tools carries: tool_choice
// "auto", never parallel_tool_calls nor a grammar or response format of
// its own, and each tool's parameters an object schema whose properties
// are a JSON object.
func checkToolBody(t *testing.T, b map[string]json.RawMessage, n int) {
	t.Helper()
	if string(b["tool_choice"]) != `"auto"` {
		t.Errorf("tool_choice: %s", b["tool_choice"])
	}
	for _, f := range []string{"parallel_tool_calls", "response_format", "grammar", "json_schema", "guided_json"} {
		if _, ok := b[f]; ok {
			t.Errorf("%s sent with the tools", f)
		}
	}
	var tools []struct {
		Function struct {
			Name       string                     `json:"name"`
			Parameters map[string]json.RawMessage `json:"parameters"`
		} `json:"function"`
	}
	if err := json.Unmarshal(b["tools"], &tools); err != nil || len(tools) != n {
		t.Fatalf("tools: %v, %s", err, b["tools"])
	}
	for _, tl := range tools {
		p := tl.Function.Parameters
		if string(p["type"]) != `"object"` || !strings.HasPrefix(string(p["properties"]), "{") {
			t.Errorf("%s: parameters type %s, properties %s", tl.Function.Name, p["type"], p["properties"])
		}
	}
}

// Every request with tools says tool_choice "auto" and nothing that limits
// the calls or adds a format of Kyro's own; every tool's properties go as
// an object. The definitions themselves are not changed. A request without
// tools names no tool_choice.
func TestRequestBodyWithTools(t *testing.T) {
	cs := &chatServer{}
	srv := cs.serve(t)
	c := New(srv.URL+"/v1", "")
	ctx := context.Background()
	before, _ := json.Marshal(oddTools)
	r := Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}, Tools: oddTools, MaxTokens: 4096, Effort: "high"}
	if _, err := c.Complete(ctx, r); err != nil {
		t.Fatal(err)
	}
	b := cs.last(t)
	checkToolBody(t, b, len(oddTools))
	// Not a Kyro console: max_tokens and the level asked for, as before.
	if string(b["max_tokens"]) != "4096" || b["max_completion_tokens"] != nil || string(b["reasoning_effort"]) != `"high"` {
		t.Errorf("max_tokens %s, max_completion_tokens %s, reasoning_effort %s", b["max_tokens"], b["max_completion_tokens"], b["reasoning_effort"])
	}
	if after, _ := json.Marshal(oddTools); string(after) != string(before) {
		t.Fatalf("the definitions changed:\n%s\n%s", before, after)
	}
	r.Tools, r.MaxTokens = nil, 0
	if _, err := c.Complete(ctx, r); err != nil {
		t.Fatal(err)
	}
	b = cs.last(t)
	for _, f := range []string{"tool_choice", "tools", "max_tokens", "max_completion_tokens", "parallel_tool_calls"} {
		if _, ok := b[f]; ok {
			t.Errorf("%s sent without tools or a cap: %s", f, b[f])
		}
	}
}

// Anthropic's tools get the same object schemas.
func TestAnthropicToolSchemasAreObjects(t *testing.T) {
	for _, u := range antTools(oddTools) {
		b, _ := json.Marshal(u)
		var tl struct {
			Name        string                     `json:"name"`
			InputSchema map[string]json.RawMessage `json:"input_schema"`
		}
		json.Unmarshal(b, &tl)
		p := tl.InputSchema
		if string(p["type"]) != `"object"` || !strings.HasPrefix(string(p["properties"]), "{") {
			t.Errorf("%s: %s", tl.Name, b)
		}
	}
}

// A model's own list of levels (reasoning.supported_efforts, top level
// first) is its list alone, kept least first; "off" is a label.
func TestSupportedEffortsTopFirst(t *testing.T) {
	var d map[string]any
	json.Unmarshal([]byte(`{"id":"m","reasoning":{"supported_efforts":["max",{"effort":"high"},"quick","off","none"]},
		"reasoning_levels":[{"level":"low","value":"low"},{"level":"xhigh","value":"xhigh"}]}`), &d)
	m := parseModel(d)
	if want := []string{"none", "quick", "high", "max"}; !reflect.DeepEqual(m.EffortLevels, want) || !m.Reasons {
		t.Fatalf("levels %v, want %v (%+v)", m.EffortLevels, want, m)
	}
	// Without it, the other lists count as before.
	json.Unmarshal([]byte(`{"id":"m","reasoning":true,"reasoning_levels":[{"level":"off","value":"none"},{"level":"high","value":"high"}]}`), &d)
	if got := parseModel(d).EffortLevels; !reflect.DeepEqual(got, []string{"none", "high"}) {
		t.Fatalf("levels without supported_efforts: %v", got)
	}
}

// Every server, a Kyro console included, gets the level a request asks
// for exactly as asked, whatever the model lists, and none when it asks
// for none. A console gets the rest of the context as
// max_completion_tokens unless the request gives a cap of its own; any
// other server gets the cap as asked, as max_tokens.
func TestConsolePresetEffortAndCap(t *testing.T) {
	cs := &chatServer{rows: []map[string]any{
		{"id": "a", "loaded": true, "context_length": 262144, "reasoning": true,
			"reasoning_levels": []any{map[string]any{"level": "off", "value": "none"}, map[string]any{"level": "low", "value": "low"}, map[string]any{"level": "high", "value": "high"}, map[string]any{"level": "xhigh", "value": "xhigh"}}},
		{"id": "b", "loaded": true, "context_length": 262144, "reasoning": map[string]any{"supported_efforts": []any{"max", "xhigh", "medium", "low"}}},
		{"id": "c", "loaded": true, "context_length": 262144},
	}}
	srv := cs.serve(t)
	ctx := context.Background()
	console := New(srv.URL+"/v1", "key")
	console.Preset = KyroPreset
	other := New(srv.URL+"/v1", "key")
	for _, c := range []*Client{console, other} {
		if _, err := c.Models(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		model, effort string
		cap           int
		want          string // reasoning_effort on every server
		wantCap       string // max_completion_tokens on the console
	}{
		{"a", "", 0, "", "-1"},
		{"a", "xhigh", RestOfContext, `"xhigh"`, "-1"}, // the list's top
		{"a", "high", 0, `"high"`, "-1"},
		{"a", "none", 0, `"none"`, "-1"},
		{"a", "max", 0, `"max"`, "-1"},    // not on the model's list
		{"a", "low", 512, `"low"`, "512"}, // a cap of the caller's own
		{"b", "", 0, "", "-1"},
		{"b", "xhigh", 0, `"xhigh"`, "-1"},
		{"b", "medium", 0, `"medium"`, "-1"},
		{"c", "", 0, "", "-1"},             // a model that lists no levels
		{"c", "think", 0, `"think"`, "-1"}, // a name Kyro does not know
	}
	tools := oddTools[4:]
	for _, tc := range cases {
		r := Request{Model: tc.model, Messages: []Message{{Role: "user", Content: "hi"}}, Tools: tools, Effort: tc.effort, MaxTokens: tc.cap}
		if _, err := console.Complete(ctx, r); err != nil {
			t.Fatal(err)
		}
		b := cs.last(t)
		checkToolBody(t, b, len(tools))
		if string(b["reasoning_effort"]) != tc.want || string(b["max_completion_tokens"]) != tc.wantCap || b["max_tokens"] != nil {
			t.Errorf("console %s at %q, cap %d: reasoning_effort %s, max_completion_tokens %s, max_tokens %s",
				tc.model, tc.effort, tc.cap, b["reasoning_effort"], b["max_completion_tokens"], b["max_tokens"])
		}
		if _, err := other.Complete(ctx, r); err != nil {
			t.Fatal(err)
		}
		b = cs.last(t)
		wantEffort := ""
		if tc.effort != "" {
			wantEffort = `"` + tc.effort + `"`
		}
		wantCap := ""
		if tc.cap > 0 {
			wantCap = fmt.Sprint(tc.cap)
		}
		if string(b["reasoning_effort"]) != wantEffort || string(b["max_tokens"]) != wantCap || b["max_completion_tokens"] != nil {
			t.Errorf("another server, %s at %q, cap %d: reasoning_effort %s, max_tokens %s, max_completion_tokens %s",
				tc.model, tc.effort, tc.cap, b["reasoning_effort"], b["max_tokens"], b["max_completion_tokens"])
		}
	}
}

// streamCalls streams chunks and returns the reply.
func streamCalls(t *testing.T, chunks ...string) *Result {
	t.Helper()
	cs := &chatServer{chunks: chunks}
	srv := cs.serve(t)
	res, err := New(srv.URL+"/v1", "").Stream(context.Background(), Request{Model: "m", Tools: oddTools[4:]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func toolDelta(index int, id, name, args string) string {
	call := map[string]any{"index": index, "function": map[string]any{"arguments": args}}
	if id != "" {
		call["id"], call["type"] = id, "function"
		call["function"].(map[string]any)["name"] = name
	}
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{call}}}}})
	return string(b)
}

// Three calls whose deltas come mixed by index, the id and name only on
// each call's first delta and the arguments in pieces, are three calls in
// index order, each with its own id, name and whole arguments; the words
// of the reply stay as they came, a tag in them included.
func TestInterleavedToolCallDeltas(t *testing.T) {
	two := `{"choices":[{"delta":{"tool_calls":[` +
		`{"index":2,"function":{"arguments":"c.txt\"}"}},` +
		`{"index":0,"function":{"arguments":"\"a.txt\"}"}}]}}]}`
	res := streamCalls(t,
		`{"choices":[{"delta":{"content":"Reading <tool_call> three."}}]}`,
		toolDelta(0, "call_a", "read_file", `{"file_path":`),
		toolDelta(2, "call_c", "read_file", `{"file_path":"`),
		toolDelta(1, "call_b", "read_file", ""),
		toolDelta(1, "", "", `{"file_path"`),
		two,
		toolDelta(1, "", "", `:"b.txt"}`),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
	)
	want := []ToolCall{
		{ID: "call_a", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"file_path":"a.txt"}`}},
		{ID: "call_b", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"file_path":"b.txt"}`}},
		{ID: "call_c", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"file_path":"c.txt"}`}},
	}
	if !reflect.DeepEqual(res.ToolCalls, want) {
		t.Fatalf("calls:\n got %+v\nwant %+v", res.ToolCalls, want)
	}
	if res.Content != "Reading <tool_call> three." || res.CallsFromText() {
		t.Fatalf("content %q, from text %v", res.Content, res.CallsFromText())
	}
	// Calls that start at index 1 are every call there is, in order.
	res = streamCalls(t,
		toolDelta(2, "call_y", "read_file", `{"file_path":"y"}`),
		toolDelta(1, "call_x", "read_file", `{"file_path":"x"}`),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
	)
	if len(res.ToolCalls) != 2 || res.ToolCalls[0].ID != "call_x" || res.ToolCalls[1].ID != "call_y" {
		t.Fatalf("calls from index 1: %+v", res.ToolCalls)
	}
}
