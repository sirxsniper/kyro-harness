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
	old := provider.StreamRetryWaits
	provider.StreamRetryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { provider.StreamRetryWaits = old })
}

// A server that answers it is briefly unable is asked again; the screen
// says so, and that it answers again.
func TestRetryAfterADrop(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{
		{status: 503, body: `{"error":{"code":"console_restarting","message":"Kyro's console is restarting - try again in a few seconds."}}`},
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
	if len(warn) != 2 || !strings.Contains(warn[0], "answered HTTP 503: Kyro's console is restarting - try again in a few seconds.; retrying 1/4 in 0 s…") || !strings.Contains(warn[1], "retrying 2/4") {
		t.Fatalf("notices: %q", warn)
	}
	if ok := notices(ui, "ok"); len(ok) != 1 || ok[0] != "The model server is answering again." {
		t.Fatalf("back: %q", ok)
	}
}

// A stopped model is said once and the turn ends.
func TestNoRetryWhenResting(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{
		{status: 503, body: `{"error":{"code":"resting","message":"Kyro is resting right now. Back soon."}}`, headers: map[string]string{"x-should-retry": "false", "x-kyro-state": "resting"}},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	err := a.Run(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "Kyro is resting right now") || s.count() != 1 || len(notices(ui, "warn")) != 0 {
		t.Fatalf("%v, %d requests, %q", err, s.count(), notices(ui, "warn"))
	}
}

// A server that stays away is tried four more times, then the cause is said.
func TestRetryGivesUp(t *testing.T) {
	quickRetries(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, url, permission.Full, ui, true)
	err := a.Run(context.Background(), "hi")
	var ce *provider.ConnError
	if !errors.As(err, &ce) || !strings.HasPrefix(err.Error(), "cannot reach 127.0.0.1:") {
		t.Fatalf("the last error: %v", err)
	}
	if got := notices(ui, "warn"); len(got) != 4 || !strings.Contains(got[3], "dropped (connection refused); retrying 4/4") {
		t.Fatalf("notices: %q", got)
	}
}

// A reply cut off in the middle, on a server that keeps no streams, starts
// again: the part shown is closed, and only the whole reply is kept.
func TestRetryMidStream(t *testing.T) {
	quickRetries(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 {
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
	if w := notices(ui, "warn"); len(w) != 1 || !strings.Contains(w[0], "restarting this reply, 1/4") {
		t.Fatalf("notice: %q", w)
	}
	var replies []string
	for _, m := range a.Messages() {
		if m.Role == "assistant" {
			replies = append(replies, fmt.Sprint(m.Content))
		}
	}
	if n.Load() != 2 || len(replies) != 1 || replies[0] != "The whole reply." {
		t.Fatalf("only the whole reply is kept: %q after %d requests", replies, n.Load())
	}
}

// A reply that restarts starts with nothing of the dropped one: a tool call
// it had begun to write as text no longer holds back the new reply, nor
// comes out with it.
func TestRestartedReplyForgetsTheDroppedOne(t *testing.T) {
	quickRetries(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 {
			w.Header().Set("Content-Length", "1000")
			w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Let me look. <tool_call>\\n<function=read_file>\"}}]}\n\n"))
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
	var after strings.Builder
	restarted := false
	for _, e := range ui.events {
		switch {
		case e.Kind == EvNotice && strings.Contains(e.Text, "restarting this reply"):
			restarted = true
		case e.Kind == EvText && restarted:
			after.WriteString(e.Text)
		}
	}
	if !restarted || after.String() != "The whole reply." {
		t.Fatalf("shown after the restart: %q (restarted %v)", after.String(), restarted)
	}
}

// Esc during the pause stops at once.
func TestRetryStopsOnEsc(t *testing.T) {
	old := provider.StreamRetryWaits
	provider.StreamRetryWaits = []time.Duration{time.Minute}
	t.Cleanup(func() { provider.StreamRetryWaits = old })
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

// A server that sent its headers or keep-alive lines but no token yet is
// reading the prompt, not offline.
func TestSilentNoticeKnowsTheServerIsThere(t *testing.T) {
	old := silentNotice
	silentNotice = 30 * time.Millisecond
	t.Cleanup(func() { silentNotice = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": kyro-ping\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Read.\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	// It shows on the working line, kept up to date, and is not printed.
	if got := notices(ui, "info"); len(got) != 0 {
		t.Fatalf("nothing printed while the server reads: %q", got)
	}
	found := false
	ui.mu.Lock()
	for _, e := range ui.events {
		if e.Kind == EvStats && strings.Contains(e.Stats.Waiting, "has not started writing yet") {
			found = true
		}
	}
	ui.mu.Unlock()
	if !found {
		t.Fatal("the working line says the server is reading the prompt")
	}
}

// A server that answers nothing at all gets one line in the conversation,
// once, and the wait on the working line.
func TestSilentServerIsSaidOnce(t *testing.T) {
	old := silentNotice
	silentNotice = 30 * time.Millisecond
	t.Cleanup(func() { silentNotice = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond) // not even its headers
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Here.\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "hi")
	said := 0
	for _, n := range notices(ui, "info") {
		if strings.Contains(n, "No reply from") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("said once: %d", said)
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[time.Duration]string{2 * time.Second: "2 s", time.Minute: "1 min", 90 * time.Second: "1 min 30 s"} {
		if got := waitText(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
}
