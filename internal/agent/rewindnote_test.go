package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// fakeNoter answers turns with "Done." and a note request with note,
// keeping every request whole. With block, the note request waits until
// its client goes away.
func fakeNoter(note string, block bool, bodies *[]map[string]json.RawMessage) *httptest.Server {
	var mu sync.Mutex
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]json.RawMessage
		json.Unmarshal(raw, &body)
		var msgs []provider.Message
		json.Unmarshal(body["messages"], &msgs)
		mu.Lock()
		*bodies = append(*bodies, body)
		mu.Unlock()
		reply := "Done."
		if strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "short note for yourself") {
			if block {
				<-r.Context().Done()
				return
			}
			reply = note
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":20}}\n\n", len(raw)*10/35)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
}

func noterAgent(t *testing.T, srvURL string) (*Agent, *recUI) {
	ui := &recUI{}
	a, _ := newTestAgent(t, srvURL, permission.Full, ui, true)
	for _, s := range []string{"first", "try the cache fix", "now try the lock"} {
		if err := a.Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	return a, ui
}

// The note is one call on the conversation exactly as last sent, with the
// ask after it, so the server reads only the ask; it names the message
// the rewind goes back to and asks for what was tried, learned and failed.
func TestRewindNoteAsksOnTheCachedConversation(t *testing.T) {
	var bodies []map[string]json.RawMessage
	srv := fakeNoter("Tried: the cache fix. Learned: the lock is held twice. Failed: the cache fix, the bug is in the lock.", false, &bodies)
	defer srv.Close()
	a, ui := noterAgent(t, srv.URL)
	before := a.Messages()
	turns := len(bodies)
	note, err := a.RewindNote(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "the lock is held twice") {
		t.Fatalf("note: %q", note)
	}
	if len(bodies) != turns+1 {
		t.Fatalf("want one call for the note, got %d", len(bodies)-turns)
	}
	if len(a.Messages()) != len(before) || len(a.Turns()) != 3 {
		t.Fatal("writing the note must change nothing")
	}
	var prev, ask []json.RawMessage
	json.Unmarshal(bodies[turns-1]["messages"], &prev)
	json.Unmarshal(bodies[turns]["messages"], &ask)
	if len(ask) != len(before)+2 { // the system prompt, the conversation, the ask
		t.Fatalf("note request has %d messages for a conversation of %d", len(ask), len(before))
	}
	for i := range prev {
		if string(prev[i]) != string(ask[i]) {
			t.Fatalf("message %d differs from what was last sent:\n%s\n%s", i, prev[i], ask[i])
		}
	}
	if string(bodies[turns]["tools"]) != string(bodies[turns-1]["tools"]) {
		t.Fatal("the note request must send the same tools, or the server reads everything again")
	}
	var last provider.Message
	json.Unmarshal(ask[len(ask)-1], &last)
	s := fmt.Sprint(last.Content)
	for _, want := range []string{`"try the cache fix"`, "what was tried", "what was learned", "what failed", "300 words", "Do not call tools"} {
		if !strings.Contains(s, want) {
			t.Fatalf("the ask misses %q: %s", want, s)
		}
	}
	progress := false
	for _, e := range ui.events {
		progress = progress || e.Kind == EvCompactProgress
	}
	if !progress {
		t.Fatal("the screen must be told how far the note has come")
	}
}

// The rewind with a note cuts the conversation as a rewind does and puts
// the note after the cut as Kyro's own note; it is not a turn, so the next
// message is the next turn, and the session log keeps it for kyro -c.
func TestRewindWithNotePutsTheNoteAfterTheCut(t *testing.T) {
	var bodies []map[string]json.RawMessage
	srv := fakeNoter("unused", false, &bodies)
	defer srv.Close()
	a, _ := noterAgent(t, srv.URL)
	msg, err := a.RewindWithNote(1, false, "Failed: the cache fix; the bug is in the lock.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "conversation is back to before that message") || !strings.Contains(msg, "a note of what was tried is kept") {
		t.Fatalf("message %q", msg)
	}
	msgs := a.Messages()
	if len(msgs) != 3 || noToday(fmt.Sprint(msgs[0].Content)) != "first" {
		t.Fatalf("cut at the wrong place: %+v", msgs)
	}
	s, _ := msgs[2].Content.(string)
	if !strings.HasPrefix(s, "[Kyro] The user went back to before their message \"try the cache fix\"") ||
		!strings.Contains(s, "Files changed after it were kept") || !strings.HasSuffix(s, "Failed: the cache fix; the bug is in the lock.") {
		t.Fatalf("note: %q", s)
	}
	if strings.Count(noToday(fmt.Sprint(msgs)), "[Kyro]") != 1 {
		t.Fatalf("one note only: %+v", msgs)
	}
	if n := len(a.Turns()); n != 1 {
		t.Fatalf("want 1 turn left, got %d", n)
	}
	if got := turnsFrom(msgs); len(got) != 1 {
		t.Fatalf("the note must not read as a turn on resume: %+v", got)
	}
	if err := a.Run(context.Background(), "try the lock"); err != nil {
		t.Fatal(err)
	}
	if tt := a.Turns(); len(tt) != 2 || tt[1].Msg != 3 {
		t.Fatalf("new turn: %+v", tt)
	}
	// An empty note rewinds as a plain rewind does.
	if msg, err := a.RewindWithNote(1, false, " "); err != nil || strings.Contains(msg, "note") {
		t.Fatalf("plain rewind: %q %v", msg, err)
	}
	if s, _ := a.Messages()[len(a.Messages())-1].Content.(string); !strings.HasPrefix(s, "[Kyro] The user went back to this point") {
		t.Fatalf("plain note: %q", s)
	}
}

// Stopping the note leaves everything as it was, and quickly.
func TestRewindNoteStops(t *testing.T) {
	var bodies []map[string]json.RawMessage
	srv := fakeNoter("", true, &bodies)
	defer srv.Close()
	a, _ := noterAgent(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := a.RewindNote(ctx, 1)
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil || !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("want the call stopped, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the note did not stop")
	}
	if len(a.Turns()) != 3 {
		t.Fatal("a stopped note changes nothing")
	}
}

// An empty reply is no note; a declined one says why; a turn that cannot
// be cut back is said at once, without a call.
func TestRewindNoteFailures(t *testing.T) {
	var bodies []map[string]json.RawMessage
	srv := fakeNoter("   ", false, &bodies)
	defer srv.Close()
	a, _ := noterAgent(t, srv.URL)
	if _, err := a.RewindNote(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty note: %v", err)
	}
	if _, err := a.RewindNote(context.Background(), 7); err == nil {
		t.Fatal("a turn that is not there")
	}
	a.mu.Lock()
	a.turns[0].Msg = -1 // summarised
	a.mu.Unlock()
	n := len(bodies)
	if _, err := a.RewindNote(context.Background(), 0); err == nil || !strings.Contains(err.Error(), "summarised") {
		t.Fatalf("summarised turn: %v", err)
	}
	if len(bodies) != n {
		t.Fatal("no call for a turn that cannot be cut back")
	}
}

// A note longer than asked is cut at a word, and says so.
func TestCapWords(t *testing.T) {
	if got := capWords("one two\nthree", 3); got != "one two\nthree" {
		t.Fatalf("short: %q", got)
	}
	if got := capWords("one two\n\nthree four", 2); got != "one two […]" {
		t.Fatalf("cut: %q", got)
	}
}

// A model that calls a tool instead of writing the note: the part being
// removed is sent as plain text, without tools and without what came
// before it, and the note still comes back.
func TestRewindNoteFallsBackToPlainText(t *testing.T) {
	var mu sync.Mutex
	var plain []provider.Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    []provider.ToolDef `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		reply := "Done."
		if strings.Contains(fmt.Sprint(body.Messages[len(body.Messages)-1].Content), "short note for yourself") {
			reply = call("read_file", map[string]string{"file_path": "a.txt"})
			if len(body.Tools) == 0 {
				reply = "PLAIN NOTE: the lock is the cause."
				mu.Lock()
				plain = body.Messages
				mu.Unlock()
			}
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	}))
	defer srv.Close()
	a, _ := noterAgent(t, srv.URL)
	note, err := a.RewindNote(context.Background(), 1)
	if err != nil || note != "PLAIN NOTE: the lock is the cause." {
		t.Fatalf("note %q, %v", note, err)
	}
	mu.Lock()
	defer mu.Unlock()
	all := fmt.Sprint(plain)
	if !strings.Contains(all, "try the cache fix") || !strings.Contains(all, "now try the lock") {
		t.Fatalf("plain text sends the removed part: %s", all)
	}
	for _, m := range plain {
		if m.Content == "first" {
			t.Fatalf("plain text sends the removed part only: %s", all)
		}
	}
}
