package signin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// lineHeader carries, on an answer about the sign-in itself, the plain line
// to show in its place (provider.APIError says it).
var lineHeader = provider.SignInHeader

// Wrap is base with the sign-in's access token on every request to server
// (its address: scheme and host), and nothing added to any other. Every
// request on a signed-in server goes through it: the conversation, helpers,
// side requests, model list reads, /v1/me.
func (s *Session) Wrap(base http.RoundTripper, server string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &transport{base: base, s: s, home: origin(server)}
}

// Client is an HTTP client that carries the sign-in to server.
func (s *Session) Client(server string) *http.Client {
	return &http.Client{Transport: s.Wrap(provider.Transport(), server)}
}

type transport struct {
	base http.RoundTripper
	s    *Session
	home string
}

// RoundTrip sends req with the access token (Token: refreshed first when
// it is about to end). A 401 whose WWW-Authenticate says invalid_token gets
// a new token (Renew) and the request is sent once more; a second 401 goes
// back as it came, with the line that says to sign in again, and nothing
// is tried a third time.
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.home == "" || origin(req.URL.String()) != t.home {
		return t.base.RoundTrip(req)
	}
	ctx := req.Context()
	tok, err := t.s.token(ctx, t.home)
	if err != nil {
		closeBody(req)
		return answerFor(req, err)
	}
	resp, err := t.base.RoundTrip(withToken(req, tok, req.Body))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && invalidToken(resp.Header) && resendable(req) {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		fresh, err := t.s.Renew(ctx, tok)
		if err != nil {
			return answerFor(req, err)
		}
		body := req.Body
		if req.GetBody != nil && req.Body != nil && req.Body != http.NoBody {
			if body, err = req.GetBody(); err != nil {
				return nil, err
			}
		}
		if resp, err = t.base.RoundTrip(withToken(req, fresh, body)); err != nil {
			return nil, err
		}
	}
	t.s.setRefused(resp.StatusCode == http.StatusUnauthorized)
	return said(resp), nil
}

// withToken is req with the access token as its only credential: no key
// header, no cookies, no browser's request headers.
func withToken(req *http.Request, tok string, body io.ReadCloser) *http.Request {
	r := req.Clone(req.Context())
	r.Body = body
	r.Header.Set("Authorization", "Bearer "+tok)
	for _, h := range []string{"X-Api-Key", "Cookie", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"} {
		r.Header.Del(h)
	}
	return r
}

// resendable reports a request that can be sent a second time: one with no
// body, or whose body can be read again.
func resendable(req *http.Request) bool {
	return req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

// invalidToken reports a WWW-Authenticate that says the token is not valid
// (error="invalid_token").
func invalidToken(h http.Header) bool {
	for _, v := range h.Values("Www-Authenticate") {
		if strings.Contains(strings.ToLower(v), "invalid_token") {
			return true
		}
	}
	return false
}

// said marks an answer the user has to act on: a 401 (sign in again), the
// console's 403 for a member who has not set up two-step sign-in (said as
// it is), its 403 for a request it cancelled (sign in again) and its 403s
// of Kyro Cloud (said as they are). The answer's body is kept for whoever
// reads it.
func said(resp *http.Response) *http.Response {
	resp.Header.Del(lineHeader) // only Kyro's own line, never one the server sent
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		resp.Header.Set(lineHeader, (&EndedError{}).Error())
	case http.StatusForbidden:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body = readCloser{io.MultiReader(bytes.NewReader(b), resp.Body), resp.Body}
		switch msg := message(b); {
		case strings.HasPrefix(msg, "This request was cancelled"):
			resp.Header.Set(lineHeader, strings.TrimRight(msg, ". ")+". Sign in again with /connect.")
		case strings.HasPrefix(msg, "Finish setting up two-step sign-in"):
			resp.Header.Set(lineHeader, msg)
		case strings.HasPrefix(msg, "Kyro Cloud"):
			// Kyro Cloud switched off, for the account or the console, or
			// not for this sign-in: the console's own line, said as it is.
			resp.Header.Set(lineHeader, msg)
		}
	}
	return resp
}

type readCloser struct {
	io.Reader
	io.Closer
}

// message is an error answer's own message, in the shapes the console and
// OpenAI-compatible servers use.
func message(b []byte) string {
	var j struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
		Message     string          `json:"message"`
		Detail      string          `json:"detail"`
	}
	if json.Unmarshal(bytes.TrimSpace(b), &j) != nil {
		return strings.TrimSpace(string(b))
	}
	var nested struct {
		Message string `json:"message"`
	}
	var s string
	switch {
	case json.Unmarshal(j.Error, &nested) == nil && nested.Message != "":
		return strings.TrimSpace(nested.Message)
	case j.Description != "":
		return strings.TrimSpace(j.Description)
	case j.Message != "":
		return strings.TrimSpace(j.Message)
	case j.Detail != "":
		return strings.TrimSpace(j.Detail)
	case json.Unmarshal(j.Error, &s) == nil:
		return strings.TrimSpace(s)
	}
	return ""
}

// answerFor is the answer to a request the sign-in could not send: one
// that says what happened to the sign-in, for an ended, missing, unreadable
// or disabled one and a refresh the console refused; the console's own
// status when it was briefly unable; the error itself when it could not be
// reached (the call tries again, as for any server that is away).
func answerFor(req *http.Request, err error) (*http.Response, error) {
	var ended *EndedError
	var oe *OAuthError
	var fe *fileError
	switch {
	case errors.As(err, &ended), errors.Is(err, ErrNotSignedIn), errors.As(err, &fe):
		return made(req, http.StatusUnauthorized, err.Error(), true), nil
	case errors.Is(err, ErrDisabled):
		return made(req, http.StatusForbidden, err.Error(), true), nil
	case errors.As(err, &oe) && oe.briefly():
		return made(req, oe.Status, err.Error(), false), nil
	case errors.As(err, &oe):
		return made(req, http.StatusUnauthorized, err.Error(), true), nil
	}
	return nil, err
}

// made is an answer Kyro makes itself, in the OpenAI error shape; marked,
// it carries the line to show (lineHeader).
func made(req *http.Request, status int, line string, mark bool) *http.Response {
	b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": line, "type": "sign_in", "code": "sign_in"}})
	h := http.Header{"Content-Type": {"application/json"}}
	if mark {
		h.Set(lineHeader, line)
	}
	return &http.Response{
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(b)),
		ContentLength: int64(len(b)),
		Request:       req,
	}
}
