package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A helper's request ended on purpose (a stopped agent, a reply that looped)
// tells a server that keeps dropped streams to stop writing it; a network
// drop does not, so the stream can still be picked up.
func TestEndedStreamIsCancelledOnTheServer(t *testing.T) {
	deleted := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Stream-Id", "ks_abc")
			sse(w, 1, "One ")
			w.(http.Flusher).Flush()
			<-r.Context().Done() // goes on writing until the client goes
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/kyro/streams/ks_abc":
			if r.Header.Get("Authorization") != "Bearer k" {
				t.Error("the cancel sends the key")
			}
			deleted <- r.URL.Path
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx, stop := context.WithCancel(context.Background())
	got := make(chan struct{}, 1)
	go func() {
		c := keptClient(srv.URL + "/v1")
		c.APIKey = "k"
		c.Stream(ctx, Request{Model: "m", Helper: true}, func(d Delta) {
			select {
			case got <- struct{}{}:
			default:
			}
		})
	}()
	<-got
	stop() // Esc
	select {
	case p := <-deleted:
		if p != "/v1/kyro/streams/ks_abc" {
			t.Fatal(p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server was not told to stop the stream")
	}
}
