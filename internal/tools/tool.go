// Package tools holds the tools the model can call. Names and parameters
// follow Qwen Code, Qwen's own harness, so Qwen3.8 models already know them.
package tools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
)

// Image is a picture a tool returns for the model to look at.
type Image struct {
	MIME string
	Data []byte
	Note string // where it came from, e.g. "screenshot of http://… at 1280×800"
}

// Result is what a tool returns.
type Result struct {
	Content string  // text for the model
	Display string  // short line for the screen (defaults to a summary of Content)
	Diff    string  // unified-style diff for the screen, if the tool changed a file
	Images  []Image // pictures for the model
	IsError bool
	// Change is the file a write or edit changed, before and after, so Kyro
	// can look at what was written (guidance); nil for other tools.
	Change *FileChange
	// Missing (verify) names the checks that could not run because their
	// command is not installed here; Failed counts every failing check.
	Missing []string
	Failed  int
	// Empty (verify) counts the checks that found no tests to run.
	Empty int
	// Link is a file or an address the screen's line for the call links
	// to, such as the picture a screenshot saved ("" for none).
	Link string
	// Exit is run_shell_command's exit code: -1 when the command did not
	// end by itself (stopped, timed out, left running, a background job)
	// or never ran; 0 for every other tool. Ran reports whether the
	// command started: false when it was refused (a sleep to wait, a
	// reserved port, calls of the jobs tool written in it, a folder that
	// is not there), when it could not start (the shell, the host's
	// connection) and for every other tool, so a result of a command that
	// never ran is never taken for one that ended well.
	Exit int
	Ran  bool
	// Media are files the call made, for the screen and the conversation's
	// record (Kyro Cloud's pictures and songs).
	Media []Media
}

// Media is a file a tool made for the user to see or hear: shown and kept,
// never sent to the model (Images is for that).
type Media struct {
	Kind       string // "image" | "audio"
	MIME, Path string
	SHA        string   // sha256 of the saved file (hex), computed while saving
	Data       []byte   // pictures up to 8 MiB, for the screen; audio nil (read from Path)
	Poster     []byte   // a still PNG for a moving picture (GIF), shown instead of it
	Also       []string // other files of the same result (the WebP of an animation)
	Width      int
	Height     int
	Seconds    float64
	Bytes      int64
	Title      string
	Style      string
	Lyrics     string
}

// FileChange is one file as it was before a tool changed it and after.
type FileChange struct {
	Path     string // absolute
	Old, New []byte // Old is nil for a new file
}

// DiffCounts counts the lines really added and removed between two versions.
func DiffCounts(a, b []byte) (add, del int) { return diffCounts(a, b) }

// Web is the web search and fetch service.
type Web interface {
	Search(ctx context.Context, query string, num int) (string, error)
	Fetch(ctx context.Context, url string, maxChars int) (text, source string, err error)
}

// Question is an ask_user question.
type Question struct {
	Text    string
	Header  string   // a short label above it: "Scope", "Database", "Plan"
	Options []string // the choices; the user can always type their own answer
	Details []string // a short description per option ("" for none)
	// Recommended is the option the model would choose (-1: none).
	Recommended int
	// Show is a document printed into the conversation before the question,
	// such as a plan to approve.
	Show string
	// Plain: Show is drawn as written, never read as Markdown (an import's
	// preview, where a hook's * or [x](y) is part of what it runs).
	Plain bool
	// Other names the last choice, which opens a text field (default
	// "Something else", "type your own answer").
	Other, OtherDetail string
}

// NoAnswer is what a question closed unanswered (Esc on the screen) answers.
const NoAnswer = "(the user did not answer; use a sensible default and say which)"

// Env is what tools get to work with.
type Env struct {
	Root        string
	State       *State
	Web         Web
	Ask         func(ctx context.Context, q Question) (string, error) // the user's decisions, in every mode; nil where no one can answer
	Tree        func() string                                         // content id of the work tree, "" if unknown
	TmpDir      string                                                // for long outputs and screenshots
	MemDir      string                                                // project memory notes
	SessionsDir string                                                // this project's saved sessions, for session_search
	SessionPath string                                                // this session's own file
	Format      bool                                                  // format a file after writing it, with the project's formatter
	Formatters  map[string]string                                     // the user's own formatter for an extension: ".ext": "command {file}"
	Shell       string                                                // shell to run commands with
	Checks      []string                                              // verify commands from KYRO.md, if any
	Spawn       func(ctx context.Context, role, task string) (string, error)
	Headless    bool
	// Approvals records which plan files the user approved (nil: none kept).
	Approvals *Approvals
	// PlanReview has a fresh reviewer go through each plan before the user
	// is asked to approve it (the plan_review setting).
	PlanReview bool
	// Checklist: a big build, setup or fix gets a locked checklist (the
	// checklist setting; docs/checklist.md). It only stops new lists: one
	// already active stays until it is done or /checklist off drops it.
	Checklist bool
	// JudgeCheck reports whether a command may run as a held check: the
	// permission check lets it run without asking in this mode, and it
	// changes nothing of the system or another machine (nil: none may).
	JudgeCheck func(cmd string) bool
	// Complete asks the helper model one question with no tools, under its
	// own system prompt (the checklist's critic); nil where it cannot.
	Complete func(ctx context.Context, system, prompt string) (string, error)
	// PlanSteps is how to plan the work what: the /plan command's steps,
	// for a workflow asked for before its plan; nil where there are none.
	PlanSteps func(what string) string
	// LiftLimits ends the limits of the work command running this turn,
	// once the user approved its plan to be built now; nil where none hold.
	LiftLimits func()

	// Code intelligence from language servers; each is nil when there is none.
	// Diagnose sends a changed file to its server and returns the problems
	// for the model and how many there are; count < 0 means no answer.
	Diagnose func(ctx context.Context, path string) (summary string, count int)
	// Warm starts the file's server in the background, ready for an edit.
	Warm func(path string)
	// Code answers the lsp tool's questions.
	Code func(ctx context.Context, q lsp.Query) (lsp.Answer, error)
	// Symbols is what a file defines by a server that already runs; it
	// starts none, and answers nil when it has no answer at once.
	Symbols func(ctx context.Context, path string) []lsp.Symbol

	// MayRead makes the test repo_map puts to each file before it reads it:
	// false for one that may hold secrets, and for one a rule of the user's
	// keeps from being read, or read unasked; nil: only files that hold
	// secrets by their name are left out.
	MayRead func() func(abs string) bool

	// Browser is the session's own headless browser, which its subagents
	// share; nil where there is none.
	Browser *Browser

	// BG holds the conversation's background work (nil: a shared fallback).
	BG *Background
	// SpawnBackground starts a subagent beside the conversation and returns
	// at once; nil where background agents cannot start.
	SpawnBackground func(role, task, title string) (BackgroundItem, error)
	// Agents is how many subagents may run at once (0: none, the main agent
	// works alone); nil where no subagent can start.
	Agents func() int
	// StartAgent starts a subagent the main agent waits for: it is tracked
	// like background work (an id, stoppable), and its steps show in the
	// conversation while the main agent waits; nil where it cannot.
	StartAgent func(role, task, title string) (BackgroundItem, error)
	// BuilderVerdict is Kyro's own word on the work of a builder that
	// started at start and has ended: whether a verify passed after its last
	// change, on the files as they are. A builder the main agent waited for
	// comes back with it, as one in the background wakes it with it. nil
	// where none is given.
	BuilderVerdict func(start time.Time) string
	// UserSignal is closed when the user writes while the main agent works,
	// so a wait can end early to answer them; nil for subagents.
	UserSignal func() <-chan struct{}
	// UserWords is what the user wrote in this turn, message by message,
	// the latest last, for actions taken only at their request (stopping a
	// workflow).
	UserWords func() []string
	// Command is the work command running this turn ("plan", "build"…),
	// "" for a plain message.
	Command string
	// Sub is the subagent's role when the tools run for one ("" = main agent).
	Sub string
	// Secrets are the passwords and keys taken out of the user's messages
	// (nil: none kept).
	Secrets *Secrets
	// Sandbox has the system hold the commands and checks the model runs to
	// the folders they may write to (nil: they run as they are).
	Sandbox *sandbox.Box
	// AskOutside reports whether the user can be asked to let one command
	// run outside the sandbox; nil where no one can be.
	AskOutside func() bool
	// Reserved are the ports commands keep off (reserved_ports), and Port
	// the free port this agent's servers listen on, given to every command
	// as $KYRO_PORT (0: none).
	Reserved config.Ports
	Port     int
	// Owner names the agent these tools run for, so the jobs it starts are
	// its own ("" for the main agent).
	Owner string
	// TellAgent passes a message to a running subagent by its id; nil where
	// it cannot.
	TellAgent func(id int, text string) error
	// Diff is the change from a snapshot to the files as they are now; nil
	// where there are no snapshots.
	Diff func(ctx context.Context, from string) (string, error)
	// Changes is Diff for recording the change file by file (MarkDiff): a
	// file too big to read line by line is in it as a binary one, so its
	// lines are never read. nil: Diff is read instead.
	Changes func(ctx context.Context, from string) (string, error)
	// Progress takes a line of output from the tool now running, for the
	// screen; nil where nothing shows it.
	Progress func(line string)
	// Nested runs a tool a codemode script calls, through the agent's own
	// checks; nil where scripts cannot call tools.
	Nested NestedFunc
	// Remote holds the host the file tools and shell commands work on in
	// host mode; nil, or one holding none, is this machine.
	Remote *HostLink
	// ReviewFails takes the workflow's checks a try_checks run found
	// failing, by where it ran, for the main agent's workflow: a reviewer
	// works on a record of its own, so what it finds goes there through
	// this. nil on the main agent, whose own record holds the workflow.
	ReviewFails func(where string, failed map[string]string)

	// Memory is the memory between conversations (nil: none here, as in
	// a bench run), MemProject this project's name in it (the slug of its
	// folder), and MemoryMode whether memory is on and whether it saves by
	// itself (nil: both on).
	Memory     *memory.Store
	MemProject string
	MemoryMode func() (on, auto bool)
	// UserSaid reports whether the user's own words in this conversation
	// hold a link or folder (any case; a trailing / or .git aside; owner/repo
	// for its GitHub address): a skill to install that the model found
	// itself is asked about first. nil: nothing counts as said.
	UserSaid func(source string) bool
	// Bypass reports whether the session's permission mode is Bypass (nil:
	// it is not).
	Bypass func() bool
	// ReadOnly: the turn runs a command that changes no files (/ask, /plan's
	// reading), so nothing is installed.
	ReadOnly bool
}

// MemoryGuard refuses text memory must never keep (a password, key or
// token). The memory tool sets it; until then it lets everything through.
var MemoryGuard = func(text string) error { return nil }

// Tool is one callable tool.
type Tool interface {
	Name() string
	Description() string
	Schema() map[string]any
	Run(ctx context.Context, env *Env, args map[string]any) Result
}

// Def turns a tool into the definition sent to the model.
func Def(t Tool) provider.ToolDef {
	return provider.ToolDef{Type: "function", Function: provider.FuncDef{Name: t.Name(), Description: t.Description(), Parameters: t.Schema()}}
}

// Registry is an ordered set of tools. It is safe for use from several
// goroutines: background agents read it while a new turn adds tools.
type Registry struct {
	mu     sync.RWMutex
	list   []Tool
	byName map[string]Tool
	hidden map[string]bool // registered, callable, but not in the list the model sees
}

// Hide keeps a tool out of the list the model sees; it can still be run
// (an MCP tool reached through mcp_search and mcp_call).
func (r *Registry) Hide(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hidden == nil {
		r.hidden = map[string]bool{}
	}
	r.hidden[name] = true
}

// IsHidden reports whether a tool is kept out of the model's list.
func (r *Registry) IsHidden(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.hidden[name]
}

// NewRegistry makes a registry from tools.
func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{byName: map[string]Tool{}}
	for _, t := range ts {
		r.Add(t)
	}
	return r
}

// Add registers a tool (replacing one with the same name).
func (r *Registry) Add(t Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byName[t.Name()]; !ok {
		r.list = append(r.list, t)
	} else {
		for i, x := range r.list {
			if x.Name() == t.Name() {
				r.list[i] = t
			}
		}
	}
	r.byName[t.Name()] = t
}

// Insert registers tools right after the one named after, in their order
// (one of the same name is replaced where it is); at the end when after is
// not registered. A list that drops tools and takes them back so keeps
// them where they were.
func (r *Registry) Insert(after string, ts ...Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := len(r.list)
	for i, t := range r.list {
		if t.Name() == after {
			at = i + 1
		}
	}
	for _, t := range ts {
		if _, ok := r.byName[t.Name()]; ok {
			for i, x := range r.list {
				if x.Name() == t.Name() {
					r.list[i] = t
					at = i + 1
				}
			}
		} else {
			r.list = slices.Insert(r.list, at, t)
			at++
		}
		r.byName[t.Name()] = t
	}
}

// Remove takes tools out by name (an MCP server stopped or restarted).
func (r *Registry) Remove(names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	gone := map[string]bool{}
	for _, n := range names {
		if _, ok := r.byName[n]; ok {
			gone[n] = true
			delete(r.byName, n)
		}
	}
	if len(gone) == 0 {
		return
	}
	kept := r.list[:0:0]
	for _, t := range r.list {
		if !gone[t.Name()] {
			kept = append(kept, t)
		}
	}
	r.list = kept
}

// Get finds a tool.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byName[name]
	return t, ok
}

// All lists tools in order.
func (r *Registry) All() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Tool(nil), r.list...)
}

// Defs builds definitions, keeping only names that pass keep (nil = all).
func (r *Registry) Defs(keep func(string) bool) []provider.ToolDef {
	var out []provider.ToolDef
	for _, t := range r.All() {
		if r.IsHidden(t.Name()) {
			continue
		}
		if keep == nil || keep(t.Name()) {
			out = append(out, Def(t))
		}
	}
	return out
}

// ---- shared state -------------------------------------------------------

// Todo is one task-list item.
type Todo struct {
	Content string    `json:"content"`
	Status  string    `json:"status"` // pending, in_progress, completed
	Started time.Time `json:"-"`      // when it went in progress
	Ended   time.Time `json:"-"`      // when it was completed
	// Held: the model marked it completed, but files changed since it
	// started and nothing proved them, so Kyro kept it in progress.
	Held bool `json:"-"`
	// listedAt is when the list was last written before it started (or
	// the turn began, if later): its work may have begun then.
	listedAt time.Time
}

// Phase names of a workflow, in order: it builds an approved plan, the
// critique proposes changes, the review decides which hold, the one fix
// applies those, and the final checks only verify. done is where it ends,
// not a step.
var Phases = []string{"build", "critique", "review", "fix", "final_checks", "done"}

// FinalChecksFailed is why a workflow stopped when its final checks failed:
// they only verify, so nothing is fixed after them and the user decides
// what comes next.
const FinalChecksFailed = "checks failed"

// Workflow is a running workflow.
type Workflow struct {
	Goal       string
	Checks     []string // run by every verify of this workflow
	PlanFile   string   // the approved plan it builds, relative to the project
	Phase      string
	Results    map[string]string
	Started    time.Time
	PhaseStart map[string]time.Time // when each phase last began
	PhaseEnd   map[string]time.Time // when each phase last ended
	Stopped    string               // why the user stopped it ("" unless stopped)
	// CheckChanges are the changes made to Checks without the user being
	// asked (no one could answer): each "reason: old → new", for the
	// closing summary.
	CheckChanges []string
	// CheckLabels says what each check proves (from the plan); CheckFiles
	// are the scripts the checks run, with their content as agreed.
	CheckLabels map[string]string
	CheckFiles  map[string]string
	StoppedIn   string // the phase it was stopped in
	// Base is the snapshot of the files when it began ("" when unknown);
	// Dirty lists the files that already had uncommitted changes then.
	// FinalBase is the files' content id as the final checks began.
	Base      string
	Dirty     []string
	FinalBase string
	// StartChecks are the checks given when it started, kept apart from
	// those a plan adds.
	StartChecks []string
	// Replaced says the user approved a new list of checks: it is the whole
	// list from then on, the plan's and the project's own checks with it.
	// ReplacedPlan is the plan's list when it was replaced, so approving
	// the same plan again does not bring the old checks back.
	Replaced     bool
	ReplacedPlan []string
	// Confirmed is the review's confirmed list, set as the review ends:
	// what the fix applies, and nothing else. None means no fix.
	Confirmed []string
	// ReviewFails are the workflow's checks seen failing in the review,
	// each with how it failed: they go on the confirmed list.
	ReviewFails []string
}

type stamp struct {
	mod  time.Time
	size int64
}

// State is per-session state shared by tools and the agent loop.
type State struct {
	mu           sync.Mutex
	Todos        []Todo
	todosAt      time.Time // when the task list was last written
	turnAt       time.Time // when the main agent's turn began (BeginTurn)
	Workflow     *Workflow
	read         map[string]stamp
	unverified   bool
	changed      map[string]bool
	verifiedTree string
	Evidence     []string // what proves the work as it is: the latest checks, then each screenshot with its size
	planReviews  map[string]*planReview
	checkProof   string
	shotProofs   []string
	Goal         *Goal // the goal of /goal (nil: none)
	tokens       func() int64
	lastChange   time.Time
	testsOK      time.Time
	shotAt       time.Time
	failedAt     time.Time           // when the checks last failed
	noted        time.Time           // the latest time now gave
	last         map[string]lastFile // by agent (Env.Owner, "" for the main agent)
	// chosen is what the user chose in a plan's box, keep or now, by plan
	// file: it holds until their next message.
	chosen map[string]string
	// hostRead is what read_file last read of each file on a host, by
	// host:path, as a hash; hostLog is every write to a host, in order.
	hostRead map[string][32]byte
	hostLog  []HostChange

	// pics are the latest pictures of the work, picN counts them all, and
	// shotAt is when the latest that counts was taken. pageMemo is which
	// changed files are pages of their own (ownPages), as of memoKey.
	// formAsked are the pages with a form asked once to be sent (unsentForm).
	pics      []*Pic
	picN      int
	pageMemo  map[string]bool
	memoKey   string
	formAsked map[string]bool
	// codeN counts the changes of code files (codeExts) the work has had,
	// and of files not known; dataMemo is which names of data files are
	// the project's data (projectData), as of dataKey.
	codeN    int
	dataMemo map[string]bool
	dataKey  string
	// root is the project the changed files are in, as the tools that
	// change and picture them know it ("" until one did): a page is asked
	// for by its path in it.
	root string
	// failing are the project's checks that failed at failedAt, and
	// failMissing whether each of them only could not run (its command is
	// not installed); headFails the checks try_checks saw fail on the last
	// commit, and when.
	failing     []string
	failMissing bool
	headFails   map[string]time.Time
	// changedAt is when each file last changed, by path. sinceProof is
	// every file changed since the work was last proven, with what the
	// changes did to it; sinceShot every file that draws a screen changed
	// since the last full set of pictures, with its kind.
	changedAt  map[string]time.Time
	sinceProof map[string]*Delta
	sinceShot  map[string]string
	// turn is what each file changed since the turn began (BeginTurn) and
	// the work was last proven, summed within that time only; made are the
	// files the turn made, proven or not: one of them deleted again in the
	// turn is no change at all.
	turn map[string]*Delta
	made map[string]bool
	// nowChecks are the checks of a plan the user chose to build now,
	// without a workflow: every verify runs them, as a goal's criteria,
	// until the work is proven after a change made since nowAt.
	nowChecks []string
	nowAt     time.Time
	// ranTree is the files as the last verify left them, what its checks
	// wrote included, and ranAt when it ended.
	ranTree string
	ranAt   time.Time
	// passedGiven are the checks given to the last verify that passed, by
	// their command, each with the files it reads outside the project as
	// it left them (outsideFiles), and passedTree the files as it left them.
	passedGiven map[string]string
	passedTree  string
	// hostRan is when a command last ran on a host, for the proof of a
	// change made there.
	hostRan time.Time
	// by is the call that last changed each file, by path; kept is the
	// work's last proof as the first change after it found it (nil while
	// the work is proven, or when nothing proved it).
	by   map[string]string
	kept *keptProof
	// strays are the project files a reviewer's or critic's own commands
	// changed, which they never should.
	strays []string
	// checksWrote is when the checks of a workflow's final checks last
	// changed each file as they ran, by path.
	checksWrote map[string]time.Time
	// toldVerifyRuns is set once the model was told that a request it sent
	// a local server by hand goes to verify instead.
	toldVerifyRuns bool
	// cl is the locked checklist (checklist.go).
	cl clState
}

// keptProof is the work's last proof as the first change after it found
// it: the files' content id then, when they had last changed and when the
// checks passed, what proved them and the files changed by then. Files
// put back to that content make the work proven again, as it was
// (BackToProof).
type keptProof struct {
	tree                    string
	at, lastChange, testsOK time.Time
	evidence, shots         []string
	check                   string
	changed                 map[string]bool
}

// HostChange is one write to a file on a host: its host:path and the lines
// it added and removed.
type HostChange struct {
	Path           string
	Added, Removed int
	at             time.Time
}

// MarkHostRead records what read_file read of a file on a host (key is
// host:path), so a write can tell whether it changed since.
func (s *State) MarkHostRead(key string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hostRead == nil {
		s.hostRead = map[string][32]byte{}
	}
	s.hostRead[key] = sha256.Sum256(data)
}

// HostReadUnchanged reports whether a file on a host was read with
// read_file and whether data, the file as it is now, is what was read.
func (s *State) HostReadUnchanged(key string, data []byte) (read bool, unchanged bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum, ok := s.hostRead[key]
	if !ok {
		return false, false
	}
	return true, sum == sha256.Sum256(data)
}

// AddHostChange records a write to a file on a host: it goes into the list
// of changed files as host:path. Kyro's checks run on this machine, so it
// leaves them as they were.
func (s *State) AddHostChange(key string, added, removed int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hostLog = append(s.hostLog, HostChange{key, added, removed, s.now()})
	s.changed[key] = true
}

// HostRan notes that a command ran on a host: what was changed there
// before it may have been tried.
func (s *State) HostRan() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hostRan = s.now()
}

// HostProofDue reports whether files on a host changed at or after since
// (the turn's start) and after the last command run there, other than
// trivially (docs, or two lines or fewer in one file): the change was not
// tried where it runs. A change an earlier turn left untried is not asked
// about again.
func (s *State) HostProofDue(since time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := map[string]int{}
	docs := true
	for _, c := range s.hostLog {
		if !c.at.After(s.hostRan) || c.at.Before(since) {
			continue
		}
		lines[c.Path] += max(c.Added, c.Removed)
		_, path, _ := strings.Cut(c.Path, ":")
		docs = docs && docFile(path)
	}
	if len(lines) == 0 || docs {
		return false
	}
	for _, n := range lines {
		return len(lines) > 1 || n > 2
	}
	return false
}

// hostKey reports whether a changed file is one on a host (host:path), not
// a path on this machine.
func hostKey(p string) bool {
	return strings.Contains(p, ":") && !filepath.IsAbs(p) && !(len(p) > 1 && p[1] == ':')
}

// HostChanges is the files on hosts changed by the writes from the from-th
// on, each once, in the order they first changed, with their lines added
// and removed summed; n is how many writes there are in all.
func (s *State) HostChanges(from int) (list []HostChange, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := map[string]int{}
	for _, c := range s.hostLog[min(max(from, 0), len(s.hostLog)):] {
		if i, ok := at[c.Path]; ok {
			list[i].Added += c.Added
			list[i].Removed += c.Removed
			continue
		}
		at[c.Path] = len(list)
		list = append(list, c)
	}
	return list, len(s.hostLog)
}

// lastFile is the file an agent read or changed most recently, and which of
// the two: "read" or "changed".
type lastFile struct{ path, how string }

// RecordChecks notes a verify run; it clears the unverified flag when the
// checks passed after the last change and, for screen changes, a screenshot
// was also taken after it. Where no browser is installed no screenshot can
// be taken, so the checks decide alone (verify says the screen was not
// seen).
func (s *State) RecordChecks(ok bool, tree, evidence string) (verified bool, needShot bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ok {
		return false, false
	}
	s.failedAt, s.failing, s.failMissing = time.Time{}, nil, false
	s.testsOK = s.now()
	s.verifiedTree = tree // also while a screenshot is due: it completes these files' verify
	s.addProof(evidence, false)
	if s.owed() {
		return false, true
	}
	s.proven()
	return true, false
}

// proven notes that the work as it is now is proven: no file changed since
// needs proof or pictures, and a plan built now with a change since it was
// chosen is built, so its checks are done with. The caller holds s.mu.
func (s *State) proven() {
	s.unverified = false
	s.sinceProof, s.sinceShot, s.turn, s.kept = nil, nil, nil, nil
	if len(s.nowChecks) > 0 && s.lastChange.After(s.nowAt) {
		s.nowChecks = nil
	}
}

// NoteChecksRan notes the files as a verify run left them (tree), what
// its checks wrote included, whether they passed or not.
func (s *State) NoteChecksRan(tree string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ranTree, s.ranAt = tree, s.now()
}

// ChecksRan is the files as the last verify run left them, and when it
// ended ("" when none ran or they could not be read).
func (s *State) ChecksRan() (tree string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ranTree, s.ranAt
}

// PassedBefore reports whether check, given to verify, passed at the last
// verify that passed, and the files are still as it left them: those it
// reads outside the project (outside, as outsideFiles gives them) and the
// project's; tree reads them, only when the check is one of those.
func (s *State) PassedBefore(check, outside string, tree func() string) bool {
	s.mu.Lock()
	was := s.passedTree
	files, ok := s.passedGiven[strings.TrimSpace(check)]
	s.mu.Unlock()
	return ok && files == outside && was != "" && tree() == was
}

// NotePassedGiven records the checks given to a verify that passed, each
// with the files it reads outside the project (outsideFiles), and the
// files as it left them (tree). Those that passed before on the same files
// stay passed.
func (s *State) NotePassedGiven(tree string, checks map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tree == "" { // the files cannot be compared
		s.passedGiven, s.passedTree = nil, ""
		return
	}
	if tree != s.passedTree || s.passedGiven == nil {
		s.passedGiven = map[string]string{}
	}
	s.passedTree = tree
	for c, outside := range checks {
		s.passedGiven[strings.TrimSpace(c)] = outside
	}
}

// BeginTurn starts the record of what a turn that begins now changes: its
// changes are told apart from the ones before it (TrivialSince), and a
// file it makes and deletes again is no change.
func (s *State) BeginTurn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turn, s.made = nil, nil
	s.turnAt = s.now()
	s.dataMemo, s.dataKey = nil, "" // the user may have changed the code since
}

// ResetProof forgets what passed: the checks changed, so the work must be
// verified again against them.
func (s *State) ResetProof() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unverified = true
	s.testsOK = time.Time{}
	s.failedAt, s.failing, s.failMissing = time.Time{}, nil, false
	s.Evidence, s.checkProof, s.shotProofs = nil, "", nil
	s.kept = nil
	s.passedGiven, s.passedTree = nil, ""
}

// now is the time for a change, a check or a screenshot: always later than
// the one noted before, since Windows' clock moves in ticks and two in one
// tick would not say which came first. The caller holds s.mu.
func (s *State) now() time.Time {
	t := time.Now()
	if !t.After(s.noted) {
		t = s.noted.Add(1)
	}
	s.noted = t
	return t
}

// MarkChecksFailed notes that the project's checks failed on the files as
// they are now.
func (s *State) MarkChecksFailed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failedAt = s.now()
}

// FailedSince reports whether the checks failed on the files as they are
// now, at or after t.
func (s *State) FailedSince(t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checksFailed() && !s.failedAt.Before(t)
}

// NoteFailing names the project's checks that failed on the files as they
// are now, so a claim that they failed before the change can be tested;
// missing are the checks of the run that could not run, their command not
// installed here.
func (s *State) NoteFailing(checks, missing []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failing = append([]string(nil), checks...)
	s.failMissing = len(checks) > 0
	for _, c := range checks {
		s.failMissing = s.failMissing && slices.Contains(missing, c)
	}
}

// FailingMissing reports whether every check failing now only could not
// run, its command not installed: nothing the files did.
func (s *State) FailingMissing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failMissing && s.checksFailed()
}

// NoteHeadFail notes that try_checks ran a check on a clean copy of the
// last commit and it failed there too.
func (s *State) NoteHeadFail(check string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.headFails == nil {
		s.headFails = map[string]time.Time{}
	}
	s.headFails[strings.TrimSpace(check)] = s.now()
}

// FailedBefore reports whether every check failing now was seen to fail
// on the last commit too, tried at or after since (the turn's start): the
// failure was there before the change. The last commit is the same before
// the failure here as after it, so a try before the change counts too.
// With no failing check named, nothing is shown.
func (s *State) FailedBefore(since time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failing) == 0 {
		return false
	}
	for _, c := range s.failing {
		at, ok := s.headFails[strings.TrimSpace(c)]
		if !ok || at.Before(since) {
			return false
		}
	}
	return true
}

// ChecksFailed reports whether the checks failed and no file changed since.
func (s *State) ChecksFailed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checksFailed()
}

// checksFailed is ChecksFailed for a caller that holds s.mu.
func (s *State) checksFailed() bool {
	return !s.failedAt.IsZero() && !s.lastChange.After(s.failedAt)
}

// ChecksState says where the checks stand on the files as they are now:
// "failing" when they failed after the last change, "shot" when they
// passed but a changed screen has no screenshot since, "unchecked" when
// files changed with no passing run, and "" when the work is checked.
func (s *State) ChecksState() string {
	s.mu.Lock()
	failed, unverified := s.checksFailed(), s.unverified
	shotDue := s.unverified && s.testsOK.After(s.lastChange) && s.owed()
	s.mu.Unlock()
	switch {
	case failed:
		return "failing"
	case shotDue:
		return "shot"
	case unverified:
		return "unchecked"
	}
	return ""
}

// ChangedSince reports whether files changed after t.
func (s *State) ChangedSince(t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastChange.After(t)
}

// PassedSince reports whether checks passed at or after t.
func (s *State) PassedSince(t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.testsOK.IsZero() && !s.testsOK.Before(t)
}

// The pictures a changed screen needs, as ShotsMissing names them.
const (
	ShotWideName   = "a wide one (1280×800)"
	ShotNarrowName = "a narrow one (390×844)"
	ShotWindowName = "one of the program's window (screenshot with window)"
)

// ShotsMissing names the pictures the screens changed since the last full
// set still need after their last change, to take: a page needs a wide and
// a narrow one of all of it, where a browser is installed, a page of its
// own needs them of itself, and a window a window shot, where one can be
// taken. A trivial change needs none. Pictures taken and not reviewed yet
// are ShotsUnreviewed.
func (s *State) ShotsMissing() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shotsMissing()
}

// shotsMissing is ShotsMissing for a caller that holds s.mu.
func (s *State) shotsMissing() []string {
	if s.trivial() {
		return nil
	}
	take, _ := s.open(true)
	return s.needNames(take)
}

// PicturedOnly reports whether every file changed since the last proof
// draws a page and the pages have every picture they need after the last
// change, reviewed: for a project with no checks, the pictures prove it. A
// window's picture shows how it looks, not that its buttons do what they
// should, so a desktop program is never proven by pictures alone.
func (s *State) PicturedOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.picturedOnly()
}

// picturedOnly is PicturedOnly for a caller that holds s.mu.
func (s *State) picturedOnly() bool {
	if !s.pagesOnly() || s.shotAt.Before(s.lastChange) {
		return false
	}
	take, review := s.open(false)
	return len(take)+len(review) == 0
}

// DrawsWindow reports whether a file changed since the last proof draws a
// program's own window, pictured already or not.
func (s *State) DrawsWindow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.sinceProof {
		if d.Screen == ScreenWindow {
			return true
		}
	}
	return false
}

// PagesOnly reports whether every file changed since the last proof draws
// a page a browser pictures.
func (s *State) PagesOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pagesOnly()
}

// pagesOnly is PagesOnly for a caller that holds s.mu.
func (s *State) pagesOnly() bool {
	for _, d := range s.sinceProof {
		if d.Screen != ScreenPage {
			return false
		}
	}
	return len(s.sinceProof) > 0
}

// addProof keeps what proves the work as it is now: the latest passing
// checks, then each screenshot taken since the last change (the latest
// few). The caller holds s.mu.
func (s *State) addProof(evidence string, shot bool) {
	if evidence == "" {
		return
	}
	if shot {
		s.shotProofs = slices.DeleteFunc(s.shotProofs, func(e string) bool { return e == evidence })
		if s.shotProofs = append(s.shotProofs, evidence); len(s.shotProofs) > 4 {
			s.shotProofs = s.shotProofs[len(s.shotProofs)-4:]
		}
	} else {
		s.checkProof = evidence
	}
	s.Evidence = s.Evidence[:0]
	if s.checkProof != "" {
		s.Evidence = append(s.Evidence, s.checkProof)
	}
	s.Evidence = append(s.Evidence, s.shotProofs...)
}

// NewState makes an empty state.
func NewState() *State {
	return &State{read: map[string]stamp{}, changed: map[string]bool{}}
}

// MarkRead records that a file was read (write/edit need this).
func (s *State) MarkRead(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fi, err := os.Stat(path); err == nil {
		s.read[path] = stamp{fi.ModTime(), fi.Size()}
	}
}

// MarkLast records the file the agent owner ("" for the main agent) has
// just read or changed (how): the one it worked on most recently. Reading
// the file it changed last leaves it changed. A builder shares the main
// agent's state, so each agent has its own.
func (s *State) MarkLast(owner, path, how string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]lastFile{}
	}
	if how == "read" && s.last[owner].path == path {
		return
	}
	s.last[owner] = lastFile{path, how}
}

// LastFile is the file the agent owner read or changed most recently in
// this session, and which of the two ("read" or "changed"); "" when there
// is none.
func (s *State) LastFile(owner string) (path, how string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.last[owner]
	return l.path, l.how
}

// ReadUnchanged reports whether a file was read and has not changed since.
func (s *State) ReadUnchanged(path string) (read bool, unchanged bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.read[path]
	if !ok {
		return false, false
	}
	fi, err := os.Stat(path)
	if err != nil {
		return true, false
	}
	return true, fi.ModTime().Equal(st.mod) && fi.Size() == st.size
}

// MarkChanged records a change to a file, as far as Kyro can tell from
// its name ("" for one it cannot name): the work becomes unverified, and
// the checks that passed before it no longer prove anything.
func (s *State) MarkChanged(path string) {
	d := Delta{}
	if path != "" {
		d.Screen = screenOf("", path, nil)
	}
	s.MarkChange(path, d)
}

// MarkChange records a change to a file and what it did to it.
func (s *State) MarkChange(path string, d Delta) { s.MarkChangeAt(path, d, time.Time{}) }

// MarkChangeAt is MarkChange of a change made at a time Kyro learnt later
// (at, the file's own time; zero for now): a check or a picture taken
// after it still counts. A time not after the last check, or yet to come,
// is not taken, as the check did not see the change.
func (s *State) MarkChangeAt(path string, d Delta, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	if !at.IsZero() && at.Before(t) && at.After(s.testsOK) && at.After(s.failedAt) {
		t = at
	}
	if s.changedAt == nil {
		s.changedAt = map[string]time.Time{}
	}
	if d.Gone && s.made[path] {
		// Made this turn and deleted again (a scratch test): no change.
		s.changedAt[path] = t
		delete(s.made, path)
		delete(s.sinceProof, path)
		delete(s.sinceShot, path)
		delete(s.turn, path)
		delete(s.changed, path)
		return
	}
	if !s.unverified && s.verifiedTree != "" && s.kept == nil {
		s.kept = &keptProof{tree: s.verifiedTree, at: t, lastChange: s.lastChange, testsOK: s.testsOK,
			evidence: slices.Clone(s.Evidence), shots: slices.Clone(s.shotProofs), check: s.checkProof, changed: maps.Clone(s.changed)}
	}
	s.unverified = true
	if t.After(s.lastChange) {
		s.lastChange = t
	}
	s.Evidence, s.checkProof, s.shotProofs = nil, "", nil
	if path != "" {
		s.changed[path] = true
	}
	s.note(path, d, t)
}

// note adds a change to the files changed since the last proof, to the
// turn's and, for a screen, to those since the last pictures. The caller
// holds s.mu.
func (s *State) note(path string, d Delta, t time.Time) {
	s.changedAt[path] = t
	if path == "" || codeExts[strings.ToLower(filepath.Ext(path))] {
		s.codeN++
	}
	if d.By != "" && path != "" {
		if s.by == nil {
			s.by = map[string]string{}
		}
		s.by[path] = d.By
	}
	if d.Made && path != "" {
		if s.made == nil {
			s.made = map[string]bool{}
		}
		s.made[path] = true
	}
	s.sinceProof = addDelta(s.sinceProof, path, d)
	s.turn = addDelta(s.turn, path, d)
	if d.Screen != "" {
		if s.sinceShot == nil {
			s.sinceShot = map[string]string{}
		}
		s.sinceShot[path] = d.Screen
	}
}

// addDelta adds what a change did to a file to what the changes before it
// did, from the first of them on, in m (made when nil).
func addDelta(m map[string]*Delta, path string, d Delta) map[string]*Delta {
	if m == nil {
		m = map[string]*Delta{}
	}
	if had := m[path]; had != nil {
		d.Added += had.Added
		d.Removed += had.Removed
		d.Made = had.Made
		d.Sized = d.Sized && had.Sized
		d.Quiet = d.Quiet && had.Quiet
		if d.Screen == "" {
			d.Screen = had.Screen
		}
	}
	m[path] = &d
	return m
}

// DrawsScreen reports whether a file changed since the last proof draws a
// screen.
func (s *State) DrawsScreen(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.sinceProof[path]
	return d != nil && d.Screen != ""
}

// ChangedAfter reports whether the file at path was recorded as changed
// after t. Windows' file names are one whatever their case, so a file the
// model named Index.html is index.html there.
func (s *State) ChangedAfter(path string, t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.changedAt[path]; ok || runtime.GOOS != "windows" {
		return at.After(t)
	}
	for p, at := range s.changedAt {
		if strings.EqualFold(p, path) && at.After(t) {
			return true
		}
	}
	return false
}

// ChangedBy is the call that last changed the file at path, as the model
// was told it ("" when Kyro did not see one).
func (s *State) ChangedBy(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.by[path]
}

// BackToProof reports whether the files (tree, their content id now; ""
// when not known) are as the work was last proven: what changed since was
// put back, by a command or by hand, or a file made since was deleted
// again, whatever made it. That is no change: the work is proven again as
// it was then, with what proved it, and a file changed and put back is not
// a changed file.
func (s *State) BackToProof(tree string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tree == "" {
		return false
	}
	if !s.unverified {
		return tree == s.verifiedTree
	}
	if s.kept == nil || s.kept.tree != tree {
		return false
	}
	s.backToProofLocked()
	return true
}

// backToProofLocked makes the work proven as it was before the changes
// recorded since its last proof (s.kept), which Kyro found to be no change
// of it. A check that failed since failed on other files. The caller holds
// s.mu.
func (s *State) backToProofLocked() {
	k := s.kept
	if k == nil {
		return
	}
	for p := range s.sinceProof {
		if !k.changed[p] {
			delete(s.changed, p)
		}
		delete(s.changedAt, p) // as it was before: a change of it now is new
	}
	s.lastChange = k.lastChange
	if s.verifiedTree != k.tree || s.testsOK.Before(k.testsOK) {
		s.testsOK, s.verifiedTree = k.testsOK, k.tree
	}
	if s.failedAt.After(k.at) {
		s.failedAt, s.failing, s.failMissing = time.Time{}, nil, false
	}
	s.Evidence = slices.Clone(k.evidence)
	s.checkProof, s.shotProofs = k.check, slices.Clone(k.shots)
	s.proven()
}

// NoteStrays notes project files that a reviewer's or critic's own
// command changed, for its report.
func (s *State) NoteStrays(files []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range files {
		if !slices.Contains(s.strays, f) {
			s.strays = append(s.strays, f)
		}
	}
}

// Strays are the project files NoteStrays noted, in the order they were.
func (s *State) Strays() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.strays)
}

// LastChange is when a file last changed (zero: none yet).
func (s *State) LastChange() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastChange
}

// Trivial reports whether every change since the work was last proven is
// trivial: to the docs only, to comments or blank lines only, or of two
// lines or fewer in one file that was there already. Such a change is never
// gated. With nothing changed since, there is nothing to prove.
func (s *State) Trivial() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trivial()
}

// TrivialSince is Trivial of the files changed at or after t alone, with
// what they changed since the turn began (BeginTurn, at t or before): what
// a turn that began at t changed. A change an earlier turn left unproven
// is not asked about again in a turn that only fixed a typo, nor added to
// the typo's lines.
func (s *State) TrivialSince(t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	since := map[string]*Delta{}
	for p, d := range s.turn {
		if !s.changedAt[p].Before(t) {
			since[p] = d
		}
	}
	return trivialSet(since)
}

// trivial is Trivial for a caller that holds s.mu.
func (s *State) trivial() bool { return trivialSet(s.sinceProof) }

// trivialSet reports whether the changes to the files of set are trivial.
func trivialSet(set map[string]*Delta) bool {
	if len(set) == 0 {
		return true
	}
	docs, quiet := true, true
	for p, d := range set {
		docs = docs && p != "" && !hostKey(p) && docFile(p)
		quiet = quiet && d.Sized && d.Quiet
	}
	if docs || quiet {
		return true
	}
	if len(set) == 1 {
		for p, d := range set {
			return p != "" && d.Sized && !d.Made && max(d.Added, d.Removed) <= 2
		}
	}
	return false
}

// SinceProof lists the files changed since the work was last proven, in
// order.
func (s *State) SinceProof() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p := range s.sinceProof {
		if p != "" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// SetNowChecks keeps the checks of a plan the user chose to build now,
// without a workflow: every verify runs them from then on, until the work
// is proven after a change (the plan is built).
func (s *State) SetNowChecks(checks []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nowChecks = append([]string(nil), checks...)
	s.nowAt = s.now()
}

// NowChecks are the checks of the plan the user chose to build now.
func (s *State) NowChecks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.nowChecks...)
}

// MarkVerified clears the unverified flag after a passing check.
func (s *State) MarkVerified(tree, evidence string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proven()
	s.verifiedTree = tree
	s.addProof(evidence, false)
}

// VerifiedTree is the content id of the files the last passing verify ran
// on ("" when unknown).
func (s *State) VerifiedTree() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifiedTree
}

// ShotDue reports whether only pictures keep the work unverified: the
// checks passed after the last change, but a changed file draws a screen
// that was not pictured as it needs since.
func (s *State) ShotDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unverified && !s.testsOK.IsZero() && !s.testsOK.Before(s.lastChange) && s.owed()
}

// Unverified reports whether files changed since the last passing check.
func (s *State) Unverified() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unverified
}

// ChangedFiles lists files changed this session.
func (s *State) ChangedFiles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for f := range s.changed {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// UIChanged reports whether a file changed since the last full set of
// pictures draws a page a browser can picture: a web page, its styles, its
// components, or a script of a web project. A phone app's screen (Swift,
// Kotlin) cannot be pictured here, so it needs no screenshot.
func (s *State) UIChanged() bool { return s.screenChanged(ScreenPage) }

// WindowChanged reports whether a file changed since the last full set of
// pictures draws a desktop app's or a game's own window.
func (s *State) WindowChanged() bool { return s.screenChanged(ScreenWindow) }

func (s *State) screenChanged(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.sinceShot {
		if k == kind {
			return true
		}
	}
	return false
}

// browserReady reports whether a browser that can picture a page is
// installed; a KYRO_BROWSER that points nowhere counts as none.
func browserReady() bool {
	p := FindBrowser()
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// TodosOpen reports whether a task list is in use.
func (s *State) TodosOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.Todos {
		if t.Status != "completed" {
			return true
		}
	}
	return false
}

// WorkflowActive reports whether a workflow is running.
func (s *State) WorkflowActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Workflow != nil && s.Workflow.Phase != "done"
}

// Snapshot returns copies for the screen.
func (s *State) Snapshot() (todos []Todo, wf *Workflow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	todos = append([]Todo(nil), s.Todos...)
	if s.Workflow != nil {
		w := *s.Workflow
		w.Results = copyMap(w.Results)
		w.PhaseStart = copyMap(w.PhaseStart)
		w.PhaseEnd = copyMap(w.PhaseEnd)
		w.Confirmed = append([]string(nil), w.Confirmed...)
		w.ReviewFails = append([]string(nil), w.ReviewFails...)
		wf = &w
	}
	return
}

func copyMap[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ---- helpers ----------------------------------------------------------------

func str(args map[string]any, k string) string {
	switch v := args[k].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func num(args map[string]any, k string, def int) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}

func boolean(args map[string]any, k string) bool {
	switch v := args[k].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

// Resolve turns a path argument into an absolute path inside or relative to root.
func Resolve(root, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return root
	}
	if strings.HasPrefix(p, "~/") || p == "~" {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return filepath.Clean(p)
}

// Rel shows a path relative to root when it is inside it, with forward
// slashes: the model copies it into shell commands, and the Git Bash of
// Windows drops the backslashes of an unquoted path.
func Rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

// ShowPath is a path as the screen shows it, in one form wherever it
// appears: relative to root inside the project, and elsewhere with forward
// slashes and the home folder as ~. The model is given Rel's form, which
// the shell reads as it is.
func ShowPath(root, p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	abs := Resolve(root, p)
	if r, ok := under(root, abs); ok {
		return r
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if r, ok := under(h, abs); ok {
			if r == "." {
				return "~"
			}
			return "~/" + r
		}
	}
	return filepath.ToSlash(abs)
}

// under is p relative to dir, with forward slashes, when p is dir or
// inside it.
func under(dir, p string) (string, bool) {
	if dir == "" {
		return "", false
	}
	r, err := filepath.Rel(dir, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", false
	}
	return filepath.ToSlash(r), true
}

// NoWayAround follows each answer where the user turns down an action Kyro
// asked about, so the rule stands next to the refusal.
const NoWayAround = "Do not try to reach the same effect another way; ask or stop."

func errResult(format string, a ...any) Result {
	return Result{Content: fmt.Sprintf(format, a...), IsError: true}
}

// sysReason is why a file operation failed, without the path the system
// gives with it: the message around it names the file already, in the
// form the model was given it, so the path is read once, and never in a
// second form (the system's is the native one, with backslashes on
// Windows).
func sysReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err.Error()
	}
	return err.Error()
}

// cannotRead is the failure of a read of p, starting with its path.
func cannotRead(root, p string, err error) Result {
	if errors.Is(err, fs.ErrNotExist) {
		return errResult("%s does not exist", Rel(root, p))
	}
	return errResult("%s cannot be read: %s", Rel(root, p), sysReason(err))
}

// cannotWrite is the failure of a write of p, starting with its path.
func cannotWrite(root, p string, err error) Result {
	return errResult("%s cannot be written: %s", Rel(root, p), sysReason(err))
}

func schema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

// Cap keeps the head and tail of long text and says how much was cut. It
// never cuts a character in two.
func Cap(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	head := runeStart(s, max*2/3)
	tail := len(s) - (max - max*2/3)
	for k := 1; k < utf8.UTFMax && tail < len(s) && !utf8.RuneStart(s[tail]); k++ {
		tail++
	}
	return s[:head] + fmt.Sprintf("\n\n[… %d characters cut …]\n\n", tail-head) + s[tail:], true
}

// cutBytes is the start of s at most n bytes long, without cutting a
// character in two.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:runeStart(s, n)]
}

// runeStart is i, or where the character that s[i] is part of starts.
// Bytes that are not valid UTF-8 are cut anywhere.
func runeStart(s string, i int) int {
	for j := i; j >= 0 && j > i-utf8.UTFMax; j-- {
		if utf8.RuneStart(s[j]) {
			return j
		}
	}
	return i
}
