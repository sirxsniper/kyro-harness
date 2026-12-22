package web

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"status/internal/hub"
)

func TestPublish(t *testing.T) {
	srv := httptest.NewServer(Handler(hub.New()))
	defer srv.Close()
	for body, want := range map[string]int{"all clear": 204, "": 400, strings.Repeat("x", 2001): 400} {
		resp, err := http.Post(srv.URL+"/publish", "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%d bytes give %d, want %d", len(body), resp.StatusCode, want)
		}
	}
}

func TestEvents(t *testing.T) {
	h := hub.New()
	srv := httptest.NewServer(Handler(h))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	time.Sleep(10 * time.Millisecond)
	h.Publish("down")
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if line != "data: down\n" {
		t.Errorf("got %q, %v", line, err)
	}
	h.Shutdown()
}
