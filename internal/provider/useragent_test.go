package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

func TestUserAgent(t *testing.T) {
	cases := []struct{ ver, goos, want string }{
		{"v0.1.57", "darwin", "kyro-harness/0.1.57 (macOS)"},
		{"v0.1.57", "windows", "kyro-harness/0.1.57 (Windows)"},
		{"v0.1.57", "linux", "kyro-harness/0.1.57 (Linux)"},
		{"0.1.0-dev", "freebsd", "kyro-harness/0.1.0-dev (FreeBSD)"},
		{"v1.2.3+abc", "plan9", "kyro-harness/1.2.3+abc (Plan 9)"},
		{"", "linux", "kyro-harness/dev (Linux)"},
		{"v0.2 (beta)\r\nX-Evil: 1", "linux", "kyro-harness/0.2betaX-Evil1 (Linux)"},
		{"v0.1.57", "newos-9", "kyro-harness/0.1.57 (newos9)"},
		// A version that would name another app is left out.
		{"v1-codex", "linux", "kyro-harness (Linux)"},
		{"Claude-Code-2", "darwin", "kyro-harness (macOS)"},
		{"opencode", "windows", "kyro-harness (Windows)"},
	}
	for _, c := range cases {
		if got := UserAgent(c.ver, c.goos); got != c.want {
			t.Errorf("UserAgent(%q, %q) = %q, want %q", c.ver, c.goos, got, c.want)
		}
	}
	for _, goos := range []string{"darwin", "windows", "linux", "android", "ios", "openbsd", "netbsd", "dragonfly", "illumos", "solaris", "aix", "js", "wasip1"} {
		ua := UserAgent("v0.1.57", goos)
		if !strings.HasPrefix(ua, "kyro-harness/0.1.57 (") || namesOtherApp(ua) || strings.Contains(ua, "("+goos+")") && goos != "illumos" {
			t.Errorf("%s: %q", goos, ua)
		}
	}
	if !strings.HasPrefix(userAgent, "kyro-harness/") || namesOtherApp(userAgent) {
		t.Fatalf("this build's User-Agent: %q", userAgent)
	}
}

// Every request Kyro's own client sends carries its User-Agent: the model
// list (and llama.cpp's /props beside it), the chat, a dropped stream picked
// up again, the week, and a ping.
func TestEveryRequestCarriesTheUserAgent(t *testing.T) {
	quickWaits(t)
	var mu sync.Mutex
	seen := map[string]string{} // "METHOD /path" to its User-Agent
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.Path] = r.Header.Get("User-Agent")
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "m"}}})
		case "/props":
			fmt.Fprint(w, `{"default_generation_settings":{"n_ctx":8192}}`)
		case "/v1/usage":
			fmt.Fprint(w, `{"object":"usage","week":{"limited":true,"used_percent":5}}`)
		case "/v1/chat/completions":
			mu.Lock()
			posts++
			mu.Unlock()
			w.Header().Set("X-Kyro-Stream-Id", "s1")
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "id: 1\ndata: {\"choices\":[{\"delta\":{\"content\":\"Hal\"}}]}\n\n") // and the stream drops
		case "/v1/kyro/streams/s1":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "id: 2\ndata: {\"choices\":[{\"delta\":{\"content\":\"f.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "key")
	ctx := context.Background()
	if ms, err := c.Models(ctx); err != nil || len(ms) != 1 || ms[0].Context != 8192 {
		t.Fatalf("models: %v %+v", err, ms)
	}
	c.remember([]ModelInfo{{ID: "m", Chats: 2}}) // a model that runs two chats at once: a helper's stream is kept
	res, err := c.Stream(ctx, Request{Model: "m", Helper: true, Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err != nil || res.Content != "Half." {
		t.Fatalf("stream: %v %+v", err, res)
	}
	if _, err := c.Usage(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, k := range []string{"GET /v1/models", "GET /props", "POST /v1/chat/completions", "GET /v1/kyro/streams/s1", "GET /v1/usage"} {
		if seen[k] != userAgent {
			t.Errorf("%s sent User-Agent %q, want %q", k, seen[k], userAgent)
		}
	}
	if posts != 1 {
		t.Fatalf("the dropped stream was sent again %d times instead of picked up", posts-1)
	}
}

// TestUserAgentNamesKyroDesktop: Kyro Desktop's session cores send their
// own word, made again when the app is set.
func TestUserAgentNamesKyroDesktop(t *testing.T) {
	defer product.Set(product.KyroCode)
	product.Set(product.KyroDesktop)
	if got := UserAgent("v0.1.80", "windows"); got != "kyro-desktop/0.1.80 (Windows)" {
		t.Fatalf("desktop UA = %q", got)
	}
	if !strings.HasPrefix(userAgent, "kyro-desktop/") {
		t.Fatalf("the requests' UA = %q", userAgent)
	}
	product.Set(product.KyroCode)
	if !strings.HasPrefix(userAgent, "kyro-harness/") {
		t.Fatalf("Kyro Code's UA = %q", userAgent)
	}
}
