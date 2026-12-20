// Package signin signs Kyro in to a Kyro console with the user's own
// account, as an alternative to an API key: the OAuth 2.0 device grant
// (RFC 8628) at the endpoints the console names in its discovery document
// (RFC 8414). Each server's tokens are kept in a file of their own in
// Kyro's folder, refreshed as the console's rules ask, and carried on every
// request to the server by one transport (Session.Wrap).
package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// ClientID names the program to the console; Scope is what it asks for.
const (
	ClientID = "kyro-harness"
	Scope    = "inference"
)

const (
	grantDevice  = "urn:ietf:params:oauth:grant-type:device_code"
	grantRefresh = "refresh_token"
	wellKnown    = "/.well-known/oauth-authorization-server"
)

// The console's rules for its tokens.
const (
	// RefreshBefore: an access token with less than this left is
	// refreshed before it is sent.
	RefreshBefore = 300 * time.Second
	// LostWindow: a refresh whose answer was lost on the way is sent again,
	// with the same refresh token, only this long after it first went out.
	LostWindow = 45 * time.Second
	// accessLife and refreshLife are the tokens' lives when the console's
	// answer does not say; signInLife is the longest a device stays signed
	// in, however often it refreshes.
	accessLife  = time.Hour
	refreshLife = 60 * 24 * time.Hour
	signInLife  = 180 * 24 * time.Hour
	// slowDown is what the console's slow_down adds to the polling interval,
	// up to maxInterval, where the console stops adding.
	slowDown    = 5 * time.Second
	maxInterval = 60 * time.Second
)

// disabledWords is the console's description of a refresh refused because
// the account is disabled: the tokens are kept, and refreshing works again
// once the owner enables the account.
const disabledWords = "the account is disabled"

// lostWaits are the pauses before a lost refresh is sent again, as long as
// LostWindow allows.
var lostWaits = []time.Duration{1 * time.Second, 3 * time.Second, 8 * time.Second, 15 * time.Second}

// now and sleep are the clock this package reads and waits by.
var (
	now   = time.Now
	sleep = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
)

// userAgent is Kyro's own, as on every model request.
var userAgent = provider.UserAgent(version.Version, runtime.GOOS)

// client sends the sign-in's own requests: no cookies, and no redirect is
// followed, so a code or a refresh token never goes anywhere but where the
// console's document said.
var client = &http.Client{
	Transport:     provider.Transport(),
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Errors a sign-in ends with, each a plain line for the user.
var (
	// ErrNotSignedIn: the server has no sign-in on this computer.
	ErrNotSignedIn = errors.New("Not signed in to this Kyro console: sign in with /connect.")
	// ErrDisabled: the console refused a refresh because the account is
	// disabled. The tokens are kept.
	ErrDisabled = errors.New("Your Kyro account is disabled on the console. Kyro works again once the owner enables it.")
	// ErrExpired: the code was not confirmed in time.
	ErrExpired = errors.New("The sign-in code expired before it was confirmed. Sign in again for a new code.")
	// ErrDenied: the sign-in was not approved on the console.
	ErrDenied = errors.New("The sign-in was not approved on the console. Sign in again for a new code, or use an API key.")
)

// deniedWords is the console's description of a sign-in the user denied,
// which ErrDenied says; any other (the account is disabled, the device was
// signed out on the console) is said with it.
const deniedWords = "the sign-in was denied"

// denied is ErrDenied with the console's description, when it says more
// than that the sign-in was denied.
func denied(why string) error {
	why = strings.TrimRight(strings.TrimSpace(why), ".")
	if why == "" || strings.EqualFold(why, deniedWords) {
		return ErrDenied
	}
	return &deniedError{why}
}

type deniedError struct{ why string }

func (e *deniedError) Error() string {
	return "The sign-in was not approved on the console (" + e.why + "). Sign in again for a new code, or use an API key."
}

func (e *deniedError) Is(target error) bool { return target == ErrDenied }

// EndedError is a sign-in that no longer works; Why is the console's
// reason, when it gave one.
type EndedError struct{ Why string }

func (e *EndedError) Error() string {
	if e.Why == "" {
		return "Your Kyro sign-in has ended: sign in again with /connect."
	}
	// The console's reason may say to sign in again itself ("the sign-in is
	// too old; sign in again"): the line says it once.
	why := strings.TrimSuffix(strings.TrimRight(e.Why, ". "), "; sign in again")
	return "Your Kyro sign-in has ended (" + why + "): sign in again with /connect."
}

// OAuthError is an error answer of the console's sign-in endpoints.
type OAuthError struct {
	Status      int
	Code        string // "invalid_grant", "slow_down"…
	Description string
	// Start: the answer is to starting a sign-in (the code, the wait for
	// it), not to a refresh.
	Start bool
}

func (e *OAuthError) Error() string {
	what := e.Code
	if what == "" {
		what = fmt.Sprintf("HTTP %d", e.Status)
	}
	if e.Description != "" {
		what += ": " + e.Description
	}
	switch {
	case e.Start && e.briefly():
		return "The Kyro console could not start a sign-in just now (" + what + "). Try again in a few minutes, or use an API key."
	case e.Start:
		return "The Kyro console refused the sign-in (" + what + "). Sign in again, or use an API key."
	case e.briefly():
		return "The Kyro console could not refresh the sign-in just now (" + what + "). Try again in a minute."
	}
	return "The Kyro console refused the sign-in (" + what + "): sign in again with /connect."
}

// briefly reports an answer that says the console is briefly unable.
func (e *OAuthError) briefly() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// oauthError reads an error answer: {"error": "...", "error_description":
// "..."}, or another shape's message.
func oauthError(status int, body []byte) *OAuthError {
	e := &OAuthError{Status: status}
	var j struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
		Message     string          `json:"message"`
	}
	if json.Unmarshal(body, &j) == nil {
		var code string
		var nested struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		switch {
		case json.Unmarshal(j.Error, &code) == nil:
			e.Code = code
		case json.Unmarshal(j.Error, &nested) == nil:
			e.Code, e.Description = nested.Code, nested.Message
		}
		if j.Description != "" {
			e.Description = j.Description
		}
		if e.Description == "" {
			e.Description = j.Message
		}
	}
	e.Code, e.Description = strings.TrimSpace(e.Code), strings.TrimSpace(e.Description)
	if e.Code == "" && e.Description == "" {
		e.Description = cut(strings.TrimSpace(string(body)), 200)
	}
	return e
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Metadata is what a console's discovery document names.
type Metadata struct {
	Issuer     string   `json:"issuer"`
	DeviceURL  string   `json:"device_authorization_endpoint"`
	TokenURL   string   `json:"token_endpoint"`
	RevokeURL  string   `json:"revocation_endpoint"`
	MeURL      string   `json:"userinfo_endpoint"`
	Grants     []string `json:"grant_types_supported"`
	Scopes     []string `json:"scopes_supported"`
	AuthMethod []string `json:"token_endpoint_auth_methods_supported"`
}

// Console is the console's own address for a server's address: the
// address without its /v1.
func Console(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	return strings.TrimRight(strings.TrimSuffix(b, "/v1"), "/")
}

// SameConsole reports whether two server addresses are the same console:
// the same scheme, host and port, which is where its tokens are sent.
func SameConsole(a, b string) bool {
	at := origin(Console(a))
	return at != "" && at == origin(Console(b))
}

// origin is an address's scheme and host, in lower case ("" when it has
// none).
func origin(addr string) string {
	u, err := url.Parse(strings.TrimSpace(addr))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// Discover reads a console's discovery document. Its endpoints are where
// the sign-in goes; every one must be at the console's own address. One the
// document gives at its issuer's address, where that is not the address
// the console was reached at (a console on the local network that names
// itself by its public address), is reached at the console's address.
func Discover(ctx context.Context, console string) (*Metadata, error) {
	console = strings.TrimRight(strings.TrimSpace(console), "/")
	home := origin(console)
	if home == "" {
		return nil, fmt.Errorf("%s is not an address Kyro can sign in at.", console)
	}
	if !provider.EnvKeyAllowed(console) {
		return nil, errors.New("Kyro signs in only over https, or over http to a machine on your local network.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, console+wellKnown, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cannot reach %s to sign in: %v", console, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s does not offer a Kyro sign-in (HTTP %d for its sign-in details). Check the address, or use an API key.", console, resp.StatusCode)
	}
	var m Metadata
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s does not offer a Kyro sign-in (its sign-in details cannot be read). Check the address, or use an API key.", console)
	}
	if m.DeviceURL == "" || m.TokenURL == "" {
		return nil, fmt.Errorf("%s does not offer a sign-in from a terminal. Use an API key.", console)
	}
	if len(m.Grants) > 0 && !has(m.Grants, grantDevice) {
		return nil, fmt.Errorf("%s does not offer a sign-in from a terminal. Use an API key.", console)
	}
	issuer := origin(m.Issuer)
	for _, e := range []*string{&m.DeviceURL, &m.TokenURL, &m.RevokeURL, &m.MeURL} {
		if *e == "" {
			continue
		}
		u, err := url.Parse(*e)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("%s names a sign-in address Kyro cannot read (%s).", console, *e)
		}
		switch at := origin(*e); {
		case at == home:
		case at == issuer:
			c, _ := url.Parse(console)
			u.Scheme, u.Host = c.Scheme, c.Host
			*e = u.String()
		default:
			return nil, fmt.Errorf("%s sends its sign-in to another address (%s); Kyro signs in only at the console's own address.", console, u.Host)
		}
	}
	return &m, nil
}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// post sends a form to one of the console's sign-in endpoints. retry is
// the answer's Retry-After, how long the console asks to be left alone
// (0 when it does not say). sent says whether the request went out whole:
// an error after it did means its answer was lost on the way.
func post(ctx context.Context, endpoint string, form url.Values) (status int, body []byte, retry time.Duration, sent bool, err error) {
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			wrote.Store(true)
		}
	}}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, 0, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, 0, wrote.Load(), err
	}
	defer resp.Body.Close()
	if n, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && n > 0 {
		retry = time.Duration(n) * time.Second
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, retry, true, err
	}
	return resp.StatusCode, b, retry, true, nil
}

// tokenAnswer is the token endpoint's answer.
type tokenAnswer struct {
	Access           string `json:"access_token"`
	Type             string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	Refresh          string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
}

// life is a token's life as the console gave it in seconds, else def.
func life(seconds int64, def time.Duration) time.Duration {
	if seconds <= 0 {
		return def
	}
	return time.Duration(seconds) * time.Second
}
