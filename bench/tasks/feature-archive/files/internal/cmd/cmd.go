// Package cmd holds the commands, one file each.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shelf/internal/audit"
	"shelf/internal/fault"
	"shelf/internal/msg"
	"shelf/internal/note"
	"shelf/internal/store"
)

// Context is what a command works with.
type Context struct {
	Out   io.Writer
	Dir   string
	Lang  string
	Now   time.Time
	Store *store.Store
}

// Say prints one message.
func (c *Context) Say(k msg.Key, args ...any) { fmt.Fprintln(c.Out, msg.Text(c.Lang, k, args...)) }

// Note finds the note a user named by its id.
func (c *Context) Note(id string) (*note.Note, error) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, fault.New(fault.NoNote, id)
	}
	return c.Store.Get(n)
}

// Changed saves the notes and writes the audit log.
func (c *Context) Changed(verb string, notes ...*note.Note) error {
	if err := c.Store.Save(); err != nil {
		return err
	}
	for _, n := range notes {
		if err := audit.Log(c.Dir, c.Now, verb, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// Main runs one command and returns the exit status.
func Main(args []string, env func(string) string, out, errOut io.Writer) int {
	c := &Context{Out: out, Dir: env("SHELF_HOME"), Lang: env("SHELF_LANG"), Now: time.Now()}
	if c.Dir == "" {
		home, _ := os.UserHomeDir()
		c.Dir = filepath.Join(home, ".shelf")
	}
	if at, err := time.Parse(time.RFC3339, env("SHELF_NOW")); err == nil {
		c.Now = at
	}
	err := run(c, args)
	if err == nil {
		return 0
	}
	var f *fault.Fault
	if errors.As(err, &f) {
		fmt.Fprintln(errOut, msg.Fault(c.Lang, f))
	} else {
		fmt.Fprintln(errOut, err)
	}
	return 1
}

func run(c *Context, args []string) error {
	if len(args) == 0 || args[0] == "help" {
		help(c)
		return nil
	}
	for _, k := range commands {
		if k.Name != args[0] {
			continue
		}
		var err error
		if c.Store, err = store.Open(c.Dir); err != nil {
			return err
		}
		return k.Run(c, args[1:])
	}
	return fault.New(fault.Usage, "help")
}

func help(c *Context) {
	c.Say(msg.Usage)
	for _, k := range commands {
		fmt.Fprintf(c.Out, "  %-18s %s\n", strings.TrimSpace(k.Name+" "+k.Args), msg.Text(c.Lang, k.Help))
	}
}
