package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Device is a sign-in under way (RFC 8628): the user confirms UserCode at
// URI on the console, in a browser, while Kyro waits for the tokens.
type Device struct {
	UserCode string
	URI      string // where the code is entered
	// URIComplete opens the page with the code filled in ("" when the
	// console gives none).
	URIComplete string
	Expires     time.Time // the code works until then

	console  string
	meta     *Metadata
	code     string
	interval time.Duration
}

// Begin starts signing in to the console at base (the server's address;
// the console is it without its /v1): it reads the console's discovery
// document and asks its device endpoint for a code. device names this
// computer to the console: "<host>, <system>".
func Begin(ctx context.Context, base, device string) (*Device, error) {
	console := Console(base)
	meta, err := Discover(ctx, console)
	if err != nil {
		return nil, err
	}
	form := url.Values{"client_id": {ClientID}, "scope": {Scope}, "device_name": {device}}
	status, body, _, _, err := post(ctx, meta.DeviceURL, form)
	if err != nil {
		return nil, fmt.Errorf("Cannot reach %s to sign in: %v", console, err)
	}
	if status != http.StatusOK {
		e := oauthError(status, body)
		e.Start = true
		return nil, e
	}
	var a struct {
		DeviceCode  string `json:"device_code"`
		UserCode    string `json:"user_code"`
		URI         string `json:"verification_uri"`
		URIComplete string `json:"verification_uri_complete"`
		ExpiresIn   int64  `json:"expires_in"`
		Interval    int64  `json:"interval"`
	}
	if err := json.Unmarshal(body, &a); err != nil || a.DeviceCode == "" || a.UserCode == "" || a.URI == "" {
		return nil, fmt.Errorf("%s gave no sign-in code Kyro can use.", console)
	}
	// The pages are shown and opened in the browser: only web pages at the
	// console's own address, or its issuer's (the public address a console
	// on the local network names its pages by), never a file or a program.
	a.URI, a.URIComplete = strings.TrimSpace(a.URI), strings.TrimSpace(a.URIComplete)
	if !consolePage(a.URI, console, meta.Issuer) {
		return nil, fmt.Errorf("%s names a sign-in page away from its own address, which Kyro does not open. Check the address, or use an API key.", console)
	}
	if !consolePage(a.URIComplete, console, meta.Issuer) {
		a.URIComplete = ""
	}
	d := &Device{
		UserCode: a.UserCode, URI: a.URI, URIComplete: a.URIComplete,
		Expires: now().Add(life(a.ExpiresIn, 10*time.Minute)),
		console: console, meta: meta, code: a.DeviceCode,
		interval: life(a.Interval, 5*time.Second),
	}
	return d, nil
}

// consolePage reports an address that is a web page (http or https) at the
// console's address or its issuer's.
func consolePage(addr, console, issuer string) bool {
	u, err := url.Parse(addr)
	if err != nil || !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	at := origin(addr)
	return at != "" && (at == origin(console) || at == origin(issuer))
}

// Page is the address to open in the browser: with the code filled in when
// the console offers one.
func (d *Device) Page() string {
	if d.URIComplete != "" {
		return d.URIComplete
	}
	return d.URI
}

// Wait asks the console for the tokens at the interval it gave until the
// user has confirmed the code: authorization_pending waits, slow_down
// waits 5 s longer from then on (up to 60 s), first waiting as long as the
// answer's Retry-After asks when it is a 429, and expired_token and
// access_denied end with ErrExpired and ErrDenied. Nothing is saved: the
// caller keeps the sign-in (Save, or Hold and Keep).
func (d *Device) Wait(ctx context.Context) (*Stored, error) {
	form := url.Values{"grant_type": {grantDevice}, "device_code": {d.code}, "client_id": {ClientID}}
	for {
		if err := sleep(ctx, d.interval); err != nil {
			return nil, err
		}
		if !now().Before(d.Expires) {
			return nil, ErrExpired
		}
		status, body, retry, _, err := post(ctx, d.meta.TokenURL, form)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue // the console is briefly away: asked again at the next turn
		}
		if status == http.StatusOK {
			return d.signedIn(body)
		}
		e := oauthError(status, body)
		switch e.Code {
		case "authorization_pending":
		case "slow_down":
			// A 429 is the console's budget for the address: it says how
			// long to leave it alone first.
			if status == http.StatusTooManyRequests && retry > 0 {
				if err := sleep(ctx, min(retry, maxInterval)); err != nil {
					return nil, err
				}
			}
			if d.interval < maxInterval {
				d.interval = min(d.interval+slowDown, maxInterval)
			}
		case "expired_token":
			return nil, ErrExpired
		case "access_denied":
			return nil, denied(e.Description)
		default:
			if e.briefly() {
				continue
			}
			e.Start = true
			return nil, e
		}
	}
}

// signedIn reads the tokens the console gave for the confirmed code.
func (d *Device) signedIn(body []byte) (*Stored, error) {
	var a tokenAnswer
	if err := json.Unmarshal(body, &a); err != nil || a.Access == "" || a.Refresh == "" {
		return nil, errors.New("The Kyro console's answer had no tokens Kyro can use.")
	}
	if a.Type != "" && !strings.EqualFold(a.Type, "bearer") {
		return nil, fmt.Errorf("The Kyro console gave a %s token, which Kyro cannot send.", a.Type)
	}
	t := now()
	return &Stored{
		Console: d.console, TokenURL: d.meta.TokenURL, RevokeURL: d.meta.RevokeURL, MeURL: d.meta.MeURL,
		Access: a.Access, AccessUntil: t.Add(life(a.ExpiresIn, accessLife)),
		Refresh: a.Refresh, RefreshUntil: t.Add(life(a.RefreshExpiresIn, refreshLife)),
		SignedIn: t,
	}, nil
}
