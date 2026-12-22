package format

import "strings"

// Notes joins an invoice's notes for the end of a line.
func Notes(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return "  " + strings.Join(notes, ", ")
}

// Loud puts the notes in capitals, for what somebody has to act on.
func Loud(notes []string) []string {
	for i, n := range notes {
		notes[i] = strings.ToUpper(n)
	}
	return notes
}
