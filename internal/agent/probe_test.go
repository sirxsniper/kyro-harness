package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// FirstReply costs one model call and runs none of the reply's calls: the
// file the reply writes is not written, the turn stops there, and the
// reply stays out of the conversation. The seeded conversation goes out as
// it was given, with the prompt after it.
func TestFirstReplyRunsNoCall(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		"Writing it.\n" + call("write_file", map[string]string{"file_path": "x.txt", "content": "no"}),
		"A second reply must never be asked for.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	seed := []provider.Message{
		{Role: "user", Content: "start the server"},
		{Role: "assistant", Content: "", ToolCalls: []provider.ToolCall{{ID: "call_1", Type: "function", Function: provider.FuncCall{Name: "run_shell_command", Arguments: `{"command":"npm run dev","is_background":true}`}}}},
		{Role: "tool", ToolCallID: "call_1", Name: "run_shell_command", Content: "Started background job 3 (running)."},
		{Role: "assistant", Content: "It runs as job 3."},
	}
	a.SeedMessages(seed)
	res, err := a.FirstReply(context.Background(), "write x.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 {
		t.Fatalf("%d model calls, want 1", len(seen))
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "write_file" || !WroteCallAsText(res) {
		t.Fatalf("reply: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err == nil {
		t.Fatal("the reply's call ran")
	}
	sent := seen[0]
	if len(sent) < 6 || sent[0].Role != "system" || fmt.Sprint(sent[1].Content) != "start the server" || sent[3].ToolCallID != "call_1" {
		t.Fatalf("sent: %+v", sent)
	}
	if last := sent[len(sent)-1]; last.Role != "user" || !strings.Contains(fmt.Sprint(last.Content), "write x.txt") {
		t.Fatalf("last message sent: %+v", last)
	}
	if n := len(a.Messages()); n != len(seed)+1 {
		t.Fatalf("the conversation has %d messages, want the seed and the prompt (%d)", n, len(seed)+1)
	}

	// The prompt's turn told today's date, as a session's first turn does.
	if !strings.Contains(fmt.Sprint(sent[len(sent)-1].Content), "[Kyro] Today is ") {
		t.Fatalf("no date with the prompt: %v", sent[len(sent)-1].Content)
	}

	// With no prompt, the conversation goes as it stands, with the notes of
	// a turn's first step after the last result: today's date.
	seen = nil
	a2, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a2.SeedMessages(seed[:3])
	if _, err := a2.FirstReply(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || len(seen[0]) != 4 || seen[0][3].Role != "tool" {
		t.Fatalf("sent without a prompt: %+v", seen)
	}
	if c := fmt.Sprint(seen[0][3].Content); !strings.HasPrefix(c, "Started background job 3 (running).") || !strings.Contains(c, "[Kyro] Today is ") {
		t.Fatalf("the last result sent without a prompt: %q", c)
	}
}

// A reply is a call written as text when its calls were read from its
// words, or when, with no call, it ends in one.
func TestWroteCallAsText(t *testing.T) {
	native := &provider.Result{ToolCalls: []provider.ToolCall{{ID: "1", Function: provider.FuncCall{Name: "glob"}}}}
	if WroteCallAsText(native) || WroteCallAsText(nil) || WroteCallAsText(&provider.Result{Content: "Done."}) {
		t.Fatal("a native call or plain words taken for a call written as text")
	}
	if !WroteCallAsText(&provider.Result{Content: "Reading it.\n" + call("read_file", map[string]string{"file_path": "a.go"})}) {
		t.Fatal("a reply ending in a call written as text")
	}
	if !WroteCallAsText(&provider.Result{Reasoning: call("read_file", map[string]string{"file_path": "a.go"})}) {
		t.Fatal("a call at the end of the thinking of an empty reply")
	}
	if !AnnouncesWork("I'll start by exploring the project. Let me check the files.") || AnnouncesWork("Say the word and I'll commit.") {
		t.Fatal("AnnouncesWork")
	}
}
