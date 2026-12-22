// Package app runs the commands.
package app

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ledger/internal/report"
	"ledger/internal/store"
)

// Run runs one command on the list in path.
func Run(args []string, path string, w io.Writer) error {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	if len(args) >= 2 && args[0] == "--today" {
		d, err := time.Parse(time.DateOnly, args[1])
		if err != nil {
			return fmt.Errorf("--today %s: want a date such as 2026-03-31", args[1])
		}
		today, args = d, args[2:]
	}
	if len(args) == 0 {
		return errors.New("which report? " + strings.Join(report.Names(), ", ") + ", or batch")
	}
	st, err := store.Open(path)
	if err != nil {
		return err
	}
	if args[0] == "batch" {
		return Batch(w, st, today, args[1:])
	}
	return one(w, st, today, args[0], strings.Join(args[1:], " "))
}

// Batch prints several reports from one reading of the list. Each is a name,
// or a name and its argument after a colon.
func Batch(w io.Writer, st *store.Store, today time.Time, specs []string) error {
	if len(specs) == 0 {
		return errors.New("batch needs at least one report")
	}
	for _, s := range specs {
		name, arg, _ := strings.Cut(s, ":")
		if err := one(w, st, today, name, arg); err != nil {
			return err
		}
	}
	return nil
}

func one(w io.Writer, st *store.Store, today time.Time, name, arg string) error {
	r, err := report.Named(name)
	if err != nil {
		return err
	}
	return r(w, st, today, arg)
}
