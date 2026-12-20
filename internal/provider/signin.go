package provider

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
)

// SignInHeader is set on an answer from a server signed in with a Kyro
// account (internal/signin) when the answer is about the sign-in itself:
// it has ended, the account is disabled, the console cancelled the request.
// Its value is the plain line said in the answer's place, which tells the
// user what to do. Its name ends in a part drawn for each run of Kyro, so
// no server can send it and have its own text said as Kyro's.
var SignInHeader = "X-Kyro-Sign-In-" + randomHex(8)

// randomHex is n random bytes, in hex.
func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// signInLine is the line an answer about the sign-in carries ("" for any
// other answer).
func (e *APIError) signInLine() string {
	if e == nil || e.Header == nil {
		return ""
	}
	return strings.TrimSpace(e.Header.Get(SignInHeader))
}

// SignInLine is the line of an error that is an answer about the sign-in,
// "" for any other error.
func SignInLine(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.signInLine()
	}
	return ""
}
