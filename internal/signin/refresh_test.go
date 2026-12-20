package signin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// lockedFolder makes the sign-ins' folder one the user cannot write in, as
// a full or failing disk is, until the function it gives is called.
func lockedFolder(t *testing.T) (lock, unlock func()) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the user cannot write in")
	}
	dir := filepath.Dir(Path("kyro"))
	unlock = func() { os.Chmod(dir, 0o700) }
	t.Cleanup(unlock)
	return func() { os.Chmod(dir, 0o500) }, unlock
}

// A refresh marks the stored pair before its token goes out, so a process
// that stops while the answer is on its way leaves the mark for the next.
// A 5xx is an answer that may have come after the console used the token:
// the same refresh token is sent again within 45 s, and the pair the
// console then gives is kept. The mark is cleared when no send of it is in
// doubt (the request never went out, or a 4xx other than invalid_grant),
// and when it cannot be saved the token is not sent at all.
func TestRefreshMarkedBeforeItGoesOut(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 0)
	rt := s.Stored().Refresh
	var marks []time.Time
	c.onRefresh = func(w http.ResponseWriter, tok string) bool {
		st, _ := readFile(Path("kyro"))
		marks = append(marks, st.LostAt)
		if len(marks) > 1 {
			return false
		}
		c.mu.Lock()
		c.refresh[tok], c.usedAt[tok] = "used", now() // the console used it, then failed
		c.mu.Unlock()
		oauthJSON(w, http.StatusBadGateway, "", "bad gateway")
		return true
	}
	tok, err := s.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sent := c.refreshes(); len(sent) != 2 || sent[0] != rt || sent[1] != rt {
		t.Fatalf("sent: %v", sent)
	}
	if len(marks) != 2 || marks[0].IsZero() || !marks[1].Equal(marks[0]) {
		t.Fatalf("the pair as each send went out: %v", marks)
	}
	if st := s.Stored(); st.Access != tok || st.Refresh == rt || !st.LostAt.IsZero() {
		t.Fatalf("stored: %+v", st)
	}

	// Answers that say the token was not used clear the mark this call made.
	for _, answer := range []func(w http.ResponseWriter){
		func(w http.ResponseWriter) { oauthJSON(w, 400, "invalid_request", "refresh_token is required") },
		func(w http.ResponseWriter) { oauthJSON(w, 429, "slow_down", "too many requests; wait 20 seconds") },
	} {
		s = c.signIn(t, "kyro", 0)
		c.onRefresh = func(w http.ResponseWriter, tok string) bool { answer(w); return true }
		s.Token(context.Background())
		if st, _ := readFile(Path("kyro")); !st.LostAt.IsZero() {
			t.Fatalf("a refused refresh left its mark: %v", st.LostAt)
		}
	}
	// So does a request that never went out.
	s = c.signIn(t, "kyro", 0)
	st := s.Stored()
	away := httptest.NewServer(http.NotFoundHandler())
	st.TokenURL = away.URL + "/token"
	away.Close()
	writeFile(Path("kyro"), st)
	if _, err := s.Token(context.Background()); err == nil {
		t.Fatal("refreshed at a closed address")
	}
	if st, _ := readFile(Path("kyro")); !st.LostAt.IsZero() {
		t.Fatalf("a request that never went out left a mark: %v", st.LostAt)
	}
	// A mark another send made stays: that send is still in doubt.
	s = c.signIn(t, "kyro", 0)
	st = s.Stored()
	st.LostAt = clock.now().Add(-10 * time.Second)
	writeFile(Path("kyro"), st)
	c.onRefresh = func(w http.ResponseWriter, tok string) bool { oauthJSON(w, 400, "invalid_request", "x"); return true }
	s.Token(context.Background())
	if got, _ := readFile(Path("kyro")); !got.LostAt.Equal(st.LostAt) {
		t.Fatalf("an earlier mark was cleared: %v", got.LostAt)
	}

	// A mark that cannot be saved: the token is not sent.
	s = c.signIn(t, "kyro", 0)
	c.onRefresh = nil
	lock, unlock := lockedFolder(t)
	n := len(c.refreshes())
	lock()
	_, err = s.Token(context.Background())
	unlock()
	if err == nil || len(c.refreshes()) != n {
		t.Fatalf("sent without a mark: %v, %d sends", err, len(c.refreshes())-n)
	}
}

// Past 45 s a refresh whose answer may have been lost is never sent again:
// the device is signed out at the console and the tokens are deleted, even
// while the access token has time left.
func TestLostRefreshPast45sSignsOut(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 200*time.Second) // refreshed before it is sent
	st := s.Stored()
	st.LostAt = clock.now().Add(-LostWindow - time.Second)
	writeFile(Path("kyro"), st)
	_, err := s.Token(context.Background())
	var ended *EndedError
	if !errors.As(err, &ended) || len(c.refreshes()) != 0 || SignedIn("kyro") {
		t.Fatalf("%v, %d refreshes, still signed in %v", err, len(c.refreshes()), SignedIn("kyro"))
	}
	c.mu.Lock()
	revoked := c.revoked.Get("token")
	c.mu.Unlock()
	if revoked != st.Refresh {
		t.Fatalf("revoked %q", revoked)
	}
}

// Once a refresh may have gone out it is never cut short: a call stopped
// (Esc, a deadline) while the console answers still keeps the new pair, so
// the used refresh token is not left to be sent again.
func TestRefreshNotCutShort(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 0)
	rt := s.Stored().Refresh
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.refreshWait = 100 * time.Millisecond
	c.onRefresh = func(w http.ResponseWriter, tok string) bool { cancel(); return false } // stopped once the request is in
	tok, err := s.Token(ctx)
	st := s.Stored()
	if err != nil || st.Refresh == rt || !st.LostAt.IsZero() || tok != st.Access {
		t.Fatalf("%v: %+v", err, st)
	}
}

// A new pair the file cannot take is kept and used: the console has used
// the refresh token sent, so the one still in the file is never sent
// again. The pair is saved as soon as the disk takes it.
func TestUnsavedPairIsKeptAndUsed(t *testing.T) {
	home(t)
	clock := useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", 0)
	rt := s.Stored().Refresh
	lock, unlock := lockedFolder(t)
	c.onRefresh = func(w http.ResponseWriter, tok string) bool { lock(); return false } // the disk stops taking files
	tok, err := s.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c.onRefresh = nil
	if inFile, _ := readFile(Path("kyro")); inFile == nil || inFile.Refresh != rt {
		t.Fatalf("in the file: %+v", inFile)
	}
	if st := s.Stored(); st.Access != tok || st.Refresh == rt {
		t.Fatalf("in use: %+v", st)
	}
	if again, err := s.Token(context.Background()); err != nil || again != tok {
		t.Fatalf("next call: %q %v", again, err)
	}
	unlock()
	clock.add(3500 * time.Second) // the new access token has 100 s left
	if _, err := s.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := c.refreshes()
	if len(sent) != 2 || sent[0] != rt || sent[1] == rt {
		t.Fatalf("sent: %v", sent)
	}
	if inFile, _ := readFile(Path("kyro")); inFile == nil || inFile.Refresh != s.Stored().Refresh {
		t.Fatalf("not saved once the disk took it: %+v", inFile)
	}
}

// A file another process holds for a moment is replaced once it lets go:
// rename tries again for about 2 s.
func TestRenameWaitsForTheFile(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "new"), filepath.Join(dir, "old")
	if err := os.WriteFile(from, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(to, "busy"), 0o700) // nothing is renamed over it until it goes
	go func() {
		time.Sleep(1200 * time.Millisecond)
		os.RemoveAll(to)
	}()
	if err := rename(from, to); err != nil {
		t.Fatal(err)
	}
}

// A sign-in whose console is not where the server is now (another port or
// scheme on the same host) is not sent there, and /connect is told the
// server has no sign-in that works, so it offers one.
func TestSignInAtAnotherConsoleIsRefused(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	moved := strings.Replace(c.base(), "http://", "https://", 1)
	pc := provider.New(moved, "")
	pc.HTTP.Transport = s.Wrap(pc.HTTP.Transport, moved)
	if _, err := pc.Models(context.Background()); err == nil || err.Error() != ErrNotSignedIn.Error() {
		t.Fatalf("error: %v", err)
	}
	if !s.Refused() || len(c.requests()) != 0 {
		t.Fatalf("refused %v, %d requests", s.Refused(), len(c.requests()))
	}
}

// A sign-in file that is there but cannot be read is said as it is, with
// what to do, and not taken for a network failure that trying again mends.
func TestUnreadableSignInFile(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	if err := os.WriteFile(Path("kyro"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := clientOn(c, s).Models(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "Kyro cannot read its sign-in file "+Path("kyro")+" (") ||
		!strings.HasSuffix(err.Error(), "): sign in again with /connect.") {
		t.Fatalf("error: %v", err)
	}
	if provider.Transient(err) || len(c.requests()) != 0 {
		t.Fatalf("tried again: %v", provider.Transient(err))
	}
}

// A new sign-in saved in place of another signs the other out at the
// console, in the background.
func TestSaveRevokesTheSignInItReplaces(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	old := c.signIn(t, "kyro", time.Hour).Stored().Refresh
	c.signIn(t, "kyro", time.Hour)
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
		c.mu.Lock()
		got := c.revoked.Get("token")
		c.mu.Unlock()
		if got == old {
			return
		}
	}
	t.Fatal("the sign-in replaced was not revoked")
}

// A sign-in file Kyro cannot delete is said: signing out still tells the
// console, and says the file stays.
func TestSignOutSaysWhenTheFileStays(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	rt := s.Stored().Refresh
	lock, _ := lockedFolder(t)
	lock()
	err := s.SignOut(context.Background())
	if err == nil || !strings.Contains(err.Error(), "could not delete "+Path("kyro")) {
		t.Fatalf("error: %v", err)
	}
	c.mu.Lock()
	revoked := c.revoked.Get("token")
	c.mu.Unlock()
	if revoked != rt {
		t.Fatalf("the console was not told: %q", revoked)
	}
}
