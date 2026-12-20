package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// tinyConsole is a Kyro console's sign-in on this machine: discovery, the
// device grant (pending answers first), revocation and the /v1 routes.
type tinyConsole struct {
	srv     *httptest.Server
	mu      sync.Mutex
	pending int // device polls answered authorization_pending first
	n       int
	revoked []string
	bearer  []string
	// modelsFail answers the model list with this status (0 for the list).
	modelsFail int
}

func newTinyConsole(t *testing.T, pending int) *tinyConsole {
	c := &tinyConsole{pending: pending}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := c.srv.URL
		w.Header().Set("Content-Type", "application/json")
		c.mu.Lock()
		defer c.mu.Unlock()
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			json.NewEncoder(w).Encode(map[string]any{"issuer": u, "device_authorization_endpoint": u + "/oauth/device/code",
				"token_endpoint": u + "/oauth/token", "revocation_endpoint": u + "/oauth/revoke", "userinfo_endpoint": u + "/v1/me",
				"grant_types_supported": []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"}})
		case "/oauth/device/code":
			json.NewEncoder(w).Encode(map[string]any{"device_code": "d1", "user_code": "WDJB-MJHT", "verification_uri": u + "/device",
				"verification_uri_complete": u + "/device?user_code=WDJB-MJHT", "expires_in": 900, "interval": 1})
		case "/oauth/token":
			if c.pending > 0 {
				c.pending--
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"authorization_pending"}`)
				return
			}
			c.n++
			fmt.Fprintf(w, `{"access_token":"kyro_at_%043d","token_type":"Bearer","expires_in":3600,"refresh_token":"kyro_rt_%043d"}`, c.n, c.n)
		case "/oauth/revoke":
			r.ParseForm()
			c.revoked = append(c.revoked, r.PostForm.Get("token"))
		case "/v1/models":
			c.bearer = append(c.bearer, r.Header.Get("Authorization"))
			if c.modelsFail != 0 {
				w.WriteHeader(c.modelsFail)
				fmt.Fprint(w, `{"error":{"message":"the model list is not available"}}`)
				return
			}
			fmt.Fprint(w, `{"object":"list","data":[{"id":"nova","object":"model","loaded":true}]}`)
		case "/v1/me":
			c.bearer = append(c.bearer, r.Header.Get("Authorization"))
			fmt.Fprint(w, `{"object":"account","account":{"display_name":"Dana Cole","plan":{"role":"member"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

// quietSignIn keeps the browser closed and the spinner still for a test,
// and gives the pages that would have opened and the spinner's last tick.
func quietSignIn(t *testing.T) (opened *[]string, tick *func(time.Time) tea.Msg) {
	var pages []string
	var last func(time.Time) tea.Msg
	oldOpen, oldTick := openSignInPage, signInTick
	openSignInPage = func(p string) error { pages = append(pages, p); return nil }
	signInTick = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd { last = fn; return nil }
	t.Cleanup(func() { openSignInPage, signInTick = oldOpen, oldTick })
	return &pages, &last
}

func labels(p *picker) []string {
	var l []string
	for _, it := range p.items {
		l = append(l, it.Label)
	}
	return l
}

// A Kyro console, and only a Kyro console, offers both ways to connect:
// signing in with the Kyro account (recommended) or an API key, where it is
// added (the connect picker, onboarding) and under Servers and keys.
func TestKyroPresetOffersBothWaysOnly(t *testing.T) {
	m, _ := connectModel(t)
	kyro, _ := provider.PresetByID("kyro")
	m.askAddress(kyro)
	m.input.onSubmit("kyro.example.com")
	if m.pick == nil || strings.Join(labels(m.pick), "|") != "Sign in with your Kyro account (recommended)|Use an API key" {
		t.Fatalf("Kyro: %+v", m.pick)
	}
	for _, id := range []string{"custom", "vllm"} {
		m.pick, m.input = nil, nil
		p, _ := provider.PresetByID(id)
		m.askAddress(p)
		m.input.onSubmit("192.168.1.20:8000")
		if m.pick != nil || m.input == nil || !strings.HasPrefix(m.input.label, "API key") {
			t.Fatalf("%s: picker %+v, input %+v", id, m.pick, m.input)
		}
	}
	m.pick, m.input = nil, nil
	openai, _ := provider.PresetByID("openai")
	m.askKeyFor(openai, openai.BaseURL)
	if m.pick != nil {
		t.Fatalf("a cloud provider: %+v", m.pick)
	}

	s := m.o.Settings
	s.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example.com/v1", Preset: "kyro"},
		{Name: "spark", Kind: "openai", BaseURL: "http://10.0.0.20:8080/v1", Preset: "llamacpp"}}
	for name, want := range map[string]string{
		"kyro":  "Test the connection|Sign in with your Kyro account (recommended)|Use an API key|Change the address|Remove this server",
		"spark": "Test the connection|Set or change the key|Change the address|Remove this server",
	} {
		m.pick = nil
		m.configServers()
		for _, it := range m.pick.items {
			if it.Value == name {
				m.pick.onPick(it)
				break
			}
		}
		if got := strings.Join(labels(m.pick), "|"); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// Signing in from the screen: the code and the address in a box, the page
// opened in the browser, the wait until the code is confirmed, then who is
// signed in and the models, and the server named and saved with its
// sign-in and no key.
func TestSignInFromTheScreen(t *testing.T) {
	m, _ := connectModel(t)
	m.Update(teaSize(110, 40))
	opened, _ := quietSignIn(t)
	c := newTinyConsole(t, 1)
	kyro, _ := provider.PresetByID("kyro")
	base := c.srv.URL + "/v1"
	m.kyroWays(kyro, base)
	cmd := m.pick.onPick(m.pick.items[0])
	// The code is asked for; the box shows it.
	var wait tea.Cmd
	for _, cc := range cmd().(tea.BatchMsg) {
		if fm, ok := cc().(funcMsg); ok {
			wait = fm(m)
		}
	}
	box := ansi.Strip(m.viewPicker())
	if !strings.Contains(box, "Code     WDJB-MJHT") || !strings.Contains(box, "Address  "+c.srv.URL+"/device ") ||
		!strings.Contains(box, "Direct   "+c.srv.URL+"/device?user_code=WDJB-MJHT") || !strings.Contains(box, "Waiting for you to confirm") {
		t.Fatalf("the box:\n%s", box)
	}
	if len(*opened) != 1 || (*opened)[0] != c.srv.URL+"/device?user_code=WDJB-MJHT" {
		t.Fatalf("opened: %v", *opened)
	}
	runConnect(m, wait)
	if m.input == nil || !strings.HasPrefix(m.input.label, "Signed in as Dana Cole (member), 1 model. Name this server") {
		t.Fatalf("after the wait: %+v (picker %v)", m.input, m.pick != nil)
	}
	runConnect(m, m.input.onSubmit(""))
	saved, ok := m.o.Settings.Provider("kyro")
	if !ok || saved.KeyName != "" || saved.KeyEnv != "" || saved.Preset != "kyro" || saved.BaseURL != base {
		t.Fatalf("saved: %+v", saved)
	}
	if !signin.SignedIn("kyro") || !strings.HasPrefix(signin.Status("kyro"), "Signed in as Dana Cole (member)") {
		t.Fatalf("status: %q", signin.Status("kyro"))
	}
	for _, b := range c.bearer {
		if !strings.HasPrefix(b, "Bearer kyro_at_") {
			t.Fatalf("sent %q", b)
		}
	}
}

// Esc closes the box and stops the wait: nothing is saved.
func TestSignInEscStops(t *testing.T) {
	m, _ := connectModel(t)
	m.Update(teaSize(110, 40))
	_, tick := quietSignIn(t)
	c := newTinyConsole(t, 1000)
	kyro, _ := provider.PresetByID("kyro")
	m.kyroWays(kyro, c.srv.URL+"/v1")
	cmd := m.pick.onPick(m.pick.items[0])
	var wait tea.Cmd
	for _, cc := range cmd().(tea.BatchMsg) {
		if fm, ok := cc().(funcMsg); ok {
			wait = fm(m)
		}
	}
	m.keyPicker(tea.KeyMsg{Type: tea.KeyEsc})
	if m.pick != nil || *tick == nil {
		t.Fatal("the box is still open")
	}
	runConnect(m, func() tea.Msg { return (*tick)(time.Now()) }) // the spinner's next turn sees it closed
	done := make(chan struct{})
	go func() { runConnect(m, wait); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after Esc")
	}
	if signin.SignedIn("kyro") || len(m.o.Settings.Providers) != 0 {
		t.Fatal("something was saved")
	}
}

// A Kyro console set up with a key signs in from Servers and keys: the
// sign-in replaces the key. An API key set later replaces the sign-in,
// which the console is told of.
func TestSignInReplacesKeyAndKeyReplacesSignIn(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("PATH", t.TempDir()) // no system key store: keys go to the test's own keys.json
	quietSignIn(t)
	c := newTinyConsole(t, 0)
	base := c.srv.URL + "/v1"
	if err := config.SetKey("kyro", "kyro_sk_old"); err != nil {
		t.Fatal(err)
	}
	s := m.o.Settings
	s.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: base, Preset: "kyro", KeyName: "kyro"}}
	p, _ := s.Provider("kyro")
	cmd := m.kyroAction("signin", p)
	var wait tea.Cmd
	for _, cc := range cmd().(tea.BatchMsg) {
		if fm, ok := cc().(funcMsg); ok {
			wait = fm(m)
		}
	}
	runConnect(m, wait)
	p, _ = s.Provider("kyro")
	if p.KeyName != "" || config.GetKey("kyro", "") != "" || !signin.SignedIn("kyro") {
		t.Fatalf("after signing in: %+v, key %q", p, config.GetKey("kyro", ""))
	}
	rt := signin.For("kyro").Stored().Refresh

	m.useKey(p)
	runConnect(m, m.input.onSubmit("kyro_sk_new"))
	p, _ = s.Provider("kyro")
	if p.KeyName != "kyro" || config.GetKey("kyro", "") != "kyro_sk_new" || signin.SignedIn("kyro") {
		t.Fatalf("after the key: %+v", p)
	}
	if len(c.revoked) != 1 || c.revoked[0] != rt {
		t.Fatalf("revoked: %v", c.revoked)
	}
}

// /connect offers both ways for a Kyro console with neither a key nor a
// sign-in (its sign-in has ended), and nothing for one that has either.
func TestConnectOffersSignInWhenItEnded(t *testing.T) {
	m, _ := connectModel(t)
	t.Setenv("PATH", t.TempDir())
	s := m.o.Settings
	s.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example.com/v1", Preset: "kyro"}}
	runConnect(m, m.offerSignIn())
	if m.pick == nil || strings.Join(labels(m.pick), "|") != "Sign in with your Kyro account (recommended)|Use an API key" {
		t.Fatalf("offered: %+v", m.pick)
	}
	m.pick = nil
	config.SetKey("kyro", "kyro_sk_x")
	s.Providers[0].KeyName = "kyro"
	runConnect(m, m.offerSignIn())
	if m.pick != nil {
		t.Fatalf("offered with a key: %v", labels(m.pick))
	}
}
