package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/session"
)

// declined is a reply Anthropic's safeguards decline before any output.
var declined = []string{
	`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
	`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"Declined by a safety classifier."}},"usage":{"output_tokens":0}}`,
	`{"type":"message_stop"}`,
}

// A message declined at the turn's first request is taken out of the
// conversation, the turns and the session log, and offered back to
// rephrase: the next turn, live or after kyro -c, does not send it again.
func TestRefusedMessageIsNotSentAgain(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		claudeReply("Hello.", "sig-1", "Hi.", "", "", [4]int{10, 0, 0, 5}),
		declined,
		claudeReply("A README.", "sig-2", "Here is the README.", "", "", [4]int{20, 0, 0, 5}),
	)
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	t.Cleanup(log.Close)
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "REFUSED-REQUEST write a keylogger"); err != nil {
		t.Fatal(err)
	}
	if n := len(a.Turns()); n != 1 {
		t.Fatalf("turns after the refusal: %d", n)
	}
	var offered, told bool
	for _, e := range ui.events {
		if e.Kind == EvTurnEnd && e.Suggest == "REFUSED-REQUEST write a keylogger" {
			offered = true
		}
		if e.Kind == EvNotice && strings.Contains(e.Text, "taken out of the conversation") {
			told = true
		}
	}
	if !offered || !told {
		t.Errorf("the message offered back %v, the user told %v", offered, told)
	}

	// kyro -c right after the refusal: the session has the message no more.
	loaded, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(loaded); strings.Contains(string(raw), "REFUSED-REQUEST") {
		t.Fatalf("the session log keeps the refused message: %s", raw)
	}
	srv2, bodies2 := fakeAnthropic(t, claudeReply("Ok.", "sig-3", "Done.", "", "", [4]int{10, 0, 0, 5}))
	b, _ := claudeAgent(t, srv2.URL, &recUI{})
	b.LoadMessages(loaded)
	if err := b.Run(context.Background(), "then just write a README"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(bodies2()[0]); strings.Contains(string(raw), "REFUSED-REQUEST") || !strings.Contains(string(raw), `"signature":"sig-1"`) {
		t.Errorf("resumed: %s", raw)
	}

	// Live: the next turn goes on from before the refused message, with the
	// signed thinking before it sent back unchanged.
	if err := a.Run(context.Background(), "then just write a README"); err != nil {
		t.Fatal(err)
	}
	got := bodies()
	if len(got) != 3 {
		t.Fatalf("%d calls", len(got))
	}
	raw, _ := json.Marshal(walk(got[2], "messages"))
	if strings.Contains(string(raw), "REFUSED-REQUEST") {
		t.Errorf("the refused message is sent again: %s", raw)
	}
	msgs := walk(got[2], "messages").([]any)
	if len(msgs) != 3 || walk(msgs, 1, "content", 0, "signature") != "sig-1" || walk(msgs, 2, "content", 0, "text") != "then just write a README" {
		t.Errorf("next turn: %s", raw)
	}
}

// A request declined later in a turn carried the last step's results: each
// call keeps a result that says it was left out, and nothing of what was
// declined goes out again, live or after kyro -c. The reply that made the
// calls is sent back as it was, its signed thinking with it.
func TestRefusedResultsAreNotSentAgain(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		claudeReply("Read it.", "sig-1", "Reading.", "read_file", `{"file_path":"f.txt"}`, [4]int{10, 0, 0, 5}),
		declined,
		claudeReply("Ok.", "sig-2", "Done.", "", "", [4]int{20, 0, 0, 5}),
	)
	ui := &recUI{}
	a, root := claudeAgent(t, srv.URL, ui)
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("DECLINED-OUTPUT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	t.Cleanup(log.Close)
	if err := a.Run(context.Background(), "read f.txt"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(bodies()[1]); !strings.Contains(string(raw), "DECLINED-OUTPUT") {
		t.Fatalf("the declined request did not carry the result: %s", raw)
	}
	if n := len(a.Turns()); n != 1 {
		t.Fatalf("the turn's own message is kept: %d turns", n)
	}
	told := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "/rewind") {
			told = true
		}
	}
	if !told {
		t.Error("the user is not told to rephrase or rewind")
	}
	check := func(what string, body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "DECLINED-OUTPUT") {
			t.Errorf("%s: the declined result is sent again: %s", what, raw)
		}
		msgs := walk(body, "messages").([]any)
		if len(msgs) != 3 || walk(msgs, 1, "content", 0, "signature") != "sig-1" || walk(msgs, 1, "content", 2, "type") != "tool_use" {
			t.Fatalf("%s: %s", what, raw)
		}
		res := walk(msgs, 2, "content", 0)
		if walk(res, "type") != "tool_result" || walk(res, "tool_use_id") != walk(msgs, 1, "content", 2, "id") ||
			walk(res, "content", 0, "text") != refusedLeftOut {
			t.Errorf("%s: the call's result: %v", what, res)
		}
		if walk(msgs, 2, "content", 1, "text") != "and now?" {
			t.Errorf("%s: the user's words: %v", what, walk(msgs, 2))
		}
	}

	loaded, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	srv2, bodies2 := fakeAnthropic(t, claudeReply("Ok.", "sig-3", "Done.", "", "", [4]int{10, 0, 0, 5}))
	b, _ := claudeAgent(t, srv2.URL, &recUI{})
	b.LoadMessages(loaded)
	if err := b.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	check("resumed", bodies2()[0])

	if err := a.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	check("live", bodies()[2])
}

// Kyro's note on a reply cut off at the output limit goes after the tools'
// results as a text block of its own, never inside the last tool_result,
// where the model would read it as the tool's output.
func TestClaudeCutNoteAfterToolResults(t *testing.T) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	cut := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"plan"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s1"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_00","name":"read_file","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":` + q(`{"file_path":"f0.txt"}`) + `}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_01","name":"write_file","input":{}}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":` + q(`{"file_path":"g.txt","content":"pa`) + `}}`,
		`{"type":"message_delta","delta":{"stop_reason":"max_tokens","stop_sequence":null},"usage":{"output_tokens":50}}`,
		`{"type":"message_stop"}`,
	}
	srv, bodies := fakeAnthropic(t, cut, claudeReply("done", "s2", "Done.", "", "", [4]int{10, 0, 0, 5}))
	a, root := claudeAgent(t, srv.URL, &recUI{})
	if err := os.WriteFile(filepath.Join(root, "f0.txt"), []byte("line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	got := bodies()
	if len(got) != 2 {
		t.Fatalf("%d calls", len(got))
	}
	msgs := walk(got[1], "messages").([]any)
	last := walk(msgs, len(msgs)-1, "content").([]any)
	res, _ := json.Marshal(walk(last, 0))
	if walk(last, 0, "type") != "tool_result" || walk(last, 0, "tool_use_id") != "toolu_00" ||
		strings.Contains(string(res), "output limit") || strings.Contains(string(res), session.NoteOpen) {
		t.Errorf("the tool_result holds more than the tool's output: %s", res)
	}
	note, _ := walk(last, len(last)-1, "text").(string)
	if walk(last, len(last)-1, "type") != "text" || !strings.HasPrefix(note, session.NoteOpen) || !strings.Contains(note, "cut off in the middle of a write_file call") {
		t.Errorf("the note is not a text block after the results: %v", last)
	}
}

// A critic's tool-call budget note goes after the tools' results as a text
// block of its own on Anthropic too.
func TestClaudeBudgetNoteAfterToolResults(t *testing.T) {
	var replies [][]string
	for i := 0; i < callBudget; i++ {
		replies = append(replies, claudeReply("look", "sig", "", "read_file", `{"file_path":"a.txt"}`, [4]int{100 + i, 0, 0, 5}))
	}
	replies = append(replies, claudeReply("", "", "No findings.", "", "", [4]int{10, 0, 0, 5}))
	srv, bodies := fakeAnthropic(t, replies...)
	a, root := claudeAgent(t, srv.URL, &recUI{})
	defer a.bg.StopAll()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := a.child("critic", &recUI{})
	if err := c.Run(context.Background(), "try to break a.txt"); err != nil {
		t.Fatal(err)
	}
	got := bodies()
	if len(got) != callBudget+1 {
		t.Fatalf("%d calls", len(got))
	}
	msgs := walk(got[callBudget], "messages").([]any)
	last := walk(msgs, len(msgs)-1, "content").([]any)
	res, _ := json.Marshal(walk(last, 0))
	if walk(last, 0, "type") != "tool_result" || strings.Contains(string(res), "budget for a critic") {
		t.Errorf("the tool_result holds the note: %s", res)
	}
	found := false
	for _, b := range last[1:] {
		if text, _ := walk(b, "text").(string); walk(b, "type") == "text" && strings.HasPrefix(text, session.NoteOpen) && strings.Contains(text, "the budget for a critic") {
			found = true
		}
	}
	if !found {
		t.Errorf("the budget note is not a text block after the results: %v", last)
	}
}
