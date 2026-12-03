package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// A cache breakpoint finds an entry written before at most 20 positions back
// (a run of tool_use blocks, or of tool_result blocks, is one position). A
// long reply whose calls each come after a thinking block gets breakpoints
// of its own, so the next request still reads the previous one's entry.

// longReply is a reply of n calls, each after a signed thinking block (a
// progress note), after the reply's first reasoning, then the n results.
func longReply(n int) []Message {
	a := Message{Role: "assistant", Blocks: []Block{{Type: BlockThinking, Text: "plan", Signature: "sig-r"}}}
	var results []Message
	for k := 0; k < n; k++ {
		id := fmt.Sprintf("toolu_%02d", k)
		a.Blocks = append(a.Blocks, Block{Type: BlockThinking, Text: fmt.Sprintf("Reading f%d.", k), Signature: fmt.Sprintf("sig-%d", k)}, Block{Type: BlockToolUse, ID: id})
		a.ToolCalls = append(a.ToolCalls, ToolCall{ID: id, Type: "function", Function: FuncCall{Name: "read_file", Arguments: fmt.Sprintf(`{"path":"f%d.txt"}`, k)}})
		results = append(results, Message{Role: "tool", ToolCallID: id, Name: "read_file", Content: "line"})
	}
	return append([]Message{a}, results...)
}

// sentBlocks are the message blocks of a request body, in order.
func sentBlocks(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range get(body, "messages").([]any) {
		for _, b := range get(m, "content").([]any) {
			out = append(out, b.(map[string]any))
		}
	}
	return out
}

// lookback counts the positions after block from up to block to, as the
// cache does.
func lookback(blocks []map[string]any, from, to int) int {
	n, prev := 0, blocks[from]["type"]
	for _, b := range blocks[from+1 : to+1] {
		typ := b["type"]
		if typ != prev || typ != "tool_use" && typ != "tool_result" {
			n++
		}
		prev = typ
	}
	return n
}

// marked are the indexes of the blocks that carry cache_control.
func marked(blocks []map[string]any) []int {
	var out []int
	for i, b := range blocks {
		if b["cache_control"] != nil {
			out = append(out, i)
		}
	}
	return out
}

// breakpoints counts a request's cache points: the top-level one, the
// system prompt's and the message blocks'.
func breakpoints(t *testing.T, body map[string]any) int {
	n := len(marked(sentBlocks(t, body)))
	if body["cache_control"] != nil {
		n++
	}
	for _, s := range get(body, "system").([]any) {
		if get(s, "cache_control") != nil {
			n++
		}
	}
	return n
}

// requests sends the conversation before the reply, then the one with the
// reply and its results, and returns both bodies.
func requests(t *testing.T, before, after []Message) (prev, next map[string]any) {
	t.Helper()
	f := newAntFake(t, antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...))
	c := f.client()
	for _, msgs := range [][]Message{before, after} {
		if _, err := c.Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: msgs}, nil); err != nil {
			t.Fatal(err)
		}
	}
	reqs := f.messages()
	return reqs[0].Body, reqs[1].Body
}

func TestAnthropicLongReplyStaysInCacheReach(t *testing.T) {
	before := []Message{{Role: "system", Content: "You are Kyro."}, {Role: "user", Content: "read f0.txt to f9.txt"}}
	prev, next := requests(t, before, append(append([]Message{}, before...), longReply(10)...))
	pb, nb := sentBlocks(t, prev), sentBlocks(t, next)
	end := len(pb) - 1 // the previous request's cache point: its last block
	if n := lookback(nb, end, len(nb)-1); n <= 20 {
		t.Fatalf("the reply adds %d positions; the case needs more than 20", n)
	}
	m := marked(nb)
	if len(m) != 1 {
		t.Fatalf("breakpoints in the messages at %v, want one", m)
	}
	if n := lookback(nb, end, m[0]); n > antLookbackStep {
		t.Errorf("the breakpoint is %d positions after the previous request's last block", n)
	}
	if n := lookback(nb, m[0], len(nb)-1); n > 20 {
		t.Errorf("the top-level breakpoint is %d positions after the reply's", n)
	}
	if typ := nb[m[0]]["type"]; typ != "tool_use" {
		t.Errorf("the breakpoint is on a %v block", typ)
	}
	if get(nb[m[0]], "cache_control", "type") != "ephemeral" || get(nb[m[0]], "cache_control", "ttl") != nil {
		t.Errorf("not the top-level breakpoint's lifetime: %v", nb[m[0]]["cache_control"])
	}
	if breakpoints(t, next) > 4 {
		t.Errorf("%d breakpoints", breakpoints(t, next))
	}
	// The previous request had none of its own, and its blocks go again
	// unchanged.
	if len(marked(pb)) != 0 {
		t.Errorf("a short conversation got breakpoints at %v", marked(pb))
	}
	a, _ := json.Marshal(pb)
	b, _ := json.Marshal(nb[:len(pb)])
	if string(a) != string(b) {
		t.Errorf("the conversation before the reply changed:\n%s\n%s", a, b)
	}
}

// A short reply needs none: the top-level breakpoint reaches the previous
// entry.
func TestAnthropicShortReplyNoExtraBreakpoints(t *testing.T) {
	before := []Message{{Role: "user", Content: "read them"}}
	_, next := requests(t, before, append(append([]Message{}, before...), longReply(6)...))
	if m := marked(sentBlocks(t, next)); len(m) != 0 {
		t.Errorf("breakpoints at %v", m)
	}
	// Parallel calls in a run are one position, however many.
	msgs := append([]Message{}, before...)
	a := Message{Role: "assistant", Blocks: []Block{{Type: BlockThinking, Text: "plan", Signature: "s"}}}
	for k := 0; k < 40; k++ {
		id := fmt.Sprintf("toolu_%02d", k)
		a.Blocks = append(a.Blocks, Block{Type: BlockToolUse, ID: id})
		a.ToolCalls = append(a.ToolCalls, ToolCall{ID: id, Function: FuncCall{Name: "read_file", Arguments: `{}`}})
	}
	msgs = append(msgs, a)
	for _, tc := range a.ToolCalls {
		msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Content: "x"})
	}
	_, next = requests(t, before, msgs)
	if m := marked(sentBlocks(t, next)); len(m) != 0 {
		t.Errorf("parallel calls: breakpoints at %v", m)
	}
}

// A longer reply gets one every antLookbackStep positions, never more than
// the two a request has left, and never on a thinking block.
func TestAnthropicVeryLongReplyBreakpoints(t *testing.T) {
	before := []Message{{Role: "system", Content: "You are Kyro."}, {Role: "user", Content: "read them"}}
	prev, next := requests(t, before, append(append([]Message{}, before...), longReply(40)...))
	end := len(sentBlocks(t, prev)) - 1
	nb := sentBlocks(t, next)
	m := marked(nb)
	if len(m) != antLookbackMarks {
		t.Fatalf("breakpoints at %v", m)
	}
	if lookback(nb, end, m[0]) > antLookbackStep || lookback(nb, m[0], m[1]) > antLookbackStep {
		t.Errorf("breakpoints too far apart: %v", m)
	}
	for _, i := range m {
		if typ := nb[i]["type"]; typ == "thinking" || typ == "redacted_thinking" {
			t.Errorf("a breakpoint on a %v block", typ)
		}
	}
	if n := breakpoints(t, next); n != 4 {
		t.Errorf("%d breakpoints, want 4", n)
	}
}

// After a paused turn the reply goes on in the same assistant turn: the
// count starts where the previous request ended, after the paused part.
func TestAnthropicLookbackAfterPause(t *testing.T) {
	paused := Message{Role: "assistant", Content: "Working.", Blocks: []Block{{Type: BlockThinking, Text: "a", Signature: "s"}, {Type: BlockText, Text: "Working."}}}
	before := []Message{{Role: "user", Content: "read them"}, paused}
	prev, next := requests(t, before, append(append([]Message{}, before...), longReply(10)...))
	end := len(sentBlocks(t, prev)) - 1
	nb := sentBlocks(t, next)
	m := marked(nb)
	if len(m) != 1 || m[0] <= end || lookback(nb, end, m[0]) > antLookbackStep {
		t.Errorf("previous end at %d, breakpoints at %v", end, m)
	}

	// A conversation that starts with a reply gets a first user turn; the
	// count still starts at the reply.
	_, out := antMessages(longReply(10), false)
	raw, _ := json.Marshal(out)
	var body []any
	json.Unmarshal(raw, &body)
	nb = sentBlocks(t, map[string]any{"messages": body})
	m = marked(nb)
	if len(m) != 1 || lookback(nb, 0, m[0]) > antLookbackStep || get(nb[0], "text") != "[Kyro] The conversation continues." {
		t.Errorf("breakpoints at %v", m)
	}
}
