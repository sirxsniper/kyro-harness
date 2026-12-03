package provider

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
)

// A 429 whose retry-after is longer than a call waits: no new try is sent
// before that time, as it would fail as well. The call ends at once with the
// error, whose line says when to try again, and a goal reads the same wait.
func TestAnthropicLongRetryAfterIsNotTriedSooner(t *testing.T) {
	fastRetries(t)
	f := newAntFake(t,
		antCodeReply(429, "rate_limit_error", "ramp_limit_exceeded", "Usage is growing faster than your ramp limit allows.", map[string]string{"retry-after": "120"}),
		antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...),
	)
	var retries []Retry
	start := time.Now()
	_, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { retries = append(retries, r) }}, nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 429 {
		t.Fatalf("%v", err)
	}
	if n := len(f.messages()); n != 1 || len(retries) != 0 {
		t.Fatalf("tried again before the server's time: %d requests, retries %+v", n, retries)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("waited inside the call: %v", time.Since(start))
	}
	want := "HTTP 429: rate limit reached; try again in 2 min"
	if err.Error() != want || Cause(err) != want {
		t.Fatalf("%q / %q", err.Error(), Cause(err))
	}
	if w := ServerWait(err); w < 119*time.Second || w > 120*time.Second || !Transient(err) {
		t.Fatalf("server wait %v, transient %v", w, Transient(err))
	}
}

// A retry-after within what a call waits is waited in full, and the notice's
// wait and its line say the same time.
func TestAnthropicShortRetryAfterNoticeAgrees(t *testing.T) {
	fastRetries(t)
	var first time.Time
	f := newAntFake(t,
		func(w http.ResponseWriter) {
			first = time.Now()
			antErrorReply(429, "rate_limit_error", "Number of request tokens has exceeded your per-minute rate limit", map[string]string{"retry-after": "1"})(w)
		},
		func(w http.ResponseWriter) {
			if time.Since(first) < 900*time.Millisecond {
				t.Error("sent again before the retry-after")
			}
			antSSE(cat([]string{antStart(5, 0, 0)}, antText(0, "ok"), antEnd("end_turn", 1))...)(w)
		},
	)
	var retries []Retry
	res, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { retries = append(retries, r) }}, nil)
	if err != nil || res.Content != "ok" || len(retries) != 1 {
		t.Fatalf("%v %v %+v", res, err, retries)
	}
	if r := retries[0]; r.Wait != time.Second || r.Cause != "HTTP 429: rate limit reached; try again in 1 s" {
		t.Fatalf("the notice: wait %v, %q", r.Wait, r.Cause)
	}
}

// The rule holds for Anthropic's other brief errors too: an overloaded
// service that asks for an hour ends the call at once, and its line says
// when to try again rather than "shortly".
func TestLongRetryAfterEndsTheCall(t *testing.T) {
	fastRetries(t)
	for _, tc := range []struct {
		status int
		typ    string
		want   string
	}{
		{529, "overloaded_error", "HTTP 529: Anthropic is overloaded; try again in 60 min"},
		{500, "api_error", "HTTP 500: Anthropic had an internal error; try again in 60 min"},
	} {
		f := newAntFake(t, antErrorReply(tc.status, tc.typ, "busy", map[string]string{"retry-after": "3600"}))
		var retries []Retry
		_, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}},
			OnRetry: func(r Retry) { retries = append(retries, r) }}, nil)
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || len(f.messages()) != 1 || len(retries) != 0 {
			t.Fatalf("%d: %v after %d requests, retries %+v", tc.status, err, len(f.messages()), retries)
		}
		if err.Error() != tc.want || Cause(err) != tc.want {
			t.Errorf("%d: %q / %q", tc.status, err.Error(), Cause(err))
		}
	}
}

// An OpenAI-compatible server that asks for a wait longer than a minute is
// asked again within the call, after a minute, as before: its error line
// does not say when to try again, so ending the call at once would leave
// the user with no wait to go by.
func TestOpenAILongRetryAfterWaitsAMinute(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("retry-after", "90")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"message":"Rate limit reached for requests","type":"requests","code":"rate_limit_exceeded"}}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var retries []Retry
	_, err := New(srv.URL, "k").Stream(ctx, Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}},
		OnRetry: func(r Retry) { retries = append(retries, r); cancel() }}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the call ended without a new try: %v after %d requests", err, n.Load())
	}
	if len(retries) != 1 || retries[0].Try != 1 || retries[0].Wait != MaxCallWait || retries[0].Status != 429 {
		t.Fatalf("retries %+v", retries)
	}
	if !strings.Contains(retries[0].Cause, "Rate limit reached for requests") {
		t.Errorf("the notice's cause: %q", retries[0].Cause)
	}
}

// Anthropic's Messages API has no weekly allowance: a 429 marked
// x-should-retry: false is never taken for Kyro's weekly limit. It reads as
// Kyro's own line, with its status, never the server's raw body, whether its
// message is empty or not, and is not tried again.
func TestAnthropicNoWeeklyLimit(t *testing.T) {
	fastRetries(t)
	for _, msg := range []string{"", "something"} {
		f := newAntFake(t, antErrorReply(429, "rate_limit_error", msg, map[string]string{"x-should-retry": "false"}))
		_, err := f.client().Stream(context.Background(), Request{Model: "claude-opus-5-5", Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != 429 {
			t.Fatalf("%q: %v", msg, err)
		}
		want := "HTTP 429: rate limit reached; try again shortly"
		if ae.Quota() || err.Error() != want || Cause(err) != want || Transient(err) || len(f.messages()) != 1 {
			t.Errorf("%q: quota %v, %q / %q, transient %v, %d tries", msg, ae.Quota(), err.Error(), Cause(err), Transient(err), len(f.messages()))
		}
		if strings.Contains(ae.Message(), "{") {
			t.Errorf("%q: raw body in the message: %q", msg, ae.Message())
		}
	}
	// The weekly limit of a Kyro console is still one.
	h := http.Header{}
	h.Set("x-should-retry", "false")
	if !(&APIError{Status: 429, Header: h, Body: `{"error":{"code":"insufficient_quota","message":"Weekly limit reached"}}`}).Quota() {
		t.Error("a console's weekly limit is no longer one")
	}
}

// An error body without a message is said by its type, never as the JSON
// it came as.
func TestMessageNeverRawJSON(t *testing.T) {
	cases := map[string]string{
		`{"type":"error","error":{"type":"rate_limit_error","message":""},"request_id":"req_1"}`: "rate limit error",
		`{"error":{"code":"no_capacity"}}`: "no capacity",
		`{"something":"else"}`:             "Too Many Requests",
		`plain words`:                      "plain words",
	}
	for body, want := range cases {
		if got := (&APIError{Status: 429, Body: body}).Message(); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
}
