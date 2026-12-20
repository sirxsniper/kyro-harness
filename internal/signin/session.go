package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Session is a server's sign-in, as every request to the server uses it.
// There is one per server in a process (For): its calls take turns, so
// calls that find the access token about to end share one refresh, and its
// lock file makes processes take turns too.
type Session struct {
	// path is the tokens' file; "" while they are only held in memory (a
	// sign-in the user has not yet named the server for, see Hold).
	path string
	turn chan struct{} // one call at a time in this process

	mu  sync.Mutex
	mem *Stored // the tokens held in memory, when path is ""
	// unsaved is a new pair the file could not take (see answered): it is
	// the sign-in until a save works, so the refresh token it replaced,
	// still in the file, is never sent again.
	unsaved *Stored
	had     bool // tokens were seen in this process
	ended   *EndedError
	refused bool // the server refused the tokens (a 401 after a refresh)
}

// Refused reports whether the server last refused the sign-in's tokens in
// this process: signing in again is what helps.
func (s *Session) Refused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refused
}

func (s *Session) setRefused(v bool) {
	s.mu.Lock()
	s.refused = v
	s.mu.Unlock()
}

var registry = struct {
	sync.Mutex
	by map[string]*Session
}{by: map[string]*Session{}}

// For is the sign-in of the server of that name, the same one for every
// caller in this process.
func For(server string) *Session {
	path := Path(server)
	registry.Lock()
	defer registry.Unlock()
	if s := registry.by[path]; s != nil {
		return s
	}
	s := newSession(path)
	registry.by[path] = s
	return s
}

func newSession(path string) *Session {
	return &Session{path: path, turn: make(chan struct{}, 1)}
}

// Hold keeps a new sign-in in memory until the server it belongs to is
// named and Keep saves it.
func Hold(st *Stored) *Session {
	s := newSession("")
	c := *st
	s.mem, s.had = &c, true
	return s
}

// SignedIn reports whether the server has a sign-in kept on this computer.
func SignedIn(server string) bool {
	st, err := readFile(Path(server))
	return err == nil && st != nil
}

func (s *Session) enter(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Session) leave() { <-s.turn }

// read is the stored sign-in as it is now (nil when there is none).
func (s *Session) read() (*Stored, error) {
	if s.path == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.mem == nil {
			return nil, nil
		}
		c := *s.mem
		return &c, nil
	}
	s.mu.Lock()
	u := s.unsaved
	s.mu.Unlock()
	if u != nil {
		if writeFile(s.path, u) == nil { // the disk takes it again
			s.mu.Lock()
			if s.unsaved == u {
				s.unsaved = nil
			}
			s.mu.Unlock()
		}
		c := *u
		return &c, nil
	}
	st, err := readFile(s.path)
	if st != nil {
		s.mu.Lock()
		s.had, s.ended = true, nil
		s.mu.Unlock()
	}
	return st, err
}

func (s *Session) write(st *Stored) error {
	if s.path == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		c := *st
		s.mem = &c
		return nil
	}
	if err := writeFile(s.path, st); err != nil {
		return err
	}
	s.mu.Lock()
	s.unsaved = nil // st is it, or what came of it
	s.mu.Unlock()
	return nil
}

// lock holds the lock file (nothing for a sign-in held in memory).
func (s *Session) lock(ctx context.Context) (func(), error) {
	if s.path == "" {
		return func() {}, nil
	}
	return lockFile(ctx, s.path)
}

// drop deletes the tokens: the sign-in has ended, for why. The error says
// the file could not be deleted.
func (s *Session) drop(why string) error {
	var err error
	if s.path == "" {
		s.mu.Lock()
		s.mem = nil
		s.mu.Unlock()
	} else if derr := removeFile(s.path); derr != nil {
		err = &DeleteError{Path: s.path, Err: derr}
	}
	s.mu.Lock()
	s.ended, s.unsaved = &EndedError{Why: why}, nil
	s.mu.Unlock()
	return err
}

// gone is the error for a server with no tokens: the sign-in ended, when it
// had one in this process, else none was ever made.
func (s *Session) gone() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ended != nil:
		return s.ended
	case s.had:
		return &EndedError{}
	}
	return ErrNotSignedIn
}

// Token is the access token to send now: the one kept, refreshed first
// when it has less than RefreshBefore left. Calls that need a refresh at
// the same time share it, in this process (they take turns) and across
// processes (the lock file, and the tokens read again under it).
func (s *Session) Token(ctx context.Context) (string, error) { return s.token(ctx, "") }

// TokenFor is Token for a request to the console at base (its address,
// with or without /v1): a token a console at another address gave is never
// sent there (ErrNotSignedIn).
func (s *Session) TokenFor(ctx context.Context, base string) (string, error) {
	return s.token(ctx, origin(Console(base)))
}

// token is Token for a request to home (a scheme and host; "" for any):
// tokens a console at another address gave are never sent there.
func (s *Session) token(ctx context.Context, home string) (string, error) {
	if err := s.enter(ctx); err != nil {
		return "", err
	}
	defer s.leave()
	st, err := s.read()
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", s.gone()
	}
	if home != "" && origin(st.Console) != home {
		s.setRefused(true) // /connect offers to sign in where the server is now
		return "", ErrNotSignedIn
	}
	if st.AccessUntil.Sub(now()) >= RefreshBefore {
		return st.Access, nil
	}
	return s.refresh(ctx, st.Access, false)
}

// Renew is a new access token after the server refused used as not valid
// (a 401 whose WWW-Authenticate says invalid_token): the token another call
// or process got meanwhile, else one refreshed now.
func (s *Session) Renew(ctx context.Context, used string) (string, error) {
	if err := s.enter(ctx); err != nil {
		return "", err
	}
	defer s.leave()
	return s.refresh(ctx, used, true)
}

// refresh refreshes the tokens under the lock, unless the ones read again
// there are no longer the ones that had used as their access token: another
// process refreshed them meanwhile. rejected says the server refused used,
// which then may not be sent again.
func (s *Session) refresh(ctx context.Context, used string, rejected bool) (string, error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	st, err := s.read()
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", s.gone()
	}
	t := now()
	if st.Access != used && t.Before(st.AccessUntil) {
		return st.Access, nil
	}
	if !st.LostAt.IsZero() && t.Sub(st.LostAt) > LostWindow {
		// The console may have used the refresh token and its answer, a new
		// pair, never came: the token is never sent again, and the device
		// is signed out at the console, as its rules ask.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		revoke(rctx, st)
		cancel()
		s.drop("")
		return "", s.gone()
	}
	return s.exchange(ctx, st, rejected)
}

// exchange sends the refresh token for a new pair. The stored pair is
// marked before the token first goes out, so every process knows a send of
// it may have been used: one whose answer was lost on the way, or was a
// 5xx, is sent again with the same refresh token while LostWindow after
// the mark allows; never later. The mark is cleared only when no send of it
// is in doubt: this call made the mark, and its request never went out or
// was refused with a 4xx other than invalid_grant.
func (s *Session) exchange(ctx context.Context, st *Stored, rejected bool) (string, error) {
	marked := st.LostAt.IsZero()
	if marked {
		st.LostAt = now()
		if err := s.write(st); err != nil {
			st.LostAt = time.Time{}
			return s.unrefreshed(st, rejected, fmt.Errorf("the sign-in could not be saved before the refresh: %w", err))
		}
	}
	unmark := func() {
		st.LostAt = time.Time{}
		s.write(st)
	}
	doubt := !marked // a send of another call or process may have been used
	first := st.LostAt
	form := url.Values{"grant_type": {grantRefresh}, "refresh_token": {st.Refresh}, "client_id": {ClientID}}
	// Once it may have gone out the request is never cut short (Esc, a
	// deadline): its answer is the only pair that works then. The client's
	// own timeout bounds it.
	send := context.WithoutCancel(ctx)
	for i := 0; ; i++ {
		status, body, _, sent, err := post(send, st.TokenURL, form)
		if err == nil && status < 500 {
			if !doubt && status >= 400 && oauthError(status, body).Code != "invalid_grant" {
				unmark() // refused before the console used it
			}
			return s.answered(st, status, body, rejected)
		}
		if err != nil && !sent {
			if !doubt {
				unmark()
			}
			return s.unrefreshed(st, rejected, err) // it never went out
		}
		doubt = true
		if i >= len(lostWaits) || now().Add(lostWaits[i]).Sub(first) > LostWindow || ctx.Err() != nil || sleep(ctx, lostWaits[i]) != nil {
			if err == nil {
				return s.answered(st, status, body, rejected) // a 5xx: the mark stays
			}
			return s.unrefreshed(st, rejected, err)
		}
	}
}

// unrefreshed is what a refresh that got no answer gives: the access token
// while it still works and the server has not refused it, else the error.
func (s *Session) unrefreshed(st *Stored, rejected bool, err error) (string, error) {
	if !rejected && now().Before(st.AccessUntil) {
		return st.Access, nil
	}
	return "", &RefreshError{Err: err}
}

// RefreshError is a refresh that got no answer from the console.
type RefreshError struct{ Err error }

func (e *RefreshError) Error() string { return "cannot refresh the Kyro sign-in: " + e.Err.Error() }
func (e *RefreshError) Unwrap() error { return e.Err }

// answered handles the token endpoint's answer to a refresh: a new pair is
// saved before it is used; invalid_grant ends the sign-in, but for a
// disabled account, whose tokens are kept.
func (s *Session) answered(st *Stored, status int, body []byte, rejected bool) (string, error) {
	if status == http.StatusOK {
		var a tokenAnswer
		if err := json.Unmarshal(body, &a); err != nil || a.Access == "" {
			return "", &OAuthError{Status: status, Description: "the console's answer had no access token"}
		}
		t := now()
		n := *st
		n.Access, n.AccessUntil = a.Access, t.Add(life(a.ExpiresIn, accessLife))
		if a.Refresh != "" {
			n.Refresh, n.RefreshUntil = a.Refresh, t.Add(life(a.RefreshExpiresIn, refreshLife))
		}
		n.LostAt, n.Disabled = time.Time{}, false
		if err := s.write(&n); err != nil {
			// The console has used the refresh token sent: the new pair is
			// the only one that works. It is kept here, and saved as soon as
			// the disk takes it (read).
			s.mu.Lock()
			s.unsaved = &n
			s.mu.Unlock()
		}
		return n.Access, nil
	}
	e := oauthError(status, body)
	if e.Code == "invalid_grant" {
		if strings.EqualFold(strings.TrimRight(e.Description, "."), disabledWords) {
			st.LostAt, st.Disabled = time.Time{}, true
			s.write(st)
			return "", ErrDisabled
		}
		s.drop(e.Description)
		return "", s.gone()
	}
	// Any other answer leaves a lost refresh as it was: an error now does not
	// say the console never used the token the first time.
	if !rejected && now().Before(st.AccessUntil) {
		return st.Access, nil // the token still works; the next call asks again
	}
	return "", e
}

// SignOut deletes the tokens and revokes the refresh token at the console.
// They are deleted even when the console cannot be told, and the console is
// told even when the file cannot be deleted (a DeleteError), which the
// error then says.
func (s *Session) SignOut(ctx context.Context) error {
	st, err := s.take(ctx, "signed out")
	if st == nil {
		return err
	}
	if rerr := revoke(ctx, st); err == nil {
		err = rerr
	}
	return err
}

// Drop deletes a server's sign-in on this computer now (a key replaces it,
// the server moves or goes) and gives the call that tells the console, to
// be made when it suits; nil when the server had none. The error is a
// DeleteError: the file could not be deleted.
func Drop(server string) (func(context.Context) error, error) {
	if !SignedIn(server) {
		return nil, nil // nothing to drop, and no lock file made for it
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := For(server).take(ctx, "")
	var de *DeleteError
	if !errors.As(err, &de) {
		err = nil
	}
	if st == nil {
		return nil, err
	}
	return func(ctx context.Context) error { return revoke(ctx, st) }, err
}

// take deletes the tokens under the lock, for why, and gives what they
// were (nil when there were none); a DeleteError when the file stays.
func (s *Session) take(ctx context.Context, why string) (*Stored, error) {
	if err := s.enter(ctx); err != nil {
		return nil, err
	}
	defer s.leave()
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	st, err := s.read()
	if derr := s.drop(why); derr != nil {
		err = derr
	}
	return st, err
}

// revoke tells the console a refresh token is no longer used: POST its
// revocation endpoint, with the token and the client id.
func revoke(ctx context.Context, st *Stored) error {
	if st.RevokeURL == "" || st.Refresh == "" {
		return nil
	}
	status, body, _, _, err := post(ctx, st.RevokeURL, url.Values{"token": {st.Refresh}, "client_id": {ClientID}})
	switch {
	case err != nil:
		return err
	case status != http.StatusOK:
		return oauthError(status, body)
	}
	return nil
}

// Stored is the sign-in as kept now (nil when there is none).
func (s *Session) Stored() *Stored {
	st, _ := s.read()
	return st
}

// Account is who a sign-in is, as the console says.
type Account struct {
	Name string // display_name
	Role string // owner or member ("" when not said)
}

// String is "Dana Cole (owner)".
func (a Account) String() string {
	name := a.Name
	if name == "" {
		name = "your account"
	}
	if a.Role == "" {
		return name
	}
	return name + " (" + a.Role + ")"
}

// Me asks the console who is signed in (GET its userinfo endpoint, which is
// not metered) through hc, a client that carries the token (Wrap), and
// keeps the answer for the status lines.
func (s *Session) Me(ctx context.Context, hc *http.Client) (Account, error) {
	st, err := s.read()
	if err != nil {
		return Account{}, err
	}
	if st == nil {
		return Account{}, s.gone()
	}
	if st.MeURL == "" {
		return Account{}, errors.New("the console does not say who is signed in")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, st.MeURL, nil)
	if err != nil {
		return Account{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return Account{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		if line := resp.Header.Get(lineHeader); line != "" {
			return Account{}, errors.New(line)
		}
		return Account{}, fmt.Errorf("the console did not say who is signed in (HTTP %d)", resp.StatusCode)
	}
	a := readAccount(b)
	if err := s.enter(ctx); err == nil {
		if unlock, err := s.lock(ctx); err == nil {
			if cur, _ := s.read(); cur != nil && (cur.Name != a.Name || cur.Role != a.Role) {
				cur.Name, cur.Role = a.Name, a.Role
				s.write(cur)
			}
			unlock()
		}
		s.leave()
	}
	return a, nil
}

// readAccount reads GET /v1/me: {"account": {"display_name": "...",
// "plan": {"role": "owner"}}}, or the same fields at the top.
func readAccount(b []byte) Account {
	type acct struct {
		DisplayName string `json:"display_name"`
		Name        string `json:"name"`
		Email       string `json:"email"`
		Plan        struct {
			Role string `json:"role"`
		} `json:"plan"`
		Role string `json:"role"`
	}
	var j struct {
		acct
		Account *acct `json:"account"`
	}
	json.Unmarshal(b, &j)
	a := j.acct
	if j.Account != nil {
		a = *j.Account
	}
	out := Account{Name: a.DisplayName, Role: a.Plan.Role}
	if out.Name == "" {
		out.Name = a.Name
	}
	if out.Name == "" {
		out.Name = a.Email
	}
	if out.Role == "" {
		out.Role = a.Role
	}
	out.Name = strings.TrimSpace(out.Name)
	out.Role = strings.ToLower(strings.TrimSpace(out.Role))
	return out
}

// Save keeps a new sign-in as the server's, in place of any it had.
func Save(server string, st *Stored) (*Session, error) {
	s := For(server)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.enter(ctx); err != nil {
		return nil, err
	}
	defer s.leave()
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	old, _ := s.read()
	if err := s.write(st); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.had, s.ended, s.refused = true, nil, false
	s.mu.Unlock()
	if old != nil && old.Refresh != "" && old.Refresh != st.Refresh {
		go func() { // the sign-in this one replaces ends at the console too
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			revoke(ctx, old)
		}()
	}
	return s, nil
}

// Keep saves a sign-in held in memory (Hold) as the server's.
func (s *Session) Keep(server string) (*Session, error) {
	if s.path != "" {
		return s, nil
	}
	st, _ := s.read()
	if st == nil {
		return nil, s.gone()
	}
	return Save(server, st)
}

// Status is a server's sign-in in a few words for the lists that show the
// servers ("" when it has none): "Signed in as Dana Cole (owner) ·
// sign-in ends 18 Feb 2027".
func Status(server string) string {
	st, err := readFile(Path(server))
	if err != nil || st == nil {
		return ""
	}
	return st.Status()
}

// Status is the sign-in in a few words.
func (st *Stored) Status() string {
	line := "Signed in"
	if st.Name != "" {
		line += " as " + Account{Name: st.Name, Role: st.Role}.String()
	}
	if end := st.Ends(); !end.IsZero() {
		line += " · sign-in ends " + end.Local().Format("2 Jan 2006")
	}
	if st.Disabled {
		line += " · the account is disabled on the console"
	}
	return line
}
