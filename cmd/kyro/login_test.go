package main

import (
	"context"
	"fmt"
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

// meConsole is a signed-in Kyro console on this machine: its /v1 routes
// take the one access token it gave, and it records what is revoked.
type meConsole struct {
	srv     *httptest.Server
	mu      sync.Mutex
	bearer  []string
	revoked []string
}

const meToken = "kyro_at_0000000000000000000000000000000000000000001"

func newMeConsole(t *testing.T) *meConsole {
	c := &meConsole{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth/revoke" {
			r.ParseForm()
			c.revoked = append(c.revoked, r.PostForm.Get("token"))
			return
		}
		c.bearer = append(c.bearer, r.URL.Path+" "+r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer "+meToken {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"the access token is not valid"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"nova","object":"model","loaded":true}]}`)
		case "/v1/me":
			fmt.Fprint(w, `{"object":"account","account":{"display_name":"Dana Cole","plan":{"role":"owner"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

// signInAs keeps a sign-in to the console as server's.
func (c *meConsole) signInAs(t *testing.T, server string) {
	t.Helper()
	u := c.srv.URL
	_, err := signin.Save(server, &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: meToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_0000000000000000000000000000000000000000001",
		RefreshUntil: time.Now().Add(60 * 24 * time.Hour), SignedIn: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
}

// A Kyro console with no key uses its sign-in on every request, says who
// is signed in and when the sign-in ends where the servers are listed
// (/connect, kyro doctor), and one with a key sends the key, not a token.
func TestSignedInServerUsesItsSignIn(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	c := newMeConsole(t)
	s := &config.Settings{IdleTimeoutSec: 60, Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1", Preset: "kyro"}}}
	p := s.Providers[0]
	if got := keyState(p); got != "not signed in and no key: sign in with /connect or kyro login" {
		t.Fatalf("before signing in: %q", got)
	}
	_, err := connectModel(s, config.ModelRef{Provider: "kyro", Model: "nova"})
	if err == nil || err.Error() != "Not signed in to this Kyro console: sign in with /connect." {
		t.Fatalf("connecting before signing in: %v", err)
	}
	c.signInAs(t, "kyro")
	if _, err := connectModel(s, config.ModelRef{Provider: "kyro", Model: "nova"}); err != nil {
		t.Fatal(err)
	}
	exa := httptest.NewServer(http.NotFoundHandler()) // web search is not what this test is about
	defer exa.Close()
	rows := connections(context.Background(), s, web.New(web.Options{ExaURL: exa.URL}))
	if !strings.HasPrefix(rows[0].Account, "Signed in as Dana Cole (owner) · sign-in ends ") || !rows[0].OK {
		t.Fatalf("row: %+v", rows[0])
	}
	for _, b := range c.bearer {
		if !strings.HasSuffix(b, "Bearer "+meToken) {
			t.Fatalf("sent %q", b)
		}
	}

	// A key set for it is what it sends.
	c.bearer = nil
	config.SetKey("kyro", "kyro_sk_key")
	p.KeyName = "kyro"
	clientFor(p, s).Models(context.Background())
	if len(c.bearer) != 1 || !strings.HasSuffix(c.bearer[0], "Bearer kyro_sk_key") || !strings.HasPrefix(keyState(p), "key ") {
		t.Fatalf("with a key: %v, %q", c.bearer, keyState(p))
	}
}

// kyro login signs in to the one Kyro console, or the one named; several
// need a name, and a server that is no Kyro console is refused.
func TestLoginServerChoice(t *testing.T) {
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Preset: "kyro"}, {Name: "spark", Preset: "llamacpp"}}}
	if p, found, err := loginServer(s, nil); err != nil || !found || p.Name != "kyro" {
		t.Fatalf("one console: %+v %v %v", p, found, err)
	}
	if _, _, err := loginServer(s, []string{"spark"}); err == nil || !strings.Contains(err.Error(), "spark is not a Kyro console") {
		t.Fatalf("not a console: %v", err)
	}
	if _, _, err := loginServer(s, []string{"nothing"}); err == nil {
		t.Fatal("no such server")
	}
	s.Providers = append(s.Providers, config.Provider{Name: "kyro-2", Preset: "kyro"})
	if _, _, err := loginServer(s, nil); err == nil || !strings.Contains(err.Error(), "kyro, kyro-2") {
		t.Fatalf("several: %v", err)
	}
	if p, found, err := loginServer(s, []string{"kyro-2"}); err != nil || !found || p.Name != "kyro-2" {
		t.Fatalf("named: %+v %v", p, err)
	}
	if p, found, err := loginServer(&config.Settings{}, nil); err != nil || found || p.Name != "" {
		t.Fatalf("none set up: %+v %v %v", p, found, err)
	}
	if n := freeName(s, "kyro"); n != "kyro-3" {
		t.Fatalf("free name: %s", n)
	}
}

// kyro logout revokes the sign-in at the console and deletes it.
func TestLogoutRevokesAndDeletes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	c := newMeConsole(t)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1", Preset: "kyro"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	c.signInAs(t, "kyro")
	if err := runLogout(nil); err != nil {
		t.Fatal(err)
	}
	if signin.SignedIn("kyro") || len(c.revoked) != 1 || !strings.HasPrefix(c.revoked[0], "kyro_rt_") {
		t.Fatalf("signed in %v, revoked %v", signin.SignedIn("kyro"), c.revoked)
	}
	if err := runLogout([]string{"nothing"}); err == nil {
		t.Fatal("no such server")
	}
}
