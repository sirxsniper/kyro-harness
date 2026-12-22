// Package bg keeps the registry of Kyro Code processes that run a
// conversation: the background sessions kyro --rc starts (one file each in
// ~/.kyro/run, with a folder for their logs) and every other Kyro Code
// (~/.kyro/run/procs, one file per process). It finds Kyro Code processes,
// proves that a process is Kyro Code before anything is sent to it, starts
// a program detached from its terminal, and stops processes gracefully,
// then by force, only when they are proved to be Kyro Code.
package bg

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// The kinds of entries.
const (
	KindRemote = "remote" // a background or --fg session with remote control on
	KindScreen = "screen" // the screen
	KindTask   = "task"   // kyro -p
	KindRPC    = "rpc"    // kyro --rpc
	KindUpdate = "update" // kyro update or kyro uninstall, while they replace or remove the program
)

// The states an entry is in.
const (
	StateStarting   = "starting"
	StateConnecting = "connecting"
	StateIdle       = "idle"
	StateWorking    = "working"
	StateWaiting    = "waiting"
	StateRetrying   = "not connected"
	StateStopping   = "stopping"
	StateError      = "error"
)

// Entry is one Kyro Code process in the registry. No token or key is ever
// written in it.
type Entry struct {
	ID           string       `json:"id,omitempty"` // a background session's run id
	Kind         string       `json:"kind"`
	Foreground   bool         `json:"foreground,omitempty"`
	PID          int          `json:"pid"`
	Created      string       `json:"created"` // the system's own creation time of the process (see Created)
	Exe          string       `json:"exe"`
	Version      string       `json:"version"`
	Folder       string       `json:"folder"`
	Host         string       `json:"host"`
	Conversation Conversation `json:"conversation"`
	Remote       *Remote      `json:"remote,omitempty"`
	Model        string       `json:"model,omitempty"`
	ModelName    string       `json:"model_name,omitempty"`
	Mode         string       `json:"mode,omitempty"`
	State        string       `json:"state"`
	Waiting      string       `json:"waiting,omitempty"` // what the page is asked, while the state is waiting
	Jobs         []string     `json:"jobs,omitempty"`    // the jobs it started that still run
	Started      time.Time    `json:"started"`
	Updated      time.Time    `json:"updated"`
	Console      string       `json:"console,omitempty"` // "hidden": a Windows console that is never shown
	Job          string       `json:"job,omitempty"`     // "inside": it ends with its terminal's job
	Error        string       `json:"error,omitempty"`
}

// Conversation is the conversation an entry runs.
type Conversation struct {
	Log   string `json:"log"`
	Title string `json:"title,omitempty"`
	Turns int    `json:"turns,omitempty"`
}

// Remote is an entry's remote control.
type Remote struct {
	Session string     `json:"session"`
	URL     string     `json:"url,omitempty"`
	Server  string     `json:"server,omitempty"`
	State   string     `json:"state"`
	Viewers int        `json:"viewers"`
	RetryAt *time.Time `json:"retry_at"`
	Why     string     `json:"why,omitempty"`
}

// Ended is what a background session left when it ended (ended.json).
type Ended struct {
	ID           string    `json:"id,omitempty"`
	Why          string    `json:"why"`
	By           string    `json:"by"`
	At           time.Time `json:"at"`
	Exit         int       `json:"exit"`
	Bye          bool      `json:"bye,omitempty"` // the bye went out to the console
	Conversation string    `json:"conversation"`
	Title        string    `json:"title,omitempty"`
	URL          string    `json:"url,omitempty"`
	Folder       string    `json:"folder,omitempty"`
}

// StopNote is who asked a background session to stop (stop.json).
type StopNote struct {
	By   string    `json:"by"`
	PID  int       `json:"pid"`
	Host string    `json:"host"`
	At   time.Time `json:"at"`
}

// Last is the folder's last remote conversation (last/<slug>.json).
type Last struct {
	Log     string    `json:"log"`
	Session string    `json:"session"`
	URL     string    `json:"url,omitempty"`
	At      time.Time `json:"at"`
}

// Dir is the registry's folder, ~/.kyro/run.
func Dir() string { return config.Path("run") }

// EntryPath is the file of background session id.
func EntryPath(id string) string { return filepath.Join(Dir(), id+".json") }

// RunFolder is background session id's own folder: its logs, its first
// message, how it ended.
func RunFolder(id string) string { return filepath.Join(Dir(), id) }

// ProcPath is the file of the Kyro Code process pid.
func ProcPath(pid int) string { return filepath.Join(Dir(), "procs", itoa(pid)+".json") }

// lastPath is the folder's last remote conversation.
func lastPath(root string) string {
	return filepath.Join(Dir(), "last", config.ProjectSlug(root)+".json")
}

// WriteJSON writes v to path whole, readable only by this user: a
// temporary file, then a rename. On Windows the rename is tried again for
// up to a second while a reader has the file open.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(name)
		return errors.Join(werr, cerr)
	}
	os.Chmod(name, 0o600)
	deadline := time.Now().Add(time.Second)
	for {
		err = os.Rename(name, path)
		if err == nil || runtime.GOOS != "windows" || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}

// readJSON reads path into v, trying again a few times on a file read
// half-way (a writer on a system with no atomic rename).
func readJSON(path string, v any) error {
	var err error
	for i := 0; i < 5; i++ {
		var b []byte
		b, err = os.ReadFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return err
			}
		} else if err = json.Unmarshal(b, v); err == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

// ReadEntry reads one entry.
func ReadEntry(path string) (Entry, error) {
	var e Entry
	err := readJSON(path, &e)
	return e, err
}

// Read reads background session id's entry.
func Read(id string) (Entry, error) { return ReadEntry(EntryPath(id)) }

// Entries are the background sessions' entries, live or not, oldest first.
func Entries() []Entry {
	return readAll(Dir())
}

// ProcEntries are the other Kyro Code processes' entries, live or not.
func ProcEntries() []Entry {
	return readAll(filepath.Join(Dir(), "procs"))
}

func readAll(dir string) []Entry {
	des, _ := os.ReadDir(dir)
	var out []Entry
	for _, de := range des {
		n := de.Name()
		if de.IsDir() || !strings.HasSuffix(n, ".json") || strings.HasPrefix(n, ".") {
			continue
		}
		if e, err := ReadEntry(filepath.Join(dir, n)); err == nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// HasRun reports whether e is a background session: one with a run id and a
// folder of its own, started by kyro --rc or kyro bg.
func (e Entry) HasRun() bool {
	return e.ID != "" && (e.Kind == KindRemote || e.Kind == KindTask)
}

// pathOf is the file an entry is kept in.
func pathOf(e Entry) string {
	if e.HasRun() {
		return EntryPath(e.ID)
	}
	return ProcPath(e.PID)
}

// Live reports whether the process an entry names still runs: a process
// with its PID exists, its creation time is the recorded one, and its
// program file is Kyro Code now. The path is not compared: an update moves
// a running kyro aside.
func Live(e Entry) bool {
	if e.PID <= 0 {
		return false
	}
	created, err := CreatedOf(e.PID)
	if err != nil || created != e.Created {
		return false
	}
	img, err := ImageOf(e.PID)
	if err != nil {
		return false
	}
	_, ok := Identify(img)
	return ok
}

// liveCheck is Live; a variable so tests can fake the process table.
var liveCheck = Live

// SetLive replaces the check of whether an entry's process runs, for the
// tests of other packages, and returns what puts it back.
func SetLive(f func(Entry) bool) (restore func()) {
	was := liveCheck
	liveCheck = f
	return func() { liveCheck = was }
}

// goneWhy is what a background session that ended without a word left.
const goneWhy = "Ended without saying why: the process is gone (the computer restarted, or it was ended from outside)."

// Clean removes the entries whose process is gone, of both registries; for
// a background session it writes how it ended, unless it did already. It
// returns the entries that are live.
func Clean() (sessions, procs []Entry) {
	for _, e := range Entries() {
		if liveCheck(e) {
			sessions = append(sessions, e)
			continue
		}
		Gone(e)
	}
	for _, e := range ProcEntries() {
		if liveCheck(e) {
			procs = append(procs, e)
			continue
		}
		os.Remove(pathOf(e))
	}
	return sessions, procs
}

// Gone removes a stale entry; a background session gets an ended record
// saying the process is gone, when it wrote none.
func Gone(e Entry) {
	if e.HasRun() {
		if _, err := ReadEnded(e.ID); err != nil {
			url := ""
			if e.Remote != nil {
				url = e.Remote.URL
			}
			WriteEnded(e.ID, Ended{ID: e.ID, Why: goneWhy, By: "gone", At: time.Now(), Exit: -1,
				Conversation: e.Conversation.Log, Title: e.Conversation.Title, URL: url, Folder: e.Folder})
		}
	}
	os.Remove(pathOf(e))
}

// Remove takes an entry out of the registry.
func Remove(e Entry) { os.Remove(pathOf(e)) }

// WriteEnded records how background session id ended.
func WriteEnded(id string, en Ended) error {
	en.ID = id
	return WriteJSON(filepath.Join(RunFolder(id), "ended.json"), en)
}

// ReadEnded is how background session id ended.
func ReadEnded(id string) (Ended, error) {
	var en Ended
	err := readJSON(filepath.Join(RunFolder(id), "ended.json"), &en)
	return en, err
}

// EndedSince are the background sessions that ended after t, newest first.
func EndedSince(t time.Time) []Ended {
	des, _ := os.ReadDir(Dir())
	var out []Ended
	for _, de := range des {
		if !de.IsDir() || !IsRunID(de.Name()) {
			continue
		}
		if en, err := ReadEnded(de.Name()); err == nil && en.At.After(t) {
			if _, err := os.Stat(EntryPath(de.Name())); err == nil {
				continue // started again since
			}
			out = append(out, en)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// WriteStopNote records who asks background session id to stop.
func WriteStopNote(id string, n StopNote) error {
	return WriteJSON(filepath.Join(RunFolder(id), "stop.json"), n)
}

// ReadStopNote is who asked background session id to stop; false when
// nobody wrote it.
func ReadStopNote(id string) (StopNote, bool) {
	var n StopNote
	if readJSON(filepath.Join(RunFolder(id), "stop.json"), &n) != nil {
		return n, false
	}
	return n, true
}

// IsRunID reports whether name can be a background session's run id: 6 or
// more lower-case hex characters. ~/.kyro may be shared with other Kyro
// programs (an older Kyro app kept run/children there): a folder of
// another name is never taken for a session, listed or removed.
func IsRunID(name string) bool {
	if len(name) < 6 || len(name) > 64 {
		return false
	}
	for _, c := range name {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// holdsSession reports whether dir holds a file only a background session's
// folder has.
func holdsSession(dir string) bool {
	for _, n := range []string{"session.log", "ended.json", "output.log", "first.txt", "stop.json"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}

// sweepAge is how long the folder of an ended session is kept.
const sweepAge = 7 * 24 * time.Hour

// lockAge is how long a remote lock that nobody holds is kept.
const lockAge = 30 * 24 * time.Hour

// Sweep removes the folders of background sessions that ended more than
// 7 days ago, and remote lock files nobody holds that are older than 30
// days.
func Sweep() {
	des, _ := os.ReadDir(Dir())
	for _, de := range des {
		n := de.Name()
		if !de.IsDir() || !IsRunID(n) || !holdsSession(filepath.Join(Dir(), n)) {
			continue // not a background session's folder: never removed
		}
		if _, err := os.Stat(EntryPath(n)); err == nil {
			continue // it runs
		}
		en, err := ReadEnded(n)
		at := en.At
		if err != nil {
			if fi, err := de.Info(); err == nil {
				at = fi.ModTime()
			}
		}
		if time.Since(at) > sweepAge {
			os.RemoveAll(filepath.Join(Dir(), n))
		}
	}
	stops, _ := os.ReadDir(filepath.Join(Dir(), "stop"))
	for _, de := range stops {
		// A stop file its process never read: it had ended meanwhile.
		if fi, err := de.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(filepath.Join(Dir(), "stop", de.Name()))
		}
	}
	locks, _ := os.ReadDir(filepath.Join(Dir(), "remote"))
	for _, de := range locks {
		fi, err := de.Info()
		if err != nil || time.Since(fi.ModTime()) < lockAge {
			continue
		}
		p := filepath.Join(Dir(), "remote", de.Name())
		if !RemoteHeld(strings.TrimSuffix(de.Name(), ".lock")) {
			os.Remove(p)
		}
	}
}

// WriteLast records the folder's last remote conversation.
func WriteLast(root string, l Last) error {
	if l.At.IsZero() {
		l.At = time.Now()
	}
	return WriteJSON(lastPath(root), l)
}

// ReadLast is the folder's last remote conversation; false when there is
// none.
func ReadLast(root string) (Last, bool) {
	var l Last
	if readJSON(lastPath(root), &l) != nil || l.Log == "" {
		return l, false
	}
	return l, true
}

// Reg is this process's own entry, kept up to date: Set changes it and
// writes it at once, Update changes it and writes it at most once every 2
// seconds (Flush writes what waits).
type Reg struct {
	mu      sync.Mutex
	e       Entry
	path    string
	written time.Time
	dirty   bool
	gone    bool
}

// Register writes e as this process's entry (its PID, creation time,
// program and version are filled in) and returns the handle that keeps it.
func Register(e Entry, version string) (*Reg, error) {
	e.PID = os.Getpid()
	if c, err := CreatedOf(e.PID); err == nil {
		e.Created = c
	}
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		e.Exe = exe
	}
	e.Version = version
	if e.Started.IsZero() {
		e.Started = time.Now().UTC()
	}
	e.Updated = time.Now().UTC()
	r := &Reg{e: e, path: pathOf(e)}
	return r, r.write()
}

func (r *Reg) write() error {
	r.e.Updated = time.Now().UTC()
	r.written, r.dirty = time.Now(), false
	return WriteJSON(r.path, r.e)
}

// Entry is the entry as it stands.
func (r *Reg) Entry() Entry {
	if r == nil {
		return Entry{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.e
}

// Set changes the entry and writes it now.
func (r *Reg) Set(f func(e *Entry)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gone {
		return
	}
	f(&r.e)
	r.write()
}

// Update changes the entry, written at most once every 2 seconds.
func (r *Reg) Update(f func(e *Entry)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gone {
		return
	}
	before, _ := json.Marshal(r.e)
	f(&r.e)
	after, _ := json.Marshal(r.e)
	if string(before) != string(after) {
		r.dirty = true
	}
	if r.dirty && time.Since(r.written) >= 2*time.Second {
		r.write()
	}
}

// Flush writes a change Update held back.
func (r *Reg) Flush() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dirty && !r.gone {
		r.write()
	}
}

// Close removes the entry: the process is ending.
func (r *Reg) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.gone {
		r.gone = true
		os.Remove(r.path)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
