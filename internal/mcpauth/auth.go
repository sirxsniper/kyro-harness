// Package mcpauth signs Kyro in to MCP servers that ask for it, as the MCP
// authorization specification says (OAuth 2.1, Streamable HTTP servers
// only): Begin finds the sign-in server and starts a sign-in in the user's
// browser, and a Transport puts the token on the requests to the server and
// renews it. A token goes to the server it was made for and nowhere else.
package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Server is an MCP server at an address, as its settings have it now, every
// ${NAME} filled in.
type Server struct {
	Name     string // its sign-in is kept under this
	URL      string // the only address the sign-in counts for
	ClientID string // Kyro's id at the sign-in server, for one that does not give ids out
	Headers  map[string]string
}

// Transport adds a server's token to the requests to it. Without a sign-in
// it only watches for the server asking for one.
type Transport struct {
	server Server
	url    *url.URL
	base   http.RoundTripper

	renewing sync.Mutex // one renewal at a time

	mu    sync.Mutex
	read  bool // rec was looked up
	rec   *record
	state State
}

// State is how the last request to a server went.
type State struct {
	Denied bool  // it answered 401
	Offers bool  // its answer said where to sign in
	Ended  bool  // there was a sign-in and it does not count any more
	Renew  error // the sign-in could not be renewed for now
}

// NewTransport makes the transport for a server's requests.
func NewTransport(s Server) *Transport {
	u, err := url.Parse(s.URL)
	if err != nil {
		u = &url.URL{}
	}
	return &Transport{server: s, url: u, base: http.DefaultTransport}
}

// State says how the last request went.
func (t *Transport) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// SignedIn reports whether the requests carry a sign-in.
func (t *Transport) SignedIn() bool { return t.kept(false).usable() }

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// A redirect may lead elsewhere, and a key from the settings is used as
	// it is.
	if !sameOrigin(req.URL, t.url) || req.Header.Get("Authorization") != "" {
		return t.base.RoundTrip(req)
	}
	rec := t.kept(false)
	if rec != nil && rec.expired() {
		var err error
		if rec, err = t.renewed(req.Context(), rec); err != nil {
			if req.Body != nil {
				req.Body.Close()
			}
			return nil, err
		}
	}
	resp, err := t.base.RoundTrip(withToken(req, rec))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && (req.Body == nil || req.GetBody != nil) {
		if again := t.other(req.Context(), rec); again != nil {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			next := withToken(req, again)
			if req.GetBody != nil {
				if next.Body, err = req.GetBody(); err != nil {
					return nil, err
				}
			}
			if resp, err = t.base.RoundTrip(next); err != nil {
				return nil, err
			}
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.Denied, t.state.Offers = resp.StatusCode == http.StatusUnauthorized, challenged(resp.Header).metadata != ""
	if !t.state.Denied {
		t.state.Ended, t.state.Renew = false, nil
	} else if rec != nil && t.state.Renew == nil {
		t.state.Ended = true
	}
	return resp, nil
}

// withToken is req with the token of rec; req itself is not changed.
func withToken(req *http.Request, rec *record) *http.Request {
	if rec == nil {
		return req
	}
	next := req.Clone(req.Context())
	next.Header.Set("Authorization", "Bearer "+rec.access)
	return next
}

// kept is the sign-in to use, looked up once, or afresh.
func (t *Transport) kept(afresh bool) *record {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.read || afresh {
		t.rec, t.read = load(t.server), true
	}
	return t.rec
}

// other is another token to try when the server refused the one of rec: one
// from a sign-in made meanwhile, or a renewed one. nil = there is none.
func (t *Transport) other(ctx context.Context, rec *record) *record {
	if rec == nil {
		rec = t.kept(true)
		if rec == nil || !rec.expired() {
			return rec
		}
	}
	next, err := t.renewed(ctx, rec)
	if err != nil || next == nil || next.access == rec.access {
		return nil
	}
	return next
}

const renewTimeout = 45 * time.Second // the wait for another Kyro included

// renewed is a sign-in newer than stale. It is nil when the sign-in has
// ended, and an error when it could not be renewed for now. The work goes on
// when the caller gives up: what it gets has to be kept, as the token it
// used counts once.
func (t *Transport) renewed(ctx context.Context, stale *record) (*record, error) {
	type result struct {
		rec *record
		err error
	}
	done := make(chan result, 1)
	go func() {
		t.renewing.Lock()
		defer t.renewing.Unlock()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renewTimeout)
		defer cancel()
		rec, err := t.renew(ctx, stale)
		if err != nil {
			err = fmt.Errorf("your sign-in could not be renewed: %w", err)
		}
		t.mu.Lock()
		t.state.Renew = err
		t.state.Ended = err == nil && rec == nil
		if err == nil {
			t.rec, t.read = rec, true
		}
		t.mu.Unlock()
		done <- result{rec, err}
	}()
	select {
	case r := <-done:
		return r.rec, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (t *Transport) renew(ctx context.Context, stale *record) (*record, error) {
	fresh := func(r *record) bool { return r != nil && r.access != stale.access && !r.expired() }
	if r := t.kept(false); fresh(r) {
		return r, nil
	}
	unlock := lock(ctx, t.server.Name)
	defer unlock()
	rec := load(t.server) // another Kyro may have renewed or removed it
	if rec == nil || fresh(rec) {
		return rec, nil
	}
	if rec.refresh == "" {
		return nil, nil
	}
	next, err := ask(ctx, newWeb(rec.near), rec, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rec.refresh}})
	var no *refusal
	if errors.As(err, &no) && (no.code == "invalid_grant" || no.code == "invalid_client" || no.code == "unauthorized_client") {
		_, err := drop(t.server.Name)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	// One that cannot be kept still serves until Kyro ends.
	save(t.server, next)
	return next, nil
}
