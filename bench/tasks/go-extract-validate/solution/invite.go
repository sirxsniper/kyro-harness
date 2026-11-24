package accounts

import (
	"errors"
	"strings"
)

// Invite checks an invitation from a member to an email address.
func Invite(from, email string) error {
	if from == "" {
		return errors.New("no sender")
	}
	if !validEmail(strings.TrimSpace(email)) {
		return errors.New("invalid email")
	}
	return nil
}
