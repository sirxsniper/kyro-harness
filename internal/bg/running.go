package bg

import (
	"errors"
	"os"
)

// Running is a process as Kyro's stop check sees it: which processes this
// Kyro Code started, so that a command stopping any other is asked about.
type Running struct {
	Proc
	Session int    // its sign-in session (Windows); 0 elsewhere, where the user is what counts
	Mine    bool   // it runs as this user (false when that cannot be read)
	Cmd     string // its command line, where the system gives it cheaply ("" elsewhere)
	Own     bool   // this Kyro Code started it (see RunningProcs)
}

// errNoSelf is a process list without this process's own creation time:
// nothing can be told Kyro's own.
var errNoSelf = errors.New("this process's creation time cannot be read")

// runningTable lists every process with its user and session; a variable
// so tests can give a table of their own.
var runningTable = everyProc

// RunningProcs lists every process this computer runs, each marked Own
// when this Kyro Code started it: it runs as this user, in this sign-in
// session (Windows), and began after this process did or descends from
// it, or it is in a job an earlier Kyro Code left running that this one
// took over (TakeGroup). An error when the list, or this process's own start, cannot be read:
// the stop check then leaves every stop to the mode.
func RunningProcs() ([]Running, error) {
	all, err := runningTable()
	if err != nil {
		return nil, err
	}
	created := SelfCreated()
	if created == "" {
		return nil, errNoSelf
	}
	return markTaken(markOwn(all, os.Getpid(), created, selfSession())), nil
}

// markOwn marks the processes of all that self (created at created, in
// session session) started: this user's, in that session, created after it
// or descended from it. self itself is not its own.
func markOwn(all []Running, self int, created string, session int) []Running {
	table := make([]Proc, len(all))
	for i := range all {
		table[i] = all[i].Proc
	}
	kids := map[int]bool{}
	for _, p := range Descendants(self, created, table) {
		kids[p.PID] = true
	}
	for i := range all {
		r := &all[i]
		after := r.Created != "" && createdBefore(created, r.Created)
		r.Own = r.PID != self && r.Mine && r.Session == session && (kids[r.PID] || after)
	}
	return all
}
