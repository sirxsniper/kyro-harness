package web

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"status/internal/hub"
)

func TestHiddenVisitorsLeave(t *testing.T) {
	h := hub.New()
	srv := httptest.NewServer(Handler(h)) // Close would wait for a visitor who hangs
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	before := runtime.NumGoroutine()
	for range 20 {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		h.Publish("one\ntwo")
		line, err := bufio.NewReader(resp.Body).ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "data: one") {
			t.Fatalf("the first line is %q, %v", line, err)
		}
		cancel()
		resp.Body.Close()
	}
	// Nothing is published any more: a quiet hub must notice too.
	for range 100 {
		if h.Len() == 0 && runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("%d visitors who left are still subscribed, %d goroutines stay behind", h.Len(), runtime.NumGoroutine()-before)
}
