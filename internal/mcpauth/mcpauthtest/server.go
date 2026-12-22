// Package mcpauthtest is a pretend MCP server that wants a sign-in and the
// pretend sign-in server it names, for tests. The sign-in server is strict:
// what a real one would refuse is refused here.
package mcpauthtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Rules are how the two servers behave.
type Rules struct {
	NoRegistration bool // Kyro cannot register: only the client "known" exists
	Secret         bool // a registered client gets a secret, for a basic header
	NoChallenge    bool // the 401 does not say where the metadata is
	NoMetadata     bool // the MCP server does not say who signs people in
	Alone          bool // it has no metadata but is its own sign-in server, as the older ones
	Deny           bool // the user says no on the page
	Down           bool // nobody gets a token for now
	Life           int  // how many seconds a token counts, 0 = not said
	Pad            int  // how much longer the tokens are
	// Change alters a document before it is sent: "resource", "server",
	// "registered" or "token".
	Change func(what string, doc map[string]any)
}

// Fake is the pair of servers.
type Fake struct {
	URL    string // the MCP server's address
	Origin string // the same without its path
	Issuer string // the sign-in server's address

	t testing.TB

	mu       sync.Mutex
	rules    Rules
	clients  map[string][]string // the return addresses of each
	secrets  map[string]string
	codes    map[string]url.Values // what each code was asked with
	access   map[string]bool
	refresh  map[string]bool
	resource string // what tokens are for, as the metadata says
	made     int
	renewals int
	auth     []string
	asked    []string
}

// New starts the two servers; they stop with the test.
func New(t testing.TB) *Fake {
	f := &Fake{t: t, clients: map[string][]string{"known": {"http://127.0.0.1/callback"}}, secrets: map[string]string{},
		codes: map[string]url.Values{}, access: map[string]bool{}, refresh: map[string]bool{}}
	docs, door := httptest.NewServer(http.HandlerFunc(f.docs)), httptest.NewServer(http.HandlerFunc(f.door))
	t.Cleanup(docs.Close)
	t.Cleanup(door.Close)
	f.Origin, f.Issuer = docs.URL, door.URL
	f.URL = f.Origin + "/mcp"
	f.resource = f.URL
	return f
}

// Set changes how the servers behave from now on.
func (f *Fake) Set(r Rules) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = r
}

// End makes every token given so far count no more; with refresh the ones
// to renew them with too.
func (f *Fake) End(refresh bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.access)
	if refresh {
		clear(f.refresh)
	}
}

// Renewals is how often a token was renewed.
func (f *Fake) Renewals() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.renewals
}

// Auth is the Authorization header of each request the MCP server got.
func (f *Fake) Auth() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.auth)
}

// Asked is the path of each request the sign-in server got.
func (f *Fake) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// Answer signs in on a page as a user does and returns the address the
// browser is sent back to, without going there.
func (f *Fake) Answer(page string) (back string, err error) {
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := hc.Get(page)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("the sign-in page: %s", b)
	}
	return resp.Header.Get("Location"), nil
}

// Browse is the user's browser: it signs in on a page and goes back to
// Kyro. It fits where Kyro opens a page.
func (f *Fake) Browse(page string) error {
	back, err := f.Answer(page)
	if err == nil {
		var resp *http.Response
		if resp, err = http.Get(back); err == nil {
			resp.Body.Close()
		}
	}
	if err != nil {
		f.t.Error(err)
	}
	return nil
}

func send(w http.ResponseWriter, status int, doc any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(doc)
}

func no(w http.ResponseWriter, code, text string) {
	send(w, http.StatusBadRequest, map[string]any{"error": code, "error_description": text})
}

func (f *Fake) change(what string, doc map[string]any) map[string]any {
	if f.rules.Change != nil {
		f.rules.Change(what, doc)
	}
	return doc
}

func (f *Fake) next(kind string) string {
	f.made++
	return fmt.Sprintf("%s-%d%s", kind, f.made, strings.Repeat("x", f.rules.Pad))
}

// docs is the MCP server.
func (f *Fake) docs(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const known = "/.well-known/oauth-protected-resource"
	switch {
	case r.URL.Path == known+"/mcp" && !f.rules.NoMetadata && !f.rules.Alone:
		doc := f.change("resource", map[string]any{"resource": f.URL, "authorization_servers": []string{f.Issuer}, "scopes_supported": []string{"docs.read"}})
		f.resource, _ = doc["resource"].(string)
		send(w, http.StatusOK, doc)
		return
	case r.URL.Path != "/mcp" && f.rules.Alone:
		f.signIn(w, r)
		return
	case r.URL.Path != "/mcp":
		http.NotFound(w, r)
		return
	}
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); !ok || !f.access[token] {
		if !f.rules.NoChallenge {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", resource_metadata="`+f.Origin+known+`/mcp"`)
		}
		send(w, http.StatusUnauthorized, map[string]any{"error": "invalid_token"})
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	json.NewDecoder(r.Body).Decode(&msg)
	if len(msg.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result := map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
	switch msg.Method {
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "search", "inputSchema": map[string]any{"type": "object"}}}}
	case "tools/call":
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "found it"}}}
	}
	send(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
}

// door is the sign-in server.
func (f *Fake) door(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signIn(w, r)
}

func (f *Fake) signIn(w http.ResponseWriter, r *http.Request) {
	f.asked = append(f.asked, r.URL.Path)
	switch r.URL.Path {
	case "/.well-known/oauth-authorization-server":
		me := "http://" + r.Host
		doc := map[string]any{"issuer": me, "authorization_endpoint": me + "/authorize", "token_endpoint": me + "/token",
			"code_challenge_methods_supported": []string{"plain", "S256"}, "scopes_supported": []string{"docs.read", "offline_access"},
			"token_endpoint_auth_methods_supported": []string{"none"}, "authorization_response_iss_parameter_supported": true}
		if f.rules.Secret {
			doc["token_endpoint_auth_methods_supported"] = []string{"client_secret_basic"}
		}
		if !f.rules.NoRegistration {
			doc["registration_endpoint"] = me + "/register"
		}
		send(w, http.StatusOK, f.change("server", doc))
	case "/register":
		f.register(w, r)
	case "/authorize":
		f.authorize(w, r)
	case "/token":
		f.token(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Returns []string `json:"redirect_uris"`
		Auth    string   `json:"token_endpoint_auth_method"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if r.Method != http.MethodPost || f.rules.NoRegistration || len(in.Returns) == 0 {
		no(w, "invalid_client_metadata", "not like this")
		return
	}
	id := f.next("client")
	f.clients[id] = in.Returns
	doc := map[string]any{"client_id": id, "redirect_uris": in.Returns, "token_endpoint_auth_method": in.Auth}
	if f.rules.Secret {
		f.secrets[id] = f.next("secret/+")
		doc["client_secret"] = f.secrets[id]
	}
	send(w, http.StatusCreated, f.change("registered", doc))
}

func (f *Fake) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	fits := slices.Contains(f.clients[q.Get("client_id")], q.Get("redirect_uri"))
	if q.Get("client_id") == "known" && err == nil { // set up by hand: any port of this computer
		fits = back.Scheme == "http" && back.Hostname() == "127.0.0.1" && back.Path == "/callback"
	}
	switch {
	case !fits:
		no(w, "invalid_request", "unknown client or return address")
	case q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43:
		no(w, "invalid_request", "no code with S256")
	case len(q.Get("state")) < 20:
		no(w, "invalid_request", "no state")
	case q.Get("resource") != f.resource:
		no(w, "invalid_target", "for another server: "+q.Get("resource"))
	default:
		a := url.Values{"state": {q.Get("state")}, "iss": {"http://" + r.Host}}
		if f.rules.Deny {
			a.Set("error", "access_denied")
			a.Set("error_description", "The user said no")
		} else {
			code := f.next("code")
			f.codes[code] = q
			a.Set("code", code)
		}
		back.RawQuery = a.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	}
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	in, id := r.PostForm, r.PostForm.Get("client_id")
	secret := in.Get("client_secret")
	if user, pass, ok := r.BasicAuth(); ok {
		id, _ = url.QueryUnescape(user)
		secret, _ = url.QueryUnescape(pass)
	}
	switch {
	case f.rules.Down:
		send(w, http.StatusServiceUnavailable, map[string]any{})
		return
	case f.clients[id] == nil || f.secrets[id] != secret:
		no(w, "invalid_client", "unknown client")
		return
	case in.Get("resource") != f.resource:
		no(w, "invalid_target", "for another server: "+in.Get("resource"))
		return
	}
	switch in.Get("grant_type") {
	case "authorization_code":
		q := f.codes[in.Get("code")]
		delete(f.codes, in.Get("code"))
		sum := sha256.Sum256([]byte(in.Get("code_verifier")))
		if q == nil || q.Get("client_id") != id || q.Get("redirect_uri") != in.Get("redirect_uri") ||
			q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
			no(w, "invalid_grant", "the code does not count")
			return
		}
	case "refresh_token":
		if !f.refresh[in.Get("refresh_token")] {
			no(w, "invalid_grant", "The sign-in has ended")
			return
		}
		delete(f.refresh, in.Get("refresh_token")) // each counts once
		f.renewals++
	default:
		no(w, "unsupported_grant_type", "")
		return
	}
	access, refresh := f.next("access"), f.next("refresh")
	f.access[access], f.refresh[refresh] = true, true
	doc := map[string]any{"access_token": access, "token_type": "Bearer", "refresh_token": refresh}
	if f.rules.Life > 0 {
		doc["expires_in"] = f.rules.Life
	}
	send(w, http.StatusOK, f.change("token", doc))
}

// Keys is a key store in memory.
type Keys struct {
	mu  sync.Mutex
	all map[string]string
}

func (k *Keys) Get(name string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.all[name]
}

// Set refuses what Windows Credential Manager would.
func (k *Keys) Set(name, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(value) > 2560 {
		return fmt.Errorf("%d bytes are too many", len(value))
	}
	if k.all == nil {
		k.all = map[string]string{}
	}
	k.all[name] = value
	return nil
}

func (k *Keys) Delete(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.all, name)
	return nil
}

// Names are the names of what is kept, sorted.
func (k *Keys) Names() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for n := range k.all {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}
