package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// What kyro diff ends with when it has no patch to print. 2 to 5 are taken
// (see exitCode).
const (
	exitNoChange  = 6
	exitNoSession = 7
)

// runDiff is kyro diff [turn|session|uncommitted]: what the latest session
// of this folder changed, or what is not committed yet, as a plain patch.
func runDiff(args []string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return printDiff(ctx, root, args, os.Stdout, os.Stderr)
}

// printDiff writes the whole patch to out and everything said about it to
// say, so a pipe gets the patch alone.
func printDiff(ctx context.Context, root string, args []string, out, say io.Writer) error {
	end := func(code int, text string) error {
		fmt.Fprintln(say, text)
		return &exitCode{code: code, err: errors.New(text), reported: true}
	}
	what := review.OneTurn
	if len(args) > 0 {
		what = strings.ToLower(args[0])
	}
	if len(args) > 1 || what != review.OneTurn && what != review.WholeSession && what != review.Uncommitted {
		return end(1, fmt.Sprintf("kyro diff takes turn (the latest one, as with no word), session or uncommitted: %q. To give Kyro Code a first message, put it in quotes: kyro %q",
			strings.Join(args, " "), "diff "+strings.Join(args, " ")))
	}
	p := review.Project{Root: root}
	if what != review.Uncommitted {
		config.MoveProjectData(root)
		slug := config.ProjectSlug(root)
		list := session.List(config.Path("sessions", slug))
		if len(list) == 0 {
			return end(exitNoSession, "No sessions in this folder yet, so there is nothing to compare with. kyro diff uncommitted shows what git has not committed.")
		}
		p.History = review.Read(list[0].Path)
		if len(p.History.Turns) == 0 {
			return end(exitNoSession, "The latest session in this folder has no turn with a snapshot, so there is nothing to compare with. kyro diff uncommitted shows what git has not committed.")
		}
		p.Store = snapshot.View(root, config.Path("snapshots", slug))
		p.Busy = session.InUse(list[0].Path)
	}
	src, err := review.Open(ctx, what, len(p.History.Turns)-1, p)
	if err != nil {
		return end(1, err.Error())
	}
	defer src.Close()
	any, err := src.Patch(ctx, out)
	if err != nil {
		return end(1, err.Error())
	}
	notes := src.Notes
	if any {
		notes = append(notes, src.Known...)
	}
	for _, n := range notes {
		fmt.Fprintln(say, n)
	}
	if !any {
		return end(exitNoChange, map[string]string{
			review.OneTurn:      "The latest turn changed no files. kyro diff session shows the whole session.",
			review.WholeSession: "The latest session changed no files.",
			review.Uncommitted:  "Nothing is waiting to be committed.",
		}[what])
	}
	return nil
}
