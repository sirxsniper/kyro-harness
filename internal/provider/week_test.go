package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWeekFromHeaders(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("x-kyro-week-used-percent", "42")
	h.Set("x-ratelimit-reset-tokens", "2d4h12m0s")
	h.Set("x-ratelimit-limit-tokens", "1000000")
	h.Set("x-ratelimit-remaining-tokens", "580000")
	w := WeekFromHeaders(h, now)
	if w == nil || !w.Limited || w.UsedPct != 42 || w.State != "open" || !w.ResetsAt.Equal(now.Add(52*time.Hour+12*time.Minute)) || w.LimitTokens != 1000000 || w.RemainingTokens != 580000 {
		t.Fatalf("kyro headers: %+v", w)
	}

	a := http.Header{}
	a.Set("anthropic-ratelimit-unified-7d-utilization", "0.915")
	a.Set("anthropic-ratelimit-tokens-reset", "2026-11-30T09:00:00Z")
	if w := WeekFromHeaders(a, now); w == nil || w.UsedPct != 92 || w.ResetsAt.Format(time.RFC3339) != "2026-11-30T09:00:00Z" {
		t.Fatalf("anthropic headers: %+v", w)
	}
	u := http.Header{}
	u.Set("anthropic-ratelimit-unified-7d-utilization", "1")
	u.Set("anthropic-ratelimit-unified-status", "rejected")
	u.Set("anthropic-ratelimit-unified-reset", "1764493200")
	if w := WeekFromHeaders(u, now); w == nil || w.State != "closed" || w.ResetsAt.Unix() != 1764493200 {
		t.Fatalf("rejected: %+v", w)
	}
	l := http.Header{}
	l.Set("x-kyro-last-turn", "1")
	if w := WeekFromHeaders(l, now); w == nil || w.State != "last_turn" || w.UsedPct != 100 || !w.Closed(now) {
		t.Fatalf("last turn: %+v", w)
	}

	// OpenAI's own per-minute limits are not a week.
	o := http.Header{}
	o.Set("x-ratelimit-limit-tokens", "30000")
	o.Set("x-ratelimit-reset-tokens", "6m0s")
	if w := WeekFromHeaders(o, now); w != nil {
		t.Fatalf("per-minute headers alone: %+v", w)
	}
	if (&Week{State: "closed", ResetsAt: now.Add(-time.Minute)}).Closed(now) {
		t.Fatal("a week past its reset is open again")
	}
}

func TestParseDays(t *testing.T) {
	for in, want := range map[string]time.Duration{"2d4h12m0s": 52*time.Hour + 12*time.Minute, "3h": 3 * time.Hour, "1d": 24 * time.Hour, "45m30s": 45*time.Minute + 30*time.Second} {
		if got, ok := parseDays(in); !ok || got != want {
			t.Errorf("%s: %v %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "xd", "soon"} {
		if _, ok := parseDays(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestAPIErrorQuota(t *testing.T) {
	retry := http.Header{}
	retry.Set("retry-after", "486000")
	retry.Set("x-should-retry", "false")
	openai := &APIError{Status: 429, Header: retry, Body: `{"error":{"type":"insufficient_quota","code":"insufficient_quota","message":"Weekly limit reached (quota exceeded) - resets Mon 30 Nov 09:00 (UK time), in 5 days 15 hours."}}`}
	if !openai.Quota() || openai.Error() != "Weekly limit reached (quota exceeded) - resets Mon 30 Nov 09:00 (UK time), in 5 days 15 hours." {
		t.Fatalf("openai shape: %v %q", openai.Quota(), openai.Error())
	}
	now := time.Now()
	if got := openai.RetryAfter(now); got.Sub(now) != 486000*time.Second {
		t.Fatalf("retry-after: %v", got.Sub(now))
	}
	anthropic := &APIError{Status: 429, Body: `{"type":"error","error":{"type":"rate_limit_error","message":"Weekly limit reached - resets Mon 30 Nov 09:00"}}`}
	if !anthropic.Quota() || anthropic.Message() != "Weekly limit reached - resets Mon 30 Nov 09:00" {
		t.Fatalf("anthropic shape: %v %q", anthropic.Quota(), anthropic.Message())
	}
	noRetry := http.Header{}
	noRetry.Set("x-should-retry", "false")
	if !(&APIError{Status: 429, Header: noRetry, Body: `{"error":{"message":"closed"}}`}).Quota() {
		t.Fatal("x-should-retry: false on a 429 is the weekly limit")
	}
	plain := &APIError{Status: 429, Body: `{"error":{"type":"rate_limit","message":"Too many requests, slow down"}}`}
	if plain.Quota() || !strings.HasPrefix(plain.Error(), "server answered 429: Too many requests") {
		t.Fatalf("an ordinary 429 stays an error: %v %q", plain.Quota(), plain.Error())
	}
	if (&APIError{Status: 400, Body: `{"error":{"code":"insufficient_quota","message":"x"}}`}).Quota() {
		t.Fatal("only a 429 is the weekly limit")
	}
}

func TestUsageEndpoint(t *testing.T) {
	body := `{"object":"usage","week":{"limited":true,"used_percent":42,"resets_at":"2026-11-30T09:00:00Z","resets_at_unix":1764493200,"resets_in_s":486000,"state":"open"},"limit_tokens":1000000,"used_tokens":420000,"remaining_tokens":580000}`
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" || r.Header.Get("Authorization") != "Bearer k" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "k")
	w, err := c.Usage(context.Background())
	if err != nil || w == nil || w.UsedPct != 42 || w.State != "open" || w.ResetsAt.Format(time.RFC3339) != "2026-11-30T09:00:00Z" || w.RemainingTokens != 580000 {
		t.Fatalf("usage: %+v %v", w, err)
	}
	// The live answer for an account without a limit.
	body = `{"object": "usage", "week": {"limited": false, "used_percent": null, "resets_at": "2026-11-30T09:00:00Z", "resets_at_unix": 1796029200, "resets_in_s": 474829, "state": "open"}, "limit_tokens": null, "used_tokens": 5820010, "remaining_tokens": null}`
	if w, err := c.Usage(context.Background()); w != nil || err != nil {
		t.Fatalf("no limit: %+v %v", w, err)
	}
	body = `{"object": "usage", "week": {"limited": true, "used_percent": 7, "resets_at": "2026-11-30T09:00:00Z", "state": "open"}, "limit_tokens": null, "used_tokens": null, "remaining_tokens": null}`
	if w, err := c.Usage(context.Background()); err != nil || w == nil || w.UsedPct != 7 || w.LimitTokens != 0 {
		t.Fatalf("a member: percent only: %+v %v", w, err)
	}
	body = `{"object":"usage","week":{"limited":true,"used_percent":null,"resets_in_s":3600,"state":"closed"}}`
	if w, _ := c.Usage(context.Background()); w == nil || w.UsedPct != -1 || w.State != "closed" || time.Until(w.ResetsAt) < 59*time.Minute {
		t.Fatalf("member, closed: %+v", w)
	}
	status = 401
	if _, err := c.Usage(context.Background()); err == nil {
		t.Fatal("a bad key is an error")
	}
	other := New(srv.URL+"/elsewhere", "k") // a server without the endpoint
	if w, err := other.Usage(context.Background()); w != nil || err != nil {
		t.Fatalf("no endpoint: %+v %v", w, err)
	}
}

func TestStreamCarriesWeekAndLastTurn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("x-kyro-week-used-percent", "100")
		w.Header().Set("x-kyro-last-turn", "1")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Wrapping up.\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil || !res.LastTurn || res.Week == nil || res.Week.State != "last_turn" || res.Content != "Wrapping up." {
		t.Fatalf("%+v %v", res, err)
	}
}
