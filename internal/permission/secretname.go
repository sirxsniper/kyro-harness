package permission

import "strings"

// SecretFileName reports whether a file of this name holds secrets wherever
// it lives, by the rule a read of it is judged with: .env and its variants
// other than the templates, .netrc, .pgpass, keys, certificates, private SSH
// keys and histories. name is a file's own name, never a pattern: a *, ? or
// [ in it is a plain character.
func SecretFileName(name string) bool {
	return secretBase(strings.Map(func(r rune) rune {
		if r == '*' || r == '?' || r == '[' {
			return '_'
		}
		return r
	}, name))
}
