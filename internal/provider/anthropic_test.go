package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Anthropic tests replay the Messages API's answers as its documentation
// shows them: SSE streams with event lines, JSON error bodies and the model
// list. No real server is called.

// antModelsJSON is the model list: two models in two pages, and a retired
// one that is left out.
var antModelsPage1 = `{"data":[
 {"type":"model","id":"claude-opus-5-5","display_name":"Claude Opus 5.5","created_at":"2026-10-01T00:00:00Z","lifecycle":"active","line":"opus",
  "max_input_tokens":1000000,"max_tokens":128000,
  "capabilities":{"image_input":{"supported":true},"structured_outputs":{"supported":true},
   "thinking":{"supported":true,"types":{"enabled":{"supported":false},"adaptive":{"supported":true},"disabled":{"supported":false},"between_tools":{"supported":false}}},
   "effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}},
 {"type":"model","id":"claude-opus-3","display_name":"Claude Opus 3","created_at":"2024-02-29T00:00:00Z","lifecycle":"retired","line":"opus",
  "max_input_tokens":200000,"max_tokens":4096,"capabilities":{}}
],"has_more":true,"first_id":"claude-opus-5-5","last_id":"claude-opus-3"}`

var antModelsPage2 = `{"data":[
 {"type":"model","id":"claude-haiku-4-5","display_name":"Claude Haiku 4.5","created_at":"2025-10-01T00:00:00Z","lifecycle":"active","line":"haiku",
  "max_input_tokens":200000,"max_tokens":64000,
  "capabilities":{"image_input":{"supported":true},
   "thinking":{"supported":true,"types":{"enabled":{"supported":true},"adaptive":{"supported":false},"disabled":{"supported":true},"between_tools":{"supported":false}}},
   "effort":{"supported":false,"low":{"supported":false},"medium":{"supported":false},"high":{"supported":false},"xhigh":{"supported":false},"max":{"supported":false}}}},
 {"type":"model","id":"claude-opus-5","display_name":"Claude Opus 5","created_at":"2026-06-01T00:00:00Z","lifecycle":"active","line":"opus",
  "max_input_tokens":1000000,"max_tokens":128000,
  "capabilities":{"image_input":{"supported":true},
   "thinking":{"supported":true,"types":{"enabled":{"supported":false},"adaptive":{"supported":true},"disabled":{"supported":true},"between_tools":{"supported":false}}},
   "effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}}
],"has_more":false,"first_id":"claude-haiku-4-5","last_id":"claude-opus-5"}`

// antSeen is one request the fake server got.
type antSeen struct {
	Method, Path string
	Header       http.Header
	Body         map[string]any
	Raw          string
}

// antFake is a fake Anthropic server: /v1/models (two pages), /v1/models/{id}
// and /v1/messages, which answers with the next of replies (the last one
// again when they run out).
type antFake struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	seen    []antSeen
	replies []func(w http.ResponseWriter)
	n       int
}

func newAntFake(t *testing.T, replies ...func(w http.ResponseWriter)) *antFake {
	f := &antFake{t: t, replies: replies}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Millisecond) // the Windows clock moves in steps: an answer sooner takes no time at all
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.seen = append(f.seen, antSeen{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body, Raw: string(raw)})
		f.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("after_id") == "claude-opus-3" {
				io.WriteString(w, antModelsPage2)
			} else {
				io.WriteString(w, antModelsPage1)
			}
		case strings.HasPrefix(r.URL.Path, "/v1/models/"):
			w.Header().Set("Content-Type", "application/json")
			var list struct {
				Data []json.RawMessage `json:"data"`
			}
			json.Unmarshal([]byte(antModelsPage1), &list)
			for _, m := range list.Data {
				if strings.Contains(string(m), `"id":"`+strings.TrimPrefix(r.URL.Path, "/v1/models/")+`"`) {
					w.Write(m)
					return
				}
			}
			antErrorReply(404, "not_found_error", "model: "+strings.TrimPrefix(r.URL.Path, "/v1/models/"), nil)(w)
		case r.URL.Path == "/v1/messages":
			f.mu.Lock()
			i := min(f.n, len(f.replies)-1)
			f.n++
			f.mu.Unlock()
			f.replies[i](w)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// messages are the bodies of the /v1/messages requests.
func (f *antFake) messages() []antSeen {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []antSeen
	for _, s := range f.seen {
		if s.Path == "/v1/messages" {
			out = append(out, s)
		}
	}
	return out
}

// client is a client of the fake server, with what it knows of the models
// read from the list.
func (f *antFake) client() *Client {
	c := NewKind(KindAnthropic, f.srv.URL+"/v1", "sk-ant-test-key")
	if _, err := c.Models(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	return c
}

// antSSE answers with a stream of events, each with its event line, as the
// API sends them.
func antSSE(events ...string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("request-id", "req_test")
		for _, e := range events {
			var head struct {
				Type string `json:"type"`
			}
			json.Unmarshal([]byte(e), &head)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", head.Type, e)
			w.(http.Flusher).Flush()
		}
	}
}

func antStart(input, created, cached int) string {
	return fmt.Sprintf(`{"type":"message_start","message":{"id":"msg_01","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":1}}}`, input, created, cached)
}

func antEnd(stop string, output int) []string {
	return []string{
		fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":"%s","stop_sequence":null},"usage":{"output_tokens":%d}}`, stop, output),
		`{"type":"message_stop"}`,
	}
}

func antText(i int, parts ...string) []string {
	out := []string{fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, i)}
	for _, p := range parts {
		b, _ := json.Marshal(p)
		out = append(out, fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, i, b))
	}
	return append(out, fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
}

func antThinking(i int, text, sig string) []string {
	b, _ := json.Marshal(text)
	return []string{
		fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":"","signature":""}}`, i),
		fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"thinking_delta","thinking":%s}}`, i, b),
		fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"signature_delta","signature":"%s"}}`, i, sig),
		fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i),
	}
}

func antToolStart(i int, id, name string) string {
	return fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"%s","name":"%s","input":{}}}`, i, id, name)
}

func antArgs(i int, partial string) string {
	b, _ := json.Marshal(partial)
	return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, i, b)
}

func antStop(i int) string { return fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i) }

func antPing() string { return `{"type":"ping"}` }

func cat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// antErrorReply answers with an error status and the API's error body.
func antErrorReply(status int, typ, msg string, header map[string]string) func(w http.ResponseWriter) {
	return antCodeReply(status, typ, "", msg, header)
}

// antCodeReply is an error answer whose error.details.error_code names its
// cause ("" for none).
func antCodeReply(status int, typ, code, msg string, header map[string]string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("request-id", "req_011CSHoEeqs5C35K2UUqR7Fy")
		w.WriteHeader(status)
		e := map[string]any{"type": typ, "message": msg}
		if code != "" {
			e["details"] = map[string]string{"error_code": code}
		}
		b, _ := json.Marshal(map[string]any{"type": "error", "error": e, "request_id": "req_011CSHoEeqs5C35K2UUqR7Fy"})
		w.Write(b)
	}
}

func fastRetries(t *testing.T) {
	old := StreamRetryWaits
	StreamRetryWaits = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond}
	t.Cleanup(func() { StreamRetryWaits = old })
}

// get walks a decoded JSON body: get(body, "system", 0, "text").
func get(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k < 0 || k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

// The connection test lists the models through the SDK: both pages, the
// retired model left out, the context from max_input_tokens, the longest
// reply from max_tokens, and the reasoning levels each model takes.
func TestAnthropicModels(t *testing.T) {
	f := newAntFake(t, antSSE())
	ms, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "sk-ant-test-key").Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "claude-opus-5-5,claude-haiku-4-5,claude-opus-5" {
		t.Fatalf("models: %v", ids)
	}
	opus := ms[0]
	if opus.Context != 1000000 || opus.MaxOutput != 128000 || !opus.Vision || !opus.ToolsNative || !opus.AdaptiveThinking {
		t.Errorf("opus 5.5: %+v", opus)
	}
	if strings.Join(opus.EffortLevels, ",") != "low,medium,high,xhigh,max" || opus.DefaultEffort != "medium" || opus.ThinkingOff != "" {
		t.Errorf("opus 5.5 levels: %v default %q off %q", opus.EffortLevels, opus.DefaultEffort, opus.ThinkingOff)
	}
	haiku := ms[1]
	if haiku.Context != 200000 || haiku.MaxOutput != 64000 || haiku.AdaptiveThinking || len(haiku.EffortLevels) != 0 {
		t.Errorf("haiku 4.5: %+v", haiku)
	}
	opus5 := ms[2]
	if strings.Join(opus5.EffortLevels, ",") != "none,low,medium,high,xhigh,max" || opus5.DefaultEffort != "high" || opus5.ThinkingOff != "disabled" {
		t.Errorf("opus 5: %v default %q off %q", opus5.EffortLevels, opus5.DefaultEffort, opus5.ThinkingOff)
	}
	for _, s := range f.seen {
		if s.Header.Get("anthropic-version") == "" || s.Header.Get("x-api-key") != "sk-ant-test-key" || s.Header.Get("Authorization") != "Bearer sk-ant-test-key" {
			t.Errorf("%s %s headers: %v", s.Method, s.Path, s.Header)
		}
	}
	if d, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "k").Ping(context.Background()); err != nil || d <= 0 {
		t.Errorf("ping: %v %v", d, err)
	}
	if w, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "k").Usage(context.Background()); w != nil || err != nil {
		t.Errorf("usage: %v %v", w, err)
	}
}

// Nothing in the environment changes where the client goes or which key it
// sends: only the address and key the server was saved with.
func TestAnthropicReadsNoEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-from-env")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token-from-env")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Leak: yes")
	f := newAntFake(t, antSSE())
	if _, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "sk-ant-saved").Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := f.seen[0].Header
	if h.Get("x-api-key") != "sk-ant-saved" || h.Get("Authorization") != "Bearer sk-ant-saved" || h.Get("X-Leak") != "" {
		t.Errorf("headers: %v", h)
	}
}

// A streamed text reply: the request carries the headers, the cache points,
// adaptive thinking shown as a summary, the effort, and none of the local
// engine's settings; the usage counts what the cache served and what was
// written to it.
func TestAnthropicTextAndRequest(t *testing.T) {
	f := newAntFake(t, antSSE(cat([]string{antStart(10, 900, 4000), antPing()}, antText(0, "Hel", "lo."), antEnd("end_turn", 7))...))
	c := f.client()
	temp, topK := 0.7, 20
	var got strings.Builder
	var alive []string
	res, err := c.Stream(context.Background(), Request{
		Model: "claude-opus-5-5", Effort: "xhigh", MaxTokens: 128000, Temperature: &temp, TopK: &topK,
		Messages: []Message{{Role: "system", Content: "You are Kyro."}, {Role: "user", Content: "hi"}},
		Tools:    []ToolDef{{Type: "function", Function: FuncDef{Name: "read_file", Description: "Read a file", Parameters: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []any{"path"}}}}},
		OnAlive:  func(k string) { alive = append(alive, k) },
	}, func(d Delta) { got.WriteString(d.Content) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "Hello." || got.String() != "Hello." || res.FinishReason != "stop" {
		t.Errorf("reply %q shown %q finish %q", res.Content, got.String(), res.FinishReason)
	}
	if res.Usage != (Usage{PromptTokens: 4910, CompletionTokens: 7, CachedTokens: 4000}) {
		t.Errorf("usage %+v", res.Usage)
	}
	if strings.Join(alive, ",") != "headers,ping" {
		t.Errorf("alive: %v", alive)
	}
	req := f.messages()[0]
	h := req.Header
	if h.Get("x-api-key") != "sk-ant-test-key" || h.Get("Authorization") != "Bearer sk-ant-test-key" || h.Get("anthropic-version") == "" {
		t.Errorf("headers: %v", h)
	}
	b := req.Body
	if b["model"] != "claude-opus-5-5" || b["max_tokens"] != float64(128000) || b["stream"] != true {
		t.Errorf("model, max_tokens, stream: %v %v %v", b["model"], b["max_tokens"], b["stream"])
	}
	for _, k := range []string{"temperature", "top_p", "top_k", "min_p", "reasoning_effort", "stream_options", "tool_choice"} {
		if _, ok := b[k]; ok {
			t.Errorf("%s was sent", k)
		}
	}
	if get(b, "cache_control", "type") != "ephemeral" || get(b, "system", 0, "cache_control", "type") != "ephemeral" || get(b, "system", 0, "text") != "You are Kyro." {
		t.Errorf("cache points: %v / %v", b["cache_control"], b["system"])
	}
	if get(b, "thinking", "type") != "adaptive" || get(b, "thinking", "display") != "summarized" || get(b, "output_config", "effort") != "xhigh" {
		t.Errorf("thinking %v output_config %v", b["thinking"], b["output_config"])
	}
	if get(b, "tools", 0, "name") != "read_file" || get(b, "tools", 0, "eager_input_streaming") != true || get(b, "tools", 0, "input_schema", "required", 0) != "path" {
		t.Errorf("tools: %v", b["tools"])
	}
	if get(b, "messages", 0, "role") != "user" || get(b, "messages", 0, "content", 0, "text") != "hi" || len(get(b, "messages").([]any)) != 1 {
		t.Errorf("messages: %v", b["messages"])
	}
}

// A model without adaptive thinking or effort gets neither; a level of none
// turns thinking off where the model can; max_tokens is the model's own when
// the call sets none.
func TestAnthropicThinkingPerModel(t *testing.T) {
	f := newAntFake(t, antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...))
	c := f.client()
	for _, r := range []Request{
		{Model: "claude-haiku-4-5", Effort: "high"},
		{Model: "claude-opus-5", Effort: "none"},
		{Model: "claude-opus-5-5", Effort: "none"},
	} {
		r.Messages = []Message{{Role: "user", Content: "hi"}}
		if _, err := c.Stream(context.Background(), r, nil); err != nil {
			t.Fatal(err)
		}
	}
	reqs := f.messages()
	if b := reqs[0].Body; b["thinking"] != nil || b["output_config"] != nil || b["max_tokens"] != float64(64000) {
		t.Errorf("haiku 4.5: thinking %v output_config %v max_tokens %v", b["thinking"], b["output_config"], b["max_tokens"])
	}
	if b := reqs[1].Body; get(b, "thinking", "type") != "disabled" || b["output_config"] != nil || b["max_tokens"] != float64(128000) {
		t.Errorf("opus 5 off: %v %v %v", b["thinking"], b["output_config"], b["max_tokens"])
	}
	if b := reqs[2].Body; get(b, "thinking", "type") != "adaptive" || b["output_config"] != nil {
		t.Errorf("opus 5.5 cannot turn thinking off: %v %v", b["thinking"], b["output_config"])
	}
}

// Thinking is shown live from its deltas and kept, signed, on the reply
// with its place among the text and the calls.
func TestAnthropicThinkingAndToolUse(t *testing.T) {
	f := newAntFake(t, antSSE(cat(
		[]string{antStart(20, 0, 0)},
		antThinking(0, "Look at the file first.", "sig-A=="),
		antText(1, "Reading it."),
		[]string{antToolStart(2, "toolu_01A", "read_file"), antArgs(2, `{"path":`), antArgs(2, `"a.go"}`), antStop(2)},
		antEnd("tool_use", 40),
	)...))
	c := f.client()
	var reasoning, args strings.Builder
	var tools []string
	res, err := c.Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "read a.go"}}}, func(d Delta) {
		reasoning.WriteString(d.Reasoning)
		args.WriteString(d.Args)
		if d.ToolName != "" {
			tools = append(tools, d.ToolName)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if reasoning.String() != "Look at the file first." || res.Reasoning != "Look at the file first." {
		t.Errorf("reasoning shown %q kept %q", reasoning.String(), res.Reasoning)
	}
	if args.String() != `{"path":"a.go"}` || strings.Join(tools, ",") != "read_file" {
		t.Errorf("args %q tools %v", args.String(), tools)
	}
	if res.FinishReason != "tool_calls" || len(res.ToolCalls) != 1 || res.ToolCalls[0].ID != "toolu_01A" || res.ToolCalls[0].Function.Arguments != `{"path":"a.go"}` {
		t.Errorf("calls %+v finish %q", res.ToolCalls, res.FinishReason)
	}
	want := []Block{{Type: BlockThinking, Text: "Look at the file first.", Signature: "sig-A=="}, {Type: BlockText, Text: "Reading it."}, {Type: BlockToolUse, ID: "toolu_01A"}}
	if fmt.Sprint(res.Blocks) != fmt.Sprint(want) {
		t.Errorf("blocks %+v", res.Blocks)
	}
	if res.TTFT <= 0 || res.Chunks == 0 {
		t.Errorf("ttft %v chunks %d", res.TTFT, res.Chunks)
	}
}

// Several calls in one reply, their argument deltas interleaved, come back
// in their order with their own arguments; a redacted thinking block is kept.
func TestAnthropicParallelToolCalls(t *testing.T) {
	f := newAntFake(t, antSSE(cat(
		[]string{antStart(20, 0, 0)},
		[]string{`{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"EmwKAhgBEgy3va3pzix"}}`, antStop(0)},
		[]string{
			antToolStart(1, "toolu_01", "read_file"), antToolStart(2, "toolu_02", "read_file"),
			antArgs(1, `{"path":"a`), antArgs(2, `{"path":"b`), antArgs(2, `.go"}`), antArgs(1, `.go"}`),
			antStop(1), antStop(2),
		},
		antEnd("tool_use", 30),
	)...))
	res, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "read both"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ToolCalls) != 2 || res.ToolCalls[0].Function.Arguments != `{"path":"a.go"}` || res.ToolCalls[1].Function.Arguments != `{"path":"b.go"}` || res.ToolCalls[1].ID != "toolu_02" {
		t.Errorf("calls %+v", res.ToolCalls)
	}
	if len(res.Blocks) != 3 || res.Blocks[0].Type != BlockRedacted || res.Blocks[0].Data != "EmwKAhgBEgy3va3pzix" {
		t.Errorf("blocks %+v", res.Blocks)
	}
}

// The conversation goes out as the Messages API wants it: each reply's
// thinking blocks unchanged and in place, the tool results of a reply in one
// user turn with what follows them, pictures as image blocks, ids other
// servers made fixed up, a call without a result answered, and the same
// messages always giving the same request.
func TestAnthropicSendsConversationBack(t *testing.T) {
	f := newAntFake(t, antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...))
	c := f.client()
	png := "data:image/png;base64,iVBORw0KGgo="
	msgs := []Message{
		{Role: "system", Content: "You are Kyro."},
		{Role: "user", Content: []Part{{Type: "text", Text: "what is in this?"}, {Type: "image_url", ImageURL: &ImageURL{URL: png}}}},
		{Role: "assistant", Content: "Reading both.", ReasoningContent: "Look at the file first.", ToolCalls: []ToolCall{
			{ID: "toolu_01", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"path":"a.go"}`}},
			{ID: "toolu_02", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"path":"b.go"}`}},
		}, Blocks: []Block{
			{Type: BlockThinking, Text: "Look at the file first.", Signature: "sig-A=="},
			{Type: BlockText, Text: "Reading both."},
			{Type: BlockToolUse, ID: "toolu_01"},
			{Type: BlockThinking, Text: "", Signature: "sig-B=="},
			{Type: BlockToolUse, ID: "toolu_02"},
		}},
		{Role: "tool", ToolCallID: "toolu_01", Name: "read_file", Content: "package a"},
		{Role: "tool", ToolCallID: "toolu_02", Name: "read_file", Content: "package b"},
		{Role: "user", Content: []Part{{Type: "text", Text: "[Kyro] Images from the tool calls above:"}, {Type: "image_url", ImageURL: &ImageURL{URL: png}}}},
		{Role: "assistant", Content: "Qwen's call.", ReasoningContent: "unsigned qwen reasoning", ToolCalls: []ToolCall{
			{ID: "functions.run:0", Type: "function", Function: FuncCall{Name: "bash", Arguments: `{"cmd":`}},
		}},
		{Role: "user", Content: "go on"},
	}
	r := Request{Model: "claude-opus-5-5", Messages: msgs}
	for i := 0; i < 2; i++ {
		if _, err := c.Stream(context.Background(), r, nil); err != nil {
			t.Fatal(err)
		}
	}
	reqs := f.messages()
	if get(reqs[0].Body, "messages") == nil || fmt.Sprint(get(reqs[0].Body, "messages")) != fmt.Sprint(get(reqs[1].Body, "messages")) {
		t.Fatal("the same conversation gave two different requests")
	}
	m := get(reqs[0].Body, "messages").([]any)
	if len(m) != 5 {
		t.Fatalf("%d turns: %v", len(m), m)
	}
	if get(m, 0, "content", 1, "type") != "image" || get(m, 0, "content", 1, "source", "media_type") != "image/png" || get(m, 0, "content", 1, "source", "data") != "iVBORw0KGgo=" {
		t.Errorf("picture: %v", get(m, 0))
	}
	var types []string
	for _, b := range get(m, 1, "content").([]any) {
		types = append(types, get(b, "type").(string))
	}
	if strings.Join(types, ",") != "thinking,text,tool_use,thinking,tool_use" {
		t.Errorf("reply blocks: %v", types)
	}
	if get(m, 1, "content", 0, "signature") != "sig-A==" || get(m, 1, "content", 0, "thinking") != "Look at the file first." ||
		get(m, 1, "content", 3, "signature") != "sig-B==" || get(m, 1, "content", 3, "thinking") != "" {
		t.Errorf("thinking blocks changed: %v", get(m, 1, "content"))
	}
	if get(m, 1, "content", 2, "input", "path") != "a.go" || get(m, 1, "content", 2, "id") != "toolu_01" {
		t.Errorf("call: %v", get(m, 1, "content", 2))
	}
	types = nil
	for _, b := range get(m, 2, "content").([]any) {
		types = append(types, get(b, "type").(string))
	}
	if strings.Join(types, ",") != "tool_result,tool_result,text,image" || get(m, 2, "content", 1, "tool_use_id") != "toolu_02" || get(m, 2, "content", 1, "content", 0, "text") != "package b" {
		t.Errorf("results turn: %v", get(m, 2))
	}
	if strings.Contains(reqs[0].Raw, "unsigned qwen reasoning") || strings.Contains(reqs[0].Raw, "reasoning_content") {
		t.Error("unsigned reasoning was sent")
	}
	if len(get(m, 3, "content").([]any)) != 2 || get(m, 3, "content", 1, "id") != "functions_run_0" || fmt.Sprint(get(m, 3, "content", 1, "input")) != "map[]" {
		t.Errorf("another server's call: %v", get(m, 3))
	}
	if get(m, 4, "content", 0, "type") != "tool_result" || get(m, 4, "content", 0, "tool_use_id") != "functions_run_0" || get(m, 4, "content", 1, "text") != "go on" {
		t.Errorf("a call without a result is answered: %v", get(m, 4))
	}
}

// Kyro cuts the next-message suggestion off the end of a reply: the text
// block goes back as Kyro kept it, the thinking unchanged.
func TestAnthropicKeptTextAfterThinking(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "Done.", Blocks: []Block{
			{Type: BlockThinking, Text: "t", Signature: "s"},
			{Type: BlockText, Text: "Done.\n<next>run the tests</next>"},
		}},
		{Role: "user", Content: "thanks"},
	}
	_, out := antMessages(msgs, false)
	b, _ := json.Marshal(out)
	var m []any
	json.Unmarshal(b, &m)
	if get(m, 1, "content", 0, "signature") != "s" || get(m, 1, "content", 1, "text") != "Done." || len(get(m, 1, "content").([]any)) != 2 {
		t.Errorf("reply: %v", get(m, 1))
	}
	_, out = antMessages(msgs, true)
	b, _ = json.Marshal(out)
	if strings.Contains(string(b), `"thinking"`) {
		t.Errorf("thinking left in: %s", b)
	}

	// Text before a later thinking block stays before it, as it came, though
	// Kyro trimmed the reply's text and joined its blocks with a blank line.
	msgs[1] = Message{Role: "assistant", Content: "Looking.\n\nFound it.", Blocks: []Block{
		{Type: BlockThinking, Text: "a", Signature: "s1"},
		{Type: BlockText, Text: "\nLooking."},
		{Type: BlockThinking, Text: "b", Signature: "s2"},
		{Type: BlockText, Text: "Found it.\n<next>commit</next>"},
	}}
	_, out = antMessages(msgs, false)
	b, _ = json.Marshal(out)
	m = nil
	json.Unmarshal(b, &m)
	var got []string
	for _, x := range get(m, 1, "content").([]any) {
		got = append(got, fmt.Sprint(get(x, "type"), ":", get(x, "text"), get(x, "signature")))
	}
	if strings.Join(got, "|") != "thinking:<nil>s1|text:\nLooking.<nil>|thinking:<nil>s2|text:Found it.<nil>" {
		t.Errorf("reply: %v", got)
	}
}

// A text block in front of a later thinking block goes back as it came even
// when Kyro's text of the reply lost part of it: never with the text of the
// blocks after it, so the blocks keep their number and order. Only the last
// text block, with no thinking after it, goes back as Kyro kept it.
func TestAnthropicTextInFrontOfThinkingUnchanged(t *testing.T) {
	blocks := func(m Message) string {
		_, out := antMessages([]Message{{Role: "user", Content: "hi"}, m, {Role: "user", Content: "more"}}, false)
		b, _ := json.Marshal(out)
		var l []any
		json.Unmarshal(b, &l)
		var got []string
		for _, x := range get(l, 1, "content").([]any) {
			got = append(got, fmt.Sprint(get(x, "type"), ":", get(x, "text"), get(x, "signature")))
		}
		return strings.Join(got, "|")
	}
	m := Message{Role: "assistant", Content: "It is 4. \n\nInteger arithmetic only.", Blocks: []Block{
		{Type: BlockThinking, Text: "Answer it.", Signature: "sig-1"},
		{Type: BlockText, Text: "It is 4. <next>ask another sum</next>"},
		{Type: BlockThinking, Text: "Add a caveat.", Signature: "sig-2"},
		{Type: BlockText, Text: "Integer arithmetic only."},
	}}
	want := "thinking:<nil>sig-1|text:It is 4. <next>ask another sum</next><nil>|thinking:<nil>sig-2|text:Integer arithmetic only.<nil>"
	if got := blocks(m); got != want {
		t.Errorf("reply:\n got %s\nwant %s", got, want)
	}

	// The last text block is followed by thinking: it goes back as it came.
	m = Message{Role: "assistant", Content: "Checking.", Blocks: []Block{
		{Type: BlockThinking, Text: "a", Signature: "s1"},
		{Type: BlockText, Text: "Checking. <next>x</next>"},
		{Type: BlockRedacted, Data: "sealed"},
		{Type: BlockToolUse, ID: "toolu_1"},
	}, ToolCalls: []ToolCall{{ID: "toolu_1", Type: "function", Function: FuncCall{Name: "bash", Arguments: `{"command":"ls"}`}}}}
	want = "thinking:<nil>s1|text:Checking. <next>x</next><nil>|redacted_thinking:<nil> <nil>|tool_use:<nil> <nil>"
	if got := blocks(m); got != want {
		t.Errorf("reply with a call:\n got %s\nwant %s", got, want)
	}

	// A suggestion cut from the end of the last text block: that block
	// alone goes back as Kyro kept it, and a block made only of it is left
	// out.
	m = Message{Role: "assistant", Content: "Done.", Blocks: []Block{
		{Type: BlockThinking, Text: "a", Signature: "s1"},
		{Type: BlockText, Text: "Done."},
		{Type: BlockThinking, Text: "b", Signature: "s2"},
		{Type: BlockText, Text: "<next>run the tests</next>"},
	}}
	want = "thinking:<nil>s1|text:Done.<nil>|thinking:<nil>s2"
	if got := blocks(m); got != want {
		t.Errorf("suggestion block:\n got %s\nwant %s", got, want)
	}
}

// Each stop reason: the output limit ends as "length" and the context
// window as "context", a stop of its own as the conversation must be made
// shorter, not the reply (a call cut short keeps its incomplete arguments in
// both, so Kyro drops it); a refusal drops the reply and says why in one
// line, pause_turn is passed on.
func TestAnthropicStopReasons(t *testing.T) {
	f := newAntFake(t,
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Writing."), []string{antToolStart(1, "toolu_01", "write_file"), antArgs(1, `{"path":"a.go","content":"pack`)}, antEnd("max_tokens", 100))...),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Partial"), []string{antToolStart(1, "toolu_02", "bash"), antArgs(1, `{"cmd":"rm`),
			`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"This request was declined by a safety classifier."}},"usage":{"output_tokens":12}}`,
			`{"type":"message_stop"}`})...),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Searching."), antEnd("pause_turn", 3))...),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Long."), []string{antToolStart(1, "toolu_03", "write_file"), antArgs(1, `{"path":"b.go","content":"pack`)}, antEnd("model_context_window_exceeded", 3))...),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Stop."), antEnd("stop_sequence", 3))...),
		antSSE(cat([]string{antStart(5, 0, 0)},
			[]string{`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":null},"usage":{"output_tokens":0}}`, `{"type":"message_stop"}`})...),
	)
	c := f.client()
	r := Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "go"}}}
	res, err := c.Stream(context.Background(), r, nil)
	if err != nil || res.FinishReason != "length" || len(res.ToolCalls) != 1 || json.Valid([]byte(res.ToolCalls[0].Function.Arguments)) {
		t.Errorf("max_tokens: %v %+v", err, res)
	}
	res, err = c.Stream(context.Background(), r, nil)
	if err != nil || res.FinishReason != "refusal" || res.Content != "" || len(res.ToolCalls) != 0 ||
		res.Refusal != "The model declined to answer (cyber): This request was declined by a safety classifier." {
		t.Errorf("refusal: %v %+v", err, res)
	}
	if res, err = c.Stream(context.Background(), r, nil); err != nil || res.FinishReason != "pause_turn" {
		t.Errorf("want pause_turn: %v %+v", err, res)
	}
	res, err = c.Stream(context.Background(), r, nil)
	if err != nil || res.FinishReason != "context" || res.Content != "Long." || len(res.ToolCalls) != 1 || json.Valid([]byte(res.ToolCalls[0].Function.Arguments)) {
		t.Errorf("model_context_window_exceeded: %v %+v", err, res)
	}
	if res, err = c.Stream(context.Background(), r, nil); err != nil || res.FinishReason != "stop" {
		t.Errorf("want stop: %v %+v", err, res)
	}
	if res, err = c.Stream(context.Background(), r, nil); err != nil || res.Refusal != "The model declined to answer." {
		t.Errorf("refusal without details: %v %+v", err, res)
	}
}

// Each error status reads as one plain line, never the raw body or the key;
// 429 says when to try again; the brief ones are tried again by Kyro (the
// SDK's own retries are off), the others are not.
func TestAnthropicErrors(t *testing.T) {
	fastRetries(t)
	cases := []struct {
		status int
		typ    string
		msg    string
		header map[string]string
		want   string
		tries  int
	}{
		{400, "invalid_request_error", "Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.", nil, "HTTP 400: the account's credit balance is too low; add credit under Plans & Billing in the Anthropic Console", 1},
		{400, "invalid_request_error", "messages: roles must alternate between \"user\" and \"assistant\"", nil, `HTTP 400: messages: roles must alternate between "user" and "assistant"`, 1},
		{401, "authentication_error", "invalid x-api-key", nil, "HTTP 401: the API key was refused; check it, or make a new one in the Anthropic Console", 1},
		{403, "permission_error", "Your API key does not have permission to use the specified resource.", nil, "HTTP 403: this key is not allowed to do that: Your API key does not have permission to use the specified resource.", 1},
		{404, "not_found_error", "model: claude-nope", nil, "HTTP 404: no such model, or this key cannot use it (model: claude-nope)", 1},
		{413, "request_too_large", "Request exceeds the maximum allowed number of bytes.", nil, "HTTP 413: the request is too large: Request exceeds the maximum allowed number of bytes.", 1},
		{429, "rate_limit_error", "Number of request tokens has exceeded your per-minute rate limit", map[string]string{"retry-after": "20"}, "HTTP 429: rate limit reached; try again in 20 s", 1},
		{429, "rate_limit_error", "Number of request tokens has exceeded your per-minute rate limit", nil, "HTTP 429: rate limit reached; try again shortly", 5},
		{429, "rate_limit_error", "", map[string]string{"x-should-retry": "false"}, "HTTP 429: rate limit reached; try again shortly", 1},
		{500, "api_error", "Internal server error", nil, "HTTP 500: Anthropic had an internal error; try again", 5},
		{529, "overloaded_error", "Overloaded", nil, "HTTP 529: Anthropic is overloaded; try again shortly", 5},
	}
	for _, tc := range cases {
		waits := StreamRetryWaits
		if tc.header["retry-after"] != "" {
			StreamRetryWaits = nil // the server's wait (20 s) is checked below, not waited out
		}
		f := newAntFake(t, antErrorReply(tc.status, tc.typ, tc.msg, tc.header))
		c := f.client()
		var retries []Retry
		_, err := c.Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
			OnRetry: func(r Retry) { retries = append(retries, r) }}, nil)
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status {
			t.Errorf("%d: %v", tc.status, err)
			continue
		}
		if err.Error() != tc.want {
			t.Errorf("%d: %q", tc.status, err.Error())
		}
		if strings.Contains(err.Error(), "{") || strings.Contains(err.Error(), "sk-ant") {
			t.Errorf("%d: raw body or key in %q", tc.status, err.Error())
		}
		if n := len(f.messages()); n != tc.tries {
			t.Errorf("%d: %d tries, want %d", tc.status, n, tc.tries)
		}
		if tc.tries > 1 && (len(retries) != 4 || retries[0].Status != tc.status || retries[0].Mode != "resend") {
			t.Errorf("%d: retries %+v", tc.status, retries)
		}
		StreamRetryWaits = waits
		if tc.header["retry-after"] != "" {
			if w := RetryWait(err, 1); w != 20*time.Second || !Transient(err) {
				t.Errorf("429 wait %v, transient %v", w, Transient(err))
			}
		}
	}
	// A 429 whose error code says the organisation reached the monthly usage
	// limit of its API tier is no rate limit: it is sent once, never counts
	// as brief (with or without retry-after or x-should-retry), is not taken
	// for a weekly allowance, and says what to do. A ramp limit 429 is tried
	// again.
	spend := "Your organization has reached its monthly usage limit for its API tier."
	for _, h := range []map[string]string{nil, {"retry-after": "30"}, {"x-should-retry": "false"}} {
		f := newAntFake(t, antCodeReply(429, "rate_limit_error", "enforced_spend_limit_reached", spend, h))
		var retries []Retry
		_, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
			OnRetry: func(r Retry) { retries = append(retries, r) }}, nil)
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != 429 {
			t.Fatalf("spend limit %v: %v", h, err)
		}
		want := "HTTP 429: the organisation has reached its monthly API usage limit for its tier; raise it under Limits in the Anthropic Console"
		if n := len(f.messages()); n != 1 || len(retries) != 0 || Transient(err) || ae.Quota() || err.Error() != want || Cause(err) != want {
			t.Errorf("spend limit %v: %d tries, %d retries, transient %v, quota %v, %q / %q", h, n, len(retries), Transient(err), ae.Quota(), err.Error(), Cause(err))
		}
	}
	f := newAntFake(t, antCodeReply(429, "rate_limit_error", "ramp_limit_exceeded", "Usage is growing faster than your ramp limit allows.", nil),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Fine."), antEnd("end_turn", 2))...))
	if _, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}}}, nil); err != nil || len(f.messages()) != 2 {
		t.Errorf("ramp limit: %v after %d tries", err, len(f.messages()))
	}

	// The connection test says the same line.
	f = newAntFake(t, antSSE())
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		antErrorReply(401, "authentication_error", "invalid x-api-key", nil)(w)
	})
	_, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "sk-ant-bad").Models(context.Background())
	if err == nil || err.Error() != "HTTP 401: the API key was refused; check it, or make a new one in the Anthropic Console" {
		t.Errorf("models: %v", err)
	}
}

// A stream that breaks off before message_stop, or brings an overloaded
// error event, is sent again; when part of it was shown, the retry says it
// starts the reply again.
func TestAnthropicStreamBreaksAndRetries(t *testing.T) {
	fastRetries(t)
	f := newAntFake(t,
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Half"))...), // no message_stop: cut
		antSSE(antStart(5, 0, 0), `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "Whole."), antEnd("end_turn", 2))...),
	)
	var retries []Retry
	res, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { retries = append(retries, r) }}, func(Delta) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "Whole." || res.Retries != 2 {
		t.Errorf("reply %q retries %d", res.Content, res.Retries)
	}
	if len(retries) != 2 || retries[0].Mode != "restart" || retries[0].Cause != "stream cut before the end" || retries[1].Status != 529 || retries[1].Mode != "resend" {
		t.Errorf("retries %+v", retries)
	}
}

// When the server no longer accepts the earlier replies' signed thinking,
// the call is sent again once without any of it, and the result says so.
func TestAnthropicThinkingRefusedSentAgain(t *testing.T) {
	f := newAntFake(t,
		antErrorReply(400, "invalid_request_error", "messages.1.content.0: Invalid `signature` in `thinking` block. The block is bound to a different conversation. Remove the block, or set `thinking.block_binding.prefix_mismatch_behavior` to \"drop_block\".", nil),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...),
	)
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello", Blocks: []Block{{Type: BlockThinking, Text: "t", Signature: "s"}, {Type: BlockText, Text: "hello"}}},
		{Role: "user", Content: "again"},
	}
	res, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: msgs}, nil)
	if err != nil || !res.DroppedThinking {
		t.Fatalf("%v %+v", err, res)
	}
	reqs := f.messages()
	if len(reqs) != 2 || !strings.Contains(reqs[0].Raw, `"signature"`) || strings.Contains(reqs[1].Raw, `"signature"`) || !strings.Contains(reqs[1].Raw, "hello") {
		t.Errorf("requests: %d", len(reqs))
	}
}

// Esc ends a reply that is streaming at once, with the context's error.
func TestAnthropicCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range cat([]string{antStart(5, 0, 0)}, antText(0, "One ")[:2]) {
			fmt.Fprintf(w, "event: x\ndata: %s\n\n", e)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := NewKind(KindAnthropic, srv.URL+"/v1", "k").Stream(ctx, Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) {
			if d.Content != "" {
				stop()
			}
		})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
	}
}

// A stream that sends nothing for the idle time is dropped and tried again.
func TestAnthropicIdleStream(t *testing.T) {
	fastRetries(t)
	oldFirst := FirstLineIdle
	FirstLineIdle = 0
	t.Cleanup(func() { FirstLineIdle = oldFirst })
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		n++
		first := n == 1
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if first {
			fmt.Fprintf(w, "event: message_start\ndata: %s\n\n", antStart(5, 0, 0))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...)(w)
	}))
	defer srv.Close()
	c := NewKind(KindAnthropic, srv.URL+"/v1", "k")
	c.IdleTimeout = 100 * time.Millisecond
	var causes []string
	res, err := c.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { causes = append(causes, r.Cause) }}, nil)
	if err != nil || res.Content != "ok" || len(causes) != 1 || !strings.HasPrefix(causes[0], "no data for") {
		t.Errorf("%v %+v %v", err, res, causes)
	}
}

// The Anthropic preset, or any address on api.anthropic.com, is an Anthropic
// server; its calls run side by side from the start.
func TestAnthropicKindAndGate(t *testing.T) {
	for _, tc := range []struct{ preset, base, want string }{
		{"anthropic", "https://api.anthropic.com/v1", KindAnthropic},
		{"custom", "https://api.anthropic.com/v1", KindAnthropic},
		{"", "https://API.anthropic.com", KindAnthropic},
		{"openai", "https://api.openai.com/v1", KindOpenAI},
		{"custom", "http://10.0.0.5:8080/v1", KindOpenAI},
	} {
		if got := KindFor(tc.preset, tc.base); got != tc.want {
			t.Errorf("%s %s: %s", tc.preset, tc.base, got)
		}
	}
	if p, _ := PresetByID("anthropic"); p.Kind != KindAnthropic {
		t.Error("the Anthropic preset is not of kind anthropic")
	}
	c := NewKind(KindAnthropic, "https://gate-test.anthropic.example/v1", "k")
	if !c.SideBySide() || c.Displaced("main") {
		t.Error("an Anthropic server's calls should run side by side")
	}
}

// An OpenAI-compatible server never gets the signed thinking blocks a
// conversation picked up from Anthropic.
func TestOpenAIServerGetsNoBlocks(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	msgs := []Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello", Blocks: []Block{{Type: BlockThinking, Text: "t", Signature: "s"}}}, {Role: "user", Content: "again"}}
	c := New(srv.URL+"/v1", "")
	c.SendReasoning = true
	if _, err := c.Stream(context.Background(), Request{Model: "m", Messages: msgs}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "blocks") || strings.Contains(body, "signature") {
		t.Errorf("blocks sent: %s", body)
	}
	if msgs[1].Blocks == nil {
		t.Error("the caller's messages were changed")
	}
}

// The notes Kyro adds at the end of a tool's result (what the user wrote
// during the turn, guidance, a job that ended) are not the tool's output:
// they go after the last tool_result of the turn, each note a text block of
// its own, and the tool_result holds only what the tool returned. A user's
// own words and the notes after them are blocks of their own too.
func TestAnthropicNotesAfterToolResults(t *testing.T) {
	note := func(s string) string { return "\n\n" + NoteOpen + "\n" + s + "\n" + NoteClose }
	png := "data:image/png;base64,iVBORw0KGgo="
	msgs := []Message{
		{Role: "user", Content: "do two things" + note("Guidance A.")},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{
			{ID: "toolu_1", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"path":"a"}`}},
			{ID: "toolu_2", Type: "function", Function: FuncCall{Name: "read_file", Arguments: `{"path":"b"}`}},
		}, Blocks: []Block{{Type: BlockThinking, Text: "t", Signature: "sig"}, {Type: BlockToolUse, ID: "toolu_1"}, {Type: BlockToolUse, ID: "toolu_2"}}},
		{Role: "tool", ToolCallID: "toolu_1", Name: "read_file", Content: "out one" + note("The user wrote while you were working:\n«also add a README»\nRead it now.")},
		{Role: "tool", ToolCallID: "toolu_2", Name: "read_file", Content: "out two" + note("A job ended.") + note("Secrets note.")},
		{Role: "user", Content: []Part{{Type: "text", Text: "[Kyro] Images from the tool calls above:"}, {Type: "image_url", ImageURL: &ImageURL{URL: png}}, {Type: "text", Text: note("Look at the picture.")}}},
	}
	_, out := antMessages(msgs, false)
	b, _ := json.Marshal(out)
	_, again := antMessages(msgs, false)
	if b2, _ := json.Marshal(again); string(b2) != string(b) {
		t.Fatal("the same messages gave two different requests")
	}
	var m []any
	json.Unmarshal(b, &m)
	if len(m) != 3 {
		t.Fatalf("%d turns: %s", len(m), b)
	}
	if get(m, 0, "content", 0, "text") != "do two things" || get(m, 0, "content", 1, "text") != NoteOpen+"\nGuidance A.\n"+NoteClose {
		t.Errorf("the user's words and the note are not blocks of their own: %v", get(m, 0))
	}
	var got []string
	for _, x := range get(m, 2, "content").([]any) {
		switch get(x, "type") {
		case "tool_result":
			got = append(got, fmt.Sprint("result:", get(x, "content", 0, "text")))
		case "text":
			got = append(got, fmt.Sprint("text:", get(x, "text")))
		default:
			got = append(got, fmt.Sprint(get(x, "type")))
		}
	}
	want := []string{
		"result:out one",
		"result:out two",
		"text:" + NoteOpen + "\nThe user wrote while you were working:\n«also add a README»\nRead it now.\n" + NoteClose,
		"text:" + NoteOpen + "\nA job ended.\n" + NoteClose,
		"text:" + NoteOpen + "\nSecrets note.\n" + NoteClose,
		"text:[Kyro] Images from the tool calls above:",
		"image",
		"text:" + NoteOpen + "\nLook at the picture.\n" + NoteClose,
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("results turn:\n got %q\nwant %q", got, want)
	}
	for _, x := range get(m, 2, "content").([]any) {
		if get(x, "type") == "tool_result" && strings.Contains(fmt.Sprint(get(x, "content")), "README") {
			t.Errorf("the user's words went inside a tool_result: %v", x)
		}
	}
}

// An error page a proxy put in front of Anthropic is never shown as it is:
// the retry notice and the cause a goal pauses with are one plain line, as
// the error itself is.
func TestAnthropicPageErrorsAreOneLine(t *testing.T) {
	fastRetries(t)
	page := func(status int, header map[string]string, body string) func(w http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			for k, v := range header {
				w.Header().Set(k, v)
			}
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
	}
	plain := func(s string) bool { return s != "" && !strings.ContainsAny(s, "<>\n") }

	// A 429 page that says when to try again is tried again: the notice is
	// the error's own plain line.
	f := newAntFake(t,
		page(429, map[string]string{"Retry-After": "1"}, "<!DOCTYPE html>\n<html>\n<head><title>Access denied | api.anthropic.com used Cloudflare to restrict access</title></head>\n<body>denied</body>\n</html>"),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...))
	var causes []string
	res, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { causes = append(causes, r.Cause) }}, nil)
	if err != nil || res.Content != "ok" || len(causes) != 1 {
		t.Fatalf("%v %+v %q", err, res, causes)
	}
	if !plain(causes[0]) || !strings.HasPrefix(causes[0], "HTTP 429: rate limit reached") {
		t.Errorf("the retry notice for a 429 page: %q", causes[0])
	}

	// A 403 page is not tried again; what a goal pauses with is the line.
	f = newAntFake(t, page(403, nil, "<!DOCTYPE html>\n<html><head><title>Attention Required! | Cloudflare</title></head><body>blocked</body></html>"))
	_, err = f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err == nil {
		t.Fatal("a 403 page went through")
	}
	if c := Cause(err); !plain(c) || c != err.Error() || c != "HTTP 403: this key is not allowed to do that" {
		t.Errorf("Cause %q, error %q", c, err.Error())
	}

	// A JSON error is said with Kyro's plain line, not the server's words
	// alone.
	f = newAntFake(t, antErrorReply(401, "authentication_error", "invalid x-api-key", nil))
	_, err = f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if c := Cause(err); err == nil || c != err.Error() || !strings.Contains(c, "the API key was refused") {
		t.Errorf("Cause %q, error %v", c, err)
	}
}
