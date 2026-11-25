package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTransient(t *testing.T) {
	no := http.Header{}
	no.Set("x-should-retry", "false")
	no.Set("x-kyro-state", "resting")
	yes := http.Header{}
	yes.Set("x-should-retry", "true")
	cases := []struct {
		err  error
		want bool
	}{
		{&ConnError{URL: "u", Err: errors.New("dial tcp: connection refused")}, true},
		{&ConnError{URL: "u", Err: fmt.Errorf("x: %w", context.Canceled)}, false},
		{&BrokenError{Err: errors.New("unexpected EOF")}, true},
		{&APIError{Status: 502, Body: "bad gateway"}, true},
		{&APIError{Status: 503, Body: "busy"}, true},
		{&APIError{Status: 504}, true},
		{&APIError{Status: 529}, true},
		{&APIError{Status: 503, Header: no, Body: `{"error":{"message":"Kyro is resting right now."}}`}, false},
		{&APIError{Status: 500, Body: "template error"}, false},
		{&APIError{Status: 500, Header: yes}, true},
		{&APIError{Status: 400, Body: "context too long"}, false},
		{&APIError{Status: 401}, false},
		{&APIError{Status: 429, Body: `{"error":{"code":"insufficient_quota","message":"Weekly limit reached"}}`}, false},
		{&APIError{Status: 429, Body: `{"error":{"message":"slow down"}}`}, false},
		{errors.New("model server error: bad request"), false},
		{fmt.Errorf("no data from the model server for 10m0s"), false},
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
	if RetryWait(errors.New("x"), 1) != 2*time.Second || RetryWait(errors.New("x"), 99) != 60*time.Second {
		t.Fatal("the steps")
	}
	h := http.Header{}
	h.Set("retry-after", "20")
	if w := RetryWait(&APIError{Status: 503, Header: h}, 1); w < 19*time.Second || w > 20*time.Second {
		t.Fatalf("the server's longer wait: %v", w)
	}
	h.Set("retry-after", "3600")
	if w := RetryWait(&APIError{Status: 503, Header: h}, 1); w != 2*time.Second {
		t.Fatalf("an hour is not waited for: %v", w)
	}
}

// The stream says which errors are which.
func TestStreamErrorKinds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := New(url, "").Stream(context.Background(), Request{Model: "m"}, nil)
	var ce *ConnError
	if !errors.As(err, &ce) || !Transient(err) || Reason(err) != "the connection was refused" {
		t.Fatalf("a closed server: %v (%q)", err, Reason(err))
	}
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n"))
	}))
	defer cut.Close()
	got := ""
	_, err = New(cut.URL, "").Stream(context.Background(), Request{Model: "m"}, func(d Delta) { got += d.Content })
	var be *BrokenError
	if !errors.As(err, &be) || got != "Hel" {
		t.Fatalf("a stream cut short: %v %q", err, got)
	}
}
