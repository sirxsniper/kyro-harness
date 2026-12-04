package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// thinkingConsole answers the chat with a head that names the request
// (none with noID), thinks until answering now is asked (or for hold), then
// answers. Its answers to answer_now are taken from replies in turn (200
// when none is left). early holds the first event back until the first ask.
type thinkingConsole struct {
	mu      sync.Mutex
	replies []int // the statuses answer_now gives, in turn
	posted  []string
	early   bool
	noID    bool
	hold    time.Duration
	asked   chan struct{}
}

func (f *thinkingConsole) serve(t *testing.T) string {
	f.asked = make(chan struct{}, 8)
	if f.hold == 0 {
		f.hold = 3 * time.Second
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/answer_now":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			f.mu.Lock()
			f.posted = append(f.posted, b["request_id"])
			status := http.StatusOK
			if len(f.replies) > 0 {
				status, f.replies = f.replies[0], f.replies[1:]
			}
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			switch status {
			case http.StatusOK:
				fmt.Fprint(w, `{"object":"answer_now","state":"thinking"}`)
			case http.StatusNotFound:
				fmt.Fprint(w, `{"error":{"type":"not_found_error","code":"unknown_request","message":"no such request"}}`)
			case http.StatusConflict:
				fmt.Fprint(w, `{"error":{"type":"not_thinking","message":"not thinking"}}`)
			}
			f.asked <- struct{}{}
		case "/v1/chat/completions":
			io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			if !f.noID {
				w.Header().Set("X-Kyro-Request-Id", "kr_9c1f04a2b7e35d10")
			}
			fl := w.(http.Flusher)
			fmt.Fprint(w, ": kyro-ping\n\n")
			fl.Flush()
			if f.early {
				select { // the console's head came; the engine's events wait
				case <-f.asked:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Let me think about this.\"}}]}\n\n")
			fl.Flush()
			select {
			case <-f.asked:
			case <-time.After(f.hold):
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Here it is.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

// asks is the ids answer_now was asked for so far.
func (f *thinkingConsole) asks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posted...)
}

// untilState waits for the agent's answer-now state to be want.
func untilState(t *testing.T, a *Agent, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.AnswerNowState() != want {
		if time.Now().After(deadline) {
			t.Fatalf("answer-now state %q, want %q", a.AnswerNowState(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func thinkingAgent(t *testing.T, base string) *Agent {
	t.Helper()
	a, _ := newTestAgent(t, base, permission.Full, &recUI{}, true)
	return a
}

// While the main conversation's reply thinks on a server whose head named
// the request, answering now posts that id; once asked it is not offered
// again, and when the reply ends nothing is offered.
func TestAnswerNowWhileThinking(t *testing.T) {
	f := &thinkingConsole{}
	a := thinkingAgent(t, f.serve(t))
	if a.AnswerNowState() != "" {
		t.Fatal("offered before any reply")
	}
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "hi") }()
	untilState(t, a, AnswerNowReady)
	if err := a.AnswerNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := a.AnswerNowState(); s != AnswerNowAsked && s != "" {
		t.Fatalf("after asking: %q", s)
	}
	if err := a.AnswerNow(context.Background()); !errors.Is(err, ErrNoAnswerNow) {
		t.Fatalf("asked twice: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := f.asks(); len(got) != 1 || got[0] != "kr_9c1f04a2b7e35d10" {
		t.Fatalf("asked %v", got)
	}
	if a.AnswerNowState() != "" {
		t.Fatal("offered after the reply")
	}
}

// The console does not know a request that has not reached the engine yet:
// asked before the first event, it is asked once more after that event.
func TestAnswerNowTriedAgainAfterTheFirstEvent(t *testing.T) {
	f := &thinkingConsole{early: true, replies: []int{http.StatusNotFound, http.StatusOK}}
	a := thinkingAgent(t, f.serve(t))
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "hi") }()
	untilState(t, a, AnswerNowReady)
	if err := a.AnswerNow(context.Background()); err != nil {
		t.Fatalf("the second try: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := f.asks(); len(got) != 2 {
		t.Fatalf("asked %d times", len(got))
	}
}

// A refusal once the reply has begun reads as one plain line: the reply
// no longer thinking, or the console not finding it.
func TestAnswerNowRefusals(t *testing.T) {
	for _, tc := range []struct {
		status int
		line   string
	}{
		{http.StatusConflict, "The reply was no longer thinking, so there was nothing to cut short."},
		{http.StatusNotFound, "The console did not find this reply, so it could not answer now."},
	} {
		f := &thinkingConsole{replies: []int{tc.status}}
		a := thinkingAgent(t, f.serve(t))
		done := make(chan error, 1)
		go func() { done <- a.Run(context.Background(), "hi") }()
		untilState(t, a, AnswerNowReady)
		// The first event has come by the time the reply thinks.
		deadline := time.Now().Add(5 * time.Second)
		for {
			a.answer.mu.Lock()
			got := a.answer.got
			a.answer.mu.Unlock()
			if got || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		err := a.AnswerNow(context.Background())
		if err == nil || err.Error() != tc.line {
			t.Errorf("%d: %v", tc.status, err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := f.asks(); len(got) != 1 {
			t.Errorf("%d: asked %d times", tc.status, len(got))
		}
	}
}

// A server whose heads name no request is never offered answering now.
func TestNoAnswerNowWithoutTheHeader(t *testing.T) {
	f := &thinkingConsole{noID: true, hold: 100 * time.Millisecond}
	a := thinkingAgent(t, f.serve(t))
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "hi") }()
	var offered atomic.Bool
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if a.AnswerNowState() != "" {
				offered.Store(true)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	close(stop)
	if offered.Load() {
		t.Fatal("offered on a server without X-Kyro-Request-Id")
	}
	if err := a.AnswerNow(context.Background()); !errors.Is(err, ErrNoAnswerNow) {
		t.Fatal(err)
	}
	if len(f.asks()) != 0 {
		t.Fatal("asked")
	}
}

// A helper's request asks for a kept stream only on a model whose card says
// it runs more than one chat at once; the main conversation's never does.
func TestHelperStreamsKeptOnlyWhereNothingWaits(t *testing.T) {
	for _, chats := range []int{4, 1} {
		main, helper := consoleModel("kyro", true, true, true), consoleModel("nova", true, true, false)
		main["parallel"] = map[string]any{"chats": 4}
		helper["parallel"] = map[string]any{"chats": chats}
		f := &fakeConsole{
			rows: []map[string]any{main, helper},
			replies: map[string][]string{
				"kyro": {call("agent", map[string]string{"role": "explorer", "task": "Find the config"}), "Done."},
				"nova": {"Found it in config.toml."},
			},
		}
		base := f.serve(t)
		a := consoleAgent(t, base, "kyro", nil)
		sub := connectTo(t, base, "nova")
		a.SetHelpers(&Model{Provider: "console", Client: sub.Client, Info: provider.ModelInfo{ID: "nova", Vision: true}}, &sub)
		if err := a.Run(context.Background(), "where is the config?"); err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		for i, b := range f.bodies {
			var model string
			json.Unmarshal(b["model"], &model)
			want := ""
			if model == "nova" && chats > 1 {
				want = "1"
			}
			if got := f.headers[i].Get("X-Kyro-Resume"); got != want {
				t.Errorf("%d chats: %s sent X-Kyro-Resume %q", chats, model, got)
			}
		}
		f.mu.Unlock()
	}
}

// A note left open when the thinking ends is the model's thinking: its
// status goes from the working line, and its text shows as thinking.
func TestUnclosedNoteShowsAsThinking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"\\u2060First, look.\\nThen\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\" decide.\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	var shown strings.Builder
	var waits []string
	ui.mu.Lock()
	for _, e := range ui.events {
		switch e.Kind {
		case EvReasoning:
			shown.WriteString(e.Text)
		case EvStats:
			if e.Stats.Waiting != "" || len(waits) > 0 {
				waits = append(waits, e.Stats.Waiting)
			}
		}
	}
	ui.mu.Unlock()
	if shown.String() != "First, look.\nThen decide." {
		t.Fatalf("shown as thinking: %q", shown.String())
	}
	if len(waits) < 2 || waits[0] != "First, look." || !slices.Contains(waits[1:], "") {
		t.Fatalf("the working line: %q", waits)
	}
	for _, m := range a.Messages() {
		if m.Role == "assistant" && m.ReasoningContent != "⁠First, look.\nThen decide." {
			t.Fatalf("kept %q", m.ReasoningContent)
		}
	}
}
