package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestExportHTMLAndMarkdown(t *testing.T) {
	msgs := []provider.Message{
		{Role: "user", Content: "fix <the> bug\n\n<system-reminder>\nnote for the model\n</system-reminder>"},
		{Role: "assistant", Content: "", ToolCalls: []provider.ToolCall{{ID: "c1", Function: provider.FuncCall{Name: "read_file", Arguments: `{"file_path":"a.go"}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "package a"},
		{Role: "user", Content: "[Kyro] internal note"},
		{Role: "assistant", Content: "Fixed **it**:\n\n```go\nx := 1 < 2\n```\n\n- one\n- two"},
	}
	turns := exportTurns(msgs)
	if len(turns) != 3 {
		t.Fatalf("turns: %+v", turns)
	}
	page := exportHTML(turns, "fix <the> bug", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{"<title>fix &lt;the&gt; bug</title>", "<details><summary><b>read_file</b>", "package a", "<strong>it</strong>", "<pre><code>x := 1 &lt; 2</code></pre>", "<li>two</li>", "prefers-color-scheme:dark"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing", want)
		}
	}
	for _, not := range []string{"note for the model", "internal note", "<script", "http"} {
		if strings.Contains(page, not) {
			t.Errorf("%q must not be in the page", not)
		}
	}
	md := exportMarkdown(turns)
	if strings.Contains(md, "note for the model") || !strings.Contains(md, "## You\n\nfix <the> bug") {
		t.Fatalf("%q", md)
	}
}

// A reply with tool calls keeps its <next> suggestion in the conversation,
// as it came: an export shows the reply without it.
func TestExportLeavesOutTheSuggestion(t *testing.T) {
	msgs := []provider.Message{
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "Reading it first.\n<next>Now run the tests</next>", ToolCalls: []provider.ToolCall{{ID: "c1", Function: provider.FuncCall{Name: "read_file", Arguments: `{"file_path":"a.go"}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "package a"},
	}
	turns := exportTurns(msgs)
	if len(turns) != 2 || turns[1].text != "Reading it first." {
		t.Fatalf("turns: %+v", turns)
	}
	if md := exportMarkdown(turns); strings.Contains(md, "next>") || strings.Contains(md, "Now run the tests") {
		t.Fatalf("%q", md)
	}
}
