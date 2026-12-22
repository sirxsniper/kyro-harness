package cmd

import (
	"fmt"
	"time"

	"shelf/internal/fault"
	"shelf/internal/msg"
)

func show(c *Context, args []string) error {
	if len(args) != 1 {
		return fault.New(fault.Usage, "show ID")
	}
	n, err := c.Note(args[0])
	if err != nil {
		return err
	}
	fmt.Fprintln(c.Out, n.Title)
	c.Say(msg.Created, n.Created.Format(time.DateOnly))
	return nil
}
