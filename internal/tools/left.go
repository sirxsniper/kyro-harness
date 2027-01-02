package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// Jobs left running. A Kyro Code asked to stop (SIGTERM: kyro --kill, kyro
// stop, a program that drives kyro --rpc) leaves the shell jobs it started
// running (LeaveRunning), and writes them to its project's left file
// (SetLeftFile): run/left/<project>.json in Kyro's folder, or, for a program
// that keeps each conversation in a folder of its own (--session-dir: one
// console chat of the kyro-agent service), run/left/<project>.session-<hash
// of the folder>.json, so a job stays the chat's that started it and
// another chat in the same folder never lists or stops it (LeftFileFor). A
// later Kyro Code in the same project (and session folder) takes those that
// still run into its own background
// work (TakeLeftJobs): the jobs tool lists them as left by an earlier
// session and reads their logs, they count as its own for the stop check,
// so it may stop them, and their logs are kept from the scratch sweep. It
// never stops one at its own end: it did not start it, so it stays in the
// file for the next one. A job is its process group, with the processes it
// had when it was left: one of those must still run in the group for the
// job to be taken, so a process id used again by another program is never
// taken for it. The file is locked while it is read or written. The
// scratch sweep keeps the logs of every left file of the project, each
// session folder's too, as all of them share its scratch folder. Windows
// holds a command's processes in a job object that a later process cannot
// take: there, nothing is written or taken.

var (
	leftMu   sync.Mutex
	leftPath string
)

// SetLeftFile names the project's left file ("" for none: nothing is
// written or taken).
func SetLeftFile(path string) {
	leftMu.Lock()
	leftPath = path
	leftMu.Unlock()
}

// LeftFileFor is the left file of the project slug in dir (Kyro's
// run/left): <slug>.json, or with sessionDir (--session-dir)
// <slug>.session-<12 hex of the folder's SHA-256>.json.
func LeftFileFor(dir, slug, sessionDir string) string {
	if sessionDir == "" {
		return filepath.Join(dir, slug+".json")
	}
	h := sha256.Sum256([]byte(filepath.Clean(sessionDir)))
	return filepath.Join(dir, slug+".session-"+hex.EncodeToString(h[:6])+".json")
}

// projectLeftFiles are the left files of the project whose left file is
// path: its own and every session folder's (LeftFileFor).
func projectLeftFiles(path string) []string {
	dir, base := filepath.Dir(path), strings.TrimSuffix(filepath.Base(path), ".json")
	if i := strings.Index(base, ".session-"); i >= 0 {
		base = base[:i]
	}
	out := []string{filepath.Join(dir, base+".json")}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasPrefix(n, base+".session-") && strings.HasSuffix(n, ".json") {
			out = append(out, filepath.Join(dir, n))
		}
	}
	return out
}

func leftFile() string {
	leftMu.Lock()
	defer leftMu.Unlock()
	if runtime.GOOS == "windows" {
		return ""
	}
	return leftPath
}

// leftJob is one job in the left file.
type leftJob struct {
	PGID    int        `json:"pgid"`    // its process group: its command's own process id
	Created string     `json:"created"` // when its command began, as the system says it
	Started time.Time  `json:"started"`
	Label   string     `json:"label"`
	Command string     `json:"command"`
	Log     string     `json:"log,omitempty"`
	Ports   []int      `json:"ports,omitempty"`
	Procs   []leftProc `json:"procs"` // its processes when it was left
}

type leftProc struct {
	PID     int    `json:"pid"`
	Created string `json:"created"`
}

type leftRecord struct {
	Jobs []leftJob `json:"jobs"`
}

// lockLeft holds the left file's lock (path.lock) until the returned
// function is called; ok is false when it could not be had within 3 s.
func lockLeft(path string) (unlock func(), ok bool) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return func() {}, false
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, false
	}
	for i := 0; ; i++ {
		got, err := flock.Lock(f)
		if err != nil || !got && i >= 150 {
			f.Close()
			return func() {}, false
		}
		if got {
			return func() { flock.Unlock(f); f.Close() }, true
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readLeft(path string) []leftJob {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var r leftRecord
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return r.Jobs
}

func writeLeft(path string, jobs []leftJob) error {
	if len(jobs) == 0 {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	b, err := json.MarshalIndent(leftRecord{Jobs: jobs}, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// leftMembers is what a later Kyro Code knows of a job it took over: the
// processes of its group it has seen. The group runs on while one of them
// does (and what they start joins them); once none does, it has ended,
// even if its number is used again by another group.
type leftMembers struct {
	mu    sync.Mutex
	known map[int]string // pid: created
}

func newLeftMembers(procs []leftProc) *leftMembers {
	m := &leftMembers{known: map[int]string{}}
	for _, p := range procs {
		m.known[p.PID] = p.Created
	}
	return m
}

// procs are the group's processes now, or nil once none of those it knew
// runs.
func (m *leftMembers) procs(pgid int, created string) []bg.Running {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.known) == 0 {
		return nil
	}
	ps := bg.GroupProcs(pgid, created)
	still := false
	for _, p := range ps {
		if c, ok := m.known[p.PID]; ok && c == p.Created {
			still = true
			break
		}
	}
	if !still {
		m.known = nil
		return nil
	}
	m.known = make(map[int]string, len(ps))
	for _, p := range ps {
		m.known[p.PID] = p.Created
	}
	return ps
}

// stillRuns reports whether a job in the left file still runs: one of the
// processes it had runs in its group.
func (j leftJob) stillRuns() bool {
	return len(newLeftMembers(j.Procs).procs(j.PGID, j.Created)) > 0
}

// saveLeftJobs writes the shell jobs this process leaves running to the
// left file, beside those already there that still run.
func saveLeftJobs() {
	path := leftFile()
	if path == "" {
		return
	}
	allMu.Lock()
	list := append([]*Background(nil), all...)
	allMu.Unlock()
	var mine []leftJob
	for _, b := range list {
		mine = append(mine, b.leavingJobs()...)
	}
	unlock, ok := lockLeft(path)
	defer unlock()
	if !ok {
		return
	}
	var out []leftJob
	seen := map[int]bool{}
	for _, j := range mine {
		seen[j.PGID] = true
		out = append(out, j)
	}
	for _, j := range readLeft(path) {
		if !seen[j.PGID] && j.stillRuns() {
			seen[j.PGID] = true
			out = append(out, j)
		}
	}
	writeLeft(path, out)
}

// leavingJobs are the registry's shell jobs that run, as the left file
// keeps them.
func (b *Background) leavingJobs() []leftJob {
	b.mu.Lock()
	var items []*bgItem
	for _, it := range b.items {
		if it.Kind == KindShell && it.Running && it.group.held() {
			items = append(items, it)
		}
	}
	b.mu.Unlock()
	var out []leftJob
	for _, it := range items {
		procs := it.group.left()
		if len(procs) == 0 {
			continue
		}
		b.mu.Lock()
		j := leftJob{PGID: it.group.pid, Created: it.group.created, Started: it.Started, Label: it.Label, Command: it.Command, Log: it.Log, Ports: append([]int(nil), it.Ports...)}
		b.mu.Unlock()
		for _, p := range procs {
			j.Procs = append(j.Procs, leftProc{PID: p.PID, Created: p.Created})
		}
		out = append(out, j)
	}
	return out
}

// TakeLeftJobs takes the jobs an earlier Kyro Code in this project left
// running, those that still run, into b as shell jobs of its own, and
// returns them. The left file keeps them, less those that ended.
func TakeLeftJobs(b *Background) []BackgroundItem {
	path := leftFile()
	if path == "" || b == nil {
		return nil
	}
	unlock, ok := lockLeft(path)
	if !ok {
		unlock()
		return nil
	}
	jobs := readLeft(path)
	var runs []leftJob
	for _, j := range jobs {
		if j.stillRuns() {
			runs = append(runs, j)
		}
	}
	if len(runs) != len(jobs) {
		writeLeft(path, runs)
	}
	unlock()
	var out []BackgroundItem
	for _, j := range runs {
		if it, ok := b.takeLeft(j); ok {
			out = append(out, it)
		}
	}
	return out
}

// takeLeft makes a job of j; false when b holds its group already.
func (b *Background) takeLeft(j leftJob) (BackgroundItem, bool) {
	b.mu.Lock()
	for _, it := range b.items {
		if it.Running && it.group != nil && it.group.pid == j.PGID {
			b.mu.Unlock()
			return BackgroundItem{}, false
		}
	}
	b.mu.Unlock()
	g := &procGroup{pid: j.PGID, created: j.Created, taken: newLeftMembers(j.Procs)}
	procs := g.left()
	if len(procs) == 0 {
		return BackgroundItem{}, false
	}
	pid := named(procs, nil)[0].PID
	it := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Label: j.Label, Command: j.Command, PID: pid, Log: j.Log,
		Ports: append([]int(nil), j.Ports...), Procs: procNames(procs, nil), Left: true}, group: g, cmdDone: true}
	b.add(it)
	b.mu.Lock()
	if !j.Started.IsZero() {
		it.Started = j.Started
	}
	snap := b.snapshot(it)
	b.mu.Unlock()
	bg.TakeGroup(j.PGID, j.Created)
	b.tell(snap, fmt.Sprintf("Background job %d (%s) left running by an earlier session: yours to read and stop", snap.ID, firstLine(snap.Label, 60)))
	go func() {
		g.waitGone()
		bg.DropGroup(j.PGID)
		b.finish(it, "ended", "", 0)
	}()
	return snap, true
}

// leftLogs are the logs of the jobs in the project's left files (each
// session folder's too: they share the scratch folder), which the scratch
// sweep keeps however old they are. nil when one cannot be read: then the
// sweep keeps every log.
func leftLogs() (map[string]bool, bool) {
	path := leftFile()
	if path == "" {
		return nil, true
	}
	out := map[string]bool{}
	for _, p := range projectLeftFiles(path) {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			continue
		}
		unlock, ok := lockLeft(p)
		if !ok {
			unlock()
			return nil, false
		}
		for _, j := range readLeft(p) {
			if j.Log != "" {
				out[filepath.Clean(j.Log)] = true
			}
		}
		unlock()
	}
	return out, true
}
