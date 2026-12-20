package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A console's answer that names a call mark in passing, in its words or in
// its thinking before a normal answer, is an answer: the turn ends with it,
// nothing is asked again and no line warns of a call written as text.
func TestConsoleMarkNamedInPassingIsAnAnswer(t *testing.T) {
	for _, tc := range []struct{ field, text string }{
		{"content", "I fixed the Nova parser: it now handles [TOOL_CALLS] when the arguments are not JSON. All tests pass."},
		{"content", "Done: the reader now accepts <function= tags with spaces."},
		{"reasoning_content", "The user wants the <tool_call> handling changed; it is done, I will report."},
	} {
		t.Run(tc.text[:20], func(t *testing.T) {
			deltas := []string{chunk(map[string]any{tc.field: tc.text})}
			if tc.field != "content" {
				deltas = append(deltas, chunk(map[string]any{"content": "The handling is changed and the tests pass."}))
			}
			srv := &ruleServer{replies: []ruleReply{{chunks: append(deltas, finished("stop"))}}}
			ui := &recUI{}
			a, _ := ruleAgent(t, srv.serve(t), true, ui)
			if err := a.Run(context.Background(), "fix the parser"); err != nil {
				t.Fatal(err)
			}
			if n := len(srv.sent()); n != 1 {
				t.Fatalf("the answer ends the turn: %d requests", n)
			}
			for _, n := range notices(ui, "warn") {
				if strings.Contains(n, "written as text") {
					t.Fatalf("warned: %q", n)
				}
			}
		})
	}
}

// The schema check leaves alone the forms a tool's own reader takes on
// purpose: jobs' id as "all" or "job 3", workflow's confirmed list as one
// item a line, codemode's code sent as script, a number given for a text
// argument (a grep for 404), and web_fetch's address in its prompt. Each
// call reaches its tool; a value no reader takes is still refused.
func TestToolsOwnFormsReachThem(t *testing.T) {
	calls := []provider.ToolCall{
		fc("c1", "jobs", `{"action":"stop","id":"all"}`),
		fc("c2", "jobs", `{"action":"output","id":"job 3"}`),
		fc("c3", "workflow", `{"action":"advance","phase":"review","result":"r","confirmed":"- a: evidence\n- b: evidence"}`),
		fc("c4", "codemode", `{"script":"return 1"}`),
		fc("c5", "grep_search", `{"pattern":404}`),
	}
	srv := &ruleServer{replies: []ruleReply{{chunks: append(callChunks(calls), toolsDone)}}}
	a, root := ruleAgent(t, srv.serve(t), true, &recUI{})
	a.reg.Add(tools.CodeMode{})
	if err := os.WriteFile(filepath.Join(root, "codes.txt"), []byte("status 404\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	results := map[string]string{}
	for _, m := range messagesOf(t, srv.sent()[1]) {
		if m.Role == "tool" {
			results[m.ToolCallID] = fmt.Sprint(m.Content)
		}
	}
	for _, c := range calls {
		r, ok := results[c.ID]
		if !ok || strings.Contains(r, "do not fit") || strings.Contains(r, "no tool named") {
			t.Errorf("%s %s did not reach its tool: %q", c.ID, c.Function.Name, r)
		}
	}
	if !strings.Contains(results["c5"], "codes.txt") {
		t.Errorf("the grep for 404 searched for the text 404: %q", results["c5"])
	}
	web, ok := a.reg.Get("web_fetch")
	if !ok {
		t.Fatal("no web_fetch")
	}
	if m := argsMisfits("web_fetch", map[string]any{"prompt": "read https://example.com/docs and summarise"}, checkSchema(web)); m != nil {
		t.Errorf("web_fetch takes its address from the prompt: %q", m)
	}
	read, _ := a.reg.Get("read_file")
	args := map[string]any{"file_path": "a.txt", "limit": "ten"}
	fitArgs(args, read.Schema(), false)
	textArgs(args, checkSchema(read))
	if m := argsMisfits("read_file", args, checkSchema(read)); len(m) != 1 || !strings.Contains(m[0], "limit must be an integer") {
		t.Errorf("a limit of ten is still refused: %q", m)
	}
}

// serverTool is an MCP server's tool: what goes on the wire is cleaned,
// what a call is checked against keeps the server's own properties, and
// the arguments it was run with are kept.
type serverTool struct {
	oddTool
	check map[string]any
	mu    *sync.Mutex
	got   *[]map[string]any
}

func (s serverTool) CheckSchema() map[string]any { return s.check }
func (s serverTool) Run(_ context.Context, _ *tools.Env, args map[string]any) tools.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	*s.got = append(*s.got, args)
	return tools.Result{Content: "found"}
}

// An MCP tool's call is checked against the server's own properties, not
// the cleaned ones sent on the wire: a required argument the server lets
// be null (anyOf with null, a type list with null) may be null, and one
// that takes a string or a number keeps its number. A required string
// sent as null is still missing.
func TestMCPCallsCheckedAgainstServerProperties(t *testing.T) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{
		"x":{"anyOf":[{"type":"string"},{"type":"null"}],"title":"X"},
		"y":{"type":["string","number"]},
		"z":{"type":["string","null"]},
		"w":{"type":"string"}},
		"required":["x","z","w"]}`), &raw); err != nil {
		t.Fatal(err)
	}
	clean := ext.CleanSchema(raw)
	check := map[string]any{}
	for k, v := range clean {
		check[k] = v
	}
	check["properties"] = raw["properties"]
	calls := []provider.ToolCall{
		fc("m1", "srv__find", `{"x":null,"z":null,"w":"a"}`),
		fc("m2", "srv__find", `{"x":"a","z":"a","w":null}`),
		fc("m3", "srv__find", `{"x":"a","z":"a","w":"a","y":5}`),
	}
	srv := &ruleServer{replies: []ruleReply{{chunks: append(callChunks(calls), toolsDone)}}}
	a, _ := ruleAgent(t, srv.serve(t), true, &recUI{})
	var got []map[string]any
	a.reg.Add(serverTool{oddTool{name: "srv__find", schema: clean}, check, &sync.Mutex{}, &got})
	if err := a.Run(context.Background(), "find it"); err != nil {
		t.Fatal(err)
	}
	checkRound(t, messagesOf(t, srv.sent()[1]), "", calls, []string{"found", "w is missing", "found"})
	if len(got) != 2 || got[1]["y"] != float64(5) {
		t.Fatalf("run with: %+v", got)
	}
}
