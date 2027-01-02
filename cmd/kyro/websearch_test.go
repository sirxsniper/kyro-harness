package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// searchConsole is a Kyro console's POST /v1/kyro/web/search, taking the
// one access token it gave; it records the Authorization of each search.
type searchConsole struct {
	srv  *httptest.Server
	mu   sync.Mutex
	auth []string
}

func newSearchConsole(t *testing.T) *searchConsole {
	c := &searchConsole{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.auth = append(c.auth, r.Header.Get("Authorization"))
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/kyro/web/search" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+meToken {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"no credential"}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "web.search", "provider": "searxng", "cached": false, "fallback": nil,
			"results": []any{map[string]any{"title": "From the console", "url": "https://c.example/1", "snippet": "found"}}})
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *searchConsole) signIn(t *testing.T, server string) {
	t.Helper()
	u := c.srv.URL
	if _, err := signin.Save(server, &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: meToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_0000000000000000000000000000000000000000001",
		RefreshUntil: time.Now().Add(60 * 24 * time.Hour), SignedIn: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

// Where searches go is read from the settings as saved now, each time the
// web client asks: a sign-in made after start (kyro login elsewhere, Kyro
// Desktop's sign-in step) is used, a signed-out console dropped, and a
// SearXNG address set in Settings taken, KYRO_SEARXNG_URL winning.
func TestWebRouteFollowsTheSettings(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("KYRO_SEARXNG_URL", "")
	t.Setenv("EXA_API_KEY", "")
	c := newSearchConsole(t)
	s, _ := config.Load()
	s.Providers = []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1", Preset: "kyro"}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	o := webOptions(s)
	if o.Route == nil || o.ConsoleURL != "" || o.ExaKey != "" {
		t.Fatalf("options %+v", o)
	}
	route := o.Route
	if r := route(); r.ConsoleURL != "" || r.SearxngURL != "" {
		t.Fatalf("not signed in: %+v", r)
	}

	// Signed in while Kyro runs: the console, with a client that carries
	// the sign-in, the same one each time.
	c.signIn(t, "kyro")
	r := route()
	if r.ConsoleURL != c.srv.URL+"/v1" || r.ConsoleHTTP == nil || r.ConsoleKey != "" {
		t.Fatalf("signed in: %+v", r)
	}
	if again := route(); again.ConsoleHTTP != r.ConsoleHTTP {
		t.Fatal("a new client for the same console")
	}
	w := web.New(web.Options{ExaURL: "http://127.0.0.1:1", Route: route})
	out, via, err := w.SearchSource(context.Background(), "proxmox nfs share", 3)
	if err != nil || via != "console:searxng" || !strings.Contains(out, "From the console") {
		t.Fatalf("search: %s %v\n%s", via, err, out)
	}
	c.mu.Lock()
	sent := append([]string(nil), c.auth...)
	c.mu.Unlock()
	if len(sent) != 1 || sent[0] != "Bearer "+meToken {
		t.Fatalf("sent %v", sent)
	}

	// A SearXNG address saved in Settings (another process's save): taken;
	// the variable wins over it.
	fresh, _ := config.Load()
	fresh.SearxngURL = "http://192.0.2.10:8888"
	if err := fresh.Save(); err != nil {
		t.Fatal(err)
	}
	if r := route(); r.SearxngURL != "http://192.0.2.10:8888" {
		t.Fatalf("searxng_url: %+v", r)
	}
	t.Setenv("KYRO_SEARXNG_URL", "http://192.0.2.11:8888")
	if r := route(); r.SearxngURL != "http://192.0.2.11:8888" {
		t.Fatalf("KYRO_SEARXNG_URL: %+v", r)
	}

	// Signed out: dropped.
	if _, err := signin.Drop("kyro"); err != nil {
		t.Fatal(err)
	}
	if r := route(); r.ConsoleURL != "" {
		t.Fatalf("signed out: %+v", r)
	}

	// A console set up with a key sends the key.
	config.SetKey("kyro", "kyro_sk_key")
	fresh, _ = config.Load()
	fresh.Providers[0].KeyName = "kyro"
	fresh.Save()
	if r := route(); r.ConsoleURL != c.srv.URL+"/v1" || r.ConsoleKey != "kyro_sk_key" {
		t.Fatalf("with a key: %+v", r)
	}
}

// No Exa key is needed: the connections list says web search is free,
// where it goes in order, and that Exa is only the fallback.
func TestConnectionsWebSearchRow(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("KYRO_SEARXNG_URL", "http://192.0.2.10:8888")
	t.Setenv("EXA_API_KEY", "")
	exa := httptest.NewServer(http.NotFoundHandler())
	defer exa.Close()
	s := &config.Settings{IdleTimeoutSec: 60}
	o := webOptions(s)
	o.ExaURL = exa.URL
	rows := connections(context.Background(), s, web.New(o))
	var ws, ex *struct{ Address, Account, Kind string }
	for _, r := range rows {
		switch r.Name {
		case "Web search":
			ws = &struct{ Address, Account, Kind string }{r.Address, r.Account, r.Kind}
		case "Exa":
			ex = &struct{ Address, Account, Kind string }{r.Address, r.Account, r.Kind}
		}
	}
	if ws == nil || ws.Address != "SearXNG → Exa" || ws.Account != "no key needed" || ws.Kind != "free, Exa only as the fallback" {
		t.Fatalf("web search row %+v", ws)
	}
	if ex == nil || ex.Kind != "web search and fetch fallback" {
		t.Fatalf("Exa row %+v", ex)
	}
}
