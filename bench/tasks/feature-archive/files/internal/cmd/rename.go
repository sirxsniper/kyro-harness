package cmd

import (
	"strings"

	"shelf/internal/fault"
	"shelf/internal/msg"
)

func rename(c *Context, args []string) error {
	if len(args) < 2 {
		return fault.New(fault.Usage, "rename ID TITLE")
	}
	n, err := c.Note(args[0])
	if err != nil {
		return err
	}
	title := strings.TrimSpace(strings.Join(args[1:], " "))
	if title == "" {
		return fault.New(fault.NoTitle)
	}
	n.Title = title
	if err := c.Changed("rename", n); err != nil {
		return err
	}
	c.Say(msg.Renamed, n.ID, n.Title)
	return nil
}
