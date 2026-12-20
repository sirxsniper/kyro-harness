package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseTextToolCallsXML(t *testing.T) {
	schema := map[string]map[string]string{
		"read_file":         {"file_path": "string", "offset": "integer", "limit": "integer"},
		"run_shell_command": {"command": "string", "is_background": "boolean"},
	}
	in := "Let me look.\n<tool_call>\n<function=read_file>\n<parameter=file_path>\n/tmp/a.go\n</parameter>\n<parameter=limit>\n50\n</parameter>\n</function>\n</tool_call>\n<tool_call>\n<function=run_shell_command>\n<parameter=command>\ngo test ./...\n</parameter>\n<parameter=is_background>\nfalse\n</parameter>\n</function>\n</tool_call>"
	calls, rest := ParseTextToolCalls(in, schema)
	if len(calls) != 2 {
		t.Fatalf("want 2 calls, got %d", len(calls))
	}
	if rest != "Let me look." {
		t.Fatalf("rest = %q", rest)
	}
	var a map[string]any
	json.Unmarshal([]byte(calls[0].Function.Arguments), &a)
	if calls[0].Function.Name != "read_file" || a["file_path"] != "/tmp/a.go" || a["limit"] != float64(50) {
		t.Fatalf("call 0 = %s %v", calls[0].Function.Name, a)
	}
	var b map[string]any
	json.Unmarshal([]byte(calls[1].Function.Arguments), &b)
	if b["command"] != "go test ./..." || b["is_background"] != false {
		t.Fatalf("call 1 = %v", b)
	}
}

// The IDs Kyro makes for calls written as text are new each time: the
// same reply read twice, as in two replies or two runs of Kyro, gives
// different IDs, and each call in one reply has its own.
func TestTextCallIDsAreNewEachTime(t *testing.T) {
	in := "<tool_call>\n<function=read_file>\n<parameter=file_path>\na.go\n</parameter>\n</function>\n</tool_call>\n<tool_call>\n<function=read_file>\n<parameter=file_path>\nb.go\n</parameter>\n</function>\n</tool_call>"
	schema := map[string]map[string]string{"read_file": {"file_path": "string"}}
	one, _ := ParseTextToolCalls(in, schema)
	two, _ := ParseTextToolCalls(in, schema)
	if len(one) != 2 || len(two) != 2 {
		t.Fatalf("%v %v", one, two)
	}
	seen := map[string]bool{}
	for _, c := range append(one, two...) {
		if seen[c.ID] || !strings.HasPrefix(c.ID, "call_text_") {
			t.Fatalf("IDs %s %s, %s %s", one[0].ID, one[1].ID, two[0].ID, two[1].ID)
		}
		seen[c.ID] = true
	}
	think := "plan\n<tool_call>\n<function=read_file>\n<parameter=file_path>\na.go\n</parameter>\n</function>\n</tool_call>"
	a, _ := trailingCalls(think, schema)
	b, _ := trailingCalls(think, schema)
	if len(a) != 1 || len(b) != 1 || a[0].ID == b[0].ID || !strings.HasPrefix(a[0].ID, "call_think_") {
		t.Fatalf("think IDs %v %v", a, b)
	}
}

func TestParseTextToolCallsMultilineValue(t *testing.T) {
	in := "<tool_call>\n<function=write_file>\n<parameter=file_path>\nx.txt\n</parameter>\n<parameter=content>\nline 1\n\nline 3\n</parameter>\n</function>\n</tool_call>"
	calls, _ := ParseTextToolCalls(in, map[string]map[string]string{"write_file": {"file_path": "string", "content": "string"}})
	var a map[string]any
	json.Unmarshal([]byte(calls[0].Function.Arguments), &a)
	if a["content"] != "line 1\n\nline 3" {
		t.Fatalf("content = %q", a["content"])
	}
}

func TestParseTextToolCallsJSON(t *testing.T) {
	in := `<tool_call>{"name": "glob", "arguments": {"pattern": "**/*.go"}}</tool_call>`
	calls, rest := ParseTextToolCalls(in, nil)
	if len(calls) != 1 || calls[0].Function.Name != "glob" || rest != "" {
		t.Fatalf("calls=%v rest=%q", calls, rest)
	}
}

func TestSplitThink(t *testing.T) {
	r, c := SplitThink("<think>plan it</think>\n\nAnswer")
	if r != "plan it" || c != "Answer" {
		t.Fatalf("%q %q", r, c)
	}
	r, c = SplitThink("plan it</think>Answer")
	if r != "plan it" || c != "Answer" {
		t.Fatalf("no-open: %q %q", r, c)
	}
	r, c = SplitThink("Just text")
	if r != "" || c != "Just text" {
		t.Fatalf("plain: %q %q", r, c)
	}
}

// A fake server streams reasoning, content and a native tool call split over chunks.
func TestStreamNativeToolCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != true {
			t.Errorf("not streaming")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(s string) { fmt.Fprintf(w, "data: %s\n\n", s); w.(http.Flusher).Flush() }
		send(`{"choices":[{"delta":{"reasoning_content":"thinking "}}]}`)
		send(`{"choices":[{"delta":{"content":"I'll read it."}}]}`)
		send(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read_file","arguments":"{\"file_"}}]}}]}`)
		send(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"path\":\"a.go\"}"}}]}}]}`)
		send(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
		send(`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":90}}}`)
		send(`[DONE]`)
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	var got strings.Builder
	res, err := c.Stream(context.Background(), Request{Model: "m"}, func(d Delta) { got.WriteString(d.Content) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Reasoning != "thinking " || res.Content != "I'll read it." || got.String() != "I'll read it." {
		t.Fatalf("reasoning=%q content=%q", res.Reasoning, res.Content)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Arguments != `{"file_path":"a.go"}` {
		t.Fatalf("tool calls = %+v", res.ToolCalls)
	}
	if res.Usage.CachedTokens != 90 || res.Usage.PromptTokens != 100 {
		t.Fatalf("usage = %+v", res.Usage)
	}
}

func TestStreamTextToolCallFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal("<tool_call>\n<function=glob>\n<parameter=pattern>\n*.go\n</parameter>\n</function>\n</tool_call>")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	}))
	defer srv.Close()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TextToolCall || len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "glob" || res.Content != "" {
		t.Fatalf("res = %+v", res)
	}
}

func TestParseModelDGPP(t *testing.T) {
	var d map[string]any
	json.Unmarshal([]byte(`{"id":"qwen3.8-flash-next","owned_by":"dgpp","tools":{"available":true},"reasoning":{"in_content":false,"effort_mapping":{"low":{},"xhigh":{}}},"input_modalities":["text","image"],"context":{"request_limit_tokens":262144}}`), &d)
	m := parseModel(d)
	if m.Context != 262144 || !m.Vision || !m.ToolsNative || !m.ReasoningSeparate || len(m.EffortLevels) != 2 {
		t.Fatalf("%+v", m)
	}
}

func TestParseModelGatewayEffort(t *testing.T) {
	var d map[string]any
	json.Unmarshal([]byte(`{"id":"m","context_length":524288,"max_output_tokens":65536,"reasoning":true,"tool_call":true,
		"capabilities":{"vision":true,"tools":true,"effort":{"supported":true,"low":{"supported":true},"high":{"supported":true},"max":{"supported":true}}},
		"reasoning_levels":[{"level":"off","value":"none"},{"level":"medium","value":"medium"}],
		"supported_reasoning_levels":[{"effort":"xhigh","description":"x"}],
		"default_reasoning_effort":"xhigh"}`), &d)
	m := parseModel(d)
	// The levels the row lists itself; capabilities.effort, which Kyro's
	// console fills with every level whatever the model takes, counts only
	// for a row that lists none.
	want := "none,medium,xhigh"
	if got := strings.Join(m.EffortLevels, ","); got != want || m.DefaultEffort != "xhigh" || !m.Vision || !m.ToolsNative || !m.Reasons || m.Context != 524288 || m.MaxOutput != 65536 {
		t.Fatalf("levels %q, %+v", got, m)
	}
	var g map[string]any
	json.Unmarshal([]byte(`{"id":"g","capabilities":{"effort":{"supported":true,"low":{"supported":true},"high":{"supported":true},"max":{"supported":false}}}}`), &g)
	if got := strings.Join(parseModel(g).EffortLevels, ","); got != "low,high" {
		t.Fatalf("capabilities.effort alone: %q", got)
	}
}
