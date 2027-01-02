package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// H3: a program's headers for a turn are checked, then go on every request
// to the model server while they are set (a chat, the model list) and on
// none once taken off; a redirect to another host drops them with the key.
func TestTurnHeaders(t *testing.T) {
	for _, bad := range []map[string]string{
		{"Authorization": "x"}, {"Cookie": "a"}, {"Host": "h"}, {"X-Api-Key": "k"}, {"x-session-affinity": "s"}, {"X-Kyro-Resume": "1"},
		{"Kyro-Turn": "v"}, {"X-": "v"}, {"X-a_b": "v"}, {"X-" + strings.Repeat("a", 65): "v"},
		{"X-A": ""}, {"X-A": strings.Repeat("v", 513)}, {"X-A": "tab\there"}, {"X-A": "é"},
		{"X-A": "1", "X-B": "2", "X-C": "3", "X-D": "4", "X-E": "5"}, {"X-A": "1", "x-a": "2"},
	} {
		if h, err := CheckTurnHeaders(bad); err == nil {
			t.Fatalf("%v passed as %v", bad, h)
		}
	}
	h, err := CheckTurnHeaders(map[string]string{"x-kyro-agent-turn": "t.chat.mac", "X-B": strings.Repeat("v", 512)})
	if err != nil || h.Get("X-Kyro-Agent-Turn") != "t.chat.mac" || len(h) != 2 {
		t.Fatalf("%v %v", h, err)
	}
	if h, err := CheckTurnHeaders(nil); h != nil || err != nil {
		t.Fatalf("none: %v %v", h, err)
	}

	var mu sync.Mutex
	var seen []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, "other:"+r.Header.Get("X-Kyro-Agent-Turn")+":"+r.Header.Get("Authorization"))
		mu.Unlock()
		w.Write([]byte(`{"data": []}`))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r) // a llama.cpp server's own routes, asked without the key
			return
		}
		mu.Lock()
		seen = append(seen, r.URL.Path+":"+r.Header.Get("X-Kyro-Agent-Turn"))
		mu.Unlock()
		if r.URL.Path == "/v1/moved/models" {
			http.Redirect(w, r, other.URL+"/v1/models", http.StatusFound)
			return
		}
		w.Write([]byte(`{"data": [{"id": "m"}]}`))
	}))
	defer srv.Close()
	t.Cleanup(func() { SetTurnHeaders(nil) })
	c := New(srv.URL+"/v1", "key")
	SetTurnHeaders(h)
	h.Set("X-Kyro-Agent-Turn", "changed later") // a copy was kept
	c.Models(context.Background())
	New(srv.URL+"/v1/moved", "key").Models(context.Background())
	SetTurnHeaders(nil)
	c.Models(context.Background())
	mu.Lock()
	defer mu.Unlock()
	want := []string{"/v1/models:t.chat.mac", "/v1/moved/models:t.chat.mac", "other::", "/v1/models:"}
	if strings.Join(seen, " ") != strings.Join(want, " ") {
		t.Fatalf("seen %q\nwant %q", seen, want)
	}
}

// kyro-agent review M-4: a redirect that comes after the turn ended (its
// headers taken off between the request and the redirect) still drops the
// turn's header the request carried; headers a turn never set stay.
func TestTurnHeadersDroppedOnARedirectAfterTheTurn(t *testing.T) {
	t.Cleanup(func() { SetTurnHeaders(nil) })
	h, _ := CheckTurnHeaders(map[string]string{"X-Kyro-Agent-Turn": "t.chat.mac"})
	SetTurnHeaders(h)
	first, _ := http.NewRequest("GET", "https://console.example/v1/models", nil)
	withTurnHeaders(first)
	first.Header.Set("X-Other", "kept")
	SetTurnHeaders(nil) // the turn ended while the request was on its way
	next, _ := http.NewRequest("GET", "https://elsewhere.example/v1/models", nil)
	next.Header = first.Header.Clone() // what Go copies onto the redirect
	if err := keepKeyHome(next, []*http.Request{first}); err != nil {
		t.Fatal(err)
	}
	if next.Header.Get("X-Kyro-Agent-Turn") != "" || next.Header.Get("X-Other") != "kept" {
		t.Fatalf("the redirect's headers: %v", next.Header)
	}
}
