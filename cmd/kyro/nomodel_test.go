package main

import (
	"encoding/json"
	"errors"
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
)

// modelsConsole is a Kyro console on this machine whose device grant gives
// tokens at the first poll and whose model list says which model is
// loaded: loaded names it ("" for none). Its list is read with the token.
type modelsConsole struct {
	srv    *httptest.Server
	mu     sync.Mutex
	loaded string
}

const modelsToken = "kyro_at_0000000000000000000000000000000000000000168"

func newModelsConsole(t *testing.T, loaded string) *modelsConsole {
	c := &modelsConsole{loaded: loaded}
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
			fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600,"refresh_token":"kyro_rt_0000000000000000000000000000000000000000168"}`, modelsToken)
		case "/oauth/revoke":
		case "/v1/me":
			fmt.Fprint(w, `{"object":"account","account":{"display_name":"Dana Cole","plan":{"role":"owner"}}}`)
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer "+modelsToken {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":{"message":"the access token is not valid"}}`)
				return
			}
			c.mu.Lock()
			loaded := c.loaded
			c.mu.Unlock()
			var rows []map[string]any
			for _, m := range []struct{ id, name string }{{"kyro", "Kyro"}, {"velo", "Velo"}, {"nova", "Nova"}} {
				rows = append(rows, map[string]any{"id": m.id, "object": "model", "name": m.name, "loaded": m.id == loaded})
			}
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

// login runs kyro login against the console with settings s saved first
// in a Kyro folder of its own, and gives the settings it saved and what it
// printed.
func (c *modelsConsole) login(t *testing.T, s *config.Settings) (*config.Settings, string) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return c.loginAgain(t)
}

// loginAgain runs kyro login again with the settings on file.
func (c *modelsConsole) loginAgain(t *testing.T) (*config.Settings, string) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "10.0.0.2 5022 10.0.0.1 22") // no browser opens
	var err error
	out := said(t, func() { err = runLogin(nil) })
	if err != nil {
		t.Fatalf("kyro login: %v\n%s", err, out)
	}
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return got, out
}

func (c *modelsConsole) server() config.Provider {
	return config.Provider{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1", Preset: "kyro"}
}

// kyro login with no model chosen takes the one the console has loaded,
// and says so.
func TestLoginPicksTheLoadedModel(t *testing.T) {
	c := newModelsConsole(t, "velo")
	s, out := c.login(t, &config.Settings{Providers: []config.Provider{c.server()}})
	if s.Model != (config.ModelRef{Provider: "kyro", Model: "velo"}) {
		t.Fatalf("model saved: %+v", s.Model)
	}
	if !strings.Contains(out, "Model: Velo, loaded on the console.") {
		t.Fatalf("the line: %q", out)
	}
	// A model chosen already stays, loaded or not.
	s.Model = config.ModelRef{Provider: "kyro", Model: "nova"}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, out = c.loginAgain(t)
	if s.Model.Model != "nova" || strings.Contains(out, "Model:") {
		t.Fatalf("the model chosen changed: %+v %q", s.Model, out)
	}
}

// With nothing loaded on the console, kyro login chooses no model: the
// first message would load it, and only the owner loads a model. Before,
// it took the console's first model.
func TestLoginPicksNoneWhenNothingLoaded(t *testing.T) {
	c := newModelsConsole(t, "")
	s, out := c.login(t, &config.Settings{Providers: []config.Provider{c.server()}})
	if s.Model != (config.ModelRef{}) {
		t.Fatalf("a model was chosen: %+v", s.Model)
	}
	if !strings.Contains(out, "No model is loaded on the console now. Kyro asks which to use when it starts.") {
		t.Fatalf("the line: %q", out)
	}
}

// A saved model on a server that is not set up any more is no model:
// kyro login chooses the loaded one in its place. Before, it kept the
// broken one, as only a model with no name counted as none.
func TestLoginRepairsAModelOnAMissingServer(t *testing.T) {
	c := newModelsConsole(t, "nova")
	s, out := c.login(t, &config.Settings{Providers: []config.Provider{c.server()}, Model: config.ModelRef{Provider: "gone", Model: "kyro"}})
	if s.Model != (config.ModelRef{Provider: "kyro", Model: "nova"}) {
		t.Fatalf("model saved: %+v", s.Model)
	}
	if !strings.Contains(out, "Model: Nova, loaded on the console.") {
		t.Fatalf("the line: %q", out)
	}
	if config.UsableModel(&config.Settings{Model: config.ModelRef{Provider: "gone", Model: "kyro"}}) || !config.UsableModel(s) {
		t.Fatal("UsableModel")
	}
}

// No model chosen is said in plain words, with what to do: never "run kyro
// setup", which mends nothing for a signed-in Kyro Code, and never a
// server named "".
func TestNoModelWords(t *testing.T) {
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: "http://127.0.0.1:1/v1", Preset: "kyro"}}}
	_, err := connectModel(s, config.ModelRef{})
	if !errors.Is(err, config.ErrNoModel) || err.Error() != "No model is chosen. Pick one with /model." {
		t.Fatalf("no model: %v", err)
	}
	_, err = connectModel(s, config.ModelRef{Provider: "spark", Model: "big"})
	if !errors.Is(err, config.ErrNoModel) || err.Error() != "spark is not set up any more. Pick a model with /model." {
		t.Fatalf("a server gone: %v", err)
	}
	var nm *config.NoModel
	if !errors.As(err, &nm) || nm.Text != "spark is not set up any more." || nm.Hint != "Pick a model with /model." {
		t.Fatalf("its parts: %+v", nm)
	}
	for _, e := range []error{config.ErrNoModel, err, headlessConnectError(config.ErrNoModel), headlessConnectError(err)} {
		if w := e.Error(); strings.Contains(w, "kyro setup") || strings.Contains(w, `no server named ""`) {
			t.Fatalf("setup words: %q", w)
		}
	}
}

// A start with no model chosen takes the one the console has loaded, saves
// it and connects it; a start with one chosen keeps it.
func TestStartPicksLoaded(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	c := newModelsConsole(t, "velo")
	c.signIn(t)
	s := &config.Settings{Providers: []config.Provider{c.server()}}
	m, err := startModel(s, "")
	if err != nil || m.Info.ID != "velo" || m.Provider != "kyro" {
		t.Fatalf("connected %+v: %v", m.Info, err)
	}
	if saved, _ := config.Load(); saved.Model != (config.ModelRef{Provider: "kyro", Model: "velo"}) || s.Model != saved.Model {
		t.Fatalf("saved %+v, in use %+v", saved.Model, s.Model)
	}
	if startServerName(&config.Settings{Providers: s.Providers}, "") != "kyro" {
		t.Fatal("the server being connected, for the header")
	}
	// Chosen: kept, though another is loaded.
	s.Model = config.ModelRef{Provider: "kyro", Model: "nova"}
	if m, err := startModel(s, ""); err != nil || m.Info.ID != "nova" {
		t.Fatalf("the model chosen: %+v %v", m.Info, err)
	}
	// --model: its model, never saved.
	if m, err := startModel(s, "kyro"); err != nil || m.Info.ID != "kyro" || s.Model.Model != "nova" {
		t.Fatalf("--model: %+v %v, saved %+v", m.Info, err, s.Model)
	}
}

// With nothing loaded, or several servers to choose from, a start chooses
// nothing: the screen asks which model, and nothing is loaded.
func TestStartNothingLoadedAsks(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	c := newModelsConsole(t, "")
	c.signIn(t)
	s := &config.Settings{Providers: []config.Provider{c.server()}}
	if _, err := startModel(s, ""); !errors.Is(err, config.ErrNoModel) || err.Error() != "No model is chosen. Pick one with /model." {
		t.Fatalf("nothing loaded: %v", err)
	}
	if s.Model != (config.ModelRef{}) {
		t.Fatalf("a model was chosen: %+v", s.Model)
	}
	// A saved model whose server is gone says so.
	s.Model = config.ModelRef{Provider: "spark", Model: "big"}
	if _, err := startModel(s, ""); err == nil || err.Error() != "spark is not set up any more. Pick a model with /model." {
		t.Fatalf("server gone: %v", err)
	}
	// Two servers that are no Kyro console: which one is not guessed.
	c.mu.Lock()
	c.loaded = "velo"
	c.mu.Unlock()
	two := &config.Settings{Providers: []config.Provider{
		{Name: "a", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1"},
		{Name: "b", Kind: provider.KindOpenAI, BaseURL: c.srv.URL + "/v1"}}}
	if _, err := startModel(two, ""); !errors.Is(err, config.ErrNoModel) {
		t.Fatalf("two servers: %v", err)
	}
}

// Without the screen, no model chosen says how to choose one there.
func TestHeadlessNoModelWords(t *testing.T) {
	if got := headlessConnectError(config.ErrNoModel).Error(); got != "No model is chosen. Run kyro and pick one with /model, or pass --model." {
		t.Fatalf("no model: %q", got)
	}
	if got := headlessConnectError(serverGone("spark")).Error(); got != "spark is not set up any more. Run kyro and pick a model with /model, or pass --model." {
		t.Fatalf("a server gone: %q", got)
	}
	other := errors.New("spark does not answer (dial tcp: refused).")
	if headlessConnectError(other) != other {
		t.Fatal("another error goes as it is")
	}
}

// signIn keeps a sign-in to the console as the kyro server's.
func (c *modelsConsole) signIn(t *testing.T) {
	t.Helper()
	u := c.srv.URL
	_, err := signin.Save("kyro", &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: modelsToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_0000000000000000000000000000000000000000168",
		RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
}
