package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// antPiece is one block of a replayed Claude reply: thinking (text, sig),
// text (text) or a tool call (id, name, args as the partial JSON streamed).
type antPiece struct{ kind, text, sig, id, name, args string }

// claudeBlocks is one reply's events from its blocks, in order, ending with
// stop.
func claudeBlocks(stop string, pieces ...antPiece) []string {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	ev := []string{`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":20,"output_tokens":1}}}`}
	for i, p := range pieces {
		switch p.kind {
		case "thinking":
			ev = append(ev,
				fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":"","signature":""}}`, i),
				fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"thinking_delta","thinking":%s}}`, i, q(p.text)),
				fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"signature_delta","signature":%s}}`, i, q(p.sig)))
		case "text":
			ev = append(ev,
				fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, i),
				fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, i, q(p.text)))
		case "tool":
			ev = append(ev,
				fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%s,"name":%s,"input":{}}}`, i, q(p.id), q(p.name)),
				fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, i, q(p.args)))
		}
		ev = append(ev, fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
	}
	return append(ev,
		fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%s,"stop_sequence":null},"usage":{"output_tokens":30}}`, q(stop)),
		`{"type":"message_stop"}`)
}

// blockList is a turn's content as "type:text|signature" items, in order.
func blockList(turn any) string {
	var out []string
	l, _ := walk(turn, "content").([]any)
	for _, b := range l {
		item := fmt.Sprint(walk(b, "type"))
		switch item {
		case "thinking":
			item += ":" + fmt.Sprint(walk(b, "signature"))
		case "text":
			item += ":" + fmt.Sprint(walk(b, "text"))
		case "tool_use":
			raw, _ := json.Marshal(walk(b, "input"))
			item += ":" + fmt.Sprint(walk(b, "name")) + " " + string(raw)
		}
		out = append(out, item)
	}
	return strings.Join(out, " | ")
}

// A suggestion written in a text block that a later thinking block follows
// stays in that block: the reply goes back with its blocks in the order they
// came, each text in front of a signed block unchanged, and nothing written
// after the later thinking moves in front of it. A suggestion at the end of
// the reply's last text block, with no thinking after it, is taken out and
// offered.
func TestClaudeSuggestionInFrontOfThinking(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		claudeBlocks("end_turn",
			antPiece{kind: "thinking", text: "Answer it.", sig: "sig-1"},
			antPiece{kind: "text", text: "It is 4. <next>ask another sum</next>"},
			antPiece{kind: "thinking", text: "Add a caveat.", sig: "sig-2"},
			antPiece{kind: "text", text: "Integer arithmetic only."}),
		claudeBlocks("end_turn",
			antPiece{kind: "thinking", text: "Explain.", sig: "sig-3"},
			antPiece{kind: "text", text: "Because 2 and 2 make 4."},
			antPiece{kind: "thinking", text: "Offer more.", sig: "sig-4"},
			antPiece{kind: "text", text: "Done. <next>run the tests</next>"}),
		claudeBlocks("end_turn", antPiece{kind: "thinking", text: "Ok.", sig: "sig-5"}, antPiece{kind: "text", text: "Ok."}),
	)
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	for _, in := range []string{"what is 2+2?", "why?", "thanks"} {
		if err := a.Run(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	got := bodies()
	if len(got) != 3 {
		t.Fatalf("%d calls", len(got))
	}
	msgs := walk(got[2], "messages").([]any)
	want := "thinking:sig-1 | text:It is 4. <next>ask another sum</next> | thinking:sig-2 | text:Integer arithmetic only."
	if s := blockList(msgs[1]); s != want {
		t.Errorf("first reply sent back:\n got %s\nwant %s", s, want)
	}
	want = "thinking:sig-3 | text:Because 2 and 2 make 4. | thinking:sig-4 | text:Done."
	if s := blockList(msgs[3]); s != want {
		t.Errorf("second reply sent back:\n got %s\nwant %s", s, want)
	}
	var offered []string
	shown := ""
	for _, e := range ui.events {
		if e.Kind == EvTurnEnd && e.Sub == "" {
			offered = append(offered, e.Suggest)
		}
		if e.Kind == EvText && e.Sub == "" {
			shown += e.Text
		}
	}
	if len(offered) != 3 || offered[0] != "ask another sum" || offered[1] != "run the tests" {
		t.Errorf("offered: %q", offered)
	}
	if strings.Contains(shown, "<next>") || strings.Contains(shown, "ask another sum") {
		t.Errorf("a suggestion reached the screen: %q", shown)
	}
}

// A call whose input streamed as JSON the model got wrong (a raw line break
// in a string) runs as Kyro mends it, and goes back to Anthropic as that same
// object, never as an empty one. A call whose input cannot be mended is not
// run: it goes back with no arguments, and its result says what came.
func TestClaudeMendedInputGoesBack(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		claudeBlocks("tool_use",
			antPiece{kind: "thinking", text: "Write it.", sig: "sig-1"},
			antPiece{kind: "text", text: "Writing a.txt."},
			antPiece{kind: "tool", id: "toolu_01", name: "write_file", args: "{\"file_path\":\"a.txt\",\"content\":\"line1\nline2\"}"},
			antPiece{kind: "tool", id: "toolu_02", name: "write_file", args: `{"file_path":"b.txt","content":"x"`}),
		claudeBlocks("end_turn", antPiece{kind: "thinking", text: "Done.", sig: "sig-2"}, antPiece{kind: "text", text: "Wrote a.txt."}),
	)
	a, root := claudeAgent(t, srv.URL, &recUI{})
	if err := a.Run(context.Background(), "write the files"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(b) != "line1\nline2" {
		t.Fatalf("a.txt: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); err == nil {
		t.Fatal("a call whose input is not JSON ran")
	}
	got := bodies()
	if len(got) != 2 {
		t.Fatalf("%d calls", len(got))
	}
	msgs := walk(got[1], "messages").([]any)
	want := `thinking:sig-1 | text:Writing a.txt. | tool_use:write_file {"content":"line1\nline2","file_path":"a.txt"} | tool_use:write_file {}`
	if s := blockList(msgs[1]); s != want {
		t.Errorf("reply sent back:\n got %s\nwant %s", s, want)
	}
	second, _ := json.Marshal(walk(msgs, 2, "content", 1))
	if walk(msgs, 2, "content", 1, "tool_use_id") != "toolu_02" || !strings.Contains(string(second), `INVALID_JSON`) ||
		!strings.Contains(string(second), `{\\\"file_path\\\":\\\"b.txt\\\",\\\"content\\\":\\\"x\\\"`) || !strings.Contains(string(second), "not run") {
		t.Errorf("the result of the call not run: %s", second)
	}
	// The session keeps the call as it ran, so kyro -c sends the same.
	for _, m := range a.Messages() {
		if len(m.ToolCalls) == 2 && m.ToolCalls[0].Function.Arguments != `{"content":"line1\nline2","file_path":"a.txt"}` {
			t.Errorf("kept call: %s", m.ToolCalls[0].Function.Arguments)
		}
	}
}

// Claude's calls are always tool_use blocks: Qwen's tags written in its
// words are words. They reach the screen, with or without a call in the
// same reply, and a reply cut off at the output limit is kept whole, with no
// word of a call cut short.
func TestClaudeTagWordsAreWords(t *testing.T) {
	said := "qwen.go reads each <tool_call> block the local engine writes; next I open it to check the parser."
	plain := "The <function=name> form is what the parser reads."
	cut := "The parser looks for <function=name> forms and"
	srv, bodies := fakeAnthropic(t,
		claudeBlocks("tool_use",
			antPiece{kind: "thinking", text: "Look.", sig: "sig-1"},
			antPiece{kind: "text", text: said},
			antPiece{kind: "tool", id: "toolu_01", name: "read_file", args: `{"file_path":"x.txt"}`}),
		claudeBlocks("end_turn", antPiece{kind: "thinking", text: "Done.", sig: "sig-2"}, antPiece{kind: "text", text: plain}),
		claudeBlocks("max_tokens", antPiece{kind: "thinking", text: "Think.", sig: "sig-3"}, antPiece{kind: "text", text: cut}),
		claudeBlocks("end_turn", antPiece{kind: "thinking", text: "Go on.", sig: "sig-4"}, antPiece{kind: "text", text: " that is all."}),
	)
	ui := &recUI{}
	a, root := claudeAgent(t, srv.URL, ui)
	os.WriteFile(filepath.Join(root, "x.txt"), []byte("x\n"), 0o644)
	if err := a.Run(context.Background(), "explain"); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "and the parser?"); err != nil {
		t.Fatal(err)
	}
	shown := ""
	for _, e := range ui.events {
		if e.Kind == EvText && e.Sub == "" {
			shown += e.Text
		}
		if e.Kind == EvNotice && (strings.Contains(e.Text, "call") || strings.Contains(e.Text, "smaller pieces")) {
			t.Errorf("notice: %s", e.Text)
		}
	}
	for _, s := range []string{said, plain, cut} {
		if !strings.Contains(shown, s) {
			t.Errorf("not shown: %q\nscreen: %q", s, shown)
		}
	}
	got := bodies()
	if len(got) != 4 {
		t.Fatalf("%d calls", len(got))
	}
	msgs := walk(got[3], "messages").([]any)
	last := msgs[len(msgs)-2]
	if s := blockList(last); s != "thinking:sig-3 | text:"+cut {
		t.Errorf("cut reply sent back: %s", s)
	}
	note, _ := json.Marshal(msgs[len(msgs)-1])
	if strings.Contains(string(note), "smaller pieces") || !strings.Contains(string(note), "output limit") {
		t.Errorf("note after the cut reply: %s", note)
	}
	if s := blockList(msgs[1]); s != `thinking:sig-1 | text:`+said+` | tool_use:read_file {"file_path":"x.txt"}` {
		t.Errorf("reply with a call sent back: %s", s)
	}
}

// Claude's replies are not watched for loops: they end at the max_tokens
// sent with the request. Reasoning and words that repeat one block many
// times (a table of the same rows) go through whole, in one request, with
// no notice and nothing cut from what the conversation keeps.
func TestClaudeRepeatedBlocksAreNotStopped(t *testing.T) {
	thought := strings.Repeat("Check the next row of the table.\n", 600)
	rows := "Here is the table:\n" + strings.Repeat("| row | 1 | 2 | 3 | <tool_call> |\n", 600)
	srv, bodies := fakeAnthropic(t,
		claudeBlocks("end_turn", antPiece{kind: "thinking", text: thought, sig: "sig-1"}, antPiece{kind: "text", text: rows}),
	)
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	if err := a.Run(context.Background(), "write the table"); err != nil {
		t.Fatal(err)
	}
	if n := len(bodies()); n != 1 {
		t.Fatalf("stopped and asked again: %d requests", n)
	}
	shown := ""
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "repeating") {
			t.Errorf("notice: %s", e.Text)
		}
		if e.Kind == EvText && e.Sub == "" {
			shown += e.Text
		}
	}
	if strings.Count(shown, "| row |") != 600 {
		t.Errorf("rows shown: %d", strings.Count(shown, "| row |"))
	}
	kept := false
	for _, m := range a.Messages() {
		if m.Role == "assistant" {
			s, _ := m.Content.(string)
			kept = strings.Count(s, "| row |") == 600 && strings.Count(m.ReasoningContent, "Check the next row") == 600
		}
	}
	if !kept {
		t.Error("the reply is not kept whole")
	}
}
