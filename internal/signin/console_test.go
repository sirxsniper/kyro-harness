package signin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeConsole is a Kyro console's sign-in, as its API guide describes it,
// on this machine: discovery, the device grant, the token endpoint (both
// grants, a new pair on every refresh, each refresh token good once),
// revocation and the /v1 routes. Its sign-in endpoints are at paths of its
// own, so Kyro finds them only by reading its document.
type fakeConsole struct {
	srv *httptest.Server

	mu       sync.Mutex
	n        int               // tokens issued
	access   map[string]bool   // the access tokens that work
	refresh  map[string]string // refresh token: live, used or revoked
	usedAt   map[string]time.Time
	polls    []string // the answers to the next device code polls: pending, slow, slow429, expired, denied, denied:<why>, ok
	device   url.Values
	pollForm url.Values
	sent     []string    // each refresh token sent, in order
	sentAt   []time.Time // when, by the package's clock
	revoked  url.Values
	v1       []*http.Request // every /v1 request
	bodies   []string        // and its body
	// reject answers the next /v1 requests 401 invalid_token whatever
	// they carry; forbid answers them 403 with this message.
	reject int
	forbid string
	// onRefresh, when set, answers a refresh itself (true) or lets the
	// console answer (false).
	onRefresh func(w http.ResponseWriter, tok string) bool
	// refreshWait holds every refresh answer this long.
	refreshWait time.Duration
	grace       time.Duration // a used refresh token sent again within this gets a pair (a lost answer)
}

func newConsole(t *testing.T) *fakeConsole {
	c := &fakeConsole{access: map[string]bool{}, refresh: map[string]string{}, usedAt: map[string]time.Time{}, grace: LostWindow}
	c.srv = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.srv.Close)
	return c
}

// base is the server's address, as Kyro keeps it.
func (c *fakeConsole) base() string { return c.srv.URL + "/v1" }

// pair issues a new access and refresh token, as the console writes them.
func (c *fakeConsole) pair() (string, string) {
	c.n++
	at, rt := fmt.Sprintf("kyro_at_%043d", c.n), fmt.Sprintf("kyro_rt_%043d", c.n)
	c.access[at], c.refresh[rt] = true, "live"
	return at, rt
}

func tokenJSON(w http.ResponseWriter, at, rt string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600,"refresh_token":%q,"scope":"inference"}`, at, rt)
}

func oauthJSON(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}

// drop closes the connection without an answer: the request went out, its
// answer is lost on the way.
func drop(w http.ResponseWriter) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		conn.Close()
	}
}

func (c *fakeConsole) serve(w http.ResponseWriter, r *http.Request) {
	u := c.srv.URL
	switch {
	case r.URL.Path == "/.well-known/oauth-authorization-server":
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": u, "device_authorization_endpoint": u + "/auth/x-device", "token_endpoint": u + "/auth/x-token",
			"revocation_endpoint": u + "/auth/x-revoke", "userinfo_endpoint": u + "/v1/me",
			"grant_types_supported": []string{grantDevice, "refresh_token"}, "scopes_supported": []string{"inference"},
			"token_endpoint_auth_methods_supported": []string{"none"},
		})
	case r.URL.Path == "/auth/x-device" && r.Method == http.MethodPost:
		r.ParseForm()
		c.mu.Lock()
		c.device = r.PostForm
		c.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{
			"device_code": "dev-code-1", "user_code": "WDJB-MJHT", "verification_uri": u + "/device",
			"verification_uri_complete": u + "/device?user_code=WDJB-MJHT", "expires_in": 900, "interval": 5,
		})
	case r.URL.Path == "/auth/x-token" && r.Method == http.MethodPost:
		r.ParseForm()
		if r.PostForm.Get("client_id") != ClientID {
			oauthJSON(w, 401, "invalid_client", "unknown client")
			return
		}
		switch r.PostForm.Get("grant_type") {
		case grantDevice:
			c.devicePoll(w, r.PostForm)
		case "refresh_token":
			c.refreshGrant(w, r.PostForm.Get("refresh_token"))
		default:
			oauthJSON(w, 400, "unsupported_grant_type", "")
		}
	case r.URL.Path == "/auth/x-revoke" && r.Method == http.MethodPost:
		r.ParseForm()
		c.mu.Lock()
		c.revoked = r.PostForm
		c.refresh[r.PostForm.Get("token")] = "revoked"
		c.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		c.api(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (c *fakeConsole) devicePoll(w http.ResponseWriter, form url.Values) {
	c.mu.Lock()
	c.pollForm = form
	next := "ok"
	if len(c.polls) > 0 {
		next, c.polls = c.polls[0], c.polls[1:]
	}
	var at, rt string
	if next == "ok" {
		at, rt = c.pair()
	}
	c.mu.Unlock()
	switch next {
	case "pending":
		oauthJSON(w, 400, "authorization_pending", "")
	case "slow":
		oauthJSON(w, 400, "slow_down", "")
	case "slow429":
		w.Header().Set("Retry-After", "20")
		oauthJSON(w, 429, "slow_down", "too many requests; wait 20 seconds")
	case "expired":
		oauthJSON(w, 400, "expired_token", "")
	case "denied":
		oauthJSON(w, 400, "access_denied", "")
	default:
		if why, ok := strings.CutPrefix(next, "denied:"); ok {
			oauthJSON(w, 400, "access_denied", why)
			return
		}
		tokenJSON(w, at, rt)
	}
}

func (c *fakeConsole) refreshGrant(w http.ResponseWriter, tok string) {
	c.mu.Lock()
	c.sent = append(c.sent, tok)
	c.sentAt = append(c.sentAt, now())
	hook, wait := c.onRefresh, c.refreshWait
	c.mu.Unlock()
	if hook != nil && hook(w, tok) {
		return
	}
	time.Sleep(wait)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.refresh[tok] {
	case "live":
		c.refresh[tok], c.usedAt[tok] = "used", now()
	case "used":
		if now().Sub(c.usedAt[tok]) > c.grace {
			for k := range c.access {
				c.access[k] = false
			}
			oauthJSON(w, 400, "invalid_grant", "refresh token reuse detected; the device was signed out")
			return
		}
	case "revoked":
		oauthJSON(w, 400, "invalid_grant", "the device was signed out")
		return
	default:
		oauthJSON(w, 400, "invalid_grant", "unknown refresh_token")
		return
	}
	at, rt := c.pair()
	tokenJSON(w, at, rt)
}

func (c *fakeConsole) api(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.v1 = append(c.v1, r)
	c.bodies = append(c.bodies, string(body))
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	ok := c.access[tok]
	reject, forbid := c.reject > 0, c.forbid
	if reject {
		c.reject--
	}
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case forbid != "":
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": forbid, "type": "forbidden"}})
		return
	case reject || !ok:
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="the access token is not valid"`)
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"the access token is not valid","type":"invalid_token"}}`)
		return
	}
	switch r.URL.Path {
	case "/v1/models":
		fmt.Fprint(w, `{"object":"list","data":[{"id":"nova","object":"model","loaded":true,"context_length":131072}]}`)
	case "/v1/me":
		fmt.Fprint(w, `{"object":"account","account":{"id":7,"display_name":"Dana Cole","plan":{"role":"owner","limited":true}}}`)
	case "/v1/chat/completions":
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	default:
		http.NotFound(w, r)
	}
}

// signIn gives the console a signed-in device and keeps its tokens as
// server's, the access token with left to run.
func (c *fakeConsole) signIn(t *testing.T, server string, left time.Duration) *Session {
	t.Helper()
	c.mu.Lock()
	at, rt := c.pair()
	c.mu.Unlock()
	u := c.srv.URL
	st := &Stored{Console: u, TokenURL: u + "/auth/x-token", RevokeURL: u + "/auth/x-revoke", MeURL: u + "/v1/me",
		Access: at, AccessUntil: now().Add(left), Refresh: rt, RefreshUntil: now().Add(refreshLife), SignedIn: now()}
	s, err := Save(server, st)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (c *fakeConsole) refreshes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.sent...)
}

func (c *fakeConsole) requests() []*http.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*http.Request(nil), c.v1...)
}

// fakeClock is the package's clock for a test: it starts at a fixed time
// and moves on only when the code waits (sleep) or the test moves it.
type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	slept  []time.Duration
	asleep func(d time.Duration) // runs at each wait, after the clock moved
}

func useClock(t *testing.T) *fakeClock {
	c := &fakeClock{t: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	oldNow, oldSleep := now, sleep
	now = c.now
	sleep = func(ctx context.Context, d time.Duration) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.mu.Lock()
		c.t = c.t.Add(d)
		c.slept = append(c.slept, d)
		f := c.asleep
		c.mu.Unlock()
		if f != nil {
			f(d)
		}
		return ctx.Err()
	}
	t.Cleanup(func() { now, sleep = oldNow, oldSleep })
	return c
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func (c *fakeClock) waits() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.slept...)
}

// home gives the test a Kyro folder of its own.
func home(t *testing.T) string {
	d := t.TempDir()
	t.Setenv("KYRO_HOME", d)
	return d
}
