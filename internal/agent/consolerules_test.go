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
)

// ruleServer is a fake OpenAI-format server, added as a Kyro console or
// as another server: /v1/models lists one loaded model, m, and each chat
// request gets the next scripted reply (its stream chunks, the JSON of
// each data line, and its headers), then a plain "Done.". It keeps every
// request's path and body.
type ruleServer struct {
	mu      sync.Mutex
	replies []ruleReply
	paths   []string
	bodies  []map[string]json.RawMessage
}

type ruleReply struct {
	chunks  []string
	headers map[string]string
}

func (s *ruleServer) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
				map[string]any{"id": "m", "object": "model", "loaded": true, "context_length": 262144}}})
			return
		case "/v1/chat/completions":
		default:
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Errorf("the body is not JSON: %v", err)
		}
		s.mu.Lock()
		s.bodies = append(s.bodies, b)
		rep := ruleReply{chunks: []string{`{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}}
		if len(s.replies) > 0 {
			rep, s.replies = s.replies[0], s.replies[1:]
		}
		s.mu.Unlock()
		for k, v := range rep.headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range rep.chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func (s *ruleServer) sent() []map[string]json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]json.RawMessage(nil), s.bodies...)
}

// ruleAgent is an agent on m at base, a Kyro console when console is set,
// in a folder that holds a.txt.
func ruleAgent(t *testing.T, base string, console bool, ui UI) (*Agent, string) {
	t.Helper()
	c := provider.New(base, "key")
	if console {
		c.Preset = provider.KyroPreset
	}
	ms, err := c.Models(context.Background())
	if err != nil || len(ms) != 1 {
		t.Fatalf("models: %v %+v", err, ms)
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("contents of a"), 0o644)
	return New(Config{
		Root: root, Main: Model{Provider: "console", Client: c, Info: ms[0]},
		Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, ui), root
}

func finished(reason string) string {
	return fmt.Sprintf(`{"choices":[{"delta":{},"finish_reason":%q}]}`, reason)
}

func written(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}

// On a Kyro console a reply's calls run only when it finished on them.
// One that ended otherwise (stop, or with no reason) goes back as it came,
// each call answered that it did not finish and was not run, the model
// told once after the last to send them again, the user told in one
// notice. Another server runs the whole calls of a reply that came with
// stop, as some servers send them so.
func TestConsoleRunsCallsOnlyOnToolCalls(t *testing.T) {
	calls := []provider.ToolCall{
		fc("call_1", "write_file", `{"file_path":"x.txt","content":"x"}`),
		fc("call_2", "write_file", `{"file_path":"y.txt","content":"y"}`),
	}
	cases := []struct {
		name    string
		console bool
		finish  string // "" sends no finish_reason
		runs    bool
	}{
		{"console, stop", true, "stop", false},
		{"console, no finish reason", true, "", false},
		{"console, tool_calls", true, "tool_calls", true},
		{"another server, stop", false, "stop", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reply := append([]string{chunk(map[string]any{"content": "Writing both."})}, callChunks(calls)...)
			if tc.finish != "" {
				reply = append(reply, finished(tc.finish))
			}
			srv := &ruleServer{replies: []ruleReply{{chunks: reply}}}
			ui := &recUI{}
			a, root := ruleAgent(t, srv.serve(t), tc.console, ui)
			if err := a.Run(context.Background(), "write x and y"); err != nil {
				t.Fatal(err)
			}
			if written(root, "x.txt") != tc.runs || written(root, "y.txt") != tc.runs {
				t.Fatalf("x.txt written %v, y.txt %v; want %v", written(root, "x.txt"), written(root, "y.txt"), tc.runs)
			}
			sent := srv.sent()
			if len(sent) < 2 {
				t.Fatalf("requests: %d", len(sent))
			}
			msgs := messagesOf(t, sent[1])
			told := 0
			for _, n := range notices(ui, "warn") {
				if strings.Contains(n, "ended before its tool calls finished") {
					told++
				}
			}
			if tc.runs {
				checkRound(t, msgs, "Writing both.", calls, []string{"x.txt", "y.txt"})
				if told != 0 {
					t.Fatalf("calls that ran said not to: %q", notices(ui, "warn"))
				}
				return
			}
			if len(sent) != 2 {
				t.Fatalf("the calls asked for again, then the answer: %d requests", len(sent))
			}
			checkRound(t, msgs, "Writing both.", calls, []string{unfinishedResult, unfinishedResult})
			if first, last := fmt.Sprint(msgs[len(msgs)-2].Content), fmt.Sprint(msgs[len(msgs)-1].Content); strings.Contains(first, unfinishedNote) || !strings.Contains(last, unfinishedNote) {
				t.Fatalf("the model is told once, after the last result: %q, %q", first, last)
			}
			if told != 1 {
				t.Fatalf("one notice: %q", notices(ui, "warn"))
			}
		})
	}
}

// On a Kyro console a reply cut off at the output limit has none of its
// calls run, a whole one before the cut included, as the engine may close
// a cut call's JSON so it looks whole. None goes back into the
// conversation, and the model and the user are told which were not run.
func TestConsoleLengthDropsEveryCall(t *testing.T) {
	calls := []provider.ToolCall{
		fc("call_1", "write_file", `{"file_path":"small.txt","content":"ok"}`),
		fc("call_2", "write_file", `{"file_path":"big.txt","content":"the first half"}`),
	}
	srv := &ruleServer{replies: []ruleReply{{chunks: append(callChunks(calls), finished("length"))}}}
	ui := &recUI{}
	a, root := ruleAgent(t, srv.serve(t), true, ui)
	if err := a.Run(context.Background(), "write the files"); err != nil {
		t.Fatal(err)
	}
	if written(root, "small.txt") || written(root, "big.txt") {
		t.Fatal("a call of a reply cut off ran")
	}
	sent := srv.sent()
	if len(sent) != 2 {
		t.Fatalf("requests: %d", len(sent))
	}
	msgs := messagesOf(t, sent[1])
	for _, m := range msgs {
		if len(m.ToolCalls) > 0 || m.Role == "tool" {
			t.Fatalf("a dropped call went back into the conversation: %+v", m)
		}
	}
	if last := fmt.Sprint(msgs[len(msgs)-1].Content); !strings.Contains(last, "cut off with calls in it (write_file, write_file). None of them was run") {
		t.Fatalf("the model is told: %q", last)
	}
	if got := strings.Join(notices(ui, "warn"), "\n"); !strings.Contains(got, "output limit with calls in it (write_file, write_file); none of them was run") {
		t.Fatalf("the user is told: %q", got)
	}
}

// On a Kyro console a call written as text is only words: in the reply or
// at the end of the thinking, in each format an engine writes, whole or
// cut off (at the output limit too), it is shown as it came and never run.
// The model is asked once in the turn to send it as a call, and the user
// told in one line; a call cut off at the output limit is asked for in
// smaller pieces, and both are told it reached the limit. A second such
// reply ends the turn. Another server
// still runs a call written in the reply's words.
func TestConsoleCallMarkupIsShownNeverRun(t *testing.T) {
	xml := "<tool_call>\n<function=write_file>\n<parameter=file_path>\nx.txt\n</parameter>\n<parameter=content>\nx\n</parameter>\n</function>\n</tool_call>"
	cut := "Writing it.\n<tool_call>\n<function=write_file>\n<parameter=file_path>\nx.txt\n</parameter>\n<parameter=content>\nhalf of"
	cases := []struct{ name, field, text, finish string }{
		{"xml in the reply", "content", "Writing it.\n" + xml, "stop"},
		{"xml ending the thinking", "reasoning_content", "I will write it.\n" + xml, "stop"},
		{"tool_calls tag", "content", `[TOOL_CALLS]write_file[ARGS]{"file_path":"x.txt","content":"x"}`, "stop"},
		{"atem tags", "content", "Writing it.\n<atem:invoke name=\"write_file\">\n<atem:parameter name=\"file_path\">x.txt</atem:parameter>\n<atem:parameter name=\"content\">x</atem:parameter>\n</atem:invoke>", "stop"},
		{"dsml tags", "content", "<｜DSML｜function_calls>\n<｜DSML｜invoke name=\"write_file\">\n<｜DSML｜parameter name=\"file_path\" string=\"true\">x.txt</｜DSML｜parameter>\n<｜DSML｜parameter name=\"content\" string=\"true\">x</｜DSML｜parameter>\n</｜DSML｜invoke>\n</｜DSML｜function_calls>", "stop"},
		{"cut off in a parameter", "content", cut, "stop"},
		{"cut off at the output limit", "content", cut, "length"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reply := []string{chunk(map[string]any{tc.field: tc.text}), finished(tc.finish)}
			srv := &ruleServer{replies: []ruleReply{{chunks: reply}, {chunks: reply}}}
			if tc.finish == "length" {
				srv.replies = srv.replies[:1] // a second one would be asked to carry on, as any reply cut off
			}
			ui := &recUI{}
			a, root := ruleAgent(t, srv.serve(t), true, ui)
			if err := a.Run(context.Background(), "write x"); err != nil {
				t.Fatal(err)
			}
			if written(root, "x.txt") {
				t.Fatal("a call written as text ran")
			}
			sent := srv.sent()
			if len(sent) != 2 {
				t.Fatalf("asked once, then the turn ends: %d requests", len(sent))
			}
			var msgs []struct {
				Role      string `json:"role"`
				Content   any    `json:"content"`
				Reasoning string `json:"reasoning_content"`
			}
			json.Unmarshal(sent[1]["messages"], &msgs)
			reply1, ask := msgs[len(msgs)-2], msgs[len(msgs)-1]
			kept := fmt.Sprint(reply1.Content)
			if tc.field != "content" {
				kept = reply1.Reasoning
			}
			if reply1.Role != "assistant" || kept != tc.text {
				t.Fatalf("the reply goes back as it came: %+v", reply1)
			}
			note, said := textCallNote, "tool call written as text"
			if tc.finish == "length" {
				note, said = textCallCutNote, "output limit in a tool call written as text"
			}
			if ask.Role != "user" || ask.Content != note {
				t.Fatalf("the model is asked for the call: %+v", ask)
			}
			if n := strings.Count(string(sent[1]["messages"]), "written as text"); n != 1 {
				t.Fatalf("asked %d times", n)
			}
			told := 0
			for _, n := range notices(ui, "warn") {
				if strings.Contains(n, said) {
					told++
				}
			}
			if told != 1 {
				t.Fatalf("one line for the user: %q", notices(ui, "warn"))
			}
			var shown strings.Builder
			ui.mu.Lock()
			for _, e := range ui.events {
				if e.Kind == EvText && tc.field == "content" || e.Kind == EvReasoning && tc.field != "content" {
					shown.WriteString(e.Text)
				}
			}
			ui.mu.Unlock()
			if !strings.Contains(shown.String(), tc.text) {
				t.Fatalf("shown as it came:\n%s", shown.String())
			}
		})
	}
	t.Run("another server", func(t *testing.T) {
		srv := &ruleServer{replies: []ruleReply{{chunks: []string{chunk(map[string]any{"content": "Writing it.\n" + xml}), finished("stop")}}}}
		a, root := ruleAgent(t, srv.serve(t), false, &recUI{})
		if err := a.Run(context.Background(), "write x"); err != nil {
			t.Fatal(err)
		}
		if !written(root, "x.txt") {
			t.Fatal("a server without a tool parser has its call written as text run")
		}
	})
}

// Every call is checked against its tool's own schema before it runs, on
// every server: an unknown name, a required argument missing, one of
// another type and, where a server's tool allows no others, one it does
// not name each get a result saying what was wrong, and nothing of it
// runs. A value fitArgs makes fit and an optional argument sent as null
// pass; the calls keep their order.
func TestCallsCheckedAgainstSchemas(t *testing.T) {
	calls := []provider.ToolCall{
		fc("c1", "frobnicate", `{"x":1}`),
		fc("c2", "read_file", `{"limit":10}`),
		fc("c3", "read_file", `{"file_path":"a.txt","limit":"ten"}`),
		fc("c4", "write_file", `{"file_path":"x.txt","content":{"text":"x"}}`),
		fc("c5", "srv__lookup", `{"id":"7","extra":true}`),
		fc("c6", "srv__lookup", `{"id":7.5}`),
		fc("c7", "srv__lookup", `{}`),
		fc("c8", "read_file", `{"file_path":"a.txt","offset":null,"limit":"5"}`),
		fc("c9", "read_file", `{"file_path":`),
	}
	want := []string{
		`There is no tool named "frobnicate"`,
		"The arguments do not fit read_file, so it was not run: file_path is missing.",
		"limit must be an integer, not a string",
		"content must be a string, not an object",
		"srv__lookup, so it was not run: extra is not one of its parameters.",
		"id must be an integer, not 7.5",
		"id is missing",
		"contents of a",
		"not valid JSON",
	}
	for _, console := range []bool{true, false} {
		t.Run(fmt.Sprint("console ", console), func(t *testing.T) {
			srv := &ruleServer{replies: []ruleReply{{chunks: append(callChunks(calls), toolsDone)}}}
			ui := &recUI{}
			a, root := ruleAgent(t, srv.serve(t), console, ui)
			a.reg.Add(oddTool{name: "srv__lookup", schema: map[string]any{"type": "object", "required": []any{"id"}, "additionalProperties": false,
				"properties": map[string]any{"id": map[string]any{"type": "integer"}}}})
			if err := a.Run(context.Background(), "look things up"); err != nil {
				t.Fatal(err)
			}
			if written(root, "x.txt") {
				t.Fatal("a call whose arguments do not fit ran")
			}
			sent := srv.sent()
			if len(sent) < 2 {
				t.Fatalf("requests: %d", len(sent))
			}
			checkRound(t, messagesOf(t, sent[1]), "", calls, want)
		})
	}
}

// The week's last turn on a Kyro console (tool_choice none there, and
// x-kyro-last-turn: 1) ends with its reply: a call that comes all the
// same, or one written as text, is never run nor asked for again, the
// reply is kept without the call, and nothing more is sent.
func TestConsoleLastTurnEndsWithNoCalls(t *testing.T) {
	text := "Wrapping up: x.txt is next.\n<tool_call>\n<function=write_file>\n<parameter=file_path>\nx.txt\n</parameter>\n</function>\n</tool_call>"
	reply := append([]string{chunk(map[string]any{"content": text})}, callChunks([]provider.ToolCall{fc("call_1", "write_file", `{"file_path":"y.txt","content":"y"}`)})...)
	srv := &ruleServer{replies: []ruleReply{{chunks: append(reply, toolsDone), headers: map[string]string{"x-kyro-week-used-percent": "100", "x-kyro-last-turn": "1"}}}}
	ui := &recUI{}
	a, root := ruleAgent(t, srv.serve(t), true, ui)
	if err := a.Run(context.Background(), "write x and y"); err != nil {
		t.Fatal(err)
	}
	if written(root, "x.txt") || written(root, "y.txt") {
		t.Fatal("a call ran on the last turn")
	}
	if n := len(srv.sent()); n != 1 {
		t.Fatalf("nothing is sent after the last turn: %d requests", n)
	}
	msgs := a.Messages()
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || len(last.ToolCalls) != 0 || last.Content != text {
		t.Fatalf("the reply is kept without its call: %+v", last)
	}
	if got := notices(ui, "limit"); len(got) != 1 || !strings.HasPrefix(got[0], "Weekly limit reached") {
		t.Fatalf("notices: %q", got)
	}
	for _, n := range notices(ui, "warn") {
		if strings.Contains(n, "written as text") || strings.Contains(n, "did not finish") {
			t.Fatalf("nothing is asked for on the last turn: %q", n)
		}
	}
}

// On the wire every built-in tool keeps its own parameters exactly, as
// each declares the properties of its objects, while an object parameter
// that declares none (written as "properties": {} or with no properties at
// all), in a server's tool or in mcp_call's arguments, says
// "additionalProperties": true, so the engine lets the model write its
// keys. One that says otherwise keeps what it says. A Kyro console gets
// only chat requests and the model list, and no sampling of Kyro's own.
func TestEmptyObjectParametersOnTheWire(t *testing.T) {
	srv := &ruleServer{}
	base := srv.serve(t)
	a, _ := ruleAgent(t, base, true, &recUI{})
	a.reg.Add(mcpCall{})
	a.reg.Add(oddTool{name: "srv__store", schema: map[string]any{"type": "object", "required": []any{"record"}, "properties": map[string]any{
		"record": map[string]any{"type": "object", "properties": map[string]any{}},
		"meta":   map[string]any{"type": "object", "description": "Anything."},
		"tags":   map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"strict": map[string]any{"type": "object", "additionalProperties": false},
		"name":   map[string]any{"type": "string"},
	}}})
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	b := srv.sent()[0]
	var wire []provider.ToolDef
	if err := json.Unmarshal(b["tools"], &wire); err != nil {
		t.Fatal(err)
	}
	own := map[string]any{}
	for _, d := range a.toolDefs() {
		raw, _ := json.Marshal(d.Function.Parameters)
		var p any
		json.Unmarshal(raw, &p)
		own[d.Function.Name] = p
	}
	at := func(p map[string]any, path ...string) any {
		var v any = p
		for _, k := range path {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		return v
	}
	seen := 0
	for _, d := range wire {
		p := d.Function.Parameters
		switch d.Function.Name {
		case "srv__store":
			seen++
			for _, path := range [][]string{{"record"}, {"meta"}, {"tags", "items"}} {
				if v := at(p, append([]string{"properties"}, append(path, "additionalProperties")...)...); v != true {
					t.Errorf("srv__store %s: additionalProperties %v", strings.Join(path, "."), v)
				}
			}
			if at(p, "properties", "strict", "additionalProperties") != false || at(p, "additionalProperties") != nil || at(p, "properties", "name", "additionalProperties") != nil {
				t.Errorf("srv__store: %v", p)
			}
		case "mcp_call":
			seen++
			if at(p, "properties", "arguments", "additionalProperties") != true || at(p, "properties", "tool", "additionalProperties") != nil {
				t.Errorf("mcp_call: %v", p)
			}
		default:
			if !reflect.DeepEqual(any(p), own[d.Function.Name]) {
				t.Errorf("%s changed on the wire:\n got %v\nwant %v", d.Function.Name, p, own[d.Function.Name])
			}
		}
	}
	if seen != 2 || len(wire) < 10 {
		t.Fatalf("tools sent: %d", len(wire))
	}
	for _, f := range []string{"temperature", "top_p", "top_k", "min_p", "presence_penalty", "frequency_penalty", "repetition_penalty", "seed"} {
		if v, ok := b[f]; ok {
			t.Errorf("%s sent: %s", f, v)
		}
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, p := range srv.paths {
		if p != "GET /v1/models" && p != "POST /v1/chat/completions" {
			t.Errorf("a request to %s", p)
		}
	}
}

// Three replies in a row whose calls did not finish end the turn, as three
// replies cut off do: each call still has its result.
func TestConsoleUnfinishedCallsStopAfterThree(t *testing.T) {
	var replies []ruleReply
	for i := range 4 {
		c := fc(fmt.Sprintf("call_%d", i), "write_file", `{"file_path":"x.txt","content":"x"}`)
		replies = append(replies, ruleReply{chunks: append(callChunks([]provider.ToolCall{c}), finished("stop"))})
	}
	srv := &ruleServer{replies: replies}
	ui := &recUI{}
	a, root := ruleAgent(t, srv.serve(t), true, ui)
	if err := a.Run(context.Background(), "write x"); err != nil {
		t.Fatal(err)
	}
	if written(root, "x.txt") || len(srv.sent()) != 3 {
		t.Fatalf("x.txt written %v, %d requests", written(root, "x.txt"), len(srv.sent()))
	}
	pairedGroups(t, "the conversation", a.Messages())
	if got := notices(ui, "warn"); got[len(got)-1] != cutsStopped {
		t.Fatalf("notices: %q", got)
	}
}

// Text ends in a call written as text when the last call mark in it,
// outside code, is followed by the call alone, whole or cut off.
func TestEndsInCallMarkup(t *testing.T) {
	call := "<tool_call>\n<function=read_file>\n<parameter=file_path>\na.txt\n</parameter>\n</function>\n</tool_call>"
	yes := []string{
		call,
		"Reading it.\n" + call + "\n\n",
		"Reading it.\n<function=read_file>\n<parameter=file_path>\na.txt\n</parameter>\n</function>",
		"Reading it.\n<tool_call>\n<function=read_file>\n<parameter=file_path>\na.t",
		"Reading it.\n<tool_call>\n<function=read_file>\n<parameter=file_path>\na.txt\n</parameter>\n<parameter=limit>\n2",
		`[TOOL_CALLS]read_file[ARGS]{"file_path":"a.txt"}`,
		`[TOOL_CALLS][{"name":"read_file","arguments":{"file_path":"a.txt"}}]`,
		"Reading it.\n<tool_call>",
		"Reading it.\n<tool_call>\n<function=",
		"Reading it.\n<tool_call>\n{\"name\": \"read_file\"",
		"<atem:invoke name=\"read_file\">\n<atem:parameter name=\"file_path\">a.txt</atem:parameter>\n</atem:invoke>",
		"<｜DSML｜function_calls>\n<｜DSML｜invoke name=\"read_file\">\n</｜DSML｜invoke>\n</｜DSML｜function_calls>",
	}
	no := []string{
		"",
		"All done.",
		"First I thought of " + call + "\nthen I read the file another way and it is fine.",
		"Write the call as `<tool_call>` and the engine reads it.",
		"An example:\n```\n" + call + "\n```",
		"An example:\n```\n" + call,
		// A mark named in passing in an answer is not a call.
		"I fixed the Nova parser: it now handles [TOOL_CALLS] when the arguments are not JSON. All tests pass.",
		"The user wants the <tool_call> handling changed. I will answer now.",
		"Done: the reader now accepts <function= tags with spaces.",
		"The DSML parser now reads <｜DSML｜invoke blocks; tests pass.",
		"Fixed: <atem:invoke without a name is refused now.",
	}
	for _, s := range yes {
		if !endsInCallMarkup(s) {
			t.Errorf("not seen: %q", s)
		}
	}
	for _, s := range no {
		if endsInCallMarkup(s) {
			t.Errorf("seen in: %q", s)
		}
	}
}
