package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// contextFull is a reply that stops as the conversation fills the context
// window (stop_reason model_context_window_exceeded).
func contextFull(events []string) []string {
	out := append([]string(nil), events...)
	for i, e := range out {
		out[i] = strings.Replace(e, `"stop_reason":"tool_use"`, `"stop_reason":"model_context_window_exceeded"`, 1)
		out[i] = strings.Replace(out[i], `"stop_reason":"end_turn"`, `"stop_reason":"model_context_window_exceeded"`, 1)
	}
	return out
}

// longHistory is an earlier conversation long enough to compact.
func longHistory() []provider.Message {
	var hist []provider.Message
	for i := 0; i < 6; i++ {
		hist = append(hist,
			provider.Message{Role: "user", Content: fmt.Sprintf("question %d: %s", i, strings.Repeat("question ", 2000))},
			provider.Message{Role: "assistant", Content: fmt.Sprintf("answer %d: %s", i, strings.Repeat("answer ", 2000))})
	}
	return hist
}

// noticesOf are the notices a run showed.
func noticesOf(ui *recUI) []string {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []string
	for _, e := range ui.events {
		if e.Kind == EvNotice {
			out = append(out, e.Text)
		}
	}
	return out
}

// lastUserText is the text of a request's last user turn.
func lastUserText(body map[string]any) string {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return ""
	}
	raw, _ := json.Marshal(msgs[len(msgs)-1])
	return string(raw)
}

// A reply that stops as the conversation fills the context window (not at
// the reply's own cap) is no output-limit cut: the conversation is compacted
// at once, the model is told the context window filled and goes on, with no
// word of an output limit or of smaller pieces, and the user is told the
// context was full. A call it cut short is not run, and the model is asked
// for it again. Whole calls before it run first, and the compaction comes
// once they have their results.
func TestClaudeContextFullCompactsAtOnce(t *testing.T) {
	usage := [4]int{900000, 0, 70000, 30000}
	whole := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":900000,"cache_creation_input_tokens":0,"cache_read_input_tokens":70000,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Look first."}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-1"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_glob","name":"glob","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"pattern\":\"*\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_write","name":"write_file","input":{}}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"file_path\":\"a.txt\",\"content\":\"aa"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","delta":{"stop_reason":"model_context_window_exceeded","stop_sequence":null},"usage":{"output_tokens":30000}}`,
		`{"type":"message_stop"}`,
	}
	cases := []struct {
		name   string
		reply  []string
		notice string
		note   string
		ran    bool // the whole call before the cut one ran
	}{
		{"cut call", contextFull(claudeReply("Plan it.", "sig-1", "Writing.", "write_file", `{"file_path":"a.txt","content":"aa`, usage)),
			"The context window was full in the middle of a write_file call; that call was not run. Kyro compacts the conversation and asks for it again.",
			"[Kyro] The conversation filled the context window in the middle of your write_file call, so that call was not run and is not in the conversation. Make it again.", false},
		{"no call", contextFull(claudeReply("Plan it.", "sig-1", "The first half of the answer", "", "", usage)),
			"The context window was full, so the reply was cut off; Kyro compacts the conversation and asks the model to carry on.",
			"[Kyro] The conversation filled the context window while you were writing, so your reply was cut off here. Carry on from where it stopped; do not repeat what you already wrote.", false},
		{"whole call first", whole,
			"The context window was full in the middle of a write_file call; that call was not run. Kyro compacts the conversation and asks for it again.",
			"[Kyro] The conversation filled the context window in the middle of your write_file call, so that call was not run and is not in the conversation. Make it again.", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, bodies := fakeAnthropic(t, tc.reply,
				claudeReply("", "", "SUMMARY-TEXT: the earlier questions were answered.", "", "", [4]int{10, 0, 100, 5}),
				claudeReply("ok", "sig-3", "Done.", "", "", [4]int{10, 0, 100, 5}))
			ui := &recUI{}
			a, root := claudeAgent(t, srv.URL, ui)
			a.LoadMessages(longHistory())
			if err := a.Run(context.Background(), "write a.txt"); err != nil {
				t.Fatal(err)
			}
			notices := noticesOf(ui)
			said := false
			for _, n := range notices {
				said = said || n == tc.notice
				if strings.Contains(n, "output limit") || strings.Contains(n, "smaller pieces") || strings.Contains(n, "cut off (the output limit") {
					t.Errorf("an output-limit notice: %q", n)
				}
			}
			if !said {
				t.Errorf("the notice %q is not among %q", tc.notice, notices)
			}
			got := bodies()
			if len(got) != 3 {
				t.Fatalf("%d requests, want the reply, the compaction and the next step", len(got))
			}
			next := got[2]
			first, _ := json.Marshal(walk(next, "messages", 0))
			if !strings.Contains(string(first), "[Summary of the earlier conversation]") || !strings.Contains(string(first), "SUMMARY-TEXT") {
				t.Fatalf("the next request does not start with the summary: %s", first)
			}
			last := lastUserText(next)
			if !strings.Contains(last, jsonText(tc.note)) {
				t.Errorf("the next request's last turn lacks the note %q:\n%s", tc.note, last)
			}
			sent, _ := json.Marshal(next["messages"])
			for _, bad := range []string{"output limit", "smaller pieces", "toolu_900000write_file", "toolu_write"} {
				if strings.Contains(string(sent), bad) {
					t.Errorf("the next request holds %q", bad)
				}
			}
			for _, m := range a.Messages() {
				for _, tc := range m.ToolCalls {
					if tc.Function.Name == "write_file" {
						t.Errorf("the cut call is in the conversation: %+v", tc)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(root, "a.txt")); err == nil {
				t.Error("the cut call was run")
			}
			// The whole call ran, and the compaction was asked with its
			// result: no call is parted from its result.
			asked, _ := json.Marshal(got[1]["messages"])
			ran := strings.Contains(string(asked), `"tool_use_id":"toolu_glob"`) || strings.Contains(string(asked), "[result of glob]")
			if ran != tc.ran {
				t.Errorf("the compaction was asked with the whole call's result: %v, want %v", ran, tc.ran)
			}
		})
	}
}

// jsonText is s as it reads inside JSON.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}

// A conversation too short to compact that fills the context window three
// times in a row ends the turn, saying so: another try would fill it again.
// It is never taken for three output-limit cuts.
func TestClaudeContextFullThreeTimesStops(t *testing.T) {
	srv, bodies := fakeAnthropic(t, contextFull(claudeReply("Plan.", "sig-1", "A long answer", "", "", [4]int{990000, 0, 0, 10000})))
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	if err := a.Run(context.Background(), "answer"); err != nil {
		t.Fatal(err)
	}
	ask := strings.SplitN(summaryAsk("", ""), ".", 2)[0]
	replies := 0
	for _, b := range bodies() {
		if !strings.Contains(lastUserText(b), ask) {
			replies++
		}
	}
	if replies != 3 {
		t.Fatalf("%d replies asked for, want 3", replies)
	}
	notices := strings.Join(noticesOf(ui), "\n")
	if !strings.Contains(notices, "The context window filled three times in a row, even after compacting; stopped here.") {
		t.Errorf("notices: %s", notices)
	}
	if strings.Contains(notices, "Three replies in a row were cut off") || strings.Contains(notices, "output limit") {
		t.Errorf("taken for output-limit cuts: %s", notices)
	}
	// The second request carried the note, not an output-limit one.
	if last := lastUserText(bodies()[1]); !strings.Contains(last, "filled the context window while you were writing") || strings.Contains(last, "output limit") {
		t.Errorf("the second request's last turn: %s", last)
	}
}
