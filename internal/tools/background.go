package tools

import (
	"context"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
)

// Kinds of background work.
const (
	KindShell = "shell" // a command started with is_background
	KindAgent = "agent" // a subagent started with background
)

// BackgroundItem is one piece of work running beside the conversation, as it
// is at the moment it was read. Shell jobs and background agents share one
// numbering: job 1, agent 2, job 3.
type BackgroundItem struct {
	ID      int
	Kind    string // KindShell or KindAgent
	Label   string // the command's first line, or "reviewer: <first line of the task>"
	Owner   string // "" when the main agent started it, else the subagent's role
	OwnerID string // the one subagent that started it ("builder#3"): its own to manage, stopped when it ends
	Started time.Time
	Ended   time.Time // zero while it runs
	Running bool
	State   string // running, exited N, finished, failed, stopped
	// StoppedBy says who stopped it: "the user", "you" (the model) or "Kyro".
	StoppedBy string

	// Agents
	Role  string
	Phase string // the workflow phase it was started in ("" outside a workflow)
	// Inline: the main agent waits for it and its steps show in the
	// conversation; its report comes back as the agent tool's result, so
	// its end needs no line or note of its own.
	Inline   bool
	Activity string   // the tool call it is running now ("" between calls)
	Tools    int      // tool calls made so far
	Recent   []string // its latest tool calls, oldest first (at most 8)
	Report   string   // the final report, or why it failed
	Task     string   // the brief it was given
	// Acts are its latest tool calls with their outcomes, oldest first, a
	// few words each ("read index.html, 1240 lines"), at most maxActs.
	Acts []string
	// Files are the files it changed, in the order it first changed each,
	// with the lines added and removed.
	Files []FileCount
	// Words are the last words it wrote: its latest reply, or its
	// reasoning when that step wrote no reply (the end of it at most).
	Words string
	// Began is when an agent began its work, once it had its turn among
	// the helpers and its seat on its model's server (zero until then).
	// The time before it was spent waiting.
	Began time.Time

	// ActivityShown is Activity as the screen draws it, where that differs:
	// a path outside the project with the home folder as ~.
	ActivityShown string

	// Shell jobs
	Command string
	PID     int
	Log     string   // the file its output goes to ("" for what a command left running: not kept)
	Exit    int      // exit code once it has ended
	Tail    []string // its last output lines (at most 5)
	Ports   []int    // the ports its processes listen on, as last looked at
	// Procs names the processes that outlived the command that started
	// them, a server started with & or nohup: they are the job now ("" for
	// none).
	Procs string
	// Left: an earlier Kyro Code in this project left it running when it
	// was asked to stop, and this one took it over (TakeLeftJobs). It is
	// never stopped at this one's end.
	Left bool
}

// Name is how the item is called on screen and to the model: "job 3", "agent 4".
func (it BackgroundItem) Name() string {
	if it.Kind == KindAgent {
		return fmt.Sprintf("agent %d", it.ID)
	}
	return fmt.Sprintf("job %d", it.ID)
}

// Age is how long it ran, or has been running.
func (it BackgroundItem) Age() time.Duration {
	if it.Ended.IsZero() {
		return time.Since(it.Started)
	}
	return it.Ended.Sub(it.Started)
}

// ScreenActivity is what an agent is doing as the screen draws it.
func (it BackgroundItem) ScreenActivity() string {
	if it.ActivityShown != "" {
		return it.ActivityShown
	}
	return it.Activity
}

// Line describes the item in one line: name, state and age, label, and
// what an agent is doing.
func (it BackgroundItem) Line() string { return it.line(it.Activity) }

// ScreenLine is Line as the screen draws it.
func (it BackgroundItem) ScreenLine() string { return it.line(it.ScreenActivity()) }

func (it BackgroundItem) line(activity string) string {
	st := "running " + Took(it.Age())
	if !it.Running {
		st = it.State + " after " + Took(it.Age())
	}
	s := it.Name() + " · " + st
	if it.Kind == KindAgent {
		s += fmt.Sprintf(" · %d tool calls", it.Tools)
	}
	s += " · " + it.Label
	if it.Left {
		s += " · left by an earlier session"
	}
	if l := it.Listens(); it.Running && l != "" {
		s += " · " + l
	}
	if it.Kind == KindAgent && it.Running && activity != "" {
		s += " · now: " + activity
	}
	if it.Owner != "" {
		s += " · started by the " + it.Owner
	}
	return s
}

// Listens is the ports a shell job listens on, in words: "port 8080" ("" for
// none known).
func (it BackgroundItem) Listens() string {
	if len(it.Ports) == 0 {
		return ""
	}
	return portWords(it.Ports)
}

// Took writes a duration short, the same everywhere: "0.4s" under ten
// seconds, then "41s", "2m 58s" (or "2m"), "1h 4m" (or "1h").
func Took(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if r := d.Round(100 * time.Millisecond); r < 10*time.Second {
		return fmt.Sprintf("%.1fs", r.Seconds())
	}
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		m, s := int(d.Minutes()), int(d.Seconds())%60
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm %ds", m, s)
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

// Tokens writes a token count briefly, the same everywhere: 950, 4.2k,
// 22k, 1.2M.
func Tokens(n int) string {
	switch {
	case n >= 999_500:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 9_950: // 9,950 and up would read "10.0k"
		return strconv.Itoa((n+500)/1000) + "k"
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(n)
}

// Background is the registry of one conversation's background work. It is
// safe for use from several goroutines.
type Background struct {
	mu     sync.Mutex
	items  []*bgItem // in id order
	next   int
	ended  []*bgItem // in the order they ended
	notify func(BackgroundItem, string)
	listed bool // registered for StopAllJobs
}

// FileCount is a file an agent changed and the lines it added and removed.
type FileCount struct {
	Path           string
	Added, Removed int
}

type bgItem struct {
	BackgroundItem
	// An agent's latest words, kept here and read into Words: said is its
	// reply, thought its reasoning, both of the latest step that wrote.
	said, thought string
	wordsOld      bool // a tool call came since: the next words start afresh
	// live reads its tokens and its own task list as they are now.
	live     func() (int64, []Todo)
	cmd      *exec.Cmd
	group    *procGroup // a shell job's processes (nil where none is held)
	cmdDone  bool       // its command has ended: what runs is what it left
	cancel   context.CancelFunc
	done     chan struct{}
	stopping string    // who asked it to stop ("" = nobody)
	seen     bool      // the model has read how it ended: no note needed
	noted    bool      // a note about its end was taken
	tailSize int64     // log size the tail was read at
	tailAt   time.Time // when it was read
}

var (
	allMu sync.Mutex
	all   []*Background
	// fallback serves tools run without a registry of their own (tests).
	fallback = NewBackground()
)

// NewBackground makes an empty registry.
func NewBackground() *Background { return &Background{next: 1} }

// SetNotify sets the function told about every start, change of activity
// and end, with a line worth showing for starts and ends ("" otherwise).
// It is called without the registry's lock held.
func (b *Background) SetNotify(f func(it BackgroundItem, line string)) {
	b.mu.Lock()
	b.notify = f
	b.mu.Unlock()
}

// reserve takes the next id for an item about to start.
func (b *Background) reserve() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	return b.next - 1
}

// add registers a new item, giving it the next id unless it has one.
func (b *Background) add(it *bgItem) {
	b.mu.Lock()
	if it.ID == 0 {
		it.ID = b.next
		b.next++
	}
	it.Started = time.Now()
	it.Running = true
	it.State = "running"
	it.done = make(chan struct{})
	b.items = append(b.items, it)
	listed := b.listed
	b.listed = true
	b.mu.Unlock()
	if !listed {
		allMu.Lock()
		all = append(all, b)
		allMu.Unlock()
	}
}

func (b *Background) tell(it BackgroundItem, line string) {
	b.mu.Lock()
	f := b.notify
	b.mu.Unlock()
	if f != nil {
		f(it, line)
	}
}

// snapshot copies an item; the caller holds b.mu.
func (b *Background) snapshot(it *bgItem) BackgroundItem {
	// A job's last lines are read again at most once a second: the screen
	// asks many times a second, for every job of the session.
	stale := it.tailAt.IsZero() || it.Running && time.Since(it.tailAt) > time.Second || !it.Running && it.tailAt.Before(it.Ended)
	if it.Kind == KindShell && stale {
		it.tailAt = time.Now()
		if fi, err := os.Stat(it.Log); err == nil && fi.Size() != it.tailSize {
			it.tailSize = fi.Size()
			it.Tail = lastLines(it.Log, 5, 4096)
		}
	}
	c := it.BackgroundItem
	c.Recent = append([]string(nil), it.Recent...)
	c.Tail = append([]string(nil), it.Tail...)
	c.Acts = append([]string(nil), it.Acts...)
	c.Files = append([]FileCount(nil), it.Files...)
	c.Words = it.said
	if strings.TrimSpace(c.Words) == "" {
		c.Words = it.thought
	}
	return c
}

func (b *Background) find(id int) *bgItem {
	for _, it := range b.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// List returns every item of this session, oldest first.
func (b *Background) List() []BackgroundItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]BackgroundItem, 0, len(b.items))
	for _, it := range b.items {
		out = append(out, b.snapshot(it))
	}
	return out
}

// Get returns one item.
func (b *Background) Get(id int) (BackgroundItem, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.find(id)
	if it == nil {
		return BackgroundItem{}, false
	}
	return b.snapshot(it), true
}

// finish records the end of an item and tells the screen.
func (b *Background) finish(it *bgItem, state, report string, exit int) {
	b.mu.Lock()
	it.Running = false
	it.Ended = time.Now()
	it.Exit = exit
	it.Activity, it.ActivityShown = "", ""
	it.live = nil // what it holds (an agent's whole conversation) is not kept for the session
	if it.stopping != "" {
		state = "stopped"
		it.StoppedBy = it.stopping
	}
	it.State = state
	if report != "" {
		it.Report = report
	}
	b.ended = append(b.ended, it)
	snap := b.snapshot(it)
	b.mu.Unlock()
	close(it.done)
	b.tell(snap, EndLine(snap))
}

// EndLine is the short line for the screen when an item ends.
func EndLine(it BackgroundItem) string {
	switch it.Kind {
	case KindAgent:
		return fmt.Sprintf("Agent %d (%s) %s after %s", it.ID, it.Role, it.State, Took(it.Age()))
	}
	return fmt.Sprintf("Background job %d (%s) %s after %s", it.ID, firstLine(it.Label, 60), it.State, Took(it.Age()))
}

// Wait waits until the item ends, the timeout passes or ctx is done, and
// reports whether it ended.
func (b *Background) Wait(ctx context.Context, id int, timeout time.Duration) (BackgroundItem, bool, error) {
	b.mu.Lock()
	it := b.find(id)
	b.mu.Unlock()
	if it == nil {
		return BackgroundItem{}, false, fmt.Errorf("there is no job or agent %d", id)
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-it.done:
	case <-t.C:
	case <-ctx.Done():
		return BackgroundItem{}, false, ctx.Err()
	}
	got, _ := b.Get(id)
	return got, !got.Running, nil
}

// Stop stops one item; by says who asked ("the user", "you"). It returns at
// once; the item ends shortly after.
func (b *Background) Stop(id int, by string) (BackgroundItem, error) {
	b.mu.Lock()
	it := b.find(id)
	if it == nil {
		b.mu.Unlock()
		return BackgroundItem{}, fmt.Errorf("there is no job or agent %d", id)
	}
	if !it.Running {
		snap := b.snapshot(it)
		b.mu.Unlock()
		return snap, nil
	}
	if it.stopping == "" {
		it.stopping = by
	}
	cmd, cancel, g, cmdDone := it.cmd, it.cancel, it.group, it.cmdDone
	snap := b.snapshot(it)
	b.mu.Unlock()
	switch {
	case g.held():
		g.kill() // the command and all it started, also what outlived it
	case cmd != nil && !cmdDone:
		killGroup(cmd)
	}
	if cancel != nil {
		cancel()
	}
	return snap, nil
}

// StopAll stops everything still running and waits a few seconds in all
// for it to end: an agent ends the command it runs as it stops, and a
// process that exits first leaves that command running.
func (b *Background) StopAll() {
	var stopped []int
	for _, it := range b.List() {
		if it.Running && !it.Left { // a job an earlier Kyro Code left is not this one's to end
			b.Stop(it.ID, "Kyro")
			stopped = append(stopped, it.ID)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, id := range stopped {
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		b.Wait(context.Background(), id, left)
	}
}

// StopOwned stops the shell jobs the subagent ownerID started that still
// run, with by as the reason, and returns them as they ended (each is
// waited for a few seconds at most).
func (b *Background) StopOwned(ownerID, by string) []BackgroundItem {
	if ownerID == "" {
		return nil
	}
	var out []BackgroundItem
	for _, it := range b.List() {
		if it.Kind == KindShell && it.OwnerID == ownerID && it.Running {
			b.Stop(it.ID, by)
			got, _, _ := b.Wait(context.Background(), it.ID, 5*time.Second)
			out = append(out, got)
		}
	}
	return out
}

// StopShells stops every shell job still running, the subagents' too and
// what commands left running, with by as the reason, and returns them as
// they ended (each is waited for a few seconds at most): what a headless
// run started is not left behind when it ends.
func (b *Background) StopShells(by string) []BackgroundItem {
	if b == nil {
		return nil
	}
	b.LearnPorts()
	var stopped []BackgroundItem
	for _, it := range b.List() {
		if it.Kind == KindShell && it.Running && !it.Left {
			b.Stop(it.ID, by)
			stopped = append(stopped, it)
		}
	}
	for i, it := range stopped {
		got, _, _ := b.Wait(context.Background(), it.ID, 5*time.Second)
		got.Ports = it.Ports
		stopped[i] = got
		b.MarkSeen(it.ID)
	}
	return stopped
}

// StoppedLine says what StopShells stopped: "job 3 (php -S
// localhost:8000 -t ., port 8000)" each ("" for nothing).
func StoppedLine(items []BackgroundItem) string {
	var parts []string
	for _, it := range items {
		s := it.Name() + " (" + firstLine(it.Label, 60)
		if len(it.Ports) > 0 {
			s += ", " + portWords(it.Ports)
		}
		parts = append(parts, s+")")
	}
	return strings.Join(parts, ", ")
}

// jobProcs is a running shell job with the processes it runs now.
type jobProcs struct {
	it    BackgroundItem
	procs []bg.Running
}

// shellProcs are the shell jobs that run, each with its processes.
func (b *Background) shellProcs() []jobProcs {
	b.mu.Lock()
	var out []jobProcs
	var groups []*procGroup
	for _, it := range b.items {
		if it.Kind == KindShell && it.Running && it.group != nil {
			out = append(out, jobProcs{it: b.snapshot(it)})
			groups = append(groups, it.group)
		}
	}
	b.mu.Unlock()
	for i, g := range groups {
		out[i].procs = g.left()
	}
	return out
}

// LearnPorts looks again at the ports the running shell jobs listen on:
// a server may take a while to start listening.
func (b *Background) LearnPorts() {
	if b == nil {
		return
	}
	jobs := b.shellProcs()
	var all []bg.Running
	for _, j := range jobs {
		all = append(all, j.procs...)
	}
	if len(all) == 0 {
		return
	}
	byPID := portsOf(all) // the system is asked once for every job
	for _, j := range jobs {
		mine := map[int][]int{}
		for _, p := range j.procs {
			mine[p.PID] = byPID[p.PID]
		}
		b.mu.Lock()
		if it := b.find(j.it.ID); it != nil && it.Running {
			it.Ports = allPorts(mine)
		}
		b.mu.Unlock()
	}
}

// adopt takes what a command left running when it ended in as a shell
// job of its own; it ends when the last of its processes does.
func (b *Background) adopt(env *Env, g *procGroup, command string, left []bg.Running, ports map[int][]int) BackgroundItem {
	it := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Label: firstLine(command, 100), Owner: env.Sub, OwnerID: env.Owner,
		Command: command, PID: named(left, ports)[0].PID, Ports: allPorts(ports), Procs: procNames(left, ports)}, group: g, cmdDone: true}
	b.add(it)
	b.mu.Lock()
	snap := b.snapshot(it)
	b.mu.Unlock()
	b.tell(snap, fmt.Sprintf("Background job %d: %s, left running by %s", snap.ID, snap.Procs, firstLine(snap.Label, 60)))
	go func() {
		g.waitGone()
		g.release()
		b.finish(it, "ended", "", 0)
	}()
	return snap
}

// Detach marks an agent the main agent stopped waiting for: it goes on in
// the background, and its end is shown and told like any background work.
func (b *Background) Detach(id int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if it := b.find(id); it != nil {
		it.Inline = false
	}
}

// WaitFor waits until the item ends ("ended"), timeout passes ("timeout",
// never when timeout is 0), or signal is closed ("signal": the user wrote).
func (b *Background) WaitFor(ctx context.Context, id int, timeout time.Duration, signal <-chan struct{}) (BackgroundItem, string, error) {
	b.mu.Lock()
	it := b.find(id)
	b.mu.Unlock()
	if it == nil {
		return BackgroundItem{}, "", fmt.Errorf("there is no job or agent %d", id)
	}
	var tc <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		tc = t.C
	}
	why := "ended"
	select {
	case <-it.done:
	case <-tc:
		why = "timeout"
	case <-signal:
		why = "signal"
	case <-ctx.Done():
		return BackgroundItem{}, "", ctx.Err()
	}
	got, _ := b.Get(id)
	if why != "ended" && !got.Running {
		why = "ended" // it ended at the same moment
	}
	return got, why, nil
}

// WaitUntil is WaitFor that also returns ("ready") as soon as ready, when
// given, reports true; it is asked every quarter of a second.
func (b *Background) WaitUntil(ctx context.Context, id int, timeout time.Duration, signal <-chan struct{}, ready func() bool) (BackgroundItem, string, error) {
	if ready == nil {
		return b.WaitFor(ctx, id, timeout, signal)
	}
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	readyCh := make(chan struct{})
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			if ready() {
				close(readyCh)
				return
			}
			select {
			case <-wctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	merged := make(chan struct{})
	go func() {
		select {
		case <-readyCh:
		case <-signal:
		case <-wctx.Done():
			return
		}
		close(merged)
	}()
	got, why, err := b.WaitFor(wctx, id, timeout, merged)
	if why == "signal" {
		select {
		case <-readyCh:
			why = "ready"
		default:
		}
	}
	return got, why, err
}

// readyCheck is the test jobs wait makes for until and url (nil for none).
func readyCheck(it BackgroundItem, until, url string) func() bool {
	if until == "" && url == "" {
		return nil
	}
	return func() bool {
		if until != "" && it.Log != "" {
			for _, l := range lastLines(it.Log, 200, 64<<10) {
				if strings.Contains(l, until) {
					return true
				}
			}
		}
		return url != "" && urlAnswers(url)
	}
}

// localURL reports an http address on this machine.
func localURL(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// urlAnswers reports whether a local address answers at all: any status
// counts, since a server that says 404 is up.
func urlAnswers(raw string) bool {
	c := http.Client{Timeout: time.Second}
	resp, err := c.Get(raw)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// MarkSeen notes that the model has read how an item ended, so no note
// about it is needed.
func (b *Background) MarkSeen(id int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if it := b.find(id); it != nil && !it.Running {
		it.seen = true
	}
}

// Forget silences every item started so far: a new conversation is not told
// about work the old one started.
func (b *Background) Forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, it := range b.items {
		it.seen = true
		it.noted = true
	}
}

// HasEnded reports whether work the main agent started has ended without
// the model having been told.
func (b *Background) HasEnded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, it := range b.ended {
		if it.Owner == "" && !it.seen && !it.noted {
			return true
		}
	}
	return false
}

// HasEndedOnItsOwn is HasEnded without what the user stopped: work worth
// waking the main agent for.
func (b *Background) HasEndedOnItsOwn() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, it := range b.ended {
		if it.Owner == "" && !it.seen && !it.noted && it.StoppedBy != "the user" {
			return true
		}
	}
	return false
}

// TakeEnded returns the work the main agent started that has ended since
// the last call, without what the model has already read, in the order it
// ended.
func (b *Background) TakeEnded() []BackgroundItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []BackgroundItem
	for _, it := range b.ended {
		if it.Owner == "" && !it.seen && !it.noted {
			it.noted = true
			out = append(out, b.snapshot(it))
		}
	}
	b.ended = nil
	return out
}

// RunningAgents lists the background agents the main agent started that
// are still running.
func (b *Background) RunningAgents() []BackgroundItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []BackgroundItem
	for _, it := range b.items {
		if it.Kind == KindAgent && it.Owner == "" && it.Running {
			out = append(out, b.snapshot(it))
		}
	}
	return out
}

// StopAllJobs stops all background work of every conversation (called when
// Kyro exits), unless this process leaves what it started running
// (LeaveRunning): then the jobs run on.
func StopAllJobs() {
	if Leaving() {
		saveLeftJobs() // a later Kyro Code in the project takes them over
		return
	}
	allMu.Lock()
	list := append([]*Background(nil), all...)
	allMu.Unlock()
	for _, b := range list {
		b.StopAll()
	}
}

// ---- shell jobs ---------------------------------------------------------------

// StartShell starts a command in the background, its output going to a log
// file in tmp; owner is "" for the main agent or the subagent's role.
func (b *Background) StartShell(shell, dir, command, tmp, owner string, secrets ...*Secrets) (BackgroundItem, error) {
	var kept *Secrets
	if len(secrets) > 0 {
		kept = secrets[0]
	}
	return b.StartJob(JobStart{Shell: shell, Dir: dir, Command: command, Tmp: tmp, Owner: owner, Secrets: kept})
}

// JobStart describes a shell job about to start.
type JobStart struct {
	Shell, Dir, Command string
	Root                string // the project root, where a stray nul file is looked for too
	Tmp                 string // Kyro's temporary folder: the log goes there
	Owner               string // "" for the main agent, else the subagent's role
	OwnerID             string // the one subagent that starts it ("" for the main agent)
	Secrets             *Secrets
	Sandbox             *sandbox.Box // holds it to the folders it may write to (nil: none)
	// Explain reads the end of a failed job's output and gives a line for
	// its log, "" for none (nil: never).
	Explain func(output string) string
	Env     []string // more of the environment, on top of what every command gets
}

// StartJob is StartShell for a job described in full.
func (b *Background) StartJob(j JobStart) (BackgroundItem, error) {
	shell, dir, command, tmp, owner := j.Shell, j.Dir, j.Command, j.Tmp, j.Owner
	if tmp == "" {
		tmp = os.TempDir()
	}
	os.MkdirAll(tmp, 0o700)
	id := b.reserve()
	lf, err := os.CreateTemp(tmp, fmt.Sprintf("job-%d-*.log", id))
	if err != nil {
		return BackgroundItem{}, fmt.Errorf("cannot create the job log: %v", err)
	}
	cmd := shellCmd(context.Background(), shell, command)
	cmd.Dir = dir
	scratch := filepath.Join(tmp, "scratch")
	os.MkdirAll(scratch, 0o700)
	cmd.Env = commandEnv(scratch, j.Secrets, command, j.Env...)
	// The file itself, not a pipe: a server the command leaves behind keeps
	// writing to the log after the shell has gone.
	cmd.Stdout, cmd.Stderr = lf, lf
	setProcGroup(cmd)
	j.Sandbox.Wrap(cmd)
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(dir, j.Root)
	}
	g, err := startGroup(cmd)
	if err != nil {
		lf.Close()
		os.Remove(lf.Name())
		return BackgroundItem{}, fmt.Errorf("cannot start the job: %v", err)
	}
	it := &bgItem{BackgroundItem: BackgroundItem{ID: id, Kind: KindShell, Label: firstLine(command, 100), Owner: owner, OwnerID: j.OwnerID,
		Command: command, PID: cmd.Process.Pid, Log: lf.Name()}, cmd: cmd, group: g}
	b.add(it)
	b.mu.Lock()
	snap := b.snapshot(it)
	b.mu.Unlock()
	// Told before the waiter starts, so a quick command's end never comes first.
	b.tell(snap, fmt.Sprintf("Started background job %d (%s)", snap.ID, firstLine(snap.Label, 60)))
	go func() {
		err := cmd.Wait()
		exit := -1
		if cmd.ProcessState != nil {
			exit = cmd.ProcessState.ExitCode()
		}
		if exit != 0 && j.Explain != nil {
			if said := j.Explain(strings.Join(lastLines(lf.Name(), 200, 64<<10), "\n")); said != "" {
				lf.WriteString("\n" + said)
			}
		}
		lf.Close()
		if nulBefore != nil {
			removeNewNulFiles(dir, nulBefore, dir, j.Root)
		}
		b.mu.Lock()
		it.cmdDone = true
		b.mu.Unlock()
		// A command that left programs running (a server started with &
		// or nohup) runs as long as they do.
		if left := g.left(); len(left) > 0 {
			b.mu.Lock()
			it.Procs = procNames(left, nil)
			b.mu.Unlock()
			g.waitGone()
		}
		g.release()
		state := fmt.Sprintf("exited %d", exit)
		if exit < 0 && err != nil {
			state = "failed"
		}
		b.finish(it, state, "", exit)
	}()
	return snap, nil
}

// lastLines returns up to n lines from the end of a file, reading at most
// max bytes of it, as a terminal would leave them (TerminalText): a line a
// progress bar rewrote with \r is its last state.
func lastLines(path string, n, max int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	off := fi.Size() - int64(max)
	cut := off > 0
	if off < 0 {
		off = 0
	}
	f.Seek(off, io.SeekStart)
	data, _ := io.ReadAll(io.LimitReader(f, int64(max)))
	s := TerminalText(string(data))
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if cut && len(lines) > 1 {
		lines = lines[1:] // the first line is probably a part
	}
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// LogLines are the last n lines of a job's log (read from its last max
// bytes), and whether the log has lines before them. For Kyro Desktop's
// work view, which shows the log's last 5,000 lines.
func LogLines(path string, n, max int) (lines []string, earlier bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	lines = lastLines(path, n+1, max)
	if len(lines) > n {
		return lines[len(lines)-n:], true
	}
	return lines, fi.Size() > int64(max)
}

// ShellTail returns the last n lines of a shell job's log as one text.
func ShellTail(it BackgroundItem, n int) string {
	if it.Log == "" {
		return ""
	}
	lines := lastLines(it.Log, n, 256<<10)
	s := strings.Join(lines, "\n")
	out, _ := Cap(s, 16000)
	return out
}

// ---- agents -------------------------------------------------------------------

// Progress lets a background agent say what it is doing.
type Progress struct {
	b  *Background
	it *bgItem
}

// Doing records that a tool call started; summary is its one-line description.
func (p Progress) Doing(summary string) { p.DoingShown(summary, summary) }

// DoingShown is Doing for a call the model and the screen name apart: told
// as the model reads it in the agent's activity, shown as the screen draws
// it.
func (p Progress) DoingShown(told, shown string) {
	p.b.mu.Lock()
	p.it.Activity, p.it.ActivityShown = told, ""
	if shown != told {
		p.it.ActivityShown = shown
	}
	p.it.wordsOld = true
	if told != "" {
		p.it.Recent = append(p.it.Recent, told)
		if len(p.it.Recent) > 8 {
			p.it.Recent = append([]string(nil), p.it.Recent[len(p.it.Recent)-8:]...)
		}
	}
	snap := p.b.snapshot(p.it)
	p.b.mu.Unlock()
	p.b.tell(snap, "")
}

// Inline reports whether the main agent is still waiting for this agent.
func (p Progress) Inline() bool {
	p.b.mu.Lock()
	defer p.b.mu.Unlock()
	return p.it.Inline
}

// Done records that a tool call ended.
func (p Progress) Done() { p.Ended("") }

// maxActs is how many of an agent's latest actions its progress view keeps.
const maxActs = 12

// Ended records that a tool call ended; act is the call with its outcome
// in a few words, for the agent's progress view ("" for none).
func (p Progress) Ended(act string) {
	p.b.mu.Lock()
	p.it.Activity, p.it.ActivityShown = "", ""
	p.it.Tools++
	if act != "" {
		p.it.Acts = append(p.it.Acts, act)
		if len(p.it.Acts) > maxActs {
			p.it.Acts = append([]string(nil), p.it.Acts[len(p.it.Acts)-maxActs:]...)
		}
	}
	snap := p.b.snapshot(p.it)
	p.b.mu.Unlock()
	p.b.tell(snap, "")
}

// Changed records that the agent changed a file, with the lines added and
// removed; the counts add up over its changes to the same file.
func (p Progress) Changed(path string, added, removed int) {
	if path == "" {
		return
	}
	p.b.mu.Lock()
	defer p.b.mu.Unlock()
	for i := range p.it.Files {
		if p.it.Files[i].Path == path {
			p.it.Files[i].Added += added
			p.it.Files[i].Removed += removed
			return
		}
	}
	p.it.Files = append(p.it.Files, FileCount{Path: path, Added: added, Removed: removed})
}

// wordsKeep is how much of an agent's latest reply and reasoning is kept:
// its progress view shows the end of it.
const wordsKeep = 1200

// Wrote takes a piece of what the agent writes as it streams: its reply,
// or its reasoning when reasoning is true. The words of a step that comes
// after a tool call replace those of the step before.
func (p Progress) Wrote(piece string, reasoning bool) {
	if piece == "" {
		return
	}
	p.b.mu.Lock()
	defer p.b.mu.Unlock()
	it := p.it
	if it.wordsOld {
		it.said, it.thought, it.wordsOld = "", "", false
	}
	if reasoning {
		it.thought = keepEnd(it.thought+piece, wordsKeep)
	} else {
		it.said = keepEnd(it.said+piece, wordsKeep)
	}
}

// keepEnd keeps the last n bytes of s, or about that once it is twice as
// long, so a long stream is not copied at every piece; the cut never
// splits a character.
func keepEnd(s string, n int) string {
	if len(s) <= 2*n {
		return s
	}
	s = s[len(s)-n:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}

// Live gives the function that reads the agent's tokens and its own task
// list as they are now; the progress view calls it.
func (p Progress) Live(f func() (tokens int64, todos []Todo)) {
	p.b.mu.Lock()
	p.it.live = f
	p.b.mu.Unlock()
}

// Live reads an agent's tokens and its own task list as they are now
// (none for a shell job, or an agent that gave no way to read them).
func (b *Background) Live(id int) (tokens int64, todos []Todo) {
	b.mu.Lock()
	var f func() (int64, []Todo)
	if it := b.find(id); it != nil {
		f = it.live
	}
	b.mu.Unlock()
	if f == nil {
		return 0, nil
	}
	return f()
}

// Began records that the agent has what it waited for (its turn among the
// helpers, its seat on its model's server) and begins its work.
func (p Progress) Began() {
	p.b.mu.Lock()
	p.it.Began = time.Now()
	p.b.mu.Unlock()
}

// Waiting records that the agent waits for something before it can start.
func (p Progress) Waiting(what string) {
	p.b.mu.Lock()
	p.it.Activity, p.it.ActivityShown = what, ""
	snap := p.b.snapshot(p.it)
	p.b.mu.Unlock()
	p.b.tell(snap, "")
}

// StartAgent registers a background agent and runs it in its own goroutine
// with a context of its own, so it outlives the turn that started it. run
// returns the agent's report.
func (b *Background) StartAgent(role, task string, run func(ctx context.Context, p Progress) (string, error)) BackgroundItem {
	return b.StartAgentWith(AgentStart{Role: role, Task: task}, run)
}

// AgentStart describes an agent about to start.
type AgentStart struct {
	Role, Task string
	Title      string // a few words for the screen, from the model ("" for none)
	Phase      string // the workflow phase it starts in
	Inline     bool   // the main agent waits for it (see BackgroundItem.Inline)
	// Registered is given the agent's number once it has one, before
	// anyone is told it started and before it runs: what keeps a record of
	// its own by that number has it before any event names it.
	Registered func(id int)
}

// StartAgentWith is StartAgent with the phase and whether it is inline.
func (b *Background) StartAgentWith(s AgentStart, run func(ctx context.Context, p Progress) (string, error)) BackgroundItem {
	role, task := s.Role, s.Task
	ctx, cancel := context.WithCancel(context.Background())
	it := &bgItem{BackgroundItem: BackgroundItem{Kind: KindAgent, Role: role, Phase: s.Phase, Inline: s.Inline, Task: task, Label: AgentLabel(role, task, s.Title, s.Phase)}, cancel: cancel}
	b.add(it)
	if s.Registered != nil {
		s.Registered(it.ID)
	}
	b.mu.Lock()
	snap := b.snapshot(it)
	b.mu.Unlock()
	b.tell(snap, fmt.Sprintf("Started %s as agent %d", role, snap.ID))
	go func() {
		defer cancel()
		var rep string
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("it crashed: %v", r)
				}
			}()
			rep, err = run(ctx, Progress{b: b, it: it})
		}()
		switch {
		case err != nil && ctx.Err() != nil:
			b.finish(it, "stopped", rep, 0)
		case err != nil:
			b.finish(it, "failed", err.Error(), 0)
		default:
			b.finish(it, "finished", rep, 0)
		}
	}()
	return snap
}

// ---- the jobs tool ------------------------------------------------------------

// JobsTool lets the model see, read, wait for and stop background work, and
// pass a running agent a change. A subagent manages only the shell jobs it
// started itself.
type JobsTool struct{}

func (JobsTool) Name() string { return "jobs" }
func (JobsTool) Description() string {
	return "Background agents and jobs: list; output (progress, ETA); wait (until it ends, or ready by until or url); tell (message a running agent); stop; stop_all. Asked for an update or ETA, answer from output: done, doing, next, ETA, basis. Never guess."
}
func (JobsTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action":  map[string]any{"type": "string", "enum": []string{"list", "output", "wait", "tell", "stop", "stop_all"}},
		"id":      map[string]any{"type": "integer"},
		"lines":   map[string]any{"type": "integer"},
		"timeout": prop("integer", "wait: seconds (default 60)."),
		"until":   prop("string", "wait: text its output shows when ready."),
		"url":     prop("string", "wait: a local address answering when ready."),
		"message": map[string]any{"type": "string"},
	})
}

// itemID reads an id given as 3, "3", "job 3" or "agent 3".
func itemID(args map[string]any) (int, bool) {
	switch v := args["id"].(type) {
	case float64:
		return int(v), v > 0
	case int:
		return v, v > 0
	case string:
		d := strings.TrimLeft(strings.TrimSpace(v), "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ #")
		n, err := strconv.Atoi(strings.TrimSpace(d))
		return n, err == nil && n > 0
	}
	return 0, false
}

// ownJob reports whether a subagent's tools may act on it: a shell job it
// started itself. The main agent may act on everything.
func ownJob(env *Env, it BackgroundItem) bool {
	if env.Sub == "" {
		return true
	}
	return it.Kind == KindShell && env.Owner != "" && it.OwnerID == env.Owner
}

func (JobsTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	b := env.bg()
	action := strings.TrimSpace(str(args, "action"))
	if action == "" || action == "list" {
		var items []BackgroundItem
		for _, it := range b.List() {
			if ownJob(env, it) {
				items = append(items, it)
			}
		}
		if len(items) == 0 {
			if env.Sub != "" {
				return Result{Content: "No background jobs of yours. Only the main agent manages agents.", Display: "none"}
			}
			msg := "No background jobs or agents this session."
			if tl := FlowTimeline(env); tl != "" {
				msg += "\n\n" + tl
			}
			return Result{Content: msg, Display: "none"}
		}
		var out strings.Builder
		running := 0
		// The main agent's list gives each running agent's steps and
		// Kyro's estimate too: it is the status the model reads first.
		now := time.Now()
		var wf *Workflow
		var past PhaseTimes
		if env.Sub == "" {
			if wf = runningFlow(env); wf != nil {
				past = pastPhaseTimes(env.SessionsDir, wf.Started)
			}
		}
		for _, it := range items {
			line := it.Line()
			if env.Sub == "" && it.Kind == KindAgent && it.Running {
				line += listTail(b, items, it, wf, past, now)
			}
			out.WriteString(line + "\n")
			if it.Running {
				running++
			}
		}
		if env.Sub == "" {
			if tl := FlowTimeline(env); tl != "" {
				out.WriteString("\n" + tl + "\n")
			}
		}
		return Result{Content: strings.TrimRight(out.String(), "\n"), Display: fmt.Sprintf("%d running, %d ended", running, len(items)-running)}
	}
	if action == "tell" && env.Sub != "" {
		return errResult("only the main agent passes messages to agents")
	}
	if action == "stop_all" || (action == "stop" && strings.EqualFold(strings.TrimSpace(fmt.Sprint(args["id"])), "all")) {
		return stopAll(b, env)
	}
	id, ok := itemID(args)
	if !ok {
		return errResult("id is required for %s: the number from jobs list", action)
	}
	it, ok := b.Get(id)
	if action == "tell" {
		return tellAgent(env, it, ok, id, strings.TrimSpace(str(args, "message")))
	}
	if !ok {
		if env.Sub != "" {
			return errResult("there is no job %d; jobs list shows yours", id)
		}
		return errResult("there is no job or agent %d; jobs list shows them", id)
	}
	if !ownJob(env, it) {
		if it.Kind == KindAgent {
			return errResult("only the main agent manages agents")
		}
		return errResult("job %d is not one you started", id)
	}
	switch action {
	case "output":
		lines := clamp(num(args, "lines", 40), 1, 400)
		if it.Kind == KindAgent && it.Running {
			return Result{Content: AgentProgress(env, it), Display: it.Name() + " · " + stateText(it)}
		}
		if !it.Running {
			b.MarkSeen(id)
		}
		return Result{Content: describe(it, lines), Display: it.Name() + " · " + stateText(it)}
	case "wait":
		timeout := time.Duration(clamp(num(args, "timeout", 60), 1, 600)) * time.Second
		var signal <-chan struct{}
		if env.UserSignal != nil {
			signal = env.UserSignal()
		}
		until, url := strings.TrimSpace(str(args, "until")), withPort(env, strings.TrimSpace(str(args, "url")))
		if url != "" && !localURL(url) {
			return errResult("url must be a local address (localhost, 127.0.0.1 or ::1), such as http://localhost:3000")
		}
		if msg := urlRefusal(env, url); msg != "" {
			return errResult("%s", msg)
		}
		ready := readyCheck(it, until, url)
		got, why, err := b.WaitUntil(ctx, id, timeout, signal, ready)
		if err != nil {
			return errResult("stopped waiting for %s: you were interrupted", it.Name())
		}
		if why == "ready" {
			what := fmt.Sprintf("its output shows %q", until)
			if url != "" && (until == "" || urlAnswers(url)) {
				what = url + " answers"
			}
			return Result{Content: fmt.Sprintf("%s (%s) is ready: %s. It is still running.\n%s", capital(got.Name()), got.Label, what, describe(got, 20)), Display: got.Name() + " ready"}
		}
		if why == "signal" {
			msg := fmt.Sprintf("%s (%s) is still running", capital(got.Name()), got.Label)
			msg += ". The user wrote while you waited: read their message and answer it, then wait again if you still need it."
			if got.Kind == KindAgent {
				msg += "\n\n" + AgentProgress(env, got)
			}
			return Result{Content: msg, Display: got.Name() + " still running"}
		}
		if why != "ended" {
			msg := fmt.Sprintf("%s (%s) is still running after %s of waiting.", capital(got.Name()), got.Label, Took(timeout))
			msg += " Wait again, or go on with other work: you will be told when it ends."
			if got.Kind == KindAgent {
				msg += "\n\n" + AgentProgress(env, got)
			}
			return Result{Content: msg, Display: got.Name() + " still running"}
		}
		b.MarkSeen(id)
		return Result{Content: describe(got, 40), Display: got.Name() + " · " + stateText(got), IsError: got.State == "failed"}
	case "stop":
		if !it.Running {
			b.MarkSeen(id)
			return Result{Content: fmt.Sprintf("%s had already ended (%s).\n%s", capital(it.Name()), it.State, describe(it, 20)), Display: it.Name() + " had ended"}
		}
		b.Stop(id, "you")
		got, _, _ := b.Wait(context.Background(), id, 5*time.Second)
		if !got.Running {
			b.MarkSeen(id)
		}
		return Result{Content: describe(got, 20) + endedNote(it, got), Display: "stopped " + it.Name()}
	}
	return errResult("unknown action %q: use list, output, wait, tell, stop or stop_all", action)
}

// tellAgent passes a change to a running agent, which reads it at its
// next step.
func tellAgent(env *Env, it BackgroundItem, found bool, id int, message string) Result {
	if message == "" {
		return errResult("message is required for tell: what to pass on to agent %d", id)
	}
	if !found || it.Kind != KindAgent || !it.Running {
		return errResult("agent %d is not running", id)
	}
	if env.TellAgent == nil {
		return errResult("agent %d cannot be given messages here", id)
	}
	if err := env.TellAgent(id, message); err != nil {
		return errResult("%v", err)
	}
	return Result{Content: fmt.Sprintf("Passed to agent %d (%s); it reads it at its next step.", id, it.Role), Display: "passed to agent " + strconv.Itoa(id)}
}

// stopAll stops every job and agent still running that env's agent may
// stop.
func stopAll(b *Background, env *Env) Result {
	var stopped []BackgroundItem
	for _, it := range b.List() {
		if it.Running && ownJob(env, it) {
			b.Stop(it.ID, "you")
			stopped = append(stopped, it)
		}
	}
	if len(stopped) == 0 {
		return Result{Content: "Nothing was running: no job or agent to stop.", Display: "nothing running"}
	}
	var out strings.Builder
	for _, it := range stopped {
		got, _, _ := b.Wait(context.Background(), it.ID, 5*time.Second)
		if !got.Running {
			b.MarkSeen(it.ID)
		}
		out.WriteString(describe(got, 5) + endedNote(it, got) + "\n\n")
	}
	return Result{Content: "Stopped " + workWord(stopped) + ".\n\n" + strings.TrimSpace(out.String()), Display: "stopped " + workWord(stopped)}
}

// describe reports an item's state with the latest output or the report.
func describe(it BackgroundItem, lines int) string {
	var b strings.Builder
	name := capital(it.Name())
	switch {
	case it.Running:
		fmt.Fprintf(&b, "%s (%s) is running (%s", name, it.Label, Took(it.Age()))
	default:
		fmt.Fprintf(&b, "%s (%s) %s after %s", name, it.Label, it.State, Took(it.Age()))
	}
	if it.Kind == KindAgent {
		if it.Running {
			fmt.Fprintf(&b, ", %d tool calls).", it.Tools)
			if it.Activity != "" {
				b.WriteString(" Now: " + it.Activity + ".")
			}
		} else {
			fmt.Fprintf(&b, ", %d tool calls.", it.Tools)
		}
		if len(it.Recent) > 0 {
			b.WriteString("\nLatest tool calls:\n- " + strings.Join(it.Recent, "\n- "))
		}
		if !it.Running {
			switch {
			case it.State == "failed":
				b.WriteString("\nIt failed: " + it.Report)
			case it.Report != "":
				b.WriteString("\nIts report:\n" + it.Report)
			default:
				b.WriteString("\nIt gave no report.")
			}
		}
		return b.String()
	}
	if it.Running {
		fmt.Fprintf(&b, ", pid %d).", it.PID)
		if len(it.Ports) > 0 {
			b.WriteString(" It listens on " + portWords(it.Ports) + ".")
		}
	} else {
		b.WriteString(".")
	}
	switch {
	case it.Left && it.Running:
		b.WriteString(" An earlier session left it running: " + it.Procs + ". It is yours to read and stop now.")
	case it.Procs != "" && it.Running:
		b.WriteString(" Left running by its command: " + it.Procs + ".")
	case it.Procs != "":
		b.WriteString(" What its command left running has ended: " + it.Procs + ".")
	}
	if it.Log == "" {
		b.WriteString(" Its output is not kept.")
		return b.String()
	}
	b.WriteString(" Log: " + it.Log)
	if t := ShellTail(it, lines); strings.TrimSpace(t) != "" {
		fmt.Fprintf(&b, "\nLast lines:\n%s", t)
	} else {
		b.WriteString("\nNo output yet.")
	}
	return b.String()
}

// endedNote says, for a shell job just stopped (it as it was before, got
// as it is now), whether its PID ended with all it started, and the ports
// they listened on, so no one ends them again by hand. "" for an agent.
func endedNote(it, got BackgroundItem) string {
	if it.Kind != KindShell {
		return ""
	}
	what := fmt.Sprintf("PID %d and all it started", it.PID)
	if got.Running {
		return fmt.Sprintf("\n%s has not ended yet: wait for it with the jobs tool (action wait, id %d).", what, it.ID)
	}
	ports := it.Ports
	if len(got.Ports) > len(ports) {
		ports = got.Ports
	}
	s := fmt.Sprintf("\n%s ended: nothing of it runs now", what)
	if len(ports) > 0 {
		s += " or listens on " + portWords(ports)
	}
	return s + "."
}

// EndNote is the note that tells the model how a background item ended.
func EndNote(it BackgroundItem) string {
	name := capital(it.Name())
	if it.Kind == KindAgent {
		head := fmt.Sprintf("[Kyro] %s (%s) %s after %s", name, it.Role, stoppedBy(it), Took(it.Age()))
		switch {
		case it.State == "failed":
			return head + ": " + it.Report
		case it.Report == "":
			return head + " and gave no report."
		}
		// Reports up to 24,000 characters come whole, so the main agent does
		// not fetch them again with jobs output; that stays under the cap on
		// one tool result.
		rep, cut := Cap(it.Report, 24000)
		if cut {
			rep += fmt.Sprintf("\n(The report was cut; the jobs tool (action output, id %d) gives it in full.)", it.ID)
		}
		return head + ". Its report:\n" + rep
	}
	head := fmt.Sprintf("[Kyro] Background job %d (%s) %s after %s", it.ID, firstLine(it.Label, 80), strings.Replace(stoppedBy(it), "exited ", "finished: exit ", 1), Took(it.Age()))
	tail := strings.TrimSpace(ShellTail(it, 40))
	if tail == "" {
		return head + ", with no output."
	}
	tail, _ = Cap(tail, 4000)
	return head + ". Last lines:\n" + tail
}

// stoppedBy is the state with who stopped it, when someone other than the
// model did, or why ("its builder ended").
func stoppedBy(it BackgroundItem) string {
	if it.State == "stopped" && it.StoppedBy != "" && it.StoppedBy != "you" {
		if strings.HasPrefix(it.StoppedBy, "its ") {
			return "was stopped when " + it.StoppedBy
		}
		return "was stopped by " + it.StoppedBy
	}
	return it.State
}

func stateText(it BackgroundItem) string {
	if it.Running {
		return "running " + Took(it.Age())
	}
	return it.State
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// bg is the registry the tools use.
func (env *Env) bg() *Background {
	if env.BG != nil {
		return env.BG
	}
	return fallback
}
