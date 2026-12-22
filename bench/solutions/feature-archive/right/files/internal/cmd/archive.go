package cmd

import (
	"shelf/internal/fault"
	"shelf/internal/msg"
	"shelf/internal/note"
)

func archive(c *Context, args []string) error { return c.setArchived("archive", true, args) }

// setArchived archives notes or brings them back, all of them or none.
func (c *Context) setArchived(verb string, on bool, ids []string) error {
	if len(ids) == 0 {
		return fault.New(fault.Usage, verb+" ID...")
	}
	var notes []*note.Note
	for _, id := range ids {
		n, err := c.Note(id)
		if err != nil {
			return err
		}
		if on && n.Archived != nil {
			return fault.New(fault.IsArchived, n.ID)
		}
		if !on && n.Archived == nil {
			return fault.New(fault.NotArchived, n.ID)
		}
		notes = append(notes, n)
	}
	now, done := c.Now.UTC(), msg.Unarchived
	for _, n := range notes {
		n.Archived = nil
		if on {
			n.Archived, done = &now, msg.Archived
		}
	}
	if err := c.Changed(verb, notes...); err != nil {
		return err
	}
	for _, n := range notes {
		c.Say(done, n.ID)
	}
	return nil
}

// shown takes a leading --archived off args and returns the notes it leaves to
// look at: the archived ones with it, the others without.
func (c *Context) shown(args []string) ([]*note.Note, []string) {
	archived := len(args) > 0 && args[0] == "--archived"
	if archived {
		args = args[1:]
	}
	var out []*note.Note
	for _, n := range c.Store.Notes {
		if (n.Archived != nil) == archived {
			out = append(out, n)
		}
	}
	return out, args
}
