package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func quickRetries(t *testing.T) {
	old := provider.RetryWaits
	provider.RetryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { provider.RetryWaits = old })
}

// A server that drops for a moment is asked again and the turn goes on.
func TestRetryAfterADrop(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{
		{status: 503, body: `{"error":{"message":"upstream restarting"}}`},
		{status: 502, body: "bad gateway"},
		{text: "Hello."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(); n != 3 {
		t.Fatalf("requests: %d", n)
	}
	warn := notices(ui, "warn")
	if len(warn) != 2 || !strings.HasPrefix(warn[0], "The model server did not answer: it is busy or restarting. Trying again in 0 s (1 of 3). Esc to stop.") || !strings.Contains(warn[1], "(2 of 3)") {
		t.Fatalf("notices: %q", warn)
	}
	if ok := notices(ui, "ok"); len(ok) != 1 || ok[0] != "The model server is answering again." {
		t.Fatalf("back: %q", ok)
	}
	if last := a.Messages()[len(a.Messages())-1]; last.Role != "assistant" {
		t.Fatalf("the reply is kept once: %+v", last)
	}
}

// A server that says not to retry (a stopped Kyro console) is not asked again.
func TestNoRetryWhenTold(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{
		{status: 503, body: `{"error":{"message":"Kyro is resting right now. Back soon."}}`, headers: map[string]string{"x-should-retry": "false", "x-kyro-state": "resting"}},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	err := a.Run(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "Kyro is resting right now") || s.count() != 1 {
		t.Fatalf("%v, %d requests", err, s.count())
	}
	if len(notices(ui, "warn")) != 0 {
		t.Fatal("no retry notice")
	}
}

// A server that stays away is tried a few times, then the error is said.
func TestRetryGivesUp(t *testing.T) {
	quickRetries(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, url, permission.Full, ui, true)
	err := a.Run(context.Background(), "hi")
	var ce *provider.ConnError
	if !errors.As(err, &ce) {
		t.Fatalf("the last error: %v", err)
	}
	if got := notices(ui, "warn"); len(got) != 3 || !strings.Contains(got[2], "the connection was refused") || !strings.Contains(got[2], "(3 of 3)") {
		t.Fatalf("notices: %q", got)
	}
}

// A reply cut off in the middle is asked again: nothing of it ran, and only
// the whole reply joins the conversation.
func TestRetryMidStream(t *testing.T) {
	quickRetries(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 { // cut off after the first piece
			w.Header().Set("Content-Length", "1000")
			w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Half a rep\"}}]}\n\n"))
			return
		}
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"The whole reply.\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 2 {
		t.Fatalf("requests: %d", n.Load())
	}
	if w := notices(ui, "warn"); len(w) != 1 || !strings.Contains(w[0], "in the middle of the reply") || !strings.Contains(w[0], "nothing from it was run") {
		t.Fatalf("notice: %q", w)
	}
	var replies []string
	for _, m := range a.Messages() {
		if m.Role == "assistant" {
			replies = append(replies, fmt.Sprint(m.Content))
		}
	}
	if len(replies) != 1 || replies[0] != "The whole reply." {
		t.Fatalf("only the whole reply is kept: %q", replies)
	}
}

// A stream that keeps breaking ends with the error after the last try.
func TestRetryMidStreamGivesUp(t *testing.T) {
	quickRetries(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Half\"}}]}\n\n"))
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	err := a.Run(context.Background(), "hi")
	var be *provider.BrokenError
	if !errors.As(err, &be) || n.Load() != 4 {
		t.Fatalf("%v, %d requests", err, n.Load())
	}
}

// Esc during the pause stops at once.
func TestRetryStopsOnEsc(t *testing.T) {
	old := provider.RetryWaits
	provider.RetryWaits = []time.Duration{time.Minute}
	t.Cleanup(func() { provider.RetryWaits = old })
	s := &weekServer{replies: []weekReply{{status: 503, body: "busy"}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for len(notices(ui, "warn")) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	a.Run(ctx, "hi")
	if time.Since(start) > 5*time.Second || s.count() != 1 {
		t.Fatalf("took %v, %d requests", time.Since(start), s.count())
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[time.Duration]string{2 * time.Second: "2 s", time.Minute: "1 min", 90 * time.Second: "1 min 30 s"} {
		if got := waitText(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
}
