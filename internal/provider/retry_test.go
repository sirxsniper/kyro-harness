package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func quickWaits(t *testing.T) {
	old, base, most := StreamRetryWaits, BusyBase, BusyMax
	StreamRetryWaits = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond}
	BusyBase, BusyMax = 5*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { StreamRetryWaits, BusyBase, BusyMax = old, base, most })
}

func TestTransient(t *testing.T) {
	h := func(kv ...string) http.Header {
		x := http.Header{}
		for i := 0; i+1 < len(kv); i += 2 {
			x.Set(kv[i], kv[i+1])
		}
		return x
	}
	cases := []struct {
		err  error
		want bool
	}{
		{&ConnError{URL: "u", Err: errors.New("dial tcp: connection refused")}, true},
		{&ConnError{URL: "u", Err: fmt.Errorf("x: %w", context.Canceled)}, false},
		{&BrokenError{Err: errors.New("unexpected EOF")}, true},
		{ErrStreamCut, true},
		{&IdleError{After: time.Minute}, true},
		{&APIError{Status: 502}, true},
		{&APIError{Status: 503, Header: h("retry-after", "5", "x-should-retry", "true"), Body: `{"error":{"code":"console_restarting","message":"Kyro's console is restarting - try again in a few seconds."}}`}, true},
		{&APIError{Status: 503, Body: `{"error":{"code":"resting","message":"Kyro is resting right now."}}`}, false},
		{&APIError{Status: 503, Body: `{"type":"error","error":{"type":"resting_error","message":"Kyro is resting right now."}}`}, false},
		{&APIError{Status: 503, Header: h("x-should-retry", "false", "x-kyro-state", "resting")}, false},
		{&APIError{Status: 504}, true},
		{&APIError{Status: 520}, true},
		{&APIError{Status: 524}, true},
		{&APIError{Status: 529}, true},
		{&APIError{Status: 429, Header: h("retry-after", "3")}, true},
		{&APIError{Status: 429, Header: h("x-should-retry", "true")}, true},
		{&APIError{Status: 429, Body: `{"error":{"message":"slow down"}}`}, false},
		{&APIError{Status: 429, Header: h("retry-after", "486000", "x-should-retry", "false"), Body: `{"error":{"code":"insufficient_quota","message":"Weekly limit reached"}}`}, false},
		{&APIError{Status: 400, Header: h("x-should-retry", "true")}, false},
		{&APIError{Status: 401}, false},
		{&APIError{Status: 403}, false},
		{&APIError{Status: 404}, false},
		{&APIError{Status: 413}, false},
		{&APIError{Status: 500}, false},
		{&APIError{Status: 500, Header: h("x-should-retry", "true")}, true},
		{&APIError{Status: 409, Body: `{"error":{"message":"Too many images are waiting to be encoded.","type":"model_busy","param":null,"code":null}}`}, true},
		{&APIError{Status: 409, Body: `{"error":{"message":"busy","code":"model_busy"}}`}, true},
		{&APIError{Status: 409, Header: h("x-should-retry", "false"), Body: `{"error":{"type":"model_busy"}}`}, false},
		{&APIError{Status: 409, Body: `{"error":{"type":"not_thinking"}}`}, false},
		{&APIError{Status: 503, Body: `{"error":{"type":"model_busy"}}`}, true},
		{errors.New("model server error: bad request"), false},
		{context.Canceled, false},
		{nil, false},
	}
	for i, c := range cases {
		if got := Transient(c.err); got != c.want {
			t.Errorf("%d %v: %v, want %v", i, c.err, got, c.want)
		}
	}
}

func TestRetryWait(t *testing.T) {
	if RetryWait(errors.New("x"), 1) != time.Second || RetryWait(errors.New("x"), 2) != 3*time.Second || RetryWait(errors.New("x"), 99) != 15*time.Second {
		t.Fatal("1, 3, 8, 15 s")
	}
	h := http.Header{}
	h.Set("retry-after", "20")
	if w := RetryWait(&APIError{Status: 503, Header: h}, 1); w < 19*time.Second || w > 20*time.Second {
		t.Fatalf("the server's wait: %v", w)
	}
	if WaitsTooLong(&APIError{Status: 503, Header: h}) {
		t.Fatal("20 s is waited inside the call")
	}
	// A longer wait is the server's in full, and is not made inside a call.
	h.Set("retry-after", "3600")
	if w := RetryWait(&APIError{Status: 503, Header: h}, 1); w < 59*time.Minute || !WaitsTooLong(&APIError{Status: 503, Header: h}) {
		t.Fatalf("the server's wait in full: %v", w)
	}
	if ServerWait(errors.New("x")) != 0 || WaitsTooLong(errors.New("x")) {
		t.Fatal("no retry-after, no server wait")
	}
	// An OpenAI-compatible call waits a minute at most, as before.
	if w := callWait(&APIError{Status: 503, Header: h}, 1); w != MaxCallWait {
		t.Fatalf("an OpenAI-compatible call's wait: %v", w)
	}
	h.Set("retry-after", "20")
	if w := callWait(&APIError{Status: 503, Header: h}, 1); w < 19*time.Second || w > 20*time.Second {
		t.Fatalf("a short wait is the server's: %v", w)
	}
	if callWait(errors.New("x"), 2) != 3*time.Second {
		t.Fatal("Kyro's own waits")
	}
}

func TestCauses(t *testing.T) {
	for err, want := range map[error]string{
		ErrStreamCut:                       "stream cut before the end",
		&IdleError{After: 3 * time.Minute}: "no data for 3 min",
		&APIError{Status: 503, Body: `{"error":{"message":"Kyro's console is restarting - try again in a few seconds."}}`}: "HTTP 503: Kyro's console is restarting - try again in a few seconds.",
		&ConnError{URL: "http://h:1/v1", Err: errors.New("dial tcp: connection refused")}:                                  "connection refused",
	} {
		if got := Cause(err); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
	// A web page from any server is never put in the notice: its status
	// says what it was, on one line.
	html := http.Header{"Content-Type": {"text/html"}}
	for _, e := range []*APIError{
		{Status: 429, Header: http.Header{"Content-Type": {"text/html"}, "Retry-After": {"2"}}, Body: "<!DOCTYPE html>\n<html>\n<head><title>Too many</title></head></html>"},
		{Status: 408, Header: html, Body: "<html>\n<body>timeout</body>\n</html>"},
		{Status: 403, Body: "<!DOCTYPE html>\n<html><body>blocked</body></html>"},
	} {
		want := "HTTP " + strconv.Itoa(e.Status) + ": " + http.StatusText(e.Status)
		if got := Cause(e); got != want {
			t.Errorf("%d page: %q, want %q", e.Status, got, want)
		}
	}
	if got := Cause(&APIError{Status: 500, Body: "busy\n  try\tlater"}); got != "HTTP 500: busy try later" {
		t.Errorf("a plain body over several lines: %q", got)
	}
	// Other servers' error bodies keep their message: a top-level message
	// (vLLM), a string error (Ollama, LM Studio, Text Generation Inference)
	// or a string detail.
	for body, want := range map[string]string{
		`{"object":"error","message":"\"auto\" tool choice requires --enable-auto-tool-choice","type":"BadRequestError","param":null,"code":400}`: `HTTP 400: "auto" tool choice requires --enable-auto-tool-choice`,
		`{"error":"model 'qwen3' not found, try pulling it first"}`:                                                                               "HTTP 400: model 'qwen3' not found, try pulling it first",
		`{"error":"Input validation error: inputs tokens + max_new_tokens must be <= 4096","error_type":"validation"}`:                            "HTTP 400: Input validation error: inputs tokens + max_new_tokens must be <= 4096",
		`{"detail":"Model not loaded"}`:                                "HTTP 400: Model not loaded",
		`{"detail":[{"loc":["body","model"],"msg":"field required"}]}`: "HTTP 400: Bad Request",
		`{"error":{"type":"invalid_request_error"}}`:                   "HTTP 400: invalid request error",
	} {
		if got := Cause(&APIError{Status: 400, Body: body}); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	if got := (&ConnError{URL: "http://kyro.example:8443/v1", Err: errors.New("dial tcp: connection refused")}).Error(); got != "cannot reach kyro.example:8443: connection refused" {
		t.Fatal(got)
	}
}

// sse writes events with ids, the way a Kyro console does.
func sse(w http.ResponseWriter, from int, texts ...string) {
	for i, s := range texts {
		fmt.Fprintf(w, "id: %d\ndata: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", from+i, s)
	}
}

func end(w http.ResponseWriter, id int) {
	fmt.Fprintf(w, "id: %d\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n", id)
	fmt.Fprintf(w, "id: %d\ndata: [DONE]\n\n", id+1)
}

func recordRetries() (*[]Retry, func(Retry)) {
	var mu sync.Mutex
	var got []Retry
	return &got, func(r Retry) { mu.Lock(); got = append(got, r); mu.Unlock() }
}

// (a) A connection closed before any delta is tried again and succeeds.
func TestDropBeforeAnyDelta(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			hj, _, _ := w.(http.Hijacker).Hijack()
			hj.Close()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Hello.")
		end(w, 2)
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", OnRetry: on}, nil)
	if err != nil || res.Content != "Hello." || n.Load() != 2 || len(*got) != 1 || (*got)[0].Mode != "resend" || res.Retries != 1 {
		t.Fatalf("%+v %v requests=%d retries=%+v", res, err, n.Load(), *got)
	}
}

// (b) A stream that drops after deltas, with a stream id, is picked up from
// the last event it applied, and the reply is whole, nothing doubled.
func TestDropAfterDeltasResumes(t *testing.T) {
	quickWaits(t)
	var posts atomic.Int32
	var lastEventID atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			posts.Add(1)
			if r.Header.Get("X-Kyro-Resume") != "1" {
				t.Error("X-Kyro-Resume is sent")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Stream-Id", "ks_0123456789abcdef0123456789abcdef")
			w.Header().Set("Content-Length", "100000") // the connection ends short
			sse(w, 1, "One ", "two ")
			fmt.Fprint(w, "id: 3\ndata: {\"choices\":[{\"delta\":{\"cont") // a half event
		case r.Method == http.MethodGet && r.URL.Path == "/v1/kyro/streams/ks_0123456789abcdef0123456789abcdef":
			if r.Header.Get("Authorization") != "Bearer k" || r.Header.Get("Accept") != "text/event-stream" {
				t.Error("resume sends the key and asks for a stream")
			}
			lastEventID.Store(r.Header.Get("Last-Event-ID"))
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": kyro-ping\n\n")
			sse(w, 3, "three.")
			end(w, 4)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	got, on := recordRetries()
	var shown strings.Builder
	c := keptClient(srv.URL + "/v1")
	c.APIKey = "k"
	res, err := c.Stream(context.Background(), Request{Model: "m", Helper: true, OnRetry: on}, func(d Delta) { shown.WriteString(d.Content) })
	if err != nil || res.Content != "One two three." || shown.String() != "One two three." {
		t.Fatalf("%q shown %q %v", res.Content, shown.String(), err)
	}
	if posts.Load() != 1 || lastEventID.Load() != "2" || len(*got) != 1 || (*got)[0].Mode != "resume" || !res.Resumed {
		t.Fatalf("posts=%d last-event-id=%v retries=%+v", posts.Load(), lastEventID.Load(), *got)
	}
}

// (c) A stream the server no longer has (409 resume_gap) is sent again from
// the start; what was shown is dropped, and only the new reply is returned.
func TestResumeGapRestarts(t *testing.T) {
	quickWaits(t)
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "text/event-stream")
			if posts.Add(1) == 1 {
				w.Header().Set("X-Kyro-Stream-Id", "ks_gone")
				w.Header().Set("Content-Length", "100000")
				sse(w, 1, "Half a ")
				return
			}
			w.Header().Set("X-Kyro-Stream-Id", "ks_new")
			sse(w, 1, "The whole reply.")
			end(w, 2)
		case r.URL.Path == "/kyro/streams/ks_gone":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"error":{"code":"resume_gap","message":"the events after 1 are gone"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := keptClient(srv.URL).Stream(context.Background(), Request{Model: "m", Helper: true, OnRetry: on}, func(Delta) {})
	if err != nil || res.Content != "The whole reply." || posts.Load() != 2 {
		t.Fatalf("%q %v posts=%d", res.Content, err, posts.Load())
	}
	modes := []string{}
	for _, r := range *got {
		modes = append(modes, r.Mode)
	}
	if strings.Join(modes, ",") != "resume,restart" {
		t.Fatalf("told: %v", modes)
	}
}

// (d) A body that ends with neither [DONE] nor a finish reason is a cut,
// never a reply, and is tried again.
func TestCutIsAnErrorAndRetried(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 {
			sse(w, 1, "Partial")
			return // a clean end of the body, but no end marker
		}
		sse(w, 1, "Complete.")
		end(w, 2)
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", OnRetry: on}, func(Delta) {})
	if err != nil || res.Content != "Complete." || len(*got) != 1 || (*got)[0].Cause != "stream cut before the end" || (*got)[0].Mode != "restart" {
		t.Fatalf("%q %v %+v", res.Content, err, *got)
	}
	// Every try cut: the error after the last one.
	always := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Partial")
	}))
	defer always.Close()
	if _, err := New(always.URL, "").Stream(context.Background(), Request{Model: "m"}, nil); !errors.Is(err, ErrStreamCut) {
		t.Fatalf("after the last try: %v", err)
	}
}

// (e) After [DONE] the call returns at once while the rest of the body is
// read in the background, and the connection is let go within 2 s.
func TestCleanEndDrains(t *testing.T) {
	gone := make(chan time.Time, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Done.")
		end(w, 2)
		w.(http.Flusher).Flush()
		select { // the server keeps the connection open for 3 s
		case <-r.Context().Done():
			gone <- time.Now()
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	start := time.Now()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil || res.Content != "Done." {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Fatalf("returned after %v", took)
	}
	select {
	case at := <-gone:
		if at.Sub(start) > 2500*time.Millisecond {
			t.Fatalf("let go after %v", at.Sub(start))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the connection was held to the end")
	}
}

// (f) A stopped model is said once, not asked again; (g) nor a used-up week.
func TestRestingAndQuotaNotRetried(t *testing.T) {
	quickWaits(t)
	for name, reply := range map[string]struct {
		status int
		hdr    map[string]string
		body   string
	}{
		"resting": {503, map[string]string{"x-kyro-state": "resting"}, `{"error":{"code":"resting","message":"Kyro is resting right now. Back soon."}}`},
		"quota":   {429, map[string]string{"retry-after": "486000", "x-should-retry": "false"}, `{"error":{"code":"insufficient_quota","message":"Weekly limit reached (quota exceeded)"}}`},
	} {
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			for k, v := range reply.hdr {
				w.Header().Set(k, v)
			}
			w.WriteHeader(reply.status)
			fmt.Fprint(w, reply.body)
		}))
		_, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, nil)
		var ae *APIError
		if !errors.As(err, &ae) || n.Load() != 1 {
			t.Errorf("%s: %v after %d requests", name, err, n.Load())
		}
		srv.Close()
	}
}

// A 409 model_busy (the engine is encoding other requests' pictures) is
// tried again after a few seconds, the same request unchanged.
func TestModelBusyRetried(t *testing.T) {
	quickWaits(t)
	old := BusyWait
	BusyWait = 60 * time.Millisecond
	t.Cleanup(func() { BusyWait = old })
	var n atomic.Int32
	var first time.Time
	var bodies []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		if n.Add(1) == 1 {
			first = time.Now()
			w.WriteHeader(409)
			fmt.Fprint(w, `{"error":{"message":"Too many images are waiting to be encoded.","type":"model_busy","param":null,"code":null}}`)
			return
		}
		if time.Since(first) < 50*time.Millisecond {
			t.Error("asked again before a few seconds")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Seen.")
		end(w, 2)
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "look"}}, OnRetry: on}, nil)
	if err != nil || res.Content != "Seen." || len(*got) != 1 || (*got)[0].Status != 409 || (*got)[0].Wait != BusyWait || !strings.Contains((*got)[0].Cause, "images are waiting") {
		t.Fatalf("%v %v %+v", res, err, *got)
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("the request changed: %q", bodies)
	}
	busy := &APIError{Status: 409, Body: `{"error":{"type":"model_busy"}}`}
	if w := RetryWait(busy, 3); w != BusyWait {
		t.Fatalf("a busy engine's wait: %v", w)
	}
	StreamRetryWaits = []time.Duration{time.Second}
	if w := RetryWait(busy, 1); w != time.Second {
		t.Fatalf("a longer wait of Kyro's own: %v", w)
	}
}

// A console that restarts answers 503 with retry-after: the wait it asks for
// is kept, then the answer comes.
func TestConsoleRestartingRetried(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	var first time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			first = time.Now()
			w.Header().Set("retry-after", "1")
			w.Header().Set("x-should-retry", "true")
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"code":"console_restarting","message":"Kyro's console is restarting - try again in a few seconds."}}`)
			return
		}
		if time.Since(first) < 900*time.Millisecond {
			t.Error("asked again before the retry-after")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Back.")
		end(w, 2)
	}))
	defer srv.Close()
	got, on := recordRetries()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", OnRetry: on}, nil)
	if err != nil || res.Content != "Back." || len(*got) != 1 || (*got)[0].Status != 503 || !strings.Contains((*got)[0].Cause, "console is restarting") {
		t.Fatalf("%v %v %+v", res, err, *got)
	}
}

// (h) Esc during the pause before a new try returns at once.
func TestCancelDuringBackoff(t *testing.T) {
	old := StreamRetryWaits
	StreamRetryWaits = []time.Duration{time.Minute}
	t.Cleanup(func() { StreamRetryWaits = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	waiting := make(chan struct{})
	go func() { <-waiting; time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := New(srv.URL, "").Stream(ctx, Request{Model: "m", OnRetry: func(Retry) { close(waiting) }}, nil)
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}

// Keep-alive lines count as the server being there, and keep the idle
// watchdog from firing; silence past the idle time is tried again.
func TestPingsAndIdle(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 {
			w.(http.Flusher).Flush()
			<-r.Context().Done() // silent: the watchdog ends it
			return
		}
		for range 3 {
			fmt.Fprint(w, ": kyro-ping\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		sse(w, 1, "Read it.")
		end(w, 2)
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	c.IdleTimeout = 150 * time.Millisecond
	old := FirstLineIdle
	FirstLineIdle = 150 * time.Millisecond
	t.Cleanup(func() { FirstLineIdle = old })
	var alive []string
	var mu sync.Mutex
	got, on := recordRetries()
	res, err := c.Stream(context.Background(), Request{Model: "m", OnRetry: on, OnAlive: func(k string) { mu.Lock(); alive = append(alive, k); mu.Unlock() }}, nil)
	if err != nil || res.Content != "Read it." || len(*got) != 1 || !strings.HasPrefix((*got)[0].Cause, "no data for") {
		t.Fatalf("%v %v %+v", res, err, *got)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(alive, ",")
	if strings.Count(joined, "ping") != 3 || alive[0] != "headers" {
		t.Fatalf("alive: %v", alive)
	}
}

func TestTransportSettings(t *testing.T) {
	tr := Transport()
	if !tr.ForceAttemptHTTP2 || tr.IdleConnTimeout != 90*time.Second || tr.TLSHandshakeTimeout != 15*time.Second || tr.ResponseHeaderTimeout != 0 ||
		tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout != 30*time.Second || tr.HTTP2.PingTimeout != 15*time.Second {
		t.Fatalf("%+v", tr)
	}
	if c := New("http://x", ""); c.IdleTimeout != 3*time.Minute {
		t.Fatal("idle default 3 min")
	}
}

// Before its first line a stream may stay silent longer (a server without
// keep-alives reading a long prompt); after it, the idle time holds.
func TestFirstLineWaitsLonger(t *testing.T) {
	old := FirstLineIdle
	FirstLineIdle = 400 * time.Millisecond
	t.Cleanup(func() { FirstLineIdle = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		time.Sleep(250 * time.Millisecond) // past the idle time, within the first-line wait
		sse(w, 1, "Late but fine.")
		end(w, 2)
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	c.IdleTimeout = 100 * time.Millisecond
	res, err := c.Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil || res.Content != "Late but fine." || res.Retries != 0 {
		t.Fatalf("%v %v", res, err)
	}
}

// A reply that drops mid-stream on a server that does not keep streams is
// sent again. With no onDelta (Complete: summaries, /btw, picture
// descriptions) nothing was shown, and the second answer must not be added
// to the first one's partial text.
func TestResendStartsTheReplyAfresh(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		if n.Add(1) == 1 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"PARTIAL \"}}]}\n\n")
			fl.Flush()
			return // cut without a finish reason or [DONE]
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"WHOLE\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	res, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "WHOLE" {
		t.Fatalf("content after a resend: %q, want %q", res.Content, "WHOLE")
	}
}

// The same with a tool call: the name and arguments of the dropped try are
// not joined to the next one's.
func TestResendStartsToolCallsAfresh(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) == 1 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"a\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"file_\"}}]}}]}\n\n")
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"b\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"file_path\\\":\\\"x\\\"}\"}}]}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	res, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "read_file" || res.ToolCalls[0].Function.Arguments != `{"file_path":"x"}` {
		t.Fatalf("calls after a resend: %+v", res.ToolCalls)
	}
}

// A first try that got its finish reason but broke before [DONE], then a
// second try cut short with neither: the cut reply is never whole.
func TestResendForgetsTheFinishOfTheDroppedTry(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		switch n.Add(1) {
		case 1:
			// only a finish reason, then the connection breaks
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			fl.Flush()
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			time.Sleep(10 * time.Millisecond)
			conn.Close()
		default:
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"half of the\"}}]}\n\n")
			// cut: no finish reason, no [DONE]
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	res, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatalf("a cut reply came back as whole: %q (tries %d)", res.Content, n.Load())
	}
}

// Windows words a refused or cut connection in its own way and in the
// user's language: its error numbers say which one it is.
func TestConnReasonReadsWindowsNumbers(t *testing.T) {
	for no, want := range map[syscall.Errno]string{
		10061: "connection refused",
		10053: "connection reset",
		10054: "connection reset",
		10060: "the connection timed out",
	} {
		err := fmt.Errorf("dial tcp: %w", &os.SyscallError{Syscall: "connectex", Err: no})
		if got := connReason(err); got != want {
			t.Errorf("error %d: %q, want %q", no, got, want)
		}
	}
}
