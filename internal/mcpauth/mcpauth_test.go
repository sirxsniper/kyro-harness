package mcpauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth/mcpauthtest"
)

// setUp is a fake pair of servers, the MCP server as its settings have it,
// and a key store in memory.
func setUp(t *testing.T) (*mcpauthtest.Fake, Server, *mcpauthtest.Keys) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	f, k, old := mcpauthtest.New(t), &mcpauthtest.Keys{}, Keys
	Keys = KeyStore{Get: k.Get, Set: k.Set, Delete: k.Delete}
	t.Cleanup(func() { Keys = old })
	return f, Server{Name: "docs", URL: f.URL}, k
}

func withTimeout(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func begin(t *testing.T, s Server) *Flow {
	t.Helper()
	f, err := Begin(withTimeout(t), s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

// signIn is a whole sign-in, with the browser of f.
func signIn(t *testing.T, f *mcpauthtest.Fake, s Server) {
	t.Helper()
	flow := begin(t, s)
	f.Browse(flow.AuthURL)
	if err := flow.Wait(withTimeout(t)); err != nil {
		t.Fatal(err)
	}
}

// call connects to a server as Kyro does and runs its tool.
func call(t *testing.T, tr *Transport) error {
	t.Helper()
	c := mcp.NewHTTP(tr.server.URL, nil, &http.Client{Transport: tr})
	defer c.Close(context.Background())
	ctx := withTimeout(t)
	if err := c.Initialize(ctx); err != nil {
		return err
	}
	_, err := c.CallTool(ctx, "search", nil)
	return err
}

func denied(err error) bool {
	var he *mcp.HTTPError
	return errors.As(err, &he) && he.Status == http.StatusUnauthorized
}

func TestFirstSignIn(t *testing.T) {
	f, s, keys := setUp(t)
	tr := NewTransport(s)
	if err := call(t, tr); !denied(err) || !tr.State().Offers || tr.State().Ended || SignedIn(s) {
		t.Fatalf("before the sign-in: %v, %+v", err, tr.State())
	}
	flow := begin(t, s)
	u, _ := url.Parse(flow.AuthURL)
	if q := u.Query(); q.Get("scope") != "docs.read offline_access" || flow.Host != u.Host || "http://"+u.Host != f.Issuer {
		t.Errorf("the page is %s, by %s", flow.AuthURL, flow.Host)
	}
	f.Browse(flow.AuthURL)
	if err := flow.Wait(withTimeout(t)); err != nil {
		t.Fatal(err)
	}
	// The connection that was refused uses it, and so does a new one.
	if err := call(t, tr); err != nil || tr.State() != (State{}) {
		t.Fatalf("%v, %+v", err, tr.State())
	}
	if err := call(t, NewTransport(s)); err != nil {
		t.Fatal(err)
	}
	if !SignedIn(s) || !slices.Equal(keys.Names(), []string{"mcp:docs"}) {
		t.Errorf("kept %v", keys.Names())
	}
	// It counts for this address only.
	if moved := (Server{Name: "docs", URL: f.Origin + "/other"}); SignedIn(moved) {
		t.Error("another address has the sign-in too")
	}
	if had, err := Forget("docs"); !had || err != nil || len(keys.Names()) != 0 || SignedIn(s) {
		t.Errorf("signed out: %v %v, kept %v", had, err, keys.Names())
	}
	if had, _ := Forget("docs"); had {
		t.Error("signed out twice")
	}
}

// Servers differ in what they say: each of these ends in a sign-in.
func TestSignInOtherServers(t *testing.T) {
	for name, rules := range map[string]mcpauthtest.Rules{
		"no word in the 401":  {NoChallenge: true},
		"a client secret":     {Secret: true},
		"no iss in its words": {Change: func(what string, doc map[string]any) { delete(doc, "authorization_response_iss_parameter_supported") }},
		"what it says as text": {Change: func(what string, doc map[string]any) {
			if what == "token" {
				doc["token_type"] = "bearer"
				doc["expires_in"] = "3600"
			}
		}},
		"a sign-in for all of the server": {Change: func(what string, doc map[string]any) {
			if at, ok := doc["resource"].(string); ok {
				doc["resource"] = strings.TrimSuffix(at, "mcp")
			}
		}},
		"no metadata, its own sign-in server": {Alone: true, NoChallenge: true},
		"long tokens":                         {Pad: 9000},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, keys := setUp(t)
			f.Set(rules)
			signIn(t, f, s)
			if err := call(t, NewTransport(s)); err != nil {
				t.Fatal(err)
			}
			f.End(false) // and it can be renewed
			if err := call(t, NewTransport(s)); err != nil || f.Renewals() != 1 {
				t.Fatalf("%v, renewed %d times", err, f.Renewals())
			}
			if name == "long tokens" && len(keys.Names()) < 10 {
				t.Errorf("kept as %v", keys.Names())
			}
			// Shorter ones leave nothing of the long ones behind.
			rules.Pad = 0
			f.Set(rules)
			signIn(t, f, s)
			if !slices.Equal(keys.Names(), []string{"mcp:docs"}) {
				t.Errorf("kept %v", keys.Names())
			}
		})
	}
}

// A server that only takes a key has nowhere to sign in.
func TestNowhereToSignIn(t *testing.T) {
	f, s, _ := setUp(t)
	f.Set(mcpauthtest.Rules{NoMetadata: true, NoChallenge: true})
	if _, err := Begin(withTimeout(t), s); err == nil || !strings.Contains(err.Error(), "does not say where to sign in") {
		t.Errorf("%v", err)
	}
}

func TestRenews(t *testing.T) {
	f, s, _ := setUp(t)
	f.Set(mcpauthtest.Rules{Life: 1})
	signIn(t, f, s)
	time.Sleep(1100 * time.Millisecond)
	f.Set(mcpauthtest.Rules{Life: 3600})
	before := len(f.Auth())
	tr := NewTransport(s)
	if err := call(t, tr); err != nil || f.Renewals() != 1 {
		t.Fatalf("%v, renewed %d times", err, f.Renewals())
	}
	// Before it was refused: the old token was not sent any more.
	if sent := f.Auth()[before:]; len(sent) != 3 || sent[0] != sent[2] {
		t.Errorf("sent %q", sent)
	}
	// One the server ended early is renewed too, once for all that wait.
	f.End(false)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := call(t, tr); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if f.Renewals() != 2 {
		t.Errorf("renewed %d times", f.Renewals())
	}
	// Another Kyro that still has the token from before takes the new one.
	other := NewTransport(s)
	other.kept(false)
	f.End(false)
	if err := errors.Join(call(t, tr), call(t, other)); err != nil || f.Renewals() != 3 {
		t.Errorf("%v, renewed %d times", err, f.Renewals())
	}
}

func TestRefusedRenewal(t *testing.T) {
	f, s, keys := setUp(t)
	signIn(t, f, s)
	tr := NewTransport(s)

	// A sign-in server that is down for now is no reason to forget it.
	f.End(false)
	f.Set(mcpauthtest.Rules{Down: true})
	if err := call(t, tr); err == nil || tr.State().Renew == nil || !SignedIn(s) {
		t.Fatalf("%v, %+v", err, tr.State())
	}
	f.Set(mcpauthtest.Rules{})
	if err := call(t, tr); err != nil || tr.State() != (State{}) {
		t.Fatalf("%v, %+v", err, tr.State())
	}

	f.End(true)
	if err := call(t, tr); !denied(err) || !tr.State().Ended || SignedIn(s) || len(keys.Names()) != 0 {
		t.Fatalf("%v, %+v, kept %v", err, tr.State(), keys.Names())
	}
	asked := len(f.Asked())
	if err := call(t, tr); !denied(err) || len(f.Asked()) != asked {
		t.Errorf("%v, and the sign-in server was asked again", err)
	}
	// Signing in again is all it takes.
	signIn(t, f, s)
	if err := call(t, tr); err != nil || tr.State() != (State{}) {
		t.Errorf("%v, %+v", err, tr.State())
	}
}

func TestWrongState(t *testing.T) {
	f, s, _ := setUp(t)
	flow := begin(t, s)
	back, err := f.Answer(flow.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(back)
	q := u.Query()
	q.Set("state", "of-another-sign-in")
	bad := *u
	bad.RawQuery = q.Encode()
	get := func(u string, host string) int {
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := get(bad.String(), ""); c != http.StatusBadRequest {
		t.Errorf("a wrong state is answered with %d", c)
	}
	if err := flow.Paste(bad.String()); err == nil {
		t.Error("a pasted wrong state is taken")
	}
	if c := get(back, "evil.example:"+u.Port()); c != http.StatusNotFound {
		t.Errorf("another host's name is answered with %d", c)
	}
	if err := flow.Paste("hello"); err == nil || !strings.Contains(err.Error(), flow.Return) {
		t.Errorf("%v", err)
	}
	if SignedIn(s) {
		t.Fatal("signed in")
	}
	// None of it stops the real one, here pasted from another computer and
	// copied in two lines.
	if err := flow.Paste("  " + back[:40] + "\n" + back[40:] + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := flow.Wait(withTimeout(t)); err != nil || !SignedIn(s) {
		t.Fatalf("%v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := http.Get(back); err == nil {
		t.Error("the listener still runs")
	}
}

// The listener does not wait for ever.
func TestNobodySignsIn(t *testing.T) {
	_, s, _ := setUp(t)
	old := signInWait
	signInWait = 20 * time.Millisecond
	t.Cleanup(func() { signInWait = old })
	flow := begin(t, s)
	if err := flow.Wait(withTimeout(t)); err == nil || !strings.Contains(err.Error(), "nobody signed in") {
		t.Fatalf("%v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := http.Get(flow.Return); err == nil {
		t.Error("the listener still runs")
	}
}

func TestAnswerFromAnotherSignInServer(t *testing.T) {
	f, s, _ := setUp(t)
	for _, iss := range []string{"https://evil.example", ""} {
		flow := begin(t, s)
		back, err := f.Answer(flow.AuthURL)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(back)
		q := u.Query()
		q.Set("iss", iss)
		u.RawQuery = q.Encode()
		if err := flow.Paste(u.String()); err != nil {
			t.Fatal(err)
		}
		if err := flow.Wait(withTimeout(t)); err == nil || SignedIn(s) || !strings.Contains(err.Error(), "another sign-in server") {
			t.Errorf("iss %q: %v", iss, err)
		}
	}
	if slices.Contains(f.Asked(), "/token") {
		t.Error("the code was sent on")
	}
}

func TestUserSaysNo(t *testing.T) {
	f, s, _ := setUp(t)
	f.Set(mcpauthtest.Rules{Deny: true})
	flow := begin(t, s)
	f.Browse(flow.AuthURL)
	if err := flow.Wait(withTimeout(t)); err == nil || !strings.Contains(err.Error(), "The user said no (access_denied)") {
		t.Errorf("%v", err)
	}
	flow = begin(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := flow.Wait(ctx); !errors.Is(err, context.Canceled) || SignedIn(s) {
		t.Errorf("%v", err)
	}
}

func TestNoRegistration(t *testing.T) {
	f, s, _ := setUp(t)
	f.Set(mcpauthtest.Rules{NoRegistration: true})
	if _, err := Begin(withTimeout(t), s); err == nil || !strings.Contains(err.Error(), `"client_id"`) || !strings.Contains(err.Error(), "http://127.0.0.1/callback") {
		t.Fatalf("%v", err)
	}
	s.ClientID = "known"
	signIn(t, f, s)
	f.End(false)
	if err := call(t, NewTransport(s)); err != nil || f.Renewals() != 1 {
		t.Errorf("%v, renewed %d times", err, f.Renewals())
	}
}

// The token goes to the server it was made for, not where that redirects.
func TestTokenStaysWithItsServer(t *testing.T) {
	f, s, _ := setUp(t)
	signIn(t, f, s)
	var got []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
	}))
	defer other.Close()
	tr := NewTransport(s)
	resp, err := (&http.Client{Transport: tr}).Get(other.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !slices.Equal(got, []string{""}) {
		t.Errorf("another server got %q", got)
	}
	// A key from the settings is used as it is.
	req, _ := http.NewRequest(http.MethodGet, f.URL, nil)
	req.Header.Set("Authorization", "Bearer own")
	if resp, err = tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if sent := f.Auth(); sent[len(sent)-1] != "Bearer own" {
		t.Errorf("sent %q", sent)
	}
}

// What a server says of its sign-in is checked before any of it is used.
func TestAddressesAreChecked(t *testing.T) {
	set := func(doc, key string, value any) func(string, map[string]any) {
		return func(what string, d map[string]any) {
			if what == doc {
				d[key] = value
			}
		}
	}
	for name, c := range map[string]struct {
		change func(string, map[string]any)
		want   string
	}{
		"another issuer":            {set("server", "issuer", "https://good.example"), `calls itself "https://good.example"`},
		"another server's metadata": {set("resource", "resource", "https://good.example/mcp"), "for another address"},
		"another path's metadata":   {set("resource", "resource", "ORIGIN/other"), "for another address"},
		"a plain http page":         {set("server", "authorization_endpoint", "http://good.example/authorize"), "not https"},
		"a page of another kind":    {set("server", "authorization_endpoint", "file:///c:/x"), "not a proper web address"},
		"a plain http token":        {set("server", "token_endpoint", "http://good.example/token"), "not https"},
		"plain http registration":   {set("server", "registration_endpoint", "http://good.example/register"), "not https"},
		"a plain http issuer":       {set("resource", "authorization_servers", []string{"http://good.example"}), "not https"},
		"no PKCE":                   {set("server", "code_challenge_methods_supported", []string{"plain"}), "PKCE"},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, _ := setUp(t)
			f.Set(mcpauthtest.Rules{Change: func(what string, doc map[string]any) {
				c.change(what, doc)
				if doc["resource"] == "ORIGIN/other" {
					doc["resource"] = f.Origin + "/other"
				}
			}})
			if _, err := Begin(withTimeout(t), s); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
		})
	}
	for _, address := range []string{"http://docs.example.com/mcp", "ftp://127.0.0.1/", "https://user:pw@docs.example.com/mcp", "https://2130706433/mcp", "https://0x7f.1/"} {
		if _, err := Begin(withTimeout(t), Server{Name: "docs", URL: address}); err == nil {
			t.Errorf("%s is used", address)
		}
	}
}

// A server on the internet cannot send Kyro to the user's own computer or
// network: not by name, by number, by what a name leads to, or by redirect.
func TestPublicServerCannotLeadInside(t *testing.T) {
	// 127.0.0.1 stands in for the internet, "localhost" and 10.0.0.1 are inside.
	outside := func(t *testing.T) {
		old := nearIP
		nearIP = func(ip netip.Addr) bool { return ip.Unmap() != netip.MustParseAddr("127.0.0.1") }
		t.Cleanup(func() { nearIP = old })
	}
	for _, key := range []string{"authorization_endpoint", "token_endpoint", "registration_endpoint", "authorization_servers"} {
		for _, inside := range []string{"http://localhost:PORT/x", "https://10.0.0.1/x", "https://[fd00::1]/x"} {
			t.Run(key+" "+inside, func(t *testing.T) {
				outside(t)
				f, s, _ := setUp(t)
				at := strings.Replace(inside, "PORT", f.Issuer[strings.LastIndex(f.Issuer, ":")+1:], 1)
				f.Set(mcpauthtest.Rules{Change: func(what string, doc map[string]any) {
					switch {
					case key == "authorization_servers" && what == "resource":
						doc[key] = []string{at}
					case what == "server":
						doc[key] = at
					}
				}})
				if _, err := Begin(withTimeout(t), s); !errors.Is(err, errNear) {
					t.Errorf("%v", err)
				}
			})
		}
	}
	t.Run("redirect", func(t *testing.T) {
		outside(t)
		hits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hits++; r.URL.Path == "/a" {
				http.Redirect(w, r, "http://localhost:"+r.Host[strings.LastIndex(r.Host, ":")+1:]+"/b", http.StatusFound)
			}
		}))
		defer srv.Close()
		if _, err := newWeb(false).getJSON(withTimeout(t), srv.URL+"/a", &struct{}{}); !errors.Is(err, errNear) || hits != 1 {
			t.Errorf("%v after %d requests", err, hits)
		}
	})
	t.Run("what a name leads to", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		defer srv.Close()
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		if _, _, err := newWeb(false).do(req, true); !errors.Is(err, errNear) {
			t.Errorf("%v", err)
		}
	})
	t.Run("all is well", func(t *testing.T) {
		outside(t)
		f, s, _ := setUp(t)
		signIn(t, f, s)
	})
}

func TestNearIP(t *testing.T) {
	for ip, near := range map[string]bool{
		"127.0.0.1": true, "10.1.2.3": true, "192.168.1.1": true, "169.254.169.254": true, "100.100.1.1": true, "0.0.0.0": true,
		"::1": true, "fe80::1": true, "fd00::1": true, "::ffff:10.0.0.1": true, "64:ff9b::a00:1": true, "64:ff9b::808:808": false,
		"8.8.8.8": false, "2606:4700::1111": false, "::ffff:8.8.8.8": false,
	} {
		if nearIP(netip.MustParseAddr(ip)) != near {
			t.Errorf("%s: near is %v", ip, !near)
		}
	}
}

func TestChallenge(t *testing.T) {
	for line, want := range map[string]challenge{
		`Bearer resource_metadata="https://a/x", scope="one two"`:                   {"https://a/x", "one two"},
		`Basic realm="a, b", Bearer scope=one, resource_metadata = "https://a/\"x"`: {`https://a/"x`, "one"},
		`Basic resource_metadata="https://a/x"`:                                     {},
		`bearer`:                                                                    {},
		`Bearer resource_metadata="https://a/x`:                                     {"https://a/x", ""},
	} {
		if got := challenged(http.Header{"Www-Authenticate": {line}}); got != want {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

// A sign-in of which only a part was written is not used.
func TestHalfWritten(t *testing.T) {
	f, s, keys := setUp(t)
	f.Set(mcpauthtest.Rules{Pad: 3000})
	signIn(t, f, s)
	names := keys.Names()
	if len(names) < 3 || !IsKey(names[0]) || !IsKey(names[2]) || IsKey("kyro") {
		t.Fatalf("kept as %v", names)
	}
	keys.Set(names[1], "x")
	if SignedIn(s) {
		t.Error("it is used")
	}
	if had, err := Forget("docs"); !had || err != nil || len(keys.Names()) != 0 {
		t.Errorf("%v %v, kept %v", had, err, keys.Names())
	}
}
