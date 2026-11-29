package provider

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

// ConnError is a request that never reached the model server, or whose
// connection failed before the answer began.
type ConnError struct {
	URL string
	Err error
}

func (e *ConnError) Error() string {
	host := e.URL
	if u, err := url.Parse(e.URL); err == nil && u.Host != "" {
		host = u.Host
	}
	return "cannot reach " + host + ": " + connReason(e.Err)
}
func (e *ConnError) Unwrap() error { return e.Err }

// BrokenError is a stream that broke off before its end.
type BrokenError struct{ Err error }

func (e *BrokenError) Error() string { return "stream broke: " + e.Err.Error() }
func (e *BrokenError) Unwrap() error { return e.Err }

// Resting reports a Kyro console whose owner has stopped the model: a 503
// whose error code or type starts with "resting". Asking again is pointless
// until they start it.
func (e *APIError) Resting() bool {
	if e == nil || e.Status != 503 {
		return false
	}
	code, typ, _ := e.parts()
	return strings.HasPrefix(code, "resting") || strings.HasPrefix(typ, "resting") ||
		strings.EqualFold(e.Header.Get("x-kyro-state"), "resting")
}

// Transient reports an error worth trying again: the server could not be
// reached or the connection failed, the stream broke, was cut before its
// end or went silent past the idle time, or the server said it is briefly
// unable (408, 502, 503, 504, 520 to 524, 529; a 429 that says when to try
// again; any answer marked x-should-retry: true). Never: the user's stop, a
// used-up allowance, a stopped model ("resting"), a request the server
// refuses as it is (400, 401, 403, 404, 413, a prompt too long) or an
// answer marked x-should-retry: false.
func Transient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ce *ConnError
	var be *BrokenError
	var ie *IdleError
	if errors.As(err, &ce) || errors.As(err, &be) || errors.As(err, &ie) || errors.Is(err, ErrStreamCut) {
		return true
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Quota() || ae.Resting() {
		return false
	}
	switch ae.Status {
	case 400, 401, 403, 404, 413:
		return false
	}
	switch strings.ToLower(ae.Header.Get("x-should-retry")) {
	case "false":
		return false
	case "true":
		return true
	}
	switch ae.Status {
	case 408, 502, 503, 504, 520, 521, 522, 523, 524, 529:
		return true
	case 429:
		return ae.Header.Get("retry-after") != ""
	}
	return false
}

// StreamRetryWaits are the pauses before each new try after a drop.
var StreamRetryWaits = []time.Duration{1 * time.Second, 3 * time.Second, 8 * time.Second, 15 * time.Second}

// RetryWait is the pause before try n (1-based): the server's own
// Retry-After when it asks for one, up to a minute.
func RetryWait(err error, n int) time.Duration {
	w := StreamRetryWaits[min(n, len(StreamRetryWaits))-1]
	var ae *APIError
	if errors.As(err, &ae) {
		if at := ae.RetryAfter(time.Now()); !at.IsZero() {
			w = min(time.Until(at).Round(time.Second), time.Minute)
		}
	}
	return w
}

// Cause is a transient error in a few words, for the notice that a new try
// is coming: "stream cut before the end", "no data for 3 min", "HTTP 503:
// Kyro's console is restarting - try again in a few seconds.".
func Cause(err error) string {
	var ae *APIError
	var ce *ConnError
	var be *BrokenError
	var ie *IdleError
	switch {
	case errors.As(err, &ae):
		if line := ae.gatewayLine(false); line != "" { // the notice names the host
			return line
		}
		msg := ae.Message()
		if len(msg) > 120 {
			msg = msg[:120] + "…"
		}
		if msg == "" {
			return "HTTP " + itoa(ae.Status)
		}
		return "HTTP " + itoa(ae.Status) + ": " + msg
	case errors.As(err, &ie):
		return "no data for " + durationWords(ie.After)
	case errors.Is(err, ErrStreamCut):
		return "stream cut before the end"
	case errors.As(err, &be):
		return "stream broke: " + connReason(be.Err)
	case errors.As(err, &ce):
		return connReason(ce.Err)
	}
	return err.Error()
}

// connReason is a connection failure in plain words.
func connReason(err error) string {
	if err == nil {
		return "the connection failed"
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return "connection refused"
	case strings.Contains(s, "no such host"):
		return "the address did not resolve"
	case strings.Contains(s, "reset by peer"):
		return "connection reset"
	case strings.Contains(s, "INTERNAL_ERROR") || strings.Contains(s, "stream error"):
		return "the server reset the stream"
	case strings.Contains(s, "timeout") || strings.Contains(s, "deadline"):
		return "the connection timed out"
	case strings.Contains(s, "EOF"):
		return "the connection closed"
	case strings.Contains(s, "certificate") || strings.Contains(s, "tls"):
		return "TLS: " + s
	}
	return s
}
