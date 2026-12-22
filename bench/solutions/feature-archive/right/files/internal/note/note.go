// Package note holds one note.
package note

import "time"

// Note is one note on the shelf.
type Note struct {
	ID       int        `json:"id"`
	Title    string     `json:"title"`
	Created  time.Time  `json:"created"`
	Archived *time.Time `json:"archived,omitempty"` // when, nil when it is not
}
