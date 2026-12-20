package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// oaServer is a fake OpenAI-format server. Each chat request gets the next
// scripted reply, its stream chunks (the JSON of each data line), and a
// plain "Done." when the script is over; /v1/models lists rows. Every chat
// request's body is kept.
type oaServer struct {
	mu      sync.Mutex
	rows    []map[string]any
	replies [][]string
	bodies  []map[string]json.RawMessage
}

func (s *oaServer) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			s.mu.Lock()
			rows := s.rows
			s.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Errorf("the body is not JSON: %v", err)
		}
		s.mu.Lock()
		s.bodies = append(s.bodies, b)
		chunks := []string{`{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}
		if len(s.replies) > 0 {
			chunks, s.replies = s.replies[0], s.replies[1:]
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (s *oaServer) sent() []map[string]json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]json.RawMessage(nil), s.bodies...)
}

// wireMsg is a message as a request carried it.
type wireMsg struct {
	Role       string              `json:"role"`
	Content    any                 `json:"content"`
	ToolCalls  []provider.ToolCall `json:"tool_calls"`
	ToolCallID string              `json:"tool_call_id"`
}

func messagesOf(t *testing.T, b map[string]json.RawMessage) []wireMsg {
	t.Helper()
	var msgs []wireMsg
	if err := json.Unmarshal(b["messages"], &msgs); err != nil {
		t.Fatal(err)
	}
	return msgs
}

func chunk(delta map[string]any) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
	return string(b)
}

// callChunks streams calls as a server does: each call's id, type and
// name with the first piece of its arguments, then the rest of them.
func callChunks(calls []provider.ToolCall) []string {
	var out []string
	for i, c := range calls {
		half := len(c.Function.Arguments) / 2
		out = append(out,
			chunk(map[string]any{"tool_calls": []any{map[string]any{"index": i, "id": c.ID, "type": "function", "function": map[string]any{"name": c.Function.Name, "arguments": c.Function.Arguments[:half]}}}}),
			chunk(map[string]any{"tool_calls": []any{map[string]any{"index": i, "function": map[string]any{"arguments": c.Function.Arguments[half:]}}}}))
	}
	return out
}

const toolsDone = `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`

func fc(id, name, args string) provider.ToolCall {
	return provider.ToolCall{ID: id, Type: "function", Function: provider.FuncCall{Name: name, Arguments: args}}
}

func roundAgent(t *testing.T, url string, mode permission.Mode, ui UI, headless bool, rules permission.Rules) (*Agent, string) {
	t.Helper()
	root := t.TempDir()
	for _, f := range []string{"a", "b", "c"} {
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("contents of "+f), 0o644)
	}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(url, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: mode, Headless: headless, System: "test system", Rules: rules,
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, ui)
	return a, root
}

// checkRound checks the request after a reply with calls: the reply goes
// back exactly as it came (its words and its calls), right after it one
// tool message per call with the call's id, in the calls' order, and each
// result holds what want says for its call.
func checkRound(t *testing.T, msgs []wireMsg, content string, calls []provider.ToolCall, want []string) {
	t.Helper()
	at := -1
	for i, m := range msgs {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no reply with calls in the request: %+v", msgs)
	}
	if got := msgs[at]; got.Content != content || !reflect.DeepEqual(got.ToolCalls, calls) {
		t.Fatalf("the reply as sent back:\n got %q %+v\nwant %q %+v", got.Content, got.ToolCalls, content, calls)
	}
	if len(msgs) < at+1+len(calls) {
		t.Fatalf("results missing: %+v", msgs[at:])
	}
	for i, c := range calls {
		m := msgs[at+1+i]
		if m.Role != "tool" || m.ToolCallID != c.ID || !strings.Contains(fmt.Sprint(m.Content), want[i]) {
			t.Errorf("result %d: %s %q %q, want the result of %s with %q", i, m.Role, m.ToolCallID, m.Content, c.ID, want[i])
		}
	}
	if n := at + 1 + len(calls); n < len(msgs) && msgs[n].Role == "tool" {
		t.Errorf("a result more than the calls: %+v", msgs[n])
	}
}

// One reply with three calls runs all three in one round: the next request
// holds the reply exactly as it came, then the three results in call order,
// each with its call's id, and that request is the one that answers. A
// call written in the reasoning of a reply that has tool_calls is only
// words there.
func TestThreeCallsInOneReply(t *testing.T) {
	calls := []provider.ToolCall{
		fc("call_a", "read_file", `{"file_path":"a.txt"}`),
		fc("call_b", "read_file", `{"file_path": "b.txt"}`),
		fc("call_c", "read_file", `{"file_path":"c.txt"}`),
	}
	reasoning := "Read all three.\n<tool_call>\n<function=run_shell_command>\n<parameter=command>\ntouch made.txt\n</parameter>\n</function>\n</tool_call>"
	reply := append([]string{chunk(map[string]any{"reasoning_content": reasoning}), chunk(map[string]any{"content": "Reading the three files."})}, callChunks(calls)...)
	srv := &oaServer{replies: [][]string{append(reply, toolsDone), {`{"choices":[{"delta":{"content":"All three read."},"finish_reason":"stop"}]}`}}}
	url := srv.serve(t).URL
	a, root := roundAgent(t, url, permission.Full, &recUI{}, true, permission.Rules{})
	if err := a.Run(context.Background(), "read a, b and c"); err != nil {
		t.Fatal(err)
	}
	sent := srv.sent()
	if len(sent) != 2 {
		t.Fatalf("want 2 requests (the calls, then the answer), got %d", len(sent))
	}
	checkRound(t, messagesOf(t, sent[1]), "Reading the three files.", calls, []string{"contents of a", "contents of b", "contents of c"})
	if _, err := os.Stat(filepath.Join(root, "made.txt")); err == nil {
		t.Fatal("a call written in the reasoning ran beside the reply's tool_calls")
	}
	for i, b := range sent {
		if string(b["tool_choice"]) != `"auto"` {
			t.Errorf("request %d: tool_choice %s", i, b["tool_choice"])
		}
		if _, ok := b["parallel_tool_calls"]; ok {
			t.Errorf("request %d limits the calls: %s", i, b["parallel_tool_calls"])
		}
	}
}

// The same with the calls' deltas mixed by index: each call's id and name
// come once, its arguments in pieces among the others'.
func TestThreeCallsInterleaved(t *testing.T) {
	calls := []provider.ToolCall{
		fc("call_a", "read_file", `{"file_path":"a.txt"}`),
		fc("call_b", "read_file", `{"file_path":"b.txt"}`),
		fc("call_c", "read_file", `{"file_path":"c.txt"}`),
	}
	piece := func(i int, first bool, args string) string {
		d := map[string]any{"index": i, "function": map[string]any{"arguments": args}}
		if first {
			d["id"], d["type"] = calls[i].ID, "function"
			d["function"].(map[string]any)["name"] = calls[i].Function.Name
		}
		return chunk(map[string]any{"tool_calls": []any{d}})
	}
	reply := []string{
		piece(1, true, `{"file_`), piece(0, true, ""), piece(2, true, `{"file_path"`),
		piece(0, false, `{"file_path":"a`), piece(1, false, `path":"b.txt"}`), piece(2, false, `:"c.txt"}`),
		piece(0, false, `.txt"}`), toolsDone,
	}
	srv := &oaServer{replies: [][]string{reply}}
	a, _ := roundAgent(t, srv.serve(t).URL, permission.Full, &recUI{}, true, permission.Rules{})
	if err := a.Run(context.Background(), "read a, b and c"); err != nil {
		t.Fatal(err)
	}
	sent := srv.sent()
	if len(sent) != 2 {
		t.Fatalf("requests: %d", len(sent))
	}
	checkRound(t, messagesOf(t, sent[1]), "", calls, []string{"contents of a", "contents of b", "contents of c"})
}

// A call the user declines, one that fails, one a rule blocks and a
// question in the same reply: every call still runs or is answered, each
// gets its one result with its id, in the calls' order, and none after a
// refusal is dropped.
func TestEveryCallOfAReplyGetsItsResult(t *testing.T) {
	calls := []provider.ToolCall{
		fc("c1", "read_file", `{"file_path":"a.txt"}`),
		fc("c2", "write_file", `{"file_path":"x.txt","content":"x"}`),
		fc("c3", "read_file", `{"file_path":"c.txt"}`),
		fc("c4", "read_file", `{"file_path":"missing.txt"}`),
		fc("c5", "run_shell_command", `{"command":"rm -rf build"}`),
		fc("c6", "ask_user", `{"question":"Which colour should the header be"}`),
		fc("c7", "read_file", `{"file_path":"b.txt"}`),
	}
	srv := &oaServer{replies: [][]string{append(append([]string{chunk(map[string]any{"content": "Working through the list."})}, callChunks(calls)...), toolsDone)}}
	ui := &recUI{answers: []PermissionAnswer{{Allow: false, Reason: "not now"}}}
	a, root := roundAgent(t, srv.serve(t).URL, permission.Ask, ui, false, permission.Rules{Deny: []string{"run_shell_command(rm*)"}})
	os.MkdirAll(filepath.Join(root, "build"), 0o755)
	if err := a.Run(context.Background(), "go through the list"); err != nil {
		t.Fatal(err)
	}
	sent := srv.sent()
	if len(sent) < 2 {
		t.Fatalf("requests: %d", len(sent))
	}
	checkRound(t, messagesOf(t, sent[1]), "Working through the list.", calls,
		[]string{"contents of a", "declined", "contents of c", "missing.txt", "Blocked", "The user answered: yes", "contents of b"})
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err == nil {
		t.Fatal("the declined write ran")
	}
	if _, err := os.Stat(filepath.Join(root, "build")); err != nil {
		t.Fatal("the blocked command ran")
	}
}

// pairedGroups checks that every reply with calls is followed at once by
// one result per call, in the calls' order, and that no result stands
// anywhere else.
func pairedGroups(t *testing.T, what string, msgs []provider.Message) {
	t.Helper()
	for i := 0; i < len(msgs); i++ {
		m := msgs[i]
		if m.Role == "tool" {
			t.Fatalf("%s: result %q at %d without its call right before it", what, m.ToolCallID, i)
		}
		for k, c := range m.ToolCalls {
			if i+1+k >= len(msgs) || msgs[i+1+k].Role != "tool" || msgs[i+1+k].ToolCallID != c.ID {
				t.Fatalf("%s: call %s at %d has no result in its place", what, c.ID, i)
			}
		}
		i += len(m.ToolCalls)
	}
}

// Compaction of a long task of replies with three calls each keeps whole
// groups: a reply with calls and all its results are kept or summarised
// together, and the ids and calls kept are the ones that came.
func TestCompactionKeepsWholeCallGroups(t *testing.T) {
	srv := &oaServer{replies: [][]string{{`{"choices":[{"delta":{"content":"Summary of the earlier work."},"finish_reason":"stop"}]}`}}}
	a, _ := roundAgent(t, srv.serve(t).URL, permission.Full, &recUI{}, true, permission.Rules{})
	msgs := []provider.Message{{Role: "user", Content: "go through every file"}}
	orig := map[string]provider.ToolCall{}
	for r := range 12 {
		var calls []provider.ToolCall
		for k := range 3 {
			c := fc(fmt.Sprintf("r%d_%d", r, k), "read_file", fmt.Sprintf(`{"file_path":"f%d_%d.txt"}`, r, k))
			calls = append(calls, c)
			orig[c.ID] = c
		}
		msgs = append(msgs, provider.Message{Role: "assistant", Content: fmt.Sprintf("Round %d.", r), ToolCalls: calls})
		for _, c := range calls {
			msgs = append(msgs, provider.Message{Role: "tool", ToolCallID: c.ID, Name: "read_file", Content: strings.Repeat("line of the file\n", 600)})
		}
	}
	a.LoadMessages(msgs)
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	kept := a.Messages()
	if len(kept) >= len(msgs) {
		t.Fatalf("nothing was summarised: %d of %d", len(kept), len(msgs))
	}
	pairedGroups(t, "kept", kept)
	for _, m := range kept {
		for _, c := range m.ToolCalls {
			if !reflect.DeepEqual(orig[c.ID], c) {
				t.Fatalf("a kept call changed: %+v", c)
			}
		}
	}
	// The summary request sent the conversation as it was, whole groups and all.
	sent := srv.sent()
	if len(sent) != 1 {
		t.Fatalf("requests: %d", len(sent))
	}
	var asked []provider.Message
	json.Unmarshal(sent[0]["messages"], &asked)
	pairedGroups(t, "the summary request", asked)
}

// A session read back keeps each reply's results right after it, in the
// calls' order: a missing one is said not to have run, and a result whose
// call is not right before it is left out. The ids stay as they came.
func TestReloadedCallGroupsArePaired(t *testing.T) {
	msgs := []provider.Message{
		{Role: "user", Content: "look"},
		{Role: "tool", ToolCallID: "stray", Content: "a result with no call"},
		{Role: "assistant", ToolCalls: []provider.ToolCall{fc("c1", "glob", "{}"), fc("c2", "glob", "{}"), fc("c3", "glob", "{}")}},
		{Role: "tool", ToolCallID: "c3", Content: "three"},
		{Role: "tool", ToolCallID: "other", Content: "not one of its calls"},
		{Role: "tool", ToolCallID: "c1", Content: "one"},
		{Role: "user", Content: "go on"},
	}
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		l.Message(m)
	}
	l.Close()
	loaded, err := session.Load(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	pairedGroups(t, "reloaded", loaded)
	var ids []string
	for _, m := range loaded {
		ids = append(ids, m.Role+":"+m.ToolCallID+":"+fmt.Sprint(m.Content))
	}
	want := "user::look assistant::<nil> tool:c1:one tool:c2:" + session.NotRun + " tool:c3:three user::go on"
	if strings.Join(ids, " ") != want {
		t.Fatalf("reloaded:\n got %s\nwant %s", strings.Join(ids, " "), want)
	}
}

// oddTool is a tool from elsewhere (an MCP server) whose schema has
// properties as a list, or no schema at all.
type oddTool struct {
	name   string
	schema map[string]any
}

func (o oddTool) Name() string                                                 { return o.name }
func (o oddTool) Description() string                                          { return "A tool from a server." }
func (o oddTool) Schema() map[string]any                                       { return o.schema }
func (o oddTool) Run(context.Context, *tools.Env, map[string]any) tools.Result { return tools.Result{} }

// On a Kyro console every request leaves the reply the rest of the
// context, says tool_choice "auto", and carries every built-in tool and a
// server's tools with properties as an object. With no level picked it
// carries no reasoning_effort, so the engine's default for the model
// applies; a level the user picks goes exactly as picked. A context limit
// the user set below the window caps the reply in it.
func TestConsoleRequestBody(t *testing.T) {
	srv := &oaServer{rows: []map[string]any{{"id": "m", "object": "model", "loaded": true, "context_length": 262144, "reasoning": true,
		"reasoning_levels": []any{map[string]any{"level": "off", "value": "none"}, map[string]any{"level": "low", "value": "low"}, map[string]any{"level": "high", "value": "high"}, map[string]any{"level": "xhigh", "value": "xhigh"}}}}}
	url := srv.serve(t).URL
	c := provider.New(url, "key")
	c.Preset = provider.KyroPreset
	ms, err := c.Models(context.Background())
	if err != nil || len(ms) != 1 {
		t.Fatalf("models: %v %+v", err, ms)
	}
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "console", Client: c, Info: ms[0]},
		Mode: permission.Full, Headless: true, System: "test system", Effort: provider.DefaultEffort,
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, &recUI{})
	a.reg.Add(oddTool{name: "srv__list_props", schema: map[string]any{"type": "object", "properties": []any{}}})
	a.reg.Add(oddTool{name: "srv__no_schema"})
	a.reg.Add(oddTool{name: "srv__nil_props", schema: map[string]any{"properties": map[string]any(nil)}})
	run := func(text string) map[string]json.RawMessage {
		t.Helper()
		if err := a.Run(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		sent := srv.sent()
		return sent[len(sent)-1]
	}
	b := run("hello")
	if b["reasoning_effort"] != nil || string(b["max_completion_tokens"]) != "-1" || b["max_tokens"] != nil {
		t.Fatalf("reasoning_effort %s, max_completion_tokens %s, max_tokens %s", b["reasoning_effort"], b["max_completion_tokens"], b["max_tokens"])
	}
	if string(b["tool_choice"]) != `"auto"` || b["parallel_tool_calls"] != nil {
		t.Fatalf("tool_choice %s, parallel_tool_calls %s", b["tool_choice"], b["parallel_tool_calls"])
	}
	var defs []struct {
		Function struct {
			Name       string                     `json:"name"`
			Parameters map[string]json.RawMessage `json:"parameters"`
		} `json:"function"`
	}
	json.Unmarshal(b["tools"], &defs)
	names := map[string]bool{}
	for _, d := range defs {
		names[d.Function.Name] = true
		if p := d.Function.Parameters; string(p["type"]) != `"object"` || !strings.HasPrefix(string(p["properties"]), "{") {
			t.Errorf("%s: type %s, properties %s", d.Function.Name, p["type"], p["properties"])
		}
	}
	for _, tl := range append(tools.All(), oddTool{name: "srv__list_props"}, oddTool{name: "srv__no_schema"}, oddTool{name: "srv__nil_props"}) {
		if !names[tl.Name()] && tl.Name() != "lsp" {
			t.Errorf("%s was not sent", tl.Name())
		}
	}
	for _, level := range []string{"high", "xhigh", "max"} { // max is not on the model's list: sent as picked
		a.SetEffort(level)
		if b := run("again"); string(b["reasoning_effort"]) != `"`+level+`"` {
			t.Fatalf("%s picked: %s", level, b["reasoning_effort"])
		}
	}
	a.SetEffort(provider.DefaultEffort)
	a.SetContextLimit(100000)
	b = run("once more")
	var room int
	if json.Unmarshal(b["max_completion_tokens"], &room) != nil || room <= 0 || room > 100000 || b["max_tokens"] != nil {
		t.Fatalf("a context limit of 100k: max_completion_tokens %s, max_tokens %s", b["max_completion_tokens"], b["max_tokens"])
	}
}
