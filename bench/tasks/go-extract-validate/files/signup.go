package accounts

import (
	"errors"
	"strings"
)

// Signup checks a new account's details.
func Signup(email, password string) error {
	email = strings.TrimSpace(email)
	at := strings.Index(email, "@")
	if at <= 0 || at != strings.LastIndex(email, "@") || !strings.Contains(email[at+1:], ".") || strings.HasSuffix(email, ".") {
		return errors.New("invalid email")
	}
	if len(password) < 8 {
		return errors.New("password too short")
	}
	return nil
}
