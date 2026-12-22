package cmd

import (
	"fmt"

	"shelf/internal/fault"
	"shelf/internal/msg"
	"shelf/internal/note"
)

func list(c *Context, args []string) error {
	if len(args) > 0 {
		return fault.New(fault.Usage, "list")
	}
	c.print(c.Store.Notes)
	return nil
}

// print writes one line for each note.
func (c *Context) print(notes []*note.Note) {
	for _, n := range notes {
		fmt.Fprintf(c.Out, "%3d  %s\n", n.ID, n.Title)
	}
	if len(notes) == 0 {
		c.Say(msg.Nothing)
	}
}
