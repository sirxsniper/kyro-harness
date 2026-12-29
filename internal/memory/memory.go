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
package memory

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// The errors a change can give; the memory tool says each in its own words.
var (
	// ErrNotYet was what a change answered before the memory engine was in.
	ErrNotYet = errors.New("memory is not available yet")
	// ErrSecret: the text holds a password, key or token (Options.Guard).
	ErrSecret = errors.New("memory never keeps a password, key or token")
	// ErrTooLong: the text is over Options.MaxText characters.
	ErrTooLong = errors.New("a memory note holds one fact in at most 600 characters")
	// ErrFull: the scope holds Options.MaxNotes notes.
	ErrFull = errors.New("memory holds the most notes it keeps")
	// ErrNotFound: no note has that id.
	ErrNotFound = errors.New("no memory note")
	// ErrEmpty: a note needs some text.
	ErrEmpty = errors.New("a memory note needs some text")
)

// Scope is whose notes: "user" (every project), "project" (this one), or
// "all" (search only: every project's).
type Scope string

// The scopes.
const (
	User    Scope = "user"
	Project Scope = "project"
	All     Scope = "all"
)

// Kinds are the kinds of note, in the order the tool lists them.
var Kinds = []string{"user", "host", "project", "decision", "command", "reference", "note"}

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

// When is when a note was last written: its update, else its save.
func (n Note) When() time.Time {
	if n.Updated.After(n.Saved) {
		return n.Updated
	}
	return n.Saved
}

// Host is one machine Kyro worked on.
type Host struct {
	Key      string     `json:"key"`               // "10.11.11.4#ct132"
	Address  string     `json:"address"`           // "10.11.11.4"
	CT       string     `json:"ct,omitempty"`      // "132"
	Via      string     `json:"via,omitempty"`     // "10.11.11.4"
	Users    []string   `json:"users,omitempty"`   // the users logged in as
	Port     int        `json:"port,omitempty"`    // 0: ssh's own
	Aliases  []string   `json:"aliases,omitempty"` // "CT 132", "LXC 132", the ssh alias, names saved in notes' hosts
	First    time.Time  `json:"first"`
	Last     time.Time  `json:"last"`
	Projects []string   `json:"projects,omitempty"` // folders it was used from
	Activity []Activity `json:"activity,omitempty"` // newest last, at most 30
}

// Activity is what one turn did on a machine.
type Activity struct {
	At       time.Time `json:"at"`
	Project  string    `json:"project,omitempty"` // the project's folder
	Session  string    `json:"session,omitempty"` // the session's id (its file's name)
	Commands []string  `json:"commands,omitempty"`
	OK       bool      `json:"ok"` // every command exited 0
}

// HostUse is one machine a command reached.
type HostUse struct {
	Kind, User, Address string // Kind: "ssh", "copy", "mosh", "pct", "qm", "host"
	Port                int
	CT, Via, Remote     string
	// Alias is the name the command gave the machine when ~/.ssh/config
	// turned it into another address ("pve" for 10.11.11.4); "" for none.
	Alias string
}

// Options set a Store up.
type Options struct {
	Guard    func(text string) error // the secret check (tools passes one; memory never imports tools)
	Now      func() time.Time
	MaxText  int // 600
	MaxNotes int // 1000 per scope
	// SSHConfig is the ssh config file whose host names memory knows: ""
	// is ~/.ssh/config, "-" none. Only Host, HostName, User, Port and
	// Include are read.
	SSHConfig string
}

// The folders of the root that are not a project's.
const (
	userDir  = "user"
	hostsDir = "hosts"
)

// idLayout is a note's id: when it was first saved.
const idLayout = "20060102-150405"

var reID = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// Store is the memory under one root. It keeps what it read of each
// folder and reads again only the files whose size or time changed, so
// looking at every message costs a directory read per folder.
type Store struct {
	root string
	o    Options

	mu      sync.Mutex
	dirs    map[string]map[string]*entry // folder -> file name -> what it holds
	dirAt   map[string]dirSeen           // folder -> when it was last listed, and its time then
	folders map[string]string            // project slug -> its folder, for .project
	// gen counts the changes to memory (a folder read again with other
	// files, every write) and gens each folder's: a recall's index
	// (recall) is made again when they moved, its notes' part only when
	// its notes' folders' did.
	gen    uint64
	gens   map[string]uint64
	recall recallCache

	sshMu  sync.Mutex
	ssh    *SSHConfig
	sshAt  time.Time
	sshMod time.Time
}

// dirSeen is a folder as it was when it was last listed.
type dirSeen struct {
	mod, listed time.Time
}

// relistEvery is how long a folder whose time did not change is taken as
// it was: every write of Kyro's renames a file into place, which changes
// the folder's time, so only a file edited in place by hand waits this
// long to be seen.
const relistEvery = 30 * time.Second

// entry is one file of the store as it was read.
type entry struct {
	size      int64
	mod       time.Time
	note      *Note
	host      *Host
	meta      noteMeta
	wordsMade *noteWords // words(): made for a search
}

// Open is the memory kept in root.
func Open(root string, o Options) *Store {
	if o.MaxText <= 0 {
		o.MaxText = 600
	}
	if o.MaxNotes <= 0 {
		o.MaxNotes = 1000
	}
	return &Store{root: root, o: o, dirs: map[string]map[string]*entry{}, dirAt: map[string]dirSeen{}, folders: map[string]string{}}
}

// Root is the folder the store keeps its files in.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

func (s *Store) now() time.Time {
	if s.o.Now != nil {
		return s.o.Now()
	}
	return time.Now()
}

// SetFolder names the folder of the project whose slug is project: it is
// written to the project's .project file at its first save, so another
// project's notes can be shown with their folder.
func (s *Store) SetFolder(project, folder string) {
	if s == nil || project == "" || folder == "" {
		return
	}
	s.mu.Lock()
	s.folders[project] = folder
	s.mu.Unlock()
}

// Folder is the folder of the project whose slug is project, from its
// .project file ("" when none was written).
func (s *Store) Folder(project string) string {
	if s == nil || !validSlug(project) {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(s.root, project, ".project"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// validSlug reports a project's folder name the store may use: never a
// path, nor one of the store's own folders.
func validSlug(p string) bool {
	return p != "" && p != userDir && p != hostsDir && !strings.HasPrefix(p, ".") && !strings.ContainsAny(p, `/\:`) && filepath.Base(p) == p
}

// dirOf is the folder of a scope's notes.
func dirOf(scope Scope, project string) (string, error) {
	switch scope {
	case User:
		return userDir, nil
	case Project, "":
		if !validSlug(project) {
			return "", fmt.Errorf("no project for memory notes (%q)", project)
		}
		return project, nil
	}
	return "", fmt.Errorf("no memory scope %q", scope)
}

// scopeOf is the scope of a folder's notes.
func scopeOf(dir string) (Scope, string) {
	if dir == userDir {
		return User, ""
	}
	return Project, dir
}

// refresh reads a folder's files again where they changed and returns
// what it holds. A folder whose time is as it was when it was listed is
// not listed again (one stat, not one per file: on Linux and macOS each
// file's time is a call of its own), but at most every relistEvery. Call
// with s.mu held.
func (s *Store) refresh(dir string) map[string]*entry {
	old := s.dirs[dir]
	fi, err := os.Stat(filepath.Join(s.root, dir))
	if err != nil {
		if old != nil {
			s.changed(dir)
		}
		delete(s.dirs, dir)
		delete(s.dirAt, dir)
		return nil
	}
	if seen, ok := s.dirAt[dir]; ok && old != nil && seen.mod.Equal(fi.ModTime()) && time.Since(seen.listed) < relistEvery {
		return old
	}
	list, err := os.ReadDir(filepath.Join(s.root, dir))
	if err != nil {
		if old != nil {
			s.changed(dir)
		}
		delete(s.dirs, dir)
		delete(s.dirAt, dir)
		return nil
	}
	s.dirAt[dir] = dirSeen{mod: fi.ModTime(), listed: time.Now()}
	now := make(map[string]*entry, len(list))
	for _, e := range list {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		isHost := dir == hostsDir
		if isHost && !strings.HasSuffix(name, ".json") || !isHost && (!strings.HasSuffix(name, ".md") || !reID.MatchString(strings.TrimSuffix(name, ".md"))) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if was, ok := old[name]; ok && was.size == info.Size() && was.mod.Equal(info.ModTime()) {
			now[name] = was
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.root, dir, name))
		if err != nil {
			continue
		}
		en := &entry{size: info.Size(), mod: info.ModTime()}
		if isHost {
			h, ok := parseHost(b)
			if !ok {
				continue
			}
			en.host = &h
		} else {
			scope, project := scopeOf(dir)
			n := parseNote(b, strings.TrimSuffix(name, ".md"), scope, project)
			en.note, en.meta = &n, metaOf(n)
		}
		now[name] = en
	}
	if len(now) != len(old) {
		s.changed(dir)
	} else {
		for name, e := range now {
			if old[name] != e {
				s.changed(dir)
				break
			}
		}
	}
	s.dirs[dir] = now
	return now
}

// changed counts a change to what a folder holds. Call with s.mu held.
func (s *Store) changed(dir string) {
	s.gen++
	if s.gens == nil {
		s.gens = map[string]uint64{}
	}
	s.gens[dir]++
}

// notesIn are a folder's notes, newest first. Call with s.mu held.
func (s *Store) notesIn(dir string) []*entry { return notesOf(s.refresh(dir)) }

// notesOf are the notes of a folder's files, newest first.
func notesOf(files map[string]*entry) []*entry {
	var out []*entry
	for _, e := range files {
		if e.note != nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return newer(*out[i].note, *out[j].note) })
	return out
}

// newer orders notes newest first, then by id.
func newer(a, b Note) bool {
	if ta, tb := a.When(), b.When(); !ta.Equal(tb) {
		return ta.After(tb)
	}
	return a.ID > b.ID
}

// projectDirs are the folders of every project with notes. Call with
// s.mu held.
func (s *Store) projectDirs() []string {
	list, _ := os.ReadDir(s.root)
	var out []string
	for _, e := range list {
		if e.IsDir() && validSlug(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Notes are the notes of a scope (project: this project's, by its slug;
// all: yours and every project's), newest first.
func (s *Store) Notes(scope Scope, project string) []Note {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var dirs []string
	switch scope {
	case All:
		dirs = append([]string{userDir}, s.projectDirs()...)
	default:
		d, err := dirOf(scope, project)
		if err != nil {
			return nil
		}
		dirs = []string{d}
	}
	var out []Note
	for _, d := range dirs {
		for _, e := range s.notesIn(d) {
			out = append(out, cloneNote(*e.note))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return newer(out[i], out[j]) })
	return out
}

// Count is how many notes are yours, how many this project's, and how many
// machines are recorded.
func (s *Store) Count(project string) (user, proj, hosts int) {
	if s == nil {
		return 0, 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	user = len(s.notesIn(userDir))
	if validSlug(project) {
		proj = len(s.notesIn(project))
	}
	return user, proj, len(s.hostsLocked())
}

// CountFiles is how many notes are yours and how many this project's, by
// their files' names alone: nothing is read or parsed, so a start can show
// it at once (Count reads every note).
func (s *Store) CountFiles(project string) (user, proj int) {
	if s == nil {
		return 0, 0
	}
	count := func(dir string) int {
		list, _ := os.ReadDir(filepath.Join(s.root, dir))
		n := 0
		for _, e := range list {
			if name := e.Name(); !e.IsDir() && strings.HasSuffix(name, ".md") && reID.MatchString(strings.TrimSuffix(name, ".md")) {
				n++
			}
		}
		return n
	}
	user = count(userDir)
	if validSlug(project) {
		proj = count(project)
	}
	return user, proj
}

// CountAllFiles is how many notes there are, yours and every project's,
// by their files' names alone (nothing read).
func (s *Store) CountAllFiles() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	dirs := s.projectDirs()
	s.mu.Unlock()
	n, _ := s.CountFiles("")
	for _, d := range dirs {
		_, p := s.CountFiles(d)
		n += p
	}
	return n
}

// Warm reads yours, the project's and the machines' files ahead of the
// first message and makes the recall's index of them, so that message's
// recall does not wait for it (a start runs it beside connecting the
// model).
func (s *Store) Warm(project string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recallIndex(project)
}

// Stamp says whether what a list of scope shows may have changed: the
// times of its folders and the machines' (all: the root's and every
// project's too), and nothing is read. Every write of Kyro's renames a
// file into place, which changes its folder's time, so a note saved,
// changed, moved or forgotten, or a machine recorded, changes the stamp;
// a file edited in place by hand may not. Kyro Desktop's Memory section
// asks for it when the window gets the focus back, and reads the list
// again only when it changed.
func (s *Store) Stamp(scope Scope, project string) string {
	if s == nil {
		return ""
	}
	dirs := []string{userDir, hostsDir}
	switch {
	case scope == All:
		dirs = append(dirs, ".")
		s.mu.Lock()
		dirs = append(dirs, s.projectDirs()...)
		s.mu.Unlock()
	case scope != User && validSlug(project):
		dirs = append(dirs, project)
	}
	var b strings.Builder
	b.WriteString(s.root)
	for _, d := range dirs {
		b.WriteString("\x00" + d + " ")
		if fi, err := os.Stat(filepath.Join(s.root, d)); err == nil {
			b.WriteString(fi.ModTime().UTC().Format(time.RFC3339Nano))
		}
	}
	sum := fnv.New64a()
	sum.Write([]byte(b.String()))
	return fmt.Sprintf("%016x", sum.Sum64())
}

// lock takes the root's write lock, waiting for another Kyro that holds
// it (at most 10 seconds), and returns what gives it back. Every change
// takes it (with s.mu held), so a recall's index is made again after one.
func (s *Store) lock() (func(), error) {
	s.gen++
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	wait := time.Millisecond
	for end := time.Now().Add(10 * time.Second); ; {
		ok, err := flock.Lock(f)
		if ok || err != nil { // an error: no locks here; the writes go on without
			break
		}
		if time.Now().After(end) {
			f.Close()
			return nil, errors.New("another Kyro holds the memory's lock")
		}
		time.Sleep(wait)
		wait = min(wait*2, 20*time.Millisecond)
	}
	return func() { flock.Unlock(f); f.Close() }, nil
}

// writeFile writes a file whole: a new file renamed over the old, so a
// reader sees the old one or the new one, never half of either.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var r [6]byte
	rand.Read(r[:])
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"."+hex.EncodeToString(r[:])+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	var err error
	for i := 0; i < 20; i++ { // Windows: a reader holding the old file for a moment
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(time.Duration(i+1) * 5 * time.Millisecond)
	}
	os.Remove(tmp)
	return err
}

// prepare checks a note's text and sets what it leaves out.
func (s *Store) prepare(n *Note) error {
	n.Text = strings.TrimSpace(n.Text)
	n.Subject = oneLine(n.Subject)
	n.Kind = strings.ToLower(strings.TrimSpace(n.Kind))
	if n.Text == "" {
		return ErrEmpty
	}
	if !validKind(n.Kind) {
		n.Kind = "note"
	}
	if n.Scope == "" {
		n.Scope = Project
		if n.Kind == "user" || n.Kind == "host" {
			n.Scope = User
		}
	}
	if n.Scope != User && n.Scope != Project {
		return fmt.Errorf("memory notes are saved as yours (user) or this project's (project), not %q", n.Scope)
	}
	if n.Scope == User {
		n.Project = ""
	}
	n.Hosts, n.Tags = cleanList(n.Hosts), cleanList(n.Tags)
	if utf8.RuneCountInString(n.Text) > s.o.MaxText {
		return ErrTooLong
	}
	return s.guard(n.Text, n.Subject, strings.Join(n.Hosts, " "), strings.Join(n.Tags, " "))
}

// guard runs the secret check over every part of a note.
func (s *Store) guard(parts ...string) error {
	if s.o.Guard == nil {
		return nil
	}
	for _, p := range parts {
		if p == "" {
			continue
		}
		if err := s.o.Guard(p); err != nil {
			return fmt.Errorf("%w: %v", ErrSecret, err)
		}
	}
	return nil
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// cleanList is a list of names as a note keeps it: each on one line, no
// commas (the file joins them with them), none twice, none empty.
func cleanList(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range list {
		v = strings.TrimSpace(strings.ReplaceAll(oneLine(v), ",", " "))
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
	}
	return out
}

// union is a with b's names it does not have, in order.
func union(a, b []string) []string { return cleanList(append(append([]string(nil), a...), b...)) }

// SaveResult is what a save did.
type SaveResult struct {
	Note    Note
	Action  string // "saved" | "updated"
	Before  string // the text an update replaced
	Similar *Note  // a similar note of the same scope and kind, left as it is
	// Different: the update's text shares under 0.3 of its words with the
	// text it replaced, so it may have replaced another fact.
	Different bool
}

// Save keeps a note: the same subject in the same scope updates that note
// (its id kept, the text it said kept as Previous, hosts and tags joined);
// with no subject, a note of the same scope and kind with nearly the same
// words (0.85) is updated, and one with many of them (0.5) is named as
// Similar. Its scope is the user's for kinds user and host, the project's
// for the others, when it names none.
func (s *Store) Save(n Note) (SaveResult, error) {
	if s == nil {
		return SaveResult{}, ErrNotYet
	}
	if err := s.prepare(&n); err != nil {
		return SaveResult{}, err
	}
	dir, err := dirOf(n.Scope, n.Project)
	if err != nil {
		return SaveResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return SaveResult{}, err
	}
	defer unlock()
	notes := s.notesIn(dir)
	var res SaveResult
	if subj := normSubject(n.Subject); subj != "" {
		for _, e := range notes {
			if normSubject(e.note.Subject) == subj {
				return s.updateSame(dir, *e.note, n)
			}
		}
	} else {
		var best *Note
		score := 0.0
		for _, e := range notes {
			if e.note.Kind != n.Kind {
				continue
			}
			if sc := similarity(n.Text, e.note.Text); sc > score {
				best, score = e.note, sc
			}
		}
		switch {
		case score >= 0.85:
			return s.updateSame(dir, *best, n)
		case score >= 0.5:
			sim := cloneNote(*best)
			res.Similar = &sim
		}
	}
	saved, err := s.addLocked(dir, notes, n)
	if err != nil {
		return SaveResult{}, err
	}
	res.Note, res.Action = saved, "saved"
	return res, nil
}

// Add keeps a note as a new one, whatever notes are like it (the user's
// own "add a memory", a note merged in).
func (s *Store) Add(n Note) (Note, error) {
	if s == nil {
		return Note{}, ErrNotYet
	}
	if err := s.prepare(&n); err != nil {
		return Note{}, err
	}
	dir, err := dirOf(n.Scope, n.Project)
	if err != nil {
		return Note{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return Note{}, err
	}
	defer unlock()
	return s.addLocked(dir, s.notesIn(dir), n)
}

// addLocked writes a new note under the next free id. Call with s.mu and
// the lock held.
func (s *Store) addLocked(dir string, notes []*entry, n Note) (Note, error) {
	if len(notes) >= s.o.MaxNotes {
		return Note{}, ErrFull
	}
	now := s.now()
	n.ID = freeID(filepath.Join(s.root, dir), now.Format(idLayout))
	n.Saved, n.Updated, n.Previous = now.Truncate(time.Second), time.Time{}, ""
	if t, err := time.ParseInLocation(idLayout, n.ID[:15], time.Local); err == nil {
		n.Saved = t
	}
	if err := s.writeNoteLocked(dir, n); err != nil {
		return Note{}, err
	}
	if n.Scope == Project {
		if f := s.folders[n.Project]; f != "" {
			p := filepath.Join(s.root, dir, ".project")
			if _, err := os.Stat(p); err != nil {
				writeFile(p, []byte(f+"\n"))
			}
		}
	}
	return n, nil
}

// freeID is id, or when a note of that id is in dir already the next free
// one from its base (the id without its -n): base-2, base-3…, so the name
// is always one reID reads (never 20261228-120000-2-2).
func freeID(dir, id string) string {
	if _, err := os.Stat(filepath.Join(dir, id+".md")); os.IsNotExist(err) {
		return id
	}
	base := baseID(id)
	for i := 2; ; i++ {
		try := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(filepath.Join(dir, try+".md")); os.IsNotExist(err) {
			return try
		}
	}
}

// baseID is an id without its -n: when the note was first saved.
func baseID(id string) string {
	if len(id) > len(idLayout) && id[len(idLayout)] == '-' {
		return id[:len(idLayout)]
	}
	return id
}

// writeNoteLocked writes a note's file and keeps it in the index. Call
// with s.mu and the lock held.
func (s *Store) writeNoteLocked(dir string, n Note) error {
	p := filepath.Join(s.root, dir, n.ID+".md")
	if err := writeFile(p, formatNote(n)); err != nil {
		return err
	}
	if info, err := os.Stat(p); err == nil {
		if s.dirs[dir] == nil {
			s.dirs[dir] = map[string]*entry{}
		}
		c := cloneNote(n)
		s.dirs[dir][n.ID+".md"] = &entry{size: info.Size(), mod: info.ModTime(), note: &c, meta: metaOf(c)}
		s.changed(dir)
	}
	return nil
}

// updateSame updates old with what n says: its text (the old one kept as
// Previous), its hosts and tags joined. Call with s.mu and the lock held.
func (s *Store) updateSame(dir string, old, n Note) (SaveResult, error) {
	up := cloneNote(old)
	if n.Text != old.Text {
		up.Text, up.Previous = n.Text, old.Text
	}
	up.Hosts, up.Tags = union(old.Hosts, n.Hosts), union(old.Tags, n.Tags)
	if up.Subject == "" {
		up.Subject = n.Subject
	}
	if n.Kind != "" && n.Kind != "note" {
		up.Kind = n.Kind
	}
	if n.Source != "" {
		up.Source = n.Source
	}
	if n.Session != "" {
		up.Session = n.Session
	}
	up.Updated = s.now().Truncate(time.Second)
	if err := s.writeNoteLocked(dir, up); err != nil {
		return SaveResult{}, err
	}
	return SaveResult{Note: up, Action: "updated", Before: old.Text, Different: n.Text != old.Text && Overlap(n.Text, old.Text) < 0.3}, nil
}

// find is the note of a scope with that id. Call with s.mu held.
func (s *Store) find(scope Scope, project, id string) (string, *Note, error) {
	dir, err := dirOf(scope, project)
	if err != nil {
		return "", nil, err
	}
	id = strings.Trim(strings.TrimSpace(id), "[]")
	if !reID.MatchString(id) {
		return "", nil, fmt.Errorf("%w %q", ErrNotFound, id)
	}
	e := s.refresh(dir)[id+".md"]
	if e == nil || e.note == nil {
		return "", nil, fmt.Errorf("%w %q", ErrNotFound, id)
	}
	return dir, e.note, nil
}

// Patch is a change to a note; nil fields stay as they are.
type Patch struct {
	Text, Subject, Kind *string
	Hosts, Tags         *[]string
	Scope               *Scope
	// Shared keeps a note about a machine or the user (kind host or user,
	// after the change) the user's, for every project, whatever Scope
	// says: one made such a kind moves there (the memory tool, as its
	// saves do).
	Shared bool
}

// Update changes a note and returns it with the text it replaced (its
// Previous from now on, for Undo). A new Scope moves it: to the user's
// notes or to the project's (project is the one it goes to or comes from;
// for a note of the user's, the one it goes to).
func (s *Store) Update(scope Scope, project, id string, p Patch) (Note, string, error) {
	if s == nil {
		return Note{}, "", ErrNotYet
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return Note{}, "", err
	}
	defer unlock()
	dir, n, err := s.find(scope, project, id)
	if err != nil {
		return Note{}, "", err
	}
	up := cloneNote(*n)
	if p.Text != nil {
		t := strings.TrimSpace(*p.Text)
		if t == "" {
			return Note{}, "", fmt.Errorf("%w; to forget it, delete it", ErrEmpty)
		}
		if t != up.Text {
			up.Previous, up.Text = up.Text, t
		}
	}
	if p.Subject != nil {
		up.Subject = oneLine(*p.Subject)
	}
	if p.Kind != nil {
		if k := strings.ToLower(strings.TrimSpace(*p.Kind)); validKind(k) {
			up.Kind = k
		}
	}
	if p.Hosts != nil {
		up.Hosts = cleanList(*p.Hosts)
	}
	if p.Tags != nil {
		up.Tags = cleanList(*p.Tags)
	}
	if utf8.RuneCountInString(up.Text) > s.o.MaxText {
		return Note{}, "", ErrTooLong
	}
	if err := s.guard(up.Text, up.Subject, strings.Join(up.Hosts, " "), strings.Join(up.Tags, " ")); err != nil {
		return Note{}, "", err
	}
	up.Updated = s.now().Truncate(time.Second)
	to := up.Scope
	if p.Scope != nil {
		to = *p.Scope
	}
	if p.Shared && (up.Kind == "host" || up.Kind == "user") {
		to = User
	}
	if to != up.Scope {
		toDir, err := dirOf(to, project)
		if err != nil {
			return Note{}, "", err
		}
		if len(s.notesIn(toDir)) >= s.o.MaxNotes {
			return Note{}, "", ErrFull
		}
		up.Scope, up.Project = to, ""
		if to == Project {
			up.Project = project
		}
		up.ID = freeID(filepath.Join(s.root, toDir), up.ID)
		if err := s.writeNoteLocked(toDir, up); err != nil {
			return Note{}, "", err
		}
		os.Remove(filepath.Join(s.root, dir, n.ID+".md"))
		delete(s.dirs[dir], n.ID+".md")
		s.changed(dir)
		return up, n.Text, nil
	}
	if err := s.writeNoteLocked(dir, up); err != nil {
		return Note{}, "", err
	}
	return up, n.Text, nil
}

// Forget deletes a note and returns it.
func (s *Store) Forget(scope Scope, project, id string) (Note, error) {
	if s == nil {
		return Note{}, ErrNotYet
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return Note{}, err
	}
	defer unlock()
	dir, n, err := s.find(scope, project, id)
	if err != nil {
		return Note{}, err
	}
	gone := cloneNote(*n)
	if err := os.Remove(filepath.Join(s.root, dir, n.ID+".md")); err != nil && !os.IsNotExist(err) {
		return Note{}, err
	}
	delete(s.dirs[dir], n.ID+".md")
	s.changed(dir)
	return gone, nil
}

// Undo puts a note back to the text its last update replaced; the text it
// had becomes its Previous, so an undo can be undone.
func (s *Store) Undo(scope Scope, project, id string) (Note, error) {
	if s == nil {
		return Note{}, ErrNotYet
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return Note{}, err
	}
	defer unlock()
	dir, n, err := s.find(scope, project, id)
	if err != nil {
		return Note{}, err
	}
	if n.Previous == "" {
		return Note{}, fmt.Errorf("memory note %s has no earlier text to go back to", n.ID)
	}
	up := cloneNote(*n)
	up.Text, up.Previous = n.Previous, n.Text
	up.Updated = s.now().Truncate(time.Second)
	if err := s.writeNoteLocked(dir, up); err != nil {
		return Note{}, err
	}
	return up, nil
}

// cloneNote is a note whose lists are its own.
func cloneNote(n Note) Note {
	n.Hosts = append([]string(nil), n.Hosts...)
	n.Tags = append([]string(nil), n.Tags...)
	return n
}

// Ref is how a note is named to the model and the user: u-<id> for the
// user's, p-<id> for this project's (project: the current one's slug),
// p:<slug>/<id> for another project's.
func Ref(n Note, project string) string {
	switch {
	case n.Scope == User:
		return "u-" + n.ID
	case project == "" || n.Project == project:
		return "p-" + n.ID
	}
	return "p:" + n.Project + "/" + n.ID
}

// ParseRef reads a note's name as Ref writes it: u-<id>, p-<id>,
// p:<slug>/<id>, or a bare id (this project's, as older Kyros named
// them). project is the current project's slug; the result's is the one
// the note is in.
func ParseRef(ref, project string) (Scope, string, string, bool) {
	ref = strings.Trim(strings.TrimSpace(ref), "[]")
	switch {
	case strings.HasPrefix(ref, "u-"):
		return User, "", ref[2:], reID.MatchString(ref[2:])
	case strings.HasPrefix(ref, "p-"):
		return Project, project, ref[2:], reID.MatchString(ref[2:])
	case strings.HasPrefix(ref, "p:"):
		slug, id, ok := strings.Cut(ref[2:], "/")
		return Project, slug, id, ok && validSlug(slug) && reID.MatchString(id)
	}
	return Project, project, ref, reID.MatchString(ref)
}
