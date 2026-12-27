package mcpauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Flow is a sign-in under way: the user signs in on the page at AuthURL and
// the browser brings the answer back to this computer.
type Flow struct {
	AuthURL string // the page to open
	Host    string // whose page that is
	Return  string // where the browser comes back to

	server   Server
	web      *web
	place    *place
	client   client
	state    string
	verifier string
	answers  chan answer
	http     *http.Server
}

type answer struct {
	code string
	err  error
}

// client is Kyro as a sign-in server knows it.
type client struct {
	id, secret string
	auth       string // how the secret is sent: client_secret_basic or client_secret_post
}

const returnPath = "/callback"

// BeginWait is long enough for Begin, and signInWait how long a page may
// stay open: the listener does not wait for ever.
const BeginWait = 30 * time.Second

var signInWait = 15 * time.Minute

// Begin finds out where the server's sign-in happens and starts one. It
// opens nothing: that is for the user to ask. The caller ends it with Wait
// or Close.
func Begin(ctx context.Context, s Server) (*Flow, error) {
	u, err := newWeb(true).allowed(s.URL)
	if err != nil {
		return nil, fmt.Errorf("Kyro does not sign in at its address: %w", err)
	}
	ch, denied, near, err := probe(ctx, s, u)
	if err != nil {
		return nil, err
	}
	w := newWeb(near)
	p, err := w.find(ctx, u, ch, denied)
	if err != nil {
		return nil, err
	}
	f := &Flow{Host: hostOf(p.Authorize), server: s, web: w, place: p, state: random(), verifier: random(), answers: make(chan answer, 1)}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	f.Return = "http://" + l.Addr().String() + returnPath
	f.http = &http.Server{Handler: http.HandlerFunc(f.serve), ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 64 << 10}
	go f.http.Serve(l)
	if err := f.register(ctx); err != nil {
		f.Close()
		return nil, err
	}
	f.AuthURL = f.page()
	return f, nil
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Host
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// register gets Kyro's client id: the one in the settings, else a new one,
// as the address to come back to has another port each time.
func (f *Flow) register(ctx context.Context) error {
	if f.server.ClientID != "" {
		f.client = client{id: f.server.ClientID}
		return nil
	}
	who := hostOf(f.place.Issuer)
	if f.place.Register == "" {
		return fmt.Errorf("%s does not let Kyro register by itself. Register Kyro there by hand, as a public client with the return address http://127.0.0.1%s on any port, and put the id you get in the server's settings as \"client_id\"", who, returnPath)
	}
	auth := "none"
	if can := f.place.TokenAuth; len(can) > 0 && !slices.Contains(can, "none") {
		auth = "client_secret_post"
		if slices.Contains(can, "client_secret_basic") {
			auth = "client_secret_basic"
		}
	}
	body, _ := json.Marshal(map[string]any{
		"client_name":                product.Name(),
		"application_type":           "native",
		"redirect_uris":              []string{f.Return},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": auth,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.place.Register, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	var got struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Auth   string `json:"token_endpoint_auth_method"`
	}
	if err := f.web.post(req, &got); err != nil {
		return fmt.Errorf("%s did not register Kyro: %w", who, err)
	}
	if got.ID == "" {
		return fmt.Errorf("%s did not give Kyro a client id", who)
	}
	f.client = client{id: got.ID, secret: got.Secret, auth: got.Auth}
	if got.Auth == "" {
		f.client.auth = auth
		if got.Secret != "" && auth == "none" {
			f.client.auth = "client_secret_basic" // what no word on it means
		}
	}
	return nil
}

// page is the address of the sign-in page.
func (f *Flow) page() string {
	u, _ := url.Parse(f.place.Authorize)
	sum := sha256.Sum256([]byte(f.verifier))
	q := u.Query()
	for k, v := range map[string]string{
		"response_type":         "code",
		"client_id":             f.client.id,
		"redirect_uri":          f.Return,
		"code_challenge":        base64.RawURLEncoding.EncodeToString(sum[:]),
		"code_challenge_method": "S256",
		"state":                 f.state,
		"resource":              f.place.resource,
	} {
		q.Set(k, v)
	}
	if scopes := f.place.scopes; len(scopes) > 0 {
		// Without offline_access some servers give nothing to renew with.
		if stay := "offline_access"; slices.Contains(f.place.Scopes, stay) {
			if !slices.Contains(scopes, stay) {
				scopes = append(slices.Clone(scopes), stay)
			}
			q.Set("prompt", "consent") // OpenID Connect gives it only so
		}
		q.Set("scope", strings.Join(scopes, " "))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// serve answers the browser that comes back.
func (f *Flow) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// The host is checked too: another name for 127.0.0.1 is another site.
	if r.Method != http.MethodGet || "http://"+r.Host+r.URL.Path != f.Return {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	a, err := f.read(r.URL.Query())
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintln(w, "This is not the sign-in "+product.Name()+" waits for. Start it again from "+product.Name()+".")
		return
	}
	fmt.Fprintln(w, product.Name()+" has the answer. You can close this page and go back to it.")
	http.NewResponseController(w).Flush() // before Kyro may end
	f.deliver(a)
}

// Paste takes the address the browser came back to, for a browser on
// another computer, where that page does not load.
func (f *Flow) Paste(address string) error {
	// Copied from a narrow window it may be in pieces.
	u, err := url.Parse(strings.Join(strings.Fields(address), ""))
	if err != nil || u.RawQuery == "" {
		return fmt.Errorf("paste the whole address, the one that starts with %s", f.Return)
	}
	a, err := f.read(u.Query())
	if err == nil {
		f.deliver(a)
	}
	return err
}

// read is the answer in the address the browser came back to; an error says
// it does not belong to this sign-in, which goes on.
func (f *Flow) read(q url.Values) (a answer, err error) {
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(f.state)) != 1 {
		return a, errors.New("that address is not from this sign-in")
	}
	a.code = q.Get("code")
	iss := q.Get("iss")
	switch {
	case iss != "" && iss != f.place.Issuer, iss == "" && f.place.SaysIssuer:
		a.err = errors.New("the answer came from another sign-in server than Kyro asked, so it was not used")
	case q.Get("error") != "":
		a.err = fmt.Errorf("%s said no: %w", f.Host, &refusal{code: said(q.Get("error")), text: said(q.Get("error_description"))})
	case a.code == "":
		a.err = errors.New("the answer holds no code")
	}
	return a, nil
}

func (f *Flow) deliver(a answer) {
	select {
	case f.answers <- a:
	default: // the first one counts
	}
}

// Wait waits for the user to sign in, gets the tokens and keeps them. It
// ends the flow.
func (f *Flow) Wait(ctx context.Context) error {
	defer f.Close()
	var a answer
	select {
	case a = <-f.answers:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(signInWait):
		return fmt.Errorf("nobody signed in within %d minutes, so Kyro stopped waiting", int(signInWait.Minutes()))
	}
	if a.err != nil {
		return a.err
	}
	r := &record{server: urlHash(f.server.URL), resource: f.place.resource, endpoint: f.place.Token,
		client: f.client.id, secret: f.client.secret, auth: f.client.auth, near: f.web.near}
	next, err := ask(ctx, f.web, r, url.Values{"grant_type": {"authorization_code"}, "code": {a.code}, "redirect_uri": {f.Return}, "code_verifier": {f.verifier}})
	if err != nil {
		return fmt.Errorf("%s gave no token: %w", hostOf(f.place.Token), err)
	}
	unlock := lock(ctx, f.server.Name)
	defer unlock()
	if err := save(f.server, next); err != nil {
		return fmt.Errorf("the sign-in could not be kept: %w", err)
	}
	return nil
}

// Close ends the flow and its listener. The page of an answer just taken
// still goes out.
func (f *Flow) Close() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if f.http.Shutdown(ctx) != nil {
			f.http.Close()
		}
	}()
}

// ask gets tokens for r with what form adds, and returns r with them.
func ask(ctx context.Context, w *web, r *record, form url.Values) (*record, error) {
	basic := r.secret != "" && r.auth == "client_secret_basic"
	form.Set("resource", r.resource)
	if !basic {
		form.Set("client_id", r.client)
		if r.secret != "" && r.auth != "none" {
			form.Set("client_secret", r.secret)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	if basic {
		req.SetBasicAuth(url.QueryEscape(r.client), url.QueryEscape(r.secret))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var got struct {
		Access  string          `json:"access_token"`
		Type    string          `json:"token_type"`
		Refresh string          `json:"refresh_token"`
		Expires json.RawMessage `json:"expires_in"` // some servers send it as text
	}
	if err := w.post(req, &got); err != nil {
		return nil, err
	}
	if got.Access == "" || strings.ContainsAny(got.Access, " \r\n\t") {
		return nil, errors.New("its answer holds no token")
	}
	if got.Type != "" && !strings.EqualFold(got.Type, "bearer") {
		return nil, fmt.Errorf("it gave a token of a kind Kyro cannot use, %s", said(got.Type))
	}
	next := *r
	next.access, next.expires = got.Access, 0
	if got.Refresh != "" { // else the one before still counts
		next.refresh = got.Refresh
	}
	if sec, err := strconv.ParseFloat(strings.Trim(string(got.Expires), `"`), 64); err == nil && sec > 0 {
		sec = min(sec, 10*365*24*3600)
		next.expires = time.Now().Unix() + int64(sec-min(60, sec/10)) // a little early
	}
	return &next, nil
}
