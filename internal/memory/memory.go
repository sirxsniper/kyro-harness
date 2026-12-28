// Package memory is Kyro's memory between conversations: notes for every
// project (the user's: who they are, their machines, accounts and setup),
// notes for one project, and a record of the machines worked on over ssh,
// scp or pct with the commands run there. Nothing of it is in the system
// prompt: it is found when the user's message names something it knows, or
// when the model searches it.
//
// The root holds:
//
//	user/<id>.md            yours: every project, both apps
//	<project-slug>/<id>.md  one project's (config.ProjectSlug of its folder)
//	<project-slug>/.project the project's folder path
//	hosts/<file>.json       the machine registry, written by Kyro
//	.lock                   held around every write
//
// It never imports the tools package: the secret check comes in Options.
//
// This file holds the package's types and functions as the other parts of
// Kyro call them; their work is the memory engine's (still to come: every
// call here finds nothing and saves nothing).
package memory

import (
	"errors"
	"time"
)

// ErrNotYet is what a change answers while the memory engine is not in.
var ErrNotYet = errors.New("memory is not available yet")

// Scope is whose notes: "user" (every project), "project" (this one), or
// "all" (search only: every project's).
type Scope string

// The scopes.
const (
	User    Scope = "user"
	Project Scope = "project"
	All     Scope = "all"
)

// Note is one memory note.
type Note struct {
	ID, Project, Subject, Text, Source, Session string
	Scope                                       Scope
	Kind                                        string // user, host, project, decision, command, reference, note
	Hosts, Tags                                 []string
	Saved, Updated                              time.Time
	// Previous is the text an update replaced (one level), for undo.
	Previous string
}

// Host is one machine Kyro worked on.
type Host struct {
	Key, Address, CT, Via string // "10.11.11.4#ct132", "10.11.11.4", "132", "10.11.11.4"
	Users                 []string
	Port                  int
	Aliases               []string // "CT 132", "LXC 132", names saved in notes' hosts
	First, Last           time.Time
	Projects              []string   // folders it was used from
	Activity              []Activity // newest last, at most 30
}

// Activity is what one turn did on a machine.
type Activity struct {
	At               time.Time
	Project, Session string
	Commands         []string
	OK               bool
}

// HostUse is one machine a command reached.
type HostUse struct {
	Kind, User, Address string // Kind: "ssh", "copy", "mosh", "pct", "qm", "host"
	Port                int
	CT, Via, Remote     string
}

// Options set a Store up.
type Options struct {
	Guard    func(text string) error // the secret check (tools passes one; memory never imports tools)
	Now      func() time.Time
	MaxText  int // 600
	MaxNotes int // 1000 per scope
}

// Store is the memory under one root.
type Store struct {
	root string
	o    Options
}

// Open is the memory kept in root.
func Open(root string, o Options) *Store { return &Store{root: root, o: o} }

// Root is the folder the store keeps its files in.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

// Notes are the notes of a scope (project: this project's, by its slug),
// newest first.
func (s *Store) Notes(scope Scope, project string) []Note { return nil }

// SaveResult is what a save did.
type SaveResult struct {
	Note    Note
	Action  string // "saved" | "updated"
	Before  string // the text an update replaced
	Similar *Note  // a similar note of the same scope and kind, left as it is
}

// Save keeps a note: the same subject in the same scope updates that note.
func (s *Store) Save(n Note) (SaveResult, error) { return SaveResult{}, ErrNotYet }

// Patch is a change to a note; nil fields stay as they are.
type Patch struct {
	Text, Subject, Kind *string
	Hosts, Tags         *[]string
	Scope               *Scope
}

// Update changes a note and returns it with the text it replaced.
func (s *Store) Update(scope Scope, project, id string, p Patch) (Note, string, error) {
	return Note{}, "", ErrNotYet
}

// Forget deletes a note and returns it.
func (s *Store) Forget(scope Scope, project, id string) (Note, error) { return Note{}, ErrNotYet }

// Undo puts a note back to the text its last update replaced.
func (s *Store) Undo(scope Scope, project, id string) (Note, error) { return Note{}, ErrNotYet }

// Query is a search.
type Query struct {
	Text, Project, Kind string
	Scope               Scope
	Limit               int
}

// Hit is a note or a machine a search or a recall found.
type Hit struct {
	Note  *Note
	Host  *Host
	Score float64
	Why   string
}

// Search finds notes and machines for the query, the best first.
func (s *Store) Search(q Query) []Hit { return nil }

// Recall finds what the user's message names strongly (an address, a
// container, a saved host name or subject) that seen does not hold yet.
func (s *Store) Recall(text, project string, seen map[string]bool) []Hit { return nil }

// Hosts are the machines recorded, the latest used first.
func (s *Store) Hosts() []Host { return nil }

// Host is the machine recorded under key.
func (s *Store) Host(key string) (Host, bool) { return Host{}, false }

// ForgetHost deletes a machine's record.
func (s *Store) ForgetHost(key string) error { return ErrNotYet }

// Record keeps what a turn did on the machines its commands reached.
func (s *Store) Record(uses []HostUse, a Activity) error { return nil }

// Count is how many notes are yours, how many this project's, and how many
// machines are recorded.
func (s *Store) Count(project string) (user, proj, hosts int) { return 0, 0, 0 }

// SSHConfig is what ~/.ssh/config says of its hosts (read only).
type SSHConfig struct{ Hosts []SSHHost }

// SSHHost is one Host block.
type SSHHost struct {
	Patterns       []string
	HostName, User string
	Port           int
}

// ReadSSHConfig reads the Host blocks of an ssh config file (HostName, User,
// Port and Include only; never keys); nil when there is none.
func ReadSSHConfig(path string) *SSHConfig { return nil }

// ParseHostCommands finds the machines a shell command reaches (ssh, scp,
// rsync, sftp, mosh, and pct or qm inside them), in bash or PowerShell.
func ParseHostCommands(cmd string, sshConfig *SSHConfig) []HostUse { return nil }

// SameMachine reports whether two names are one machine ("CT 132", "ct132"
// and "LXC 132"; an ssh alias and its HostName).
func SameMachine(a, b string) bool { return a != "" && a == b }

// FormatHits writes hits as note lines, at most maxBytes.
func FormatHits(hits []Hit, maxBytes int) string { return "" }

// Merge copies the notes of the memory in from into the memory in to whose
// text is not there yet (Kyro Desktop's own into the shared memory, once),
// and writes from/.shared when it is done; it returns how many it copied.
func Merge(from, to string) (copied int, err error) { return 0, nil }
