package bg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// errNotKyro is a process whose program is not Kyro Code: it is never
// sent anything.
var errNotKyro = errors.New("not Kyro Code")

// ErrNotKyro reports that a process is not Kyro Code.
var ErrNotKyro = errNotKyro

// prove checks that process pid was created at created (when given), runs
// as this user and runs Kyro Code, from its program file, which is read and
// never run. It gives Kyro Code's version.
func prove(pid int, created string) (string, error) {
	c, err := CreatedOf(pid)
	if err != nil {
		return "", err
	}
	if created != "" && c != created {
		return "", ErrNoProcess
	}
	if err := OwnedByMe(pid); err != nil {
		return "", err // another user's, whatever runs it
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

// stopFile is the file that asks process pid, created at created, to stop
// when its stop event cannot be reached (Windows, from another sign-in
// session of the same user). The creation time in its name keeps it to that
// one process.
func stopFile(pid int, created string) string {
	return filepath.Join(Dir(), "stop", strconv.Itoa(pid)+"."+created)
}

// askByFile writes process pid's stop file, once it is proved to be the
// Kyro Code created at created.
func askByFile(pid int, created string) error {
	if _, err := prove(pid, created); err != nil {
		return err
	}
	p := stopFile(pid, created)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, nil, 0o600)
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
			switch {
			case errors.Is(perr, ErrNoProcess):
				return
			case otherProgram(image):
				t.Leave = LeaveNotKyro // the engine and its helper, run as administrator
			default:
				t.Err = perr
				t.Leave = perr.Error()
			}
			targets = append(targets, t)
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

// otherProgram reports whether path is a program file that can be read and
// is not Kyro Code. One that cannot be read may be Kyro Code: false.
func otherProgram(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	f.Close()
	_, ok := Identify(path)
	return !ok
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
	Children []Proc        // programs it started that still run (never ended)
}

// ErrNotAsked is a process that could not be asked to stop, when Stop may
// not end one by force (--timeout 0).
var ErrNotAsked = errors.New("it cannot be asked to stop, and --timeout 0 never ends one by force")

// Descendants are the programs process pid (created at created) started,
// and the ones they started, that still run: each was created after its
// parent, so a parent PID taken by a later process is not followed. pid
// itself may have ended.
func Descendants(pid int, created string, table []Proc) []Proc {
	var out []Proc
	parents := map[int]string{pid: created}
	for {
		added := false
		for _, p := range table {
			pc, ok := parents[p.PPID]
			if !ok || p.PID == p.PPID {
				continue
			}
			if _, seen := parents[p.PID]; seen {
				continue
			}
			if !createdBefore(pc, p.Created) {
				continue
			}
			parents[p.PID] = p.Created
			out = append(out, p)
			added = true
		}
		if !added {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

// forcedEnd records how a background session ended when it had to be ended
// by force: it wrote nothing itself.
func forcedEnd(e Entry, by string, took time.Duration) {
	if by == "" {
		by = "another " + product.Name()
	}
	url := ""
	if e.Remote != nil {
		url = e.Remote.URL
	}
	why := fmt.Sprintf("Ended by force by %s after %d s: it did not stop when asked.", by, int(took.Round(time.Second)/time.Second))
	WriteEnded(e.ID, Ended{ID: e.ID, Why: why, By: "forced", At: time.Now(), Exit: -1,
		Conversation: e.Conversation.Log, Title: e.Conversation.Title, URL: url, Folder: e.Folder})
	Remove(e)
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
	table := func() []Proc {
		if o.Table != nil {
			t, _ := o.Table()
			return t
		}
		t, _ := procTable()
		return t
	}
	// What each started, looked at before it ends: on Linux and macOS the
	// programs a process leaves behind are given to another parent at once.
	before := table()
	started := make([][]Proc, len(targets))
	for i, t := range targets {
		started[i] = Descendants(t.PID, t.Created, before)
	}
	start := time.Now()
	for i, t := range targets {
		res[i].Target = t
		if t.Entry != nil && t.Entry.HasRun() {
			WriteStopNote(t.Entry.ID, StopNote{By: o.By, PID: os.Getpid(), Host: host, At: time.Now()})
		}
		err := requestStop(t.PID, t.Created)
		if errors.Is(err, errCannotAsk) && t.Entry != nil && runtime.GOOS == "windows" {
			// Registered, so v0.1.69 or later: its stop event is out of
			// reach (another sign-in session), and it reads its stop file.
			err = askByFile(t.PID, t.Created)
		}
		if err == nil {
			res[i].Asked = true
		} else if errors.Is(err, ErrNoProcess) {
			res[i].Ended, res[i].Took = true, 0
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
	// The wait: up to the timeout, or with no force for as long as the ones
	// asked take (--timeout 0). One that cannot be asked, with no force,
	// is not waited for: nothing would end it.
	force := o.Timeout > 0 && !o.NoForce
	deadline := start.Add(o.Timeout)
	for i := range res {
		if !force && !res[i].Ended && !res[i].Asked {
			res[i].Err = ErrNotAsked
		}
	}
	for {
		left := 0
		for i := range res {
			if res[i].Ended || res[i].Err != nil {
				continue
			}
			if !Alive(res[i].Target.PID, res[i].Target.Created) {
				report(i)
				continue
			}
			left++
		}
		if left == 0 || force && time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if force {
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
	// What the ended ones started still runs: listed, never ended. Those
	// seen before the stop that still run, and those whose parent is still
	// one of them now (Windows keeps the parent's PID).
	after := table()
	for i := range res {
		seen := map[int]bool{}
		for _, p := range started[i] {
			if p.Created != "" && Alive(p.PID, p.Created) {
				res[i].Children = append(res[i].Children, p)
				seen[p.PID] = true
			}
		}
		for _, p := range Descendants(res[i].Target.PID, res[i].Target.Created, after) {
			if !seen[p.PID] {
				res[i].Children = append(res[i].Children, p)
			}
		}
		sort.Slice(res[i].Children, func(a, b int) bool { return res[i].Children[a].PID < res[i].Children[b].PID })
	}
	for i := range res {
		if res[i].Ended && res[i].Target.Entry != nil {
			e := *res[i].Target.Entry
			if e.HasRun() {
				if _, err := ReadEnded(e.ID); err == nil {
					Remove(e)
				} else if res[i].Forced {
					forcedEnd(e, o.By, res[i].Took)
				} else {
					Gone(e)
				}
			} else {
				Remove(e)
			}
		}
	}
	return res
}
