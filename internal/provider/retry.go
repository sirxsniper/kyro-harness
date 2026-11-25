package provider

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ConnError is a request that never reached the model server.
type ConnError struct {
	URL string
	Err error
}

func (e *ConnError) Error() string {
	return "cannot reach the model server at " + e.URL + ": " + e.Err.Error()
}
func (e *ConnError) Unwrap() error { return e.Err }

// BrokenError is a stream that broke off before its end.
type BrokenError struct{ Err error }

func (e *BrokenError) Error() string { return "stream broke: " + e.Err.Error() }
func (e *BrokenError) Unwrap() error { return e.Err }

// Transient reports an error worth sending the same request again for, once
// nothing of the reply has come back: the server could not be reached, the
// stream broke off, or the server said it is briefly unable (408, 502, 503,
// 504, 529, or any answer marked x-should-retry: true). A server that says
// not to retry (x-should-retry: false, as a stopped Kyro console does), a
// used-up allowance and the user's own stop are never retried.
func Transient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ce *ConnError
	var be *BrokenError
	if errors.As(err, &ce) || errors.As(err, &be) {
		return true
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Quota() {
		return false
	}
	switch strings.ToLower(ae.Header.Get("x-should-retry")) {
	case "false":
		return false
	case "true":
		return true
	}
	switch ae.Status {
	case 408, 502, 503, 504, 529:
		return true
	}
	return false
}

// RetryWaits are the pauses before each new try: about two minutes in all,
// enough for a server that restarts or a network that drops for a moment.
var RetryWaits = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 60 * time.Second}

// RetryWait is the pause before try n (1-based): the server's own
// Retry-After when it asks for a longer one, up to two minutes.
func RetryWait(err error, n int) time.Duration {
	w := RetryWaits[min(n, len(RetryWaits))-1]
	var ae *APIError
	if errors.As(err, &ae) {
		if at := ae.RetryAfter(time.Now()); !at.IsZero() {
			if d := time.Until(at); d > w && d <= 2*time.Minute {
				w = d.Round(time.Second)
			}
		}
	}
	return w
}

// Reason is a short, plain reason for a transient error, for a notice.
func Reason(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		switch ae.Status {
		case 502, 504:
			return "the gateway in front of it did not get an answer"
		case 503, 529:
			return "it is busy or restarting"
		case 408:
			return "the request timed out"
		}
		return "it answered " + strconv.Itoa(ae.Status)
	}
	var be *BrokenError
	if errors.As(err, &be) {
		return "the connection dropped before the reply began"
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return "the connection was refused"
	case strings.Contains(s, "no such host"):
		return "its address did not resolve"
	case strings.Contains(s, "timeout") || strings.Contains(s, "deadline"):
		return "the connection timed out"
	case strings.Contains(s, "EOF") || strings.Contains(s, "reset by peer"):
		return "the connection dropped"
	}
	return "the connection failed"
}
