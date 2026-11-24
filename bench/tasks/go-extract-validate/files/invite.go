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
	email = strings.TrimSpace(email)
	at := strings.Index(email, "@")
	if at <= 0 || at != strings.LastIndex(email, "@") || !strings.Contains(email[at+1:], ".") || strings.HasSuffix(email, ".") {
		return errors.New("invalid email")
	}
	return nil
}
