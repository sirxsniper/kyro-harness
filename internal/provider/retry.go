package provider

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"syscall"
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

// EngineDown reports Kyro's console saying its engine is down: a 503
// whose error code or type is engine_unavailable. It is tried again as
// any 503 is.
func (e *APIError) EngineDown() bool {
	if e == nil || e.Status != 503 {
		return false
	}
	code, typ, _ := e.parts()
	return code == "engine_unavailable" || typ == "engine_unavailable"
}

// ModelBusy reports Kyro's engine busy with the pictures of other requests:
// a 409 whose error type or code is model_busy. It is tried again after a
// few seconds (BusyWait), as a brief failure is.
func (e *APIError) ModelBusy() bool {
	if e == nil || e.Status != http.StatusConflict {
		return false
	}
	code, typ, _ := e.parts()
	return code == "model_busy" || typ == "model_busy"
}

// Transient reports an error worth trying again: the server could not be
// reached or the connection failed, the stream broke, was cut before its
// end or went silent past the idle time, or the server said it is briefly
// unable (408, 502, 503, 504, 520 to 524, 529; a 429 that says when to try
// again; a 409 model_busy; any answer marked x-should-retry: true, or whose
// error type says it is brief, see APIError.Retryable). Never: the user's stop, a
// used-up allowance, a stopped model ("resting"), a request the server
// refuses as it is (400, 401, 403, 404, 413, a prompt too long), an answer
// marked x-should-retry: false, or one whose error code says waiting cannot
// help (APIError.Final).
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
	if !errors.As(err, &ae) || ae.Final || ae.Quota() || ae.Resting() && !ae.ShouldRetry() {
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
	if ae.Retryable || ae.ModelBusy() {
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

// ShouldRetry reports an answer marked x-should-retry: true.
func (e *APIError) ShouldRetry() bool {
	return e != nil && strings.EqualFold(strings.TrimSpace(e.Header.Get("x-should-retry")), "true")
}

// ServerAsks reports a 503 or 529 by which a server says it is briefly
// unable and asks to be tried again: it carries retry-after, or
// x-should-retry: true (a model switching, a shared pool full for ten
// minutes, a console restarting). An OpenAI-format server is tried again
// after such an answer at most BusyTries times, each after at least what it
// asked and Kyro's own pause (busyWait), one try after another, never
// several at once. An answer marked x-should-retry: false is never one: it
// is not tried again at all.
func ServerAsks(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 503 && ae.Status != 529 {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(ae.Header.Get("x-should-retry")), "false") {
		return false
	}
	return ae.ShouldRetry() || strings.TrimSpace(ae.Header.Get("retry-after")) != ""
}

// BusyTries is how many new tries a call makes after a server asked to
// wait (ServerAsks).
const BusyTries = 5

// BusyBase and BusyMax are Kyro's own pauses before those tries: BusyBase,
// doubling each time, at most BusyMax.
var (
	BusyBase = 5 * time.Second
	BusyMax  = time.Minute
)

// BusyWaitMax is the longest a server may ask a call to wait: a server that
// asks for more ends the call with its answer, which says when to try
// again, and is never asked sooner than that.
var BusyWaitMax = 10 * time.Minute

// busyWait is the pause before new try n (1-based) after a server asked to
// wait: Kyro's own pause, or what the server asked when that is longer.
func busyWait(err error, n int) time.Duration {
	w := BusyBase
	for i := 1; i < n && w < BusyMax; i++ {
		w *= 2
	}
	return max(min(w, BusyMax), ServerWait(err))
}

// StreamRetryWaits are the pauses before each new try after a drop.
var StreamRetryWaits = []time.Duration{1 * time.Second, 3 * time.Second, 8 * time.Second, 15 * time.Second}

// MaxCallWait is the longest pause a call makes before a new try. An
// OpenAI-compatible server that asks for a longer wait (retry-after) is asked
// again after MaxCallWait. Anthropic is not asked sooner than it said, as a
// try before its time fails there as well: the call ends with the error,
// whose line says when to try again (see WaitsTooLong). Either way a goal
// waits at least as long as the server asked (ServerWait).
const MaxCallWait = time.Minute

// RetryWait is the pause before try n (1-based): the server's own
// retry-after in full when it asks for one, else Kyro's own (StreamRetryWaits,
// at least BusyWait for a busy engine). A call waits MaxCallWait at most
// (callWait); a wait beyond it ends an Anthropic call (see WaitsTooLong).
func RetryWait(err error, n int) time.Duration {
	if w := ServerWait(err); w > 0 {
		return w
	}
	w := StreamRetryWaits[min(n, len(StreamRetryWaits))-1]
	var ae *APIError
	if errors.As(err, &ae) && ae.ModelBusy() {
		w = max(w, BusyWait)
	}
	return w
}

// BusyWait is the least pause before a new try after the engine said it is
// busy (APIError.ModelBusy): a few seconds, for the pictures ahead to be
// read.
var BusyWait = 3 * time.Second

// ServerWait is how long the server said to wait before a new try, from its
// retry-after (0 when it said nothing).
func ServerWait(err error) time.Duration {
	var ae *APIError
	if errors.As(err, &ae) {
		if at := ae.RetryAfter(time.Now()); !at.IsZero() {
			return max(time.Until(at).Round(time.Second), time.Second)
		}
	}
	return 0
}

// WaitsTooLong reports a server that asked for a longer wait than a call
// makes. Anthropic is sent no new try before that time.
func WaitsTooLong(err error) bool { return ServerWait(err) > MaxCallWait }

// callWait is the pause an OpenAI-compatible call makes before try n: the
// server's wait or Kyro's own (RetryWait), up to MaxCallWait.
func callWait(err error, n int) time.Duration { return min(RetryWait(err, n), MaxCallWait) }

// Cause is a transient error in a few words on one line, for the notice
// that a new try is coming and the reason a goal pauses: "stream cut before
// the end", "no data for 3 min", "HTTP 503: Kyro's console is restarting -
// try again in a few seconds.". An error Kyro has put in one plain line
// (Anthropic's) is said with that line; a web page the server answered
// with is never shown, only what its status means.
func Cause(err error) string {
	var ae *APIError
	var ce *ConnError
	var be *BrokenError
	var ie *IdleError
	switch {
	case errors.As(err, &ae):
		if line := ae.signInLine(); line != "" {
			return line
		}
		if ae.EngineDown() {
			return "the Kyro engine is down"
		}
		if ae.Line != "" && !ae.Quota() {
			return strings.Join(strings.Fields(ae.Line), " ")
		}
		if line := ae.gatewayLine(false); line != "" { // the notice names the host
			return line
		}
		msg := ae.Message()
		if _, _, own := ae.parts(); own == "" && htmlBody(ae.Body, ae.Header) {
			msg = http.StatusText(ae.Status)
		}
		msg = cutRunes(strings.Join(strings.Fields(msg), " "), 120)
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
	// Windows says these in its own long words, in the user's language.
	var no syscall.Errno
	if errors.As(err, &no) {
		switch no {
		case 10061: // WSAECONNREFUSED
			return "connection refused"
		case 10053, 10054: // WSAECONNABORTED, WSAECONNRESET
			return "connection reset"
		case 10060: // WSAETIMEDOUT
			return "the connection timed out"
		}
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

// cutRunes is s cut to n characters, with "…" when something was left out:
// a character is never split, so the line stays valid UTF-8.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
