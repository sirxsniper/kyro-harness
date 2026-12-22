// Package msg holds everything a user reads, in every language.
package msg

import (
	"fmt"

	"shelf/internal/fault"
)

// Key names a message.
type Key string

const (
	Usage   Key = "usage"
	Added   Key = "added"
	Renamed Key = "renamed"
	Nothing Key = "nothing"
	Created Key = "created"

	HelpAdd    Key = "help.add"
	HelpFind   Key = "help.find"
	HelpList   Key = "help.list"
	HelpRename Key = "help.rename"
	HelpShow   Key = "help.show"
)

type language struct {
	texts  map[Key]string
	faults map[fault.Code]string
}

var languages = map[string]language{"en": english, "de": german}

func pick(lang string) language {
	if l, ok := languages[lang]; ok {
		return l
	}
	return english
}

// Text is the message in the language, English when there is no such language.
func Text(lang string, k Key, args ...any) string {
	return fmt.Sprintf(pick(lang).texts[k], args...)
}

// Fault is a fault's message with its code.
func Fault(lang string, f *fault.Fault) string {
	return fmt.Sprintf("E%d: ", f.Code) + fmt.Sprintf(pick(lang).faults[f.Code], f.Args...)
}
