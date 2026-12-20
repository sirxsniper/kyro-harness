package bg

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// errNotKyro is a process whose program is not Kyro Code: it is never
// sent anything.
var errNotKyro = errors.New("not Kyro Code")

// ErrNotKyro reports that a process is not Kyro Code.
var ErrNotKyro = errNotKyro

// prove checks that process pid was created at created (when given) and
// runs Kyro Code, from its program file, which is read and never run. It
// gives Kyro Code's version.
func prove(pid int, created string) (string, error) {
	c, err := CreatedOf(pid)
	if err != nil {
		return "", err
	}
	if created != "" && c != created {
		return "", ErrNoProcess
	}
	img, err := ImageOf(pid)
	if err != nil {
		return "", err
	}
	v, ok := Identify(img)
	if !ok {
		return "", errNotKyro
	}
	return v, nil
}

// Prove is prove for the other packages.
func Prove(pid int, created string) (string, error) { return prove(pid, created) }

// Alive reports whether process pid still runs as the process created at
// created.
func Alive(pid int, created string) bool {
	c, err := CreatedOf(pid)
	return err == nil && c == created
}

// Target is a Kyro Code process kyro --kill or kyro stop looks at.
type Target struct {
	PID     int
	Created string
	Image   string // its program file, as shown
	Version string
	Entry   *Entry // its registry entry ("" kind: not registered)
	Leave   string // why it is left alone ("" when it is to be stopped)
	Err     error  // why it cannot be ended from here
}

// Kind is what the process is: a background session, a screen, a task,
// an RPC, an update, or "" for one not registered.
func (t Target) Kind() string {
	if t.Entry == nil {
		return ""
	}
	return t.Entry.Kind
}

// The reasons a process is left alone.
const (
	LeaveSelf     = "self"     // the Kyro Code that runs kyro --kill
	LeaveAncestor = "ancestor" // a Kyro Code whose tool ran it
	LeaveUpdate   = "update"   // an update or uninstall at work
	LeaveNotKyro  = "not Kyro Code"
)

// Survey finds the Kyro Code processes of this user: the registered ones
// and, where the system lists processes, every process whose program file
// is a known Kyro Code program or is named like one. Each is proved to be
// Kyro Code before it is a target; the rest that were looked at are listed
// as left alone, with why. scope, when set (KYRO_KILL_SCOPE, for tests),
// keeps only processes whose program file lies inside that folder. note
// says what could not be looked at.
func Survey(scope string) (targets []Target, note string) {
	sessions, procs := Clean()
	table, err := procTable()
	if err != nil {
		note = err.Error()
	}
	self := os.Getpid()
	ancestors := Ancestors(self, table)
	byPID := map[int]Entry{}
	for _, e := range append(append([]Entry{}, sessions...), procs...) {
		byPID[e.PID] = e
	}
	known := knownPrograms(append(sessions, procs...))
	seen := map[int]bool{}
	look := func(pid int, created, image, name string, perr error) {
		if seen[pid] || pid <= 0 {
			return
		}
		seen[pid] = true
		if image == "" {
			image = name // the process list's name, when the file cannot be read
		}
		t := Target{PID: pid, Created: created, Image: image}
		if e, ok := byPID[pid]; ok && (created == "" || e.Created == created) {
			e := e
			t.Entry = &e
			if t.Created == "" {
				t.Created = e.Created
			}
			if t.Image == "" {
				t.Image = e.Exe
			}
		}
		if scope != "" && !inside(t.Image, scope) {
			return
		}
		switch {
		case perr != nil && t.Entry == nil:
			if !errors.Is(perr, ErrNoProcess) {
				t.Err = perr
				t.Leave = perr.Error()
				targets = append(targets, t)
			}
			return
		}
		v, err := prove(pid, t.Created)
		switch {
		case errors.Is(err, errNotKyro):
			t.Leave = LeaveNotKyro
			targets = append(targets, t)
			return
		case errors.Is(err, ErrNoProcess):
			return
		case err != nil:
			t.Err = err
			t.Leave = err.Error()
			targets = append(targets, t)
			return
		}
		t.Version = v
		switch {
		case pid == self:
			t.Leave = LeaveSelf
		case ancestors[pid]:
			t.Leave = LeaveAncestor
		case t.Kind() == KindUpdate:
			t.Leave = LeaveUpdate
		}
		targets = append(targets, t)
	}
	for _, e := range append(append([]Entry{}, sessions...), procs...) {
		img := e.Exe
		if p, err := ImageOf(e.PID); err == nil && runtime.GOOS != "linux" {
			img = p
		}
		look(e.PID, e.Created, img, "", nil)
	}
	for _, p := range table {
		img := p.Image
		name := p.Name
		if img != "" {
			name = filepath.Base(img)
		}
		if !candidateName(name) && !isKnown(img, known) {
			continue
		}
		look(p.PID, p.Created, img, p.Name, p.Err)
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].PID < targets[j].PID })
	return targets, note
}

// knownPrograms are the program files known to be Kyro Code: this kyro,
// the installed one, and every registered entry's.
func knownPrograms(entries []Entry) []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		out = append(out, exe)
	}
	bin := "kyro"
	if runtime.GOOS == "windows" {
		bin = "kyro.exe"
	}
	out = append(out, config.Path("bin", bin))
	for _, e := range entries {
		out = append(out, e.Exe)
	}
	return out
}

func isKnown(img string, known []string) bool {
	for _, k := range known {
		if samePath(img, k) {
			return true
		}
	}
	return false
}

// Ancestors are the processes above pid, walked through the parents. Each
// parent must have been created before its child, so a parent PID that was
// reused by a later process is not followed.
func Ancestors(pid int, table []Proc) map[int]bool {
	byPID := map[int]Proc{}
	for _, p := range table {
		byPID[p.PID] = p
	}
	out := map[int]bool{}
	cur, ok := byPID[pid]
	if !ok {
		return out
	}
	for i := 0; i < 64; i++ {
		parent, ok := byPID[cur.PPID]
		if !ok || cur.PPID == cur.PID || out[parent.PID] {
			break
		}
		if !createdBefore(parent.Created, cur.Created) {
			break // the PID was reused after the child started
		}
		out[parent.PID] = true
		cur = parent
	}
	return out
}

// createdBefore compares two creation times as the system gives them.
func createdBefore(a, b string) bool {
	x, err1 := strconv.ParseUint(a, 10, 64)
	y, err2 := strconv.ParseUint(b, 10, 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return x <= y
}

// Result is how one target ended.
type Result struct {
	Target   Target
	Ended    bool
	Forced   bool          // ended by force after the wait
	Asked    bool          // it was asked to stop (it has a stop event or takes SIGTERM)
	Took     time.Duration // from the request to its end
	Err      error         // why it could not be ended
	Children []int         // programs it started that still run (never ended)
}

// StopOptions tune Stop.
type StopOptions struct {
	Timeout time.Duration // the graceful wait; 0: ask and never end by force
	NoForce bool
	By      string                // who asks, for the stop notes ("kyro stop", "kyro --kill")
	OnEnd   func(r Result)        // told of each one as it ends
	Table   func() ([]Proc, bool) // the process list, for the children left running (nil: the system's)
}

// Stop asks every target to stop at once, waits up to the timeout, then
// ends by force those still running, proving each one again just before.
// Only the proved processes are ended, never their children.
func Stop(targets []Target, o StopOptions) []Result {
	host, _ := os.Hostname()
	res := make([]Result, len(targets))
	start := time.Now()
	for i, t := range targets {
		res[i].Target = t
		if t.Entry != nil && t.Entry.ID != "" && t.Entry.Kind == KindRemote {
			WriteStopNote(t.Entry.ID, StopNote{By: o.By, PID: os.Getpid(), Host: host, At: time.Now()})
		}
		if err := requestStop(t.PID, t.Created); err == nil {
			res[i].Asked = true
		} else if !errors.Is(err, errCannotAsk) {
			if errors.Is(err, ErrNoProcess) {
				res[i].Ended, res[i].Took = true, 0
			}
		}
	}
	report := func(i int) {
		res[i].Ended = true
		res[i].Took = time.Since(start)
		if o.OnEnd != nil {
			o.OnEnd(res[i])
		}
	}
	for i := range res {
		if res[i].Ended && o.OnEnd != nil {
			o.OnEnd(res[i])
		}
	}
	deadline := start.Add(o.Timeout)
	for {
		left := 0
		for i := range res {
			if res[i].Ended {
				continue
			}
			if !Alive(res[i].Target.PID, res[i].Target.Created) {
				report(i)
				continue
			}
			left++
		}
		if left == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if o.Timeout > 0 && !o.NoForce {
		for i := range res {
			if res[i].Ended {
				continue
			}
			err := hardEnd(res[i].Target.PID, res[i].Target.Created)
			switch {
			case err == nil || errors.Is(err, ErrNoProcess):
				res[i].Forced = err == nil
				report(i)
			default:
				res[i].Err = err
			}
		}
	}
	// What the ended ones started still runs: listed, never ended.
	var table []Proc
	if o.Table != nil {
		table, _ = o.Table()
	} else {
		table, _ = procTable()
	}
	for i := range res {
		t := res[i].Target
		for _, p := range table {
			if p.PPID == t.PID && createdBefore(t.Created, p.Created) && p.PID != t.PID {
				res[i].Children = append(res[i].Children, p.PID)
			}
		}
	}
	for i := range res {
		if res[i].Ended && res[i].Target.Entry != nil {
			e := *res[i].Target.Entry
			if e.Kind == KindRemote {
				if _, err := ReadEnded(e.ID); err != nil {
					Gone(e)
				} else {
					Remove(e)
				}
			} else {
				Remove(e)
			}
		}
	}
	return res
}
