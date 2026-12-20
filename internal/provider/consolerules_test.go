package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// streamFrom streams chunks from a server added with preset and returns
// the reply.
func streamFrom(t *testing.T, preset string, chunks ...string) *Result {
	t.Helper()
	cs := &chatServer{chunks: chunks}
	c := New(cs.serve(t).URL+"/v1", "")
	c.Preset = preset
	res, err := c.Stream(context.Background(), Request{Model: "m", Tools: oddTools[4:]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func textChunk(field, text string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{field: text}}}})
	return string(b)
}

// A call written as text in the words or at the end of the thinking is
// never read as a call from a Kyro console: the reply keeps its words and
// its thinking as they came. Another server still reads it, as a server
// without a tool parser needs.
func TestConsoleNeverReadsCallsFromText(t *testing.T) {
	call := "<tool_call>\n<function=read_file>\n<parameter=file_path>\na.txt\n</parameter>\n</function>\n</tool_call>"
	cases := []struct{ field, text string }{
		{"content", "Reading it.\n" + call},
		{"reasoning_content", "I should read it.\n" + call},
	}
	for _, tc := range cases {
		chunks := []string{textChunk(tc.field, tc.text), `{"choices":[{"delta":{},"finish_reason":"stop"}]}`}
		res := streamFrom(t, KyroPreset, chunks...)
		got := res.Content
		if tc.field != "content" {
			got = res.Reasoning
		}
		if len(res.ToolCalls) != 0 || res.CallsFromText() || got != tc.text {
			t.Errorf("console, call in %s: calls %+v, from text %v, kept %q", tc.field, res.ToolCalls, res.CallsFromText(), got)
		}
		res = streamFrom(t, "", chunks...)
		if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "read_file" || !res.CallsFromText() {
			t.Errorf("another server, call in %s: calls %+v", tc.field, res.ToolCalls)
		}
	}
}

// A request sends no sampling of its own: no temperature, top_p, top_k,
// min_p, penalty or seed unless the request sets one, and then only that.
func TestNoSamplingUnlessSet(t *testing.T) {
	cs := &chatServer{}
	c := New(cs.serve(t).URL+"/v1", "")
	c.Preset = KyroPreset
	sampling := []string{"temperature", "top_p", "top_k", "min_p", "presence_penalty", "frequency_penalty", "repetition_penalty", "seed"}
	r := Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}, Tools: oddTools[4:]}
	if _, err := c.Complete(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	for _, f := range sampling {
		if v, ok := cs.last(t)[f]; ok {
			t.Errorf("%s sent unasked: %s", f, v)
		}
	}
	temp := 0.3
	r.Temperature = &temp
	if _, err := c.Complete(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	b := cs.last(t)
	for _, f := range sampling {
		if _, ok := b[f]; ok != (f == "temperature") {
			t.Errorf("a temperature set: %s sent %v", f, ok)
		}
	}
}

// An object inside a tool's parameters that declares no properties goes
// with "additionalProperties": true, wherever it sits: a parameter, an
// array's items, a branch of anyOf, a definition. One that says whether
// others may come keeps what it says, one that declares properties is
// sent as it is, and so are the parameters themselves. The definitions
// are not changed.
func TestWireToolsOpenEmptyObjects(t *testing.T) {
	params := map[string]any{"type": "object", "properties": map[string]any{
		"empty":    map[string]any{"type": "object", "properties": map[string]any{}, "description": "Any keys."},
		"bare":     map[string]any{"type": "object"},
		"nullable": map[string]any{"type": []any{"object", "null"}},
		"closed":   map[string]any{"type": "object", "additionalProperties": false},
		"typed":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
		"declared": map[string]any{"type": "object", "properties": map[string]any{
			"inner": map[string]any{"type": "object"},
			"name":  map[string]any{"type": "string"},
		}},
		"list":   map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"either": map[string]any{"anyOf": []any{map[string]any{"type": "object"}, map[string]any{"type": "string"}}},
		"word":   map[string]any{"type": "string"},
	}}
	none := map[string]any{"type": "object"} // a tool of no parameters
	defs := []ToolDef{
		{Type: "function", Function: FuncDef{Name: "server__query", Parameters: params}},
		{Type: "function", Function: FuncDef{Name: "server__ping", Parameters: none}},
		oddTools[4],
	}
	before, _ := json.Marshal(defs)
	wire := WireTools(defs)
	if after, _ := json.Marshal(defs); string(after) != string(before) {
		t.Fatalf("the definitions changed:\n%s\n%s", before, after)
	}
	got := func(path ...string) any {
		var v any = wire[0].Function.Parameters
		for _, k := range path {
			switch x := v.(type) {
			case map[string]any:
				v = x[k]
			case []any:
				i, _ := strconv.Atoi(k)
				v = x[i]
			}
		}
		return v
	}
	for _, path := range [][]string{
		{"properties", "empty", "additionalProperties"},
		{"properties", "bare", "additionalProperties"},
		{"properties", "nullable", "additionalProperties"},
		{"properties", "declared", "properties", "inner", "additionalProperties"},
		{"properties", "list", "items", "additionalProperties"},
		{"properties", "either", "anyOf", "0", "additionalProperties"},
	} {
		if got(path...) != true {
			t.Errorf("%s: %v", strings.Join(path, "."), got(path...))
		}
	}
	if got("properties", "closed", "additionalProperties") != false || !reflect.DeepEqual(got("properties", "typed"), params["properties"].(map[string]any)["typed"]) {
		t.Errorf("what a schema says is kept: %v, %v", got("properties", "closed"), got("properties", "typed"))
	}
	for _, path := range [][]string{{"additionalProperties"}, {"properties", "declared", "additionalProperties"}, {"properties", "word", "additionalProperties"}, {"properties", "either", "anyOf", "1", "additionalProperties"}} {
		if v := got(path...); v != nil {
			t.Errorf("%s: %v, want nothing added", strings.Join(path, "."), v)
		}
	}
	if p := wire[1].Function.Parameters; p["additionalProperties"] != nil || !reflect.DeepEqual(p["properties"], map[string]any{}) {
		t.Errorf("the parameters of a tool with none: %v", p)
	}
	if !reflect.DeepEqual(wire[2], oddTools[4]) {
		t.Errorf("a schema that declares its properties changed: %+v", wire[2])
	}
}
