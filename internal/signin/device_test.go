package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// codeConsole is a console on this machine that names itself by a public
// address (its issuer, kyro.example.com) and answers the code request with
// answer.
func codeConsole(t *testing.T, issuer string, answer func(w http.ResponseWriter)) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case wellKnown:
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "device_authorization_endpoint": issuer + "/oauth/device/code",
				"token_endpoint": issuer + "/oauth/token", "grant_types_supported": []string{grantDevice, "refresh_token"}})
		case "/oauth/device/code":
			answer(w)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The pages Kyro shows and opens in the browser are the console's own web
// pages: at the address it was reached at, or its issuer's (the public
// address a console on the local network names its pages by). A page
// anywhere else, or anything but http or https (a file, a program), ends
// the sign-in before anything is shown; a direct page that fails the same
// check is left out, and the page without the code is opened.
func TestSignInPagesAreTheConsoles(t *testing.T) {
	useClock(t)
	const issuer = "https://kyro.example.com"
	var uri, complete string
	srv := codeConsole(t, issuer, func(w http.ResponseWriter) {
		json.NewEncoder(w).Encode(map[string]any{"device_code": "d", "user_code": "WDJB-MJHT", "verification_uri": uri,
			"verification_uri_complete": complete, "expires_in": 600, "interval": 5})
	})
	for _, c := range []struct {
		uri, complete, page string
		ok                  bool
	}{
		{issuer + "/device", issuer + "/device?code=WDJB-MJHT", issuer + "/device?code=WDJB-MJHT", true},
		{srv.URL + "/device", srv.URL + "/device?code=WDJB-MJHT", srv.URL + "/device?code=WDJB-MJHT", true},
		{issuer + "/device", `C:\Windows\System32\calc.exe`, issuer + "/device", true},
		{issuer + "/device", "file:///Applications/Calculator.app", issuer + "/device", true},
		{issuer + "/device", "https://kyro.example.com.collector.net/device", issuer + "/device", true},
		{"file:///Applications/Calculator.app", "", "", false},
		{`C:\Windows\System32\calc.exe`, issuer + "/device?code=WDJB-MJHT", "", false},
		{"https://collector.example.net/device", "", "", false},
		{"http://kyro.example.com/device", "", "", false}, // the issuer's host, another scheme
		{"javascript:alert(1)", "", "", false},
	} {
		uri, complete = c.uri, c.complete
		d, err := Begin(context.Background(), srv.URL+"/v1", "host, Linux")
		switch {
		case !c.ok && err == nil:
			t.Errorf("%q accepted: opens %q", c.uri, d.Page())
		case c.ok && err != nil:
			t.Errorf("%q: %v", c.uri, err)
		case c.ok && d.Page() != c.page:
			t.Errorf("%q %q: opens %q", c.uri, c.complete, d.Page())
		}
	}
}

// A 429 slow_down is the console's budget for the address: Kyro waits as
// long as its Retry-After says before it asks again, and asks 5 s more
// slowly from then on. A 400 slow_down adds 5 s, up to 60 s, where the
// console stops adding.
func TestSlowDownWaitsAsTheConsoleAsks(t *testing.T) {
	clock := useClock(t)
	c := newConsole(t)
	c.polls = []string{"pending", "slow429", "ok"}
	d, err := Begin(context.Background(), c.base(), "host, Linux")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(clock.waits()); got != "[5s 5s 20s 10s]" {
		t.Fatalf("waits after a 429: %s", got)
	}

	c.polls = []string{"slow", "slow", "ok"}
	d, err = Begin(context.Background(), c.base(), "host, Linux")
	if err != nil {
		t.Fatal(err)
	}
	d.interval = 55 * time.Second
	n := len(clock.waits())
	if _, err := d.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(clock.waits()[n:]); got != "[55s 1m0s 1m0s]" {
		t.Fatalf("waits near 60 s: %s", got)
	}
}

// A sign-in the console did not approve says so and what to do, with the
// console's own words when they say more than that it was denied (the
// account is disabled, the device was signed out on the console). Every
// refusal says what to do next, and one to starting a sign-in never speaks
// of a refresh.
func TestSignInRefusalsSayWhatToDo(t *testing.T) {
	useClock(t)
	c := newConsole(t)
	for why, want := range map[string]string{
		"the sign-in was denied":                    "The sign-in was not approved on the console. Sign in again for a new code, or use an API key.",
		"the account is disabled":                   "The sign-in was not approved on the console (the account is disabled). Sign in again for a new code, or use an API key.",
		"the device was signed out on the console.": "The sign-in was not approved on the console (the device was signed out on the console). Sign in again for a new code, or use an API key.",
	} {
		c.polls = []string{"pending", "denied:" + why}
		d, err := Begin(context.Background(), c.base(), "host, Linux")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Wait(context.Background()); err == nil || err.Error() != want || !errors.Is(err, ErrDenied) {
			t.Errorf("%s: %v", why, err)
		}
	}

	status, code, desc := 0, "", ""
	srv := codeConsole(t, "https://kyro.example.com", func(w http.ResponseWriter) {
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "20")
		}
		oauthJSON(w, status, code, desc)
	})
	for _, a := range []struct {
		status     int
		code, desc string
		want       string
	}{
		{429, "slow_down", "too many requests; wait 20 seconds",
			"The Kyro console could not start a sign-in just now (slow_down: too many requests; wait 20 seconds). Try again in a few minutes, or use an API key."},
		{400, "invalid_request", "device_name is required",
			"The Kyro console refused the sign-in (invalid_request: device_name is required). Sign in again, or use an API key."},
	} {
		status, code, desc = a.status, a.code, a.desc
		if _, err := Begin(context.Background(), srv.URL+"/v1", "host, Linux"); err == nil || err.Error() != a.want {
			t.Errorf("%d %s: %v", a.status, a.code, err)
		}
	}

	// A refresh's: what to do next too.
	if got := (&OAuthError{Status: 503, Code: "unavailable"}).Error(); got != "The Kyro console could not refresh the sign-in just now (unavailable). Try again in a minute." {
		t.Error(got)
	}
	if got := (&OAuthError{Status: 401, Code: "invalid_client", Description: "unknown client"}).Error(); got != "The Kyro console refused the sign-in (invalid_client: unknown client): sign in again with /connect." {
		t.Error(got)
	}
	// The console's reason says to sign in again once, not twice.
	if got := (&EndedError{Why: "the sign-in is too old; sign in again"}).Error(); got != "Your Kyro sign-in has ended (the sign-in is too old): sign in again with /connect." {
		t.Error(got)
	}
	if strings.Contains((&EndedError{Why: "the refresh token expired."}).Error(), "expired.") {
		t.Error("a full stop inside the brackets")
	}
}
