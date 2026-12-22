package cmd

import (
	"strings"

	"shelf/internal/fault"
	"shelf/internal/note"
)

func find(c *Context, args []string) error {
	if len(args) != 1 {
		return fault.New(fault.Usage, "find WORD")
	}
	word := strings.ToLower(args[0])
	var found []*note.Note
	for _, n := range c.Store.Notes {
		if strings.Contains(strings.ToLower(n.Title), word) {
			found = append(found, n)
		}
	}
	c.print(found)
	return nil
}
