package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

var editTools = []ToolDef{
	{Type: "function", Function: FuncDef{Name: "edit", Parameters: map[string]any{"type": "object", "properties": map[string]any{
		"file_path": map[string]any{"type": "string"}, "old_string": map[string]any{"type": "string"}, "new_string": map[string]any{"type": "string"}}}}},
	{Type: "function", Function: FuncDef{Name: "run_shell_command", Parameters: map[string]any{"type": "object", "properties": map[string]any{
		"command": map[string]any{"type": "string"}}}}},
}

func streamOf(t *testing.T, reasoning string, structured string) *Result {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reasoning)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
		if structured != "" {
			a, _ := json.Marshal(structured)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"run_shell_command\",\"arguments\":%s}}]}}]}\n\n", a)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Tools: editTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

const twoEdits = "Fix the cause. Let's apply it.\n\n<tool_call>\n<function=edit>\n<parameter=file_path>\nnotes/cli.py\n</parameter>\n<parameter=new_string>\nstr(x)\n</parameter>\n<parameter=old_string>\nx\n</parameter>\n</function>\n</tool_call>\n<tool_call>\n<function=edit>\n<parameter=file_path>\ntest_notes.py\n</parameter>\n<parameter=new_string>\nb\n</parameter>\n<parameter=old_string>\na\n</parameter>\n</function>\n</tool_call>\n"

// Calls written at the end of the reasoning of a reply with no tool_calls
// run, in order.
func TestCallsAtTheEndOfTheReasoning(t *testing.T) {
	res := streamOf(t, twoEdits, "")
	if len(res.ToolCalls) != 2 || res.ThoughtCalls != 2 || !res.CallsFromText() {
		t.Fatalf("calls: %+v", res.ToolCalls)
	}
	if res.ToolCalls[0].Function.Name != "edit" || res.ToolCalls[1].Function.Name != "edit" {
		t.Fatalf("order: %+v", res.ToolCalls)
	}
	var a map[string]any
	json.Unmarshal([]byte(res.ToolCalls[0].Function.Arguments), &a)
	if a["file_path"] != "notes/cli.py" || a["new_string"] != "str(x)" {
		t.Fatalf("args: %v", a)
	}
	if res.Reasoning != "Fix the cause. Let's apply it." {
		t.Fatalf("reasoning keeps only the thought: %q", res.Reasoning)
	}
	if res.ToolCalls[0].ID == res.ToolCalls[1].ID {
		t.Fatalf("ids: %+v", res.ToolCalls)
	}
}

// A reply with tool_calls has those calls and no others, exactly as they
// came, and its reasoning stays as it came: calls written in the
// reasoning are words there.
func TestStructuredCallsAreTheCalls(t *testing.T) {
	res := streamOf(t, twoEdits, `{"command":"python3 -m unittest -q"}`)
	if len(res.ToolCalls) != 1 || res.ThoughtCalls != 0 || res.CallsFromText() {
		t.Fatalf("calls: %+v", res.ToolCalls)
	}
	if c := res.ToolCalls[0]; c.ID != "c1" || c.Function.Name != "run_shell_command" || c.Function.Arguments != `{"command":"python3 -m unittest -q"}` {
		t.Fatalf("the call: %+v", c)
	}
	if res.Reasoning != twoEdits {
		t.Fatalf("the reasoning changed: %q", res.Reasoning)
	}
}

func TestCallsInTheReasoningLeftAlone(t *testing.T) {
	// Drafted mid-thought, then more thinking: not meant to run.
	res := streamOf(t, twoEdits+"\nActually, no: first read the file again.", `{"command":"cat notes/cli.py"}`)
	if len(res.ToolCalls) != 1 || res.ThoughtCalls != 0 {
		t.Fatalf("calls: %+v", res.ToolCalls)
	}
	// A tool that does not exist.
	res = streamOf(t, "Go.\n<tool_call>\n<function=rm_everything>\n</function>\n</tool_call>", "")
	if len(res.ToolCalls) != 0 {
		t.Fatalf("unknown tool: %+v", res.ToolCalls)
	}
	// Inside a code block of the reasoning.
	res = streamOf(t, "Example:\n```\n<tool_call>\n<function=edit>\n<parameter=file_path>\na\n</parameter>\n</function>\n</tool_call>", "")
	if len(res.ToolCalls) != 0 {
		t.Fatalf("code block: %+v", res.ToolCalls)
	}
	// The same call sent both ways runs once.
	one := "Run it.\n<tool_call>\n<function=run_shell_command>\n<parameter=command>\nls\n</parameter>\n</function>\n</tool_call>"
	res = streamOf(t, one, `{"command": "ls"}`)
	if len(res.ToolCalls) != 1 {
		t.Fatalf("duplicate: %+v", res.ToolCalls)
	}
}
