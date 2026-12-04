package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// keptClient is a client of the server at url whose list shows a model "m"
// that runs four chats at once, so a helper's stream there is kept.
func keptClient(url string) *Client {
	c := New(url, "")
	c.remember([]ModelInfo{{ID: "m", Chats: 4}})
	return c
}

// The model card's name and its chats at once are read from a console's
// row; a row without them leaves both out.
func TestModelCardNameAndChats(t *testing.T) {
	row := map[string]any{"id": "nova", "display_name": "Nova", "name": "Nova", "loaded": true, "parallel": map[string]any{"chats": float64(4)}}
	if m := parseModel(row); m.Name != "Nova" || m.Chats != 4 || m.Shown() != "Nova" {
		t.Fatalf("%+v", m)
	}
	if m := parseModel(map[string]any{"id": "kyro", "name": "Kyro"}); m.Name != "Kyro" || m.Chats != 0 {
		t.Fatalf("%+v", m)
	}
	if m := parseModel(map[string]any{"id": "x", "parallel": map[string]any{"chats": "four"}}); m.Chats != 0 || m.Shown() != "x" {
		t.Fatalf("%+v", m)
	}
}

// X-Kyro-Resume goes only with a helper's request to a model whose card
// says it runs more than one chat at once: never with the main
// conversation's, never to a model of one chat, nor to one whose card does
// not say.
func TestResumeAskedOnlyWhereNothingWaits(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("X-Kyro-Resume"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	c.remember([]ModelInfo{{ID: "nova", Chats: 4}, {ID: "kyro", Chats: 1}, {ID: "kryo"}})
	for _, tc := range []struct {
		model  string
		helper bool
		want   string
	}{
		{"nova", true, "1"}, {"nova", false, ""}, {"kyro", true, ""}, {"kryo", true, ""}, {"unlisted", true, ""},
	} {
		mu.Lock()
		got = nil
		mu.Unlock()
		if _, err := c.Stream(context.Background(), Request{Model: tc.model, Helper: tc.helper}, nil); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s helper %v: X-Kyro-Resume %q", tc.model, tc.helper, got)
		}
		mu.Unlock()
	}
	a := NewKind(KindAnthropic, "https://api.anthropic.com/v1", "k")
	a.remember([]ModelInfo{{ID: "m", Chats: 4}})
	if a.resumable(Request{Model: "m", Helper: true}) {
		t.Fatal("Anthropic asked for a kept stream")
	}
}

// A stream that was not asked to be kept is never picked up, whatever its
// head says: a drop sends the request again, the partial answer dropped.
func TestUnaskedStreamIDIsNotResumed(t *testing.T) {
	quickWaits(t)
	var posts, gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			gets.Add(1)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Kyro-Stream-Id", "ks_x")
		if posts.Add(1) == 1 {
			w.Header().Set("Content-Length", "100000")
			sse(w, 1, "Half ")
			return
		}
		sse(w, 1, "Whole.")
		end(w, 2)
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := keptClient(srv.URL).Stream(context.Background(), Request{Model: "m", OnRetry: on}, func(Delta) {})
	if err != nil || res.Content != "Whole." || posts.Load() != 2 || gets.Load() != 0 || res.Resumed {
		t.Fatalf("%+v %v posts=%d gets=%d", res, err, posts.Load(), gets.Load())
	}
	if len(*got) != 1 || (*got)[0].Mode != "restart" {
		t.Fatalf("%+v", *got)
	}
}

// A kept stream picked up again asks from the last event read; events the
// console replays that were applied already are skipped, so nothing is
// doubled, whether their id comes before or after their data.
func TestResumeAppliesOnlyNewEvents(t *testing.T) {
	quickWaits(t)
	var lastEventID atomic.Value
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			posts.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Stream-Id", "ks_1")
			w.Header().Set("Content-Length", "100000")
			sse(w, 1, "One ", "two ")
			// the third event's data, then its id after it, then the drop
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"three \"}}]}\nid: 3\n")
		case r.URL.Path == "/kyro/streams/ks_1":
			lastEventID.Store(r.Header.Get("Last-Event-ID"))
			w.Header().Set("Content-Type", "text/event-stream")
			sse(w, 1, "One ", "two ", "three ") // a replay from the start
			sse(w, 4, "four.")
			end(w, 5)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var shown strings.Builder
	res, err := keptClient(srv.URL).Stream(context.Background(), Request{Model: "m", Helper: true}, func(d Delta) { shown.WriteString(d.Content) })
	if err != nil || res.Content != "One two three four." || shown.String() != res.Content || !res.Resumed {
		t.Fatalf("%q shown %q %v", res.Content, shown.String(), err)
	}
	if posts.Load() != 1 || lastEventID.Load() != "3" {
		t.Fatalf("posts=%d Last-Event-ID %v", posts.Load(), lastEventID.Load())
	}
}

// A kept stream the console no longer has (404) is sent again from the
// start, as a 409 resume_gap is.
func TestResumeNotFoundRestarts(t *testing.T) {
	quickWaits(t)
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Stream-Id", fmt.Sprintf("ks_%d", posts.Add(1)))
			if posts.Load() == 1 {
				w.Header().Set("Content-Length", "100000")
				sse(w, 1, "Half a ")
				return
			}
			sse(w, 1, "The whole reply.")
			end(w, 2)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"code":"not_found","message":"no such stream"}}`)
		}
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := keptClient(srv.URL).Stream(context.Background(), Request{Model: "m", Helper: true, OnRetry: on}, func(Delta) {})
	if err != nil || res.Content != "The whole reply." || posts.Load() != 2 {
		t.Fatalf("%q %v posts=%d", res.Content, err, posts.Load())
	}
	var modes []string
	for _, r := range *got {
		modes = append(modes, r.Mode)
	}
	if strings.Join(modes, ",") != "resume,restart" {
		t.Fatalf("told: %v", modes)
	}
}

// The head's X-Kyro-Request-Id is told as it comes, before the first
// token; a head without it tells nothing.
func TestRequestIDFromTheHead(t *testing.T) {
	withID := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if withID {
			w.Header().Set("X-Kyro-Request-Id", "kr_9c1f04a2b7e35d10")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var ids []string
	var order []string
	r := Request{Model: "m", OnRequestID: func(id string) { ids = append(ids, id); order = append(order, "id") }}
	if _, err := New(srv.URL, "").Stream(context.Background(), r, func(Delta) { order = append(order, "delta") }); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "kr_9c1f04a2b7e35d10" || order[0] != "id" {
		t.Fatalf("%v %v", ids, order)
	}
	withID, ids = false, nil
	if _, err := New(srv.URL, "").Stream(context.Background(), r, nil); err != nil || len(ids) != 0 {
		t.Fatalf("%v %v", ids, err)
	}
}

// Answering now posts the request's id; each refusal reads as one plain
// line, and the console not knowing the request yet is told apart.
func TestAnswerNow(t *testing.T) {
	var body map[string]string
	status, answer := http.StatusOK, `{"object":"answer_now","request_id":"chatcmpl-9f","state":"thinking"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/answer_now" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "k")
	if err := c.AnswerNow(context.Background(), "kr_1"); err != nil || body["request_id"] != "kr_1" {
		t.Fatalf("%v %v", err, body)
	}
	for _, tc := range []struct {
		status            int
		answer, line      string
		notStarted, think bool
	}{
		{404, `{"error":{"type":"not_found_error","code":"unknown_request","message":"no such request"}}`, "The console did not find this reply, so it could not answer now.", true, false},
		{409, `{"error":{"type":"not_thinking","message":"the request is not thinking"}}`, "The reply was no longer thinking, so there was nothing to cut short.", false, true},
		{503, `{"error":{"code":"engine_unavailable","message":"The engine is not reachable."}}`, "The console did not answer now: The engine is not reachable.", false, false},
		{400, `{"error":{"code":"http_400","message":"request_id: a string"}}`, "The console did not answer now: request_id: a string.", false, false},
	} {
		status, answer = tc.status, tc.answer
		err := c.AnswerNow(context.Background(), "kr_1")
		ae, ok := err.(*AnswerNowError)
		if !ok || err.Error() != tc.line || ae.NotStarted() != tc.notStarted || ae.NotThinking() != tc.think {
			t.Errorf("%d: %v", tc.status, err)
		}
		if strings.Contains(err.Error(), "\n") || strings.ContainsAny(err.Error(), "–—") {
			t.Errorf("%d: not one plain line: %q", tc.status, err)
		}
	}
	dead := New("http://127.0.0.1:1/v1", "")
	if err := dead.AnswerNow(context.Background(), "kr_1"); err == nil || !strings.HasPrefix(err.Error(), "Could not ask the console to answer now: ") {
		t.Fatalf("%v", err)
	}
}

// A load streams the console's progress, each step's text told as it
// comes, and ends with the model loaded.
func TestLoadStreamsProgress(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/kyro/load" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": kyro-ping\n\n")
		fmt.Fprint(w, "event: progress\ndata: {\"s\":0.0,\"stage\":\"stop\",\"text\":\"Switching from Kyro\"}\n\n")
		fmt.Fprint(w, "event: progress\ndata: {\"s\":14.2,\"stage\":\"load\",\"text\":\"Loading Nova 40%\"}\n\n")
		fmt.Fprint(w, "event: done\ndata: {\"ok\":true,\"model\":\"nova\",\"name\":\"Nova\",\"loaded\":true,\"switched\":true,\"seconds\":58.4,\"progress\":[]}\n\n")
	}))
	defer srv.Close()
	var steps []string
	res, err := New(srv.URL+"/v1", "k").Load(context.Background(), "nova", func(s string) { steps = append(steps, s) })
	if err != nil || res.Model != "nova" || !res.Switched || res.Seconds != 58.4 {
		t.Fatalf("%+v %v", res, err)
	}
	if got["model"] != "nova" || got["stream"] != true {
		t.Fatalf("sent %v", got)
	}
	if strings.Join(steps, "|") != "Switching from Kyro|Loading Nova 40%" {
		t.Fatalf("progress %q", steps)
	}
}

// What the console refuses reads as its own message on one line: a member
// (403), the hourly cap (429), a refusal to switch (503), an error event in
// the stream, and an answer in one piece that says it failed.
func TestLoadRefusals(t *testing.T) {
	cases := []struct {
		status int
		ctype  string
		body   string
		want   string
	}{
		{403, "application/json", `{"error":{"message":"Only the owner loads models.","type":"permission_denied","param":null,"code":"permission_denied"}}`, "Only the owner loads models."},
		{429, "application/json", `{"error":{"message":"Too many model switches in the last hour (20). Try again in 12 min, or switch in the console.","type":"rate_limit_exceeded","code":"rate_limit_exceeded"},"progress":[]}`, "Too many model switches in the last hour (20). Try again in 12 min, or switch in the console."},
		{503, "application/json", `{"error":{"message":"Not switching to Nova: a game uses the cards' memory. Switch in the console if you want it anyway.","type":"engine_unavailable","code":"engine_unavailable"},"progress":[]}`, "Not switching to Nova: a game uses the cards' memory. Switch in the console if you want it anyway."},
		{200, "text/event-stream", "event: progress\ndata: {\"text\":\"Stopping Kyro\"}\n\nevent: error\ndata: {\"error\":{\"message\":\"The switch to Nova did not finish: the engine stopped.\",\"type\":\"engine_unavailable\"},\"progress\":[]}\n\n", "The switch to Nova did not finish: the engine stopped."},
		{200, "application/json", "   \n {\"error\":{\"message\":\"The model is unloaded: press Reload model on the Live page.\"},\"progress\":[]}", "The model is unloaded: press Reload model on the Live page."},
		{200, "text/event-stream", "event: progress\ndata: {\"text\":\"Stopping Kyro\"}\n\n", "The console stopped answering before nova was loaded."},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tc.ctype)
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		_, err := New(srv.URL, "").Load(context.Background(), "nova", nil)
		srv.Close()
		le, ok := err.(*LoadError)
		if !ok || err.Error() != tc.want {
			t.Errorf("%d: %v", tc.status, err)
			continue
		}
		if tc.status != 200 && le.Status != tc.status {
			t.Errorf("%d: status %d", tc.status, le.Status)
		}
	}
}

// A note whose closing mark never comes by the end of the thinking was the
// model's thinking: it is shown as thinking when the answer starts (or the
// reply ends), its status taken back, and the reasoning kept is the text
// as it came.
func TestUnclosedNoteIsThinking(t *testing.T) {
	thought := "⁠Plan:\nread the file first.\nThen answer."
	for _, ending := range []string{"answer", "done"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, piece := range runes(thought, 5) {
				b, _ := json.Marshal(piece)
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
			}
			if ending == "answer" {
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
			} else {
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{}}]}\n\n")
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		var thinking strings.Builder
		var notes []string
		undone, order := 0, ""
		res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, func(d Delta) {
			if d.Note != "" {
				notes = append(notes, d.Note)
				order += "n"
			}
			if d.NoteUnclosed {
				undone++
				order += "u"
			}
			if d.Content != "" {
				order += "c"
			}
			thinking.WriteString(d.Reasoning)
		})
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if thinking.String() != "Plan:\nread the file first.\nThen answer." || undone != 1 {
			t.Errorf("%s: thinking %q, unclosed %d", ending, thinking.String(), undone)
		}
		if res.Reasoning != thought {
			t.Errorf("%s: stored %q", ending, res.Reasoning)
		}
		if strings.Join(notes, "|") != "Plan:|read the file first." {
			t.Errorf("%s: status lines %q", ending, notes)
		}
		if ending == "answer" && !strings.HasSuffix(order, "uc") && !strings.HasSuffix(order, "u") {
			t.Errorf("%s: order %q", ending, order)
		}
	}
	// A note that closes is a note: nothing of it comes as thinking.
	th, _ := splitAll([]string{switchNote, "ok"})
	var n noteSplit
	n.split(switchNote)
	if _, open := n.unclosed(); open || th != "ok" {
		t.Fatalf("a closed note: %q %v", th, open)
	}
}
