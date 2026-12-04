package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// refusingConsole answers the chat with a head that names the request and
// thinks until answer_now is taken (200), or for hold. Its answers to
// answer_now are taken from replies in turn: a status with its body, or 0
// to drop the connection. early holds the first event back until the first
// ask.
type refusingConsole struct {
	mu      sync.Mutex
	replies []int
	posted  int
	early   bool
	hold    time.Duration
	asked   chan struct{} // any ask
	took    chan struct{} // an ask the console took
}

func (f *refusingConsole) serve(t *testing.T) string {
	f.asked, f.took = make(chan struct{}, 8), make(chan struct{}, 8)
	if f.hold == 0 {
		f.hold = 10 * time.Second
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/answer_now":
			io.Copy(io.Discard, r.Body)
			f.mu.Lock()
			f.posted++
			status := http.StatusOK
			if len(f.replies) > 0 {
				status, f.replies = f.replies[0], f.replies[1:]
			}
			f.mu.Unlock()
			f.asked <- struct{}{}
			if status == 0 {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			switch status {
			case http.StatusOK:
				fmt.Fprint(w, `{"object":"answer_now","state":"thinking"}`)
				f.took <- struct{}{}
			case http.StatusNotFound:
				fmt.Fprint(w, `{"error":{"type":"not_found_error","code":"unknown_request","message":"no such request"}}`)
			case http.StatusConflict:
				fmt.Fprint(w, `{"error":{"type":"not_thinking","message":"not thinking"}}`)
			case http.StatusServiceUnavailable:
				fmt.Fprint(w, `{"error":{"message":"The engine is not reachable.","code":"engine_unavailable"}}`)
			}
		case "/v1/chat/completions":
			io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Request-Id", "kr_5e0a71c3d9b24f86")
			fl := w.(http.Flusher)
			fmt.Fprint(w, ": kyro-ping\n\n")
			fl.Flush()
			if f.early {
				select {
				case <-f.asked:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Let me think about this.\"}}]}\n\n")
			fl.Flush()
			select {
			case <-f.took:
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

func (f *refusingConsole) asks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.posted
}

// untilFirstEvent waits for the first event of the main reply.
func untilFirstEvent(t *testing.T, a *Agent) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.answer.mu.Lock()
		got := a.answer.got
		a.answer.mu.Unlock()
		if got {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no first event")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A refusal while the reply still thinks leaves it as not asked: the
// thinking line names the key again, and the key asks again. This holds
// for a refusal of the first ask and of the ask after the first event.
func TestAnswerNowAskedAgainAfterARefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		early   bool
		replies []int
		line    string // the refusal, or its start when it ends in "..."
	}{
		{"engine down", false, []int{http.StatusServiceUnavailable, http.StatusOK},
			"The console did not answer now: The engine is not reachable."},
		{"connection dropped", false, []int{0, http.StatusOK},
			"Could not ask the console to answer now: ..."},
		{"engine down on the ask after the first event", true, []int{http.StatusNotFound, http.StatusServiceUnavailable, http.StatusOK},
			"The console did not answer now: The engine is not reachable."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &refusingConsole{early: tc.early, replies: tc.replies}
			a := thinkingAgent(t, f.serve(t))
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel) // before the server closes
			done := make(chan error, 1)
			go func() { done <- a.Run(ctx, "hi") }()
			untilState(t, a, AnswerNowReady)
			if !tc.early {
				untilFirstEvent(t, a)
			}
			err := a.AnswerNow(context.Background())
			switch {
			case err == nil:
				t.Fatal("no refusal")
			case strings.HasSuffix(tc.line, "..."):
				if !strings.HasPrefix(err.Error(), strings.TrimSuffix(tc.line, "...")) {
					t.Fatalf("refusal %q", err)
				}
			case err.Error() != tc.line:
				t.Fatalf("refusal %q", err)
			}
			if s := a.AnswerNowState(); s != AnswerNowReady {
				t.Fatalf("after the refusal, while the reply thinks: %q", s)
			}
			if err := a.AnswerNow(context.Background()); err != nil {
				t.Fatalf("asked again: %v", err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := f.asks(); got != len(tc.replies) {
				t.Fatalf("asked %d times, want %d", got, len(tc.replies))
			}
		})
	}
}

// When the console says the reply no longer thinks, it is not asked again.
func TestAnswerNowNotAskedAgainWhenNotThinking(t *testing.T) {
	f := &refusingConsole{replies: []int{http.StatusConflict}, hold: time.Second}
	a := thinkingAgent(t, f.serve(t))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // before the server closes
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, "hi") }()
	untilState(t, a, AnswerNowReady)
	untilFirstEvent(t, a)
	if err := a.AnswerNow(context.Background()); err == nil {
		t.Fatal("no refusal")
	}
	if err := a.AnswerNow(context.Background()); !errors.Is(err, ErrNoAnswerNow) {
		t.Fatalf("asked again: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := f.asks(); got != 1 {
		t.Fatalf("asked %d times", got)
	}
}
