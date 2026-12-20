package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// said runs f and gives what it printed.
func said(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	out := make(chan string)
	go func() { b, _ := io.ReadAll(r); out <- string(b) }()
	defer func() {
		os.Stdout = old
		w.Close()
	}()
	f()
	os.Stdout = old
	w.Close()
	return <-out
}

// codeConsole is a Kyro console on this machine whose device grant gives
// tokens at the first poll, whose model list fails, and which records what
// is revoked.
type codeConsole struct {
	srv     *httptest.Server
	mu      sync.Mutex
	revoked []string
}

func newCodeConsole(t *testing.T) *codeConsole {
	c := &codeConsole{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := c.srv.URL
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			json.NewEncoder(w).Encode(map[string]any{"issuer": u, "device_authorization_endpoint": u + "/oauth/device/code",
				"token_endpoint": u + "/oauth/token", "revocation_endpoint": u + "/oauth/revoke", "userinfo_endpoint": u + "/v1/me",
				"grant_types_supported": []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"}})
		case "/oauth/device/code":
			json.NewEncoder(w).Encode(map[string]any{"device_code": "d1", "user_code": "WDJB-MJHT", "verification_uri": u + "/device",
				"expires_in": 600, "interval": 1})
		case "/oauth/token":
			fmt.Fprint(w, `{"access_token":"kyro_at_0000000000000000000000000000000000000000005","token_type":"Bearer","expires_in":3600,"refresh_token":"kyro_rt_0000000000000000000000000000000000000000005"}`)
		case "/oauth/revoke":
			r.ParseForm()
			c.mu.Lock()
			c.revoked = append(c.revoked, r.PostForm.Get("token"))
			c.mu.Unlock()
		default:
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"the model list is not available"}}`)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *codeConsole) revokes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.revoked...)
}

// kyro login signs out a new sign-in it does not keep: here, one whose
// console does not list its models.
func TestLoginSignsOutWhatItDoesNotKeep(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("SSH_CONNECTION", "10.0.0.2 5022 10.0.0.1 22") // no browser opens
	c := newCodeConsole(t)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1", Preset: "kyro"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	var err error
	said(t, func() { err = runLogin(nil) })
	if err == nil || !strings.Contains(err.Error(), "did not list its models") {
		t.Fatalf("error: %v", err)
	}
	if got := c.revokes(); len(got) != 1 || got[0] != "kyro_rt_0000000000000000000000000000000000000000005" || signin.SignedIn("kyro") {
		t.Fatalf("revoked %v, signed in %v", got, signin.SignedIn("kyro"))
	}
}

// kyro setup replaces a server's key with a sign-in, or its sign-in with a
// key, only once the last question is answered, and says so as the screen
// and kyro login do. A setup stopped at the last question changes nothing.
func TestSetupReplacesOnlyOnceAllIsAnswered(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // no system key store: keys go to the test's own keys.json
	c := newMeConsole(t)
	u := c.srv.URL
	base := u + "/v1"
	stop := func() (string, error) { return "", tui.ErrCancelled }
	auto := func() (string, error) { return "auto", nil }

	// A key the sign-in replaces.
	if err := config.SetKey("kyro", "kyro_sk_old"); err != nil {
		t.Fatal(err)
	}
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: base, Preset: "kyro", KeyName: "kyro"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	held := signin.Hold(&signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: meToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_0000000000000000000000000000000000000000002",
		RefreshUntil: time.Now().Add(60 * 24 * time.Hour), SignedIn: time.Now()})
	p := config.Provider{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: base, Preset: "kyro"}
	kept, err := keepServer(s, p, "nova", held, stop)
	if kept || !errors.Is(err, tui.ErrCancelled) || config.GetKey("kyro", "") != "kyro_sk_old" || signin.SignedIn("kyro") {
		t.Fatalf("stopped: kept %v, %v, key %q, signed in %v", kept, err, config.GetKey("kyro", ""), signin.SignedIn("kyro"))
	}
	if on, _ := config.Load(); on.Mode == "auto" || on.Model.Model != "" || on.Providers[0].KeyName != "kyro" {
		t.Fatalf("saved when stopped: %+v", on)
	}
	out := said(t, func() { kept, err = keepServer(s, p, "nova", held, auto) })
	if !kept || err != nil || config.GetKey("kyro", "") != "" || !signin.SignedIn("kyro") || !strings.Contains(out, "The sign-in replaces the API key kyro had.") {
		t.Fatalf("answered: kept %v, %v, key %q, signed in %v\n%s", kept, err, config.GetKey("kyro", ""), signin.SignedIn("kyro"), out)
	}
	if on, _ := config.Load(); on.Mode != "auto" || on.Providers[0].KeyName != "" || on.Model.Model != "nova" {
		t.Fatalf("saved: %+v", on)
	}

	// The sign-in a key replaces: the console is told.
	if err := config.SetKey("kyro", "kyro_sk_new"); err != nil {
		t.Fatal(err)
	}
	p.KeyName = "kyro"
	if kept, err := keepServer(s, p, "nova", nil, stop); kept || err == nil || !signin.SignedIn("kyro") || len(c.revoked) != 0 {
		t.Fatalf("stopped: %v, signed in %v, revoked %v", err, signin.SignedIn("kyro"), c.revoked)
	}
	out = said(t, func() { _, err = keepServer(s, p, "nova", nil, auto) })
	if err != nil || signin.SignedIn("kyro") || !strings.Contains(out, "It replaces the Kyro sign-in kyro had.") {
		t.Fatalf("answered: %v, signed in %v\n%s", err, signin.SignedIn("kyro"), out)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.revoked) != 1 || c.revoked[0] != "kyro_rt_0000000000000000000000000000000000000000002" {
		t.Fatalf("revoked: %v", c.revoked)
	}
}

// kyro uninstall --all signs out every server signed in with a Kyro account
// before it deletes Kyro's folder, so the console does not keep the
// devices.
func TestUninstallSignsOut(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	c := newMeConsole(t)
	c.signInAs(t, "kyro")
	c.signInAs(t, "kyro-2")
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Preset: "kyro"}, {Name: "kyro-2", Preset: "kyro"}, {Name: "spark", Preset: "llamacpp"}}}
	signOutAll(s)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.revoked) != 2 || signin.SignedIn("kyro") || signin.SignedIn("kyro-2") {
		t.Fatalf("revoked %v", c.revoked)
	}
}
