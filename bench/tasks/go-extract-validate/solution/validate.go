package accounts

import "strings"

// validEmail reports whether email looks like an address: one "@" with
// something before it, and a dot after it that is not at the end.
func validEmail(email string) bool {
	at := strings.Index(email, "@")
	return at > 0 && at == strings.LastIndex(email, "@") && strings.Contains(email[at+1:], ".") && !strings.HasSuffix(email, ".")
}
