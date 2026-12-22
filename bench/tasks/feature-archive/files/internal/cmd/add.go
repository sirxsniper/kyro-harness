package cmd

import (
	"strings"

	"shelf/internal/fault"
	"shelf/internal/msg"
	"shelf/internal/note"
)

func add(c *Context, args []string) error {
	title := strings.TrimSpace(strings.Join(args, " "))
	if title == "" {
		return fault.New(fault.NoTitle)
	}
	n := &note.Note{Title: title, Created: c.Now.UTC()}
	c.Store.Add(n)
	if err := c.Changed("add", n); err != nil {
		return err
	}
	c.Say(msg.Added, n.ID)
	return nil
}
