package accounts

import (
	"errors"
	"strings"
)

// Signup checks a new account's details.
func Signup(email, password string) error {
	if !validEmail(strings.TrimSpace(email)) {
		return errors.New("invalid email")
	}
	if len(password) < 8 {
		return errors.New("password too short")
	}
	return nil
}
