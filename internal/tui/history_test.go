package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestHistoryBlockShowsLatestExchanges(t *testing.T) {
	var msgs []provider.Message
	for i := 0; i < historyLimit+2; i++ {
		msgs = append(msgs,
			provider.Message{Role: "user", Content: "question " + string(rune('a'+i))},
			provider.Message{Role: "assistant", Content: "", ToolCalls: []provider.ToolCall{{}}},
			provider.Message{Role: "tool", Content: "out"},
			provider.Message{Role: "user", Content: "[Not done yet: run verify]"},
			provider.Message{Role: "assistant", Content: "<think>hmm</think>answer " + string(rune('a'+i))},
		)
	}
	out := ansi.Strip(historyBlock(msgs, true)(80))
	if strings.Contains(out, "question a") || !strings.Contains(out, "2 earlier exchanges") {
		t.Fatalf("old exchanges must be folded:\n%s", out)
	}
	last := string(rune('a' + historyLimit + 1))
	if !strings.Contains(out, "question "+last) || !strings.Contains(out, "answer "+last) || !strings.Contains(out, "1 tool call") {
		t.Fatalf("latest exchange missing:\n%s", out)
	}
	if strings.Contains(out, "hmm") || strings.Contains(out, "Not done yet") {
		t.Fatalf("reasoning and Kyro's own notes must not show:\n%s", out)
	}
	if historyBlock(nil, true) != nil {
		t.Fatal("no history, no block")
	}
}

// A reply with tool calls keeps its <next> suggestion in the conversation,
// as it came: a reopened session's history shows the reply without it.
func TestHistoryBlockLeavesOutTheSuggestion(t *testing.T) {
	msgs := []provider.Message{
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "Reading it first.\n<next>Now run the tests</next>", ToolCalls: []provider.ToolCall{{ID: "c1", Function: provider.FuncCall{Name: "read_file", Arguments: `{"file_path":"a.go"}`}}}},
		{Role: "tool", ToolCallID: "c1", Content: "package a"},
	}
	out := ansi.Strip(historyBlock(msgs, true)(80))
	if !strings.Contains(out, "Reading it first.") || strings.Contains(out, "next>") || strings.Contains(out, "Now run the tests") {
		t.Fatalf("the reply as shown:\n%s", out)
	}
}
