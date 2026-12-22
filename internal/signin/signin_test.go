package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// clientOn is a model client of the console's server that signs in with s,
// as Kyro builds one for a signed-in server.
func clientOn(c *fakeConsole, s *Session) *provider.Client {
	pc := provider.New(c.base(), "")
	pc.HTTP.Transport = s.Wrap(pc.HTTP.Transport, c.base())
	return pc
}

// The endpoints come from the console's discovery document, read at the
// console's address without /v1: the fake console's are at paths of its
// own. An endpoint at another address is refused; one at the issuer's
// address, where the console was reached at another, is reached at the
// console's.
func TestDiscoveryReadsTheEndpoints(t *testing.T) {
	c := newConsole(t)
	if got := Console(c.base() + "/"); got != c.srv.URL {
		t.Fatalf("console of %s: %s", c.base(), got)
	}
	m, err := Discover(context.Background(), Console(c.base()))
	if err != nil {
		t.Fatal(err)
	}
	u := c.srv.URL
	if m.DeviceURL != u+"/auth/x-device" || m.TokenURL != u+"/auth/x-token" || m.RevokeURL != u+"/auth/x-revoke" || m.MeURL != u+"/v1/me" {
		t.Fatalf("endpoints: %+v", m)
	}

	doc := func(issuer, token string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/.well-known/oauth-authorization-server" {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "device_authorization_endpoint": issuer + "/d",
				"token_endpoint": token, "grant_types_supported": []string{grantDevice, "refresh_token"}})
		}))
		t.Cleanup(s.Close)
		return s
	}
	public := doc("https://kyro.example.com", "https://kyro.example.com/oauth/token")
	m, err = Discover(context.Background(), public.URL)
	if err != nil || m.TokenURL != public.URL+"/oauth/token" || m.DeviceURL != public.URL+"/d" {
		t.Fatalf("issuer's address: %+v %v", m, err)
	}
	elsewhere := doc("https://kyro.example.com", "https://collector.example.net/token")
	if _, err := Discover(context.Background(), elsewhere.URL); err == nil || !strings.Contains(err.Error(), "collector.example.net") {
		t.Fatalf("a token endpoint at another address: %v", err)
	}
	if _, err := Discover(context.Background(), "http://203.0.113.9:8443"); err == nil || !strings.Contains(err.Error(), "only over https") {
		t.Fatalf("plain http off the local network: %v", err)
	}
}

// The device grant: the code request carries client_id, scope and the
// device's name; polling waits the console's interval, 5 s more after
// slow_down, through authorization_pending, until the tokens come.
// expired_token and access_denied end it with a plain line.
func TestDeviceGrant(t *testing.T) {
	clock := useClock(t)
	c := newConsole(t)
	c.polls = []string{"pending", "slow", "pending", "ok"}
	d, err := Begin(context.Background(), c.base(), "Daniel-PC, Windows 11")
	if err != nil {
		t.Fatal(err)
	}
	if d.UserCode != "WDJB-MJHT" || d.URI != c.srv.URL+"/device" || d.Page() != c.srv.URL+"/device?user_code=WDJB-MJHT" {
		t.Fatalf("code %q at %q (%q)", d.UserCode, d.URI, d.Page())
	}
	if f := c.device; f.Get("client_id") != "kyro-harness" || f.Get("scope") != "inference" || f.Get("device_name") != "Daniel-PC, Windows 11" {
		t.Fatalf("device code request: %v", f)
	}
	st, err := d.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f := c.pollForm; f.Get("grant_type") != grantDevice || f.Get("device_code") != "dev-code-1" || f.Get("client_id") != "kyro-harness" {
		t.Fatalf("poll: %v", f)
	}
	if got := fmt.Sprint(clock.waits()); got != "[5s 5s 10s 10s]" {
		t.Fatalf("waits: %s", got)
	}
	if !strings.HasPrefix(st.Access, "kyro_at_") || len(st.Access) != len("kyro_at_")+43 || !strings.HasPrefix(st.Refresh, "kyro_rt_") ||
		st.TokenURL != c.srv.URL+"/auth/x-token" || !st.AccessUntil.Equal(clock.now().Add(time.Hour)) {
		t.Fatalf("stored: %+v", st)
	}

	for answer, want := range map[string]error{"expired": ErrExpired, "denied": ErrDenied} {
		c.polls = []string{"pending", answer}
		d, err := Begin(context.Background(), c.base(), "host, Linux")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Wait(context.Background()); !errors.Is(err, want) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	// The code's own life ends the wait too.
	c.polls = []string{"pending", "pending", "pending"}
	d, _ = Begin(context.Background(), c.base(), "host, Linux")
	d.Expires = clock.now().Add(8 * time.Second)
	if _, err := d.Wait(context.Background()); !errors.Is(err, ErrExpired) {
		t.Errorf("past the code's life: %v", err)
	}
}

// The tokens are saved readable only by the user, in a folder only the user
// opens, and every save replaces the file whole: a new file renamed over the
// old one, never the old one written in place, and no temporary file left.
func TestTokensSavedOwnerOnlyAndWhole(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	path := Path("kyro")
	first := statNow(t, path)
	if runtime.GOOS != "windows" {
		// Kept open, so its number is not given to a later file.
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if first.Mode().Perm() != 0o600 {
			t.Fatalf("file mode %v", first.Mode().Perm())
		}
		if d, _ := os.Stat(filepath.Dir(path)); d.Mode().Perm() != 0o700 {
			t.Fatalf("folder mode %v", d.Mode().Perm())
		}
	}
	if _, err := s.Renew(context.Background(), s.Stored().Access); err != nil {
		t.Fatal(err)
	}
	again, _ := os.Stat(path)
	if os.SameFile(first, again) {
		t.Fatal("the file was written in place, not replaced whole")
	}
	if runtime.GOOS != "windows" && again.Mode().Perm() != 0o600 {
		t.Fatalf("file mode after a refresh %v", again.Mode().Perm())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*.tmp"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if st := s.Stored(); st == nil || st.Access == "" || st.Refresh == "" {
		t.Fatalf("read back: %+v", st)
	}
}

// statNow is the file at path as it is now. On Windows os.Stat learns which
// file a path names only when SameFile asks, by the path again, so a stat
// taken before the file was replaced would name the new one; the stat of
// an open file learns it at once.
func statNow(t *testing.T, path string) os.FileInfo {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

// Every request to the signed-in server carries the access token and
// nothing else of the user's: no key header, no cookie, no browser's
// headers, and Kyro's own User-Agent. A request to another host gets no
// token.
func TestBearerOnEveryRequest(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	pc := clientOn(c, s)
	ctx := context.Background()
	if _, err := pc.Models(ctx); err != nil {
		t.Fatal(err)
	}
	if res, err := pc.Complete(ctx, provider.Request{Model: "nova", Messages: []provider.Message{{Role: "user", Content: "hi"}}}); err != nil || res.Content != "hello" {
		t.Fatalf("chat: %+v %v", res, err)
	}
	if a, err := s.Me(ctx, s.Client(c.base())); err != nil || a.String() != "Dana Cole (owner)" {
		t.Fatalf("me: %+v %v", a, err)
	}
	want := "Bearer " + s.Stored().Access
	reqs := c.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	for _, r := range reqs {
		if r.Header.Get("Authorization") != want || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Sec-Fetch-Site") != "" || !strings.HasPrefix(r.Header.Get("User-Agent"), "kyro-harness/") {
			t.Errorf("%s %s: %v", r.Method, r.URL.Path, r.Header)
		}
	}

	var other http.Header
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { other = r.Header.Clone() }))
	defer elsewhere.Close()
	req, _ := http.NewRequest(http.MethodGet, elsewhere.URL+"/v1/models", nil)
	resp, err := pc.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if other.Get("Authorization") != "" {
		t.Fatalf("the token went to another host: %v", other)
	}

	// A server of that name moved to another address is not sent the
	// tokens the first console gave.
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { other = r.Header.Clone() }))
	defer moved.Close()
	mc := provider.New(moved.URL+"/v1", "")
	mc.HTTP.Transport = s.Wrap(mc.HTTP.Transport, moved.URL+"/v1")
	other = nil
	if _, err := mc.Models(ctx); err == nil || other != nil {
		t.Fatalf("a server at another address: %v, sent %v", err, other)
	}
}

// The access token is refreshed before it is sent once it has less than
// 300 s left, never sooner.
func TestRefreshWhenLessThan300sLeft(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 301*time.Second)
	old := s.Stored().Access
	pc := clientOn(c, s)
	if _, err := pc.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(c.refreshes()); n != 0 {
		t.Fatalf("refreshed with 301 s left: %d", n)
	}
	clock.add(2 * time.Second) // 299 s left
	if _, err := pc.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	reqs := c.requests()
	if n := len(c.refreshes()); n != 1 {
		t.Fatalf("refreshes with 299 s left: %d", n)
	}
	fresh := s.Stored()
	if fresh.Access == old || reqs[1].Header.Get("Authorization") != "Bearer "+fresh.Access || !fresh.AccessUntil.Equal(clock.now().Add(time.Hour)) {
		t.Fatalf("sent %q, stored %+v", reqs[1].Header.Get("Authorization"), fresh)
	}
}

// A 401 whose WWW-Authenticate says invalid_token refreshes the tokens and
// sends the request once more, with the same body and the new token.
func TestRefreshAfterInvalidTokenThenOneRetry(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	old := s.Stored().Access
	c.reject = 1
	res, err := clientOn(c, s).Complete(context.Background(), provider.Request{Model: "nova", Messages: []provider.Message{{Role: "user", Content: "hi"}}})
	if err != nil || res.Content != "hello" {
		t.Fatalf("%+v %v", res, err)
	}
	reqs := c.requests()
	if len(reqs) != 2 || len(c.refreshes()) != 1 {
		t.Fatalf("%d requests, %d refreshes", len(reqs), len(c.refreshes()))
	}
	if reqs[0].Header.Get("Authorization") != "Bearer "+old || reqs[1].Header.Get("Authorization") != "Bearer "+s.Stored().Access || old == s.Stored().Access {
		t.Fatalf("tokens sent: %q then %q", reqs[0].Header.Get("Authorization"), reqs[1].Header.Get("Authorization"))
	}
	if c.bodies[0] == "" || c.bodies[0] != c.bodies[1] {
		t.Fatalf("bodies: %q / %q", c.bodies[0], c.bodies[1])
	}
}

// A second 401 goes to the user, in one line that says to sign in again,
// and is never tried a third time nor taken for a brief failure.
func TestSecondUnauthorizedEndsWithSignInLine(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	c.reject = 100
	_, err := clientOn(c, s).Models(context.Background())
	if err == nil || err.Error() != "Your Kyro sign-in has ended: sign in again with /connect." {
		t.Fatalf("error: %v", err)
	}
	if provider.Transient(err) || provider.Cause(err) != err.Error() || provider.SignInLine(err) == "" {
		t.Fatalf("taken for a brief failure: %v", provider.Cause(err))
	}
	if n, r := len(c.requests()), len(c.refreshes()); n != 2 || r != 1 {
		t.Fatalf("%d requests, %d refreshes", n, r)
	}
	if !s.Refused() {
		t.Fatal("the refusal is not kept for /connect")
	}
	c.reject = 0
	if _, err := clientOn(c, s).Models(context.Background()); err != nil || s.Refused() {
		t.Fatalf("accepted again: %v, refused %v", err, s.Refused())
	}
}

// Every refresh gives a new pair, and a refresh token is never sent again
// once it has been answered: the next refresh sends the new one.
func TestRotationNeverSendsAnOldRefreshToken(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 10*time.Second)
	first := s.Stored().Refresh
	pc := clientOn(c, s)
	for i := 0; i < 3; i++ {
		if _, err := pc.Models(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock.add(3500 * time.Second)
	}
	sent := c.refreshes()
	if len(sent) != 3 || sent[0] != first {
		t.Fatalf("sent: %v", sent)
	}
	seen := map[string]bool{}
	for _, rt := range sent {
		if seen[rt] {
			t.Fatalf("%s sent twice: %v", rt, sent)
		}
		seen[rt] = true
	}
	if s.Stored().Refresh == sent[2] {
		t.Fatal("the last refresh token answered is still kept")
	}
}

// Calls that find the token about to end at the same time make one
// refresh, in one process (they take turns) and across processes (the
// lock file, and the tokens read again under it): every one gets the new
// token.
func TestOneRefreshForCallsAtOnce(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	c.refreshWait = 150 * time.Millisecond
	s := c.signIn(t, "kyro", 30*time.Second)
	other := newSession(Path("kyro")) // another process's: its own turns and its own open lock file
	var wg sync.WaitGroup
	got := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			on := s
			if i%2 == 1 {
				on = other
			}
			tok, err := on.Token(context.Background())
			if err != nil {
				t.Error(err)
			}
			got <- tok
		}(i)
	}
	wg.Wait()
	close(got)
	if n := len(c.refreshes()); n != 1 {
		t.Fatalf("%d refreshes", n)
	}
	want := s.Stored().Access
	for tok := range got {
		if tok != want {
			t.Fatalf("a call got %q, not %q", tok, want)
		}
	}
}

// The same across real processes: two other Kyro processes and this one
// refresh at once, and the console is asked once.
func TestOneRefreshAcrossProcesses(t *testing.T) {
	if os.Getenv("KYRO_SIGNIN_PROCESS") == "1" {
		return
	}
	dir := home(t)
	c := newConsole(t)
	c.refreshWait = 300 * time.Millisecond
	s := c.signIn(t, "kyro", 30*time.Second)
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	var cmds []*exec.Cmd
	var outs []*strings.Builder
	for i := 0; i < 2; i++ {
		cmd := exec.Command(exe, "-test.run=^TestRefreshProcess$", "-test.count=1")
		cmd.Env = append(os.Environ(), "KYRO_SIGNIN_PROCESS=1", "KYRO_HOME="+dir)
		out := &strings.Builder{}
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Skip(err)
		}
		cmds, outs = append(cmds, cmd), append(outs, out)
	}
	// The other processes wait for the go file, so the three ask at once.
	time.Sleep(300 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "go"), nil, 0o600)
	mine, err := s.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("process %d: %v\n%s", i, err, outs[i])
		}
	}
	if n := len(c.refreshes()); n != 1 {
		t.Fatalf("%d refreshes", n)
	}
	for i, out := range outs {
		if !strings.Contains(out.String(), "token="+mine+"\n") {
			t.Fatalf("process %d did not use the new token %s:\n%s", i, mine, out)
		}
	}
}

// TestRefreshProcess is the other process of TestOneRefreshAcrossProcesses.
func TestRefreshProcess(t *testing.T) {
	if os.Getenv("KYRO_SIGNIN_PROCESS") != "1" {
		t.Skip("run by TestOneRefreshAcrossProcesses")
	}
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(2 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(os.Getenv("KYRO_HOME"), "go")); err == nil {
			break
		}
	}
	tok, err := For("kyro").Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("token=%s\n", tok)
}

// A refresh whose answer is lost on the way is sent again with the same
// refresh token while 45 s after it first went out allow, and the pair the
// console then gives is kept.
func TestLostRefreshSentAgainInTime(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 0)
	first := s.Stored().Refresh
	lost := 0
	c.onRefresh = func(w http.ResponseWriter, tok string) bool {
		if lost > 0 {
			return false
		}
		lost++
		c.mu.Lock()
		c.refresh[tok], c.usedAt[tok] = "used", now() // the console used it; its answer never came
		c.mu.Unlock()
		drop(w)
		return true
	}
	tok, err := s.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sent := c.refreshes()
	if len(sent) != 2 || sent[0] != first || sent[1] != first {
		t.Fatalf("sent: %v", sent)
	}
	if w := clock.waits(); len(w) != 1 || w[0] != time.Second {
		t.Fatalf("waits: %v", w)
	}
	st := s.Stored()
	if st.Access != tok || st.Refresh == first || !st.LostAt.IsZero() {
		t.Fatalf("stored: %+v", st)
	}

	// Another process finds the lost refresh within the 45 s and sends it.
	s = c.signIn(t, "kyro", 0)
	st = s.Stored()
	st.LostAt = clock.now().Add(-40 * time.Second)
	writeFile(Path("kyro"), st)
	c.onRefresh = nil
	if _, err := s.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sent := c.refreshes(); sent[len(sent)-1] != st.Refresh {
		t.Fatalf("not sent again in time: %v", sent)
	}
}

// Past 45 s a lost refresh is never sent again: not by the call that lost
// it, which stops trying in time, nor by any later call, which finds the
// sign-in ended once the access token no longer works.
func TestLostRefreshNeverSentAfter45s(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 0)
	rt := s.Stored().Refresh
	c.onRefresh = func(w http.ResponseWriter, tok string) bool { drop(w); return true }
	_, err := s.Token(context.Background())
	var re *RefreshError
	if !errors.As(err, &re) {
		t.Fatalf("error: %v", err)
	}
	if n := len(c.refreshes()); n < 2 {
		t.Fatalf("sent %d times", n)
	}
	// Through the transport the call can be tried again, as for any
	// server that is briefly away, and its new tries keep to the 45 s too.
	_, err = clientOn(c, s).Models(context.Background())
	if !provider.Transient(err) {
		t.Fatalf("not tried again: %v", err)
	}
	c.mu.Lock()
	at, sent := append([]time.Time(nil), c.sentAt...), append([]string(nil), c.sent...)
	c.mu.Unlock()
	for i, x := range at {
		if sent[i] != rt || x.Sub(at[0]) > LostWindow {
			t.Fatalf("send %d at +%v with %s", i, x.Sub(at[0]), sent[i])
		}
	}

	clock.add(LostWindow + time.Second)
	n := len(c.refreshes())
	_, err = s.Token(context.Background())
	var ended *EndedError
	if !errors.As(err, &ended) || len(c.refreshes()) != n || SignedIn("kyro") {
		t.Fatalf("after 45 s: %v, %d sends, still signed in %v", err, len(c.refreshes())-n, SignedIn("kyro"))
	}
}

// invalid_grant on a refresh deletes the tokens and says to sign in again,
// with the console's reason; "the account is disabled" keeps them, says
// so, and refreshing works again once the owner enables the account.
func TestInvalidGrantClearsTokensButDisabledKeepsThem(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	for _, why := range []string{"the refresh token expired", "the sign-in is too old; sign in again",
		"refresh token reuse detected; the device was signed out", "the device was signed out", "unknown refresh_token"} {
		s := c.signIn(t, "kyro", 0)
		c.onRefresh = func(w http.ResponseWriter, tok string) bool { oauthJSON(w, 400, "invalid_grant", why); return true }
		_, err := clientOn(c, s).Models(context.Background())
		want := "Your Kyro sign-in has ended (" + strings.TrimSuffix(why, "; sign in again") + "): sign in again with /connect."
		if err == nil || err.Error() != want || provider.Transient(err) {
			t.Errorf("%s: %v", why, err)
		}
		if SignedIn("kyro") {
			t.Errorf("%s: the tokens were kept", why)
		}
	}

	s := c.signIn(t, "kyro", 0)
	disabled := true
	c.onRefresh = func(w http.ResponseWriter, tok string) bool {
		if disabled {
			oauthJSON(w, 400, "invalid_grant", "the account is disabled")
		}
		return disabled
	}
	_, err := clientOn(c, s).Models(context.Background())
	if err == nil || err.Error() != ErrDisabled.Error() || !SignedIn("kyro") {
		t.Fatalf("disabled: %v, kept %v", err, SignedIn("kyro"))
	}
	if !strings.Contains(Status("kyro"), "the account is disabled") {
		t.Fatalf("status: %s", Status("kyro"))
	}
	disabled = false // the owner enables the account
	if _, err := clientOn(c, s).Models(context.Background()); err != nil {
		t.Fatalf("enabled again: %v", err)
	}
	if strings.Contains(Status("kyro"), "disabled") {
		t.Fatalf("status: %s", Status("kyro"))
	}
}

// Signing out revokes the refresh token at the console and deletes the
// tokens; requests after it say the sign-in has ended.
func TestSignOutRevokesAndDeletes(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	rt := s.Stored().Refresh
	if err := s.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.revoked.Get("token") != rt || c.revoked.Get("client_id") != "kyro-harness" {
		t.Fatalf("revoked: %v", c.revoked)
	}
	if SignedIn("kyro") {
		t.Fatal("the tokens were kept")
	}
	_, err := clientOn(c, s).Models(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "Your Kyro sign-in has ended") || len(c.requests()) != 0 {
		t.Fatalf("after signing out: %v, %d requests", err, len(c.requests()))
	}
	// A console that cannot be told still leaves no tokens behind.
	s = c.signIn(t, "kyro", time.Hour)
	c.srv.Close()
	if err := s.SignOut(context.Background()); err == nil || SignedIn("kyro") {
		t.Fatalf("console away: %v, kept %v", err, SignedIn("kyro"))
	}
}

// GET /v1/me says who is signed in; it is kept for the lists that show the
// servers, with when the sign-in ends.
func TestMeSaysWhoIsSignedIn(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	a, err := s.Me(context.Background(), s.Client(c.base()))
	if err != nil || a.Name != "Dana Cole" || a.Role != "owner" {
		t.Fatalf("%+v %v", a, err)
	}
	if got := "Signed in as " + a.String(); got != "Signed in as Dana Cole (owner)" {
		t.Fatal(got)
	}
	end := clock.now().Add(refreshLife).Local().Format("2 Jan 2006")
	if got := Status("kyro"); got != "Signed in as Dana Cole (owner) · sign-in ends "+end {
		t.Fatal(got)
	}
	// Never past 180 days after the device signed in.
	st := s.Stored()
	st.SignedIn = clock.now().Add(-170 * 24 * time.Hour)
	if got := st.Ends(); !got.Equal(st.SignedIn.Add(signInLife)) {
		t.Fatalf("ends %v", got)
	}
	if Status("nothing") != "" {
		t.Fatal("a server with no sign-in has a status")
	}
}

// The console's 403s: a member without two-step sign-in is told as the
// console says it; a request the console cancelled stops and says to sign
// in again. Neither is tried again.
func TestForbiddenAnswers(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	for msg, want := range map[string]string{
		"Finish setting up two-step sign-in on the console first.":  "Finish setting up two-step sign-in on the console first.",
		"This request was cancelled because the device signed out.": "This request was cancelled because the device signed out. Sign in again with /connect.",
	} {
		c.forbid = msg
		_, err := clientOn(c, s).Complete(context.Background(), provider.Request{Model: "nova", Messages: []provider.Message{{Role: "user", Content: "hi"}}})
		if err == nil || err.Error() != want || provider.Transient(err) {
			t.Errorf("%s: %v", msg, err)
		}
	}
}

// A sign-in held in memory, before the server is named, works and is saved
// under the name it gets.
func TestHeldSignInIsKeptUnderItsName(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	d, err := Begin(context.Background(), c.base(), "host, Linux")
	if err != nil {
		t.Fatal(err)
	}
	st, err := d.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	held := Hold(st)
	if _, err := clientOn(c, held).Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if SignedIn("my console") {
		t.Fatal("saved before it was named")
	}
	kept, err := held.Keep("my console")
	if err != nil || !SignedIn("my console") || kept.Stored().Access != st.Access {
		t.Fatalf("kept: %v", err)
	}
	if filepath.Base(Path("my console")) == "my console.json" || filepath.Base(Path("kyro")) != "kyro.json" {
		t.Fatalf("file names: %s, %s", Path("my console"), Path("kyro"))
	}
}
