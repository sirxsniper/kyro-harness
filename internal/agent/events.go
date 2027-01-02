// Package agent runs the conversation: model calls, tool calls, permission
// checks, the done gate, context compaction and subagents.
package agent

import (
	"context"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Kind is the type of an event sent to the screen.
type Kind int

const (
	EvText      Kind = iota // a piece of the reply
	EvReasoning             // a piece of the model's reasoning
	EvReplyDone             // the reply text of this step is complete
	EvToolStart             // a tool call begins
	EvToolEnd               // a tool call ended
	EvStats                 // speed, context, cache; with Sub set, a subagent's (its own context, not the conversation's)
	EvNotice                // a line from Kyro itself
	EvTurnEnd               // the turn is over
	EvCompacted             // the context was compacted
	// EvBackground: a background job or agent started, changed what it is
	// doing, or ended. Background holds the item as it is now; Text is a
	// line worth showing (on start and end only, "" otherwise) and Level
	// its notice level. The full list is Agent.Background().
	EvBackground
	// EvGuide: Kyro gave the model a guidance note. Text is a short label,
	// Summary the guide's id, Output the note itself.
	EvGuide
	// EvToolArgs: a tool call is still being written by the model: Tool,
	// Summary (its file, when the arguments name one so far) and Size (the
	// characters written so far). Nothing shows of a call until it is
	// whole, so without it fast writing reads as nothing happening.
	EvToolArgs
	// EvCompactProgress: compaction is under way; Compact says how far.
	EvCompactProgress
	// EvToolProgress: a line of output from the tool now running: Tool and
	// Text.
	EvToolProgress
	// EvGoal: the goal of /goal changed or carries on. Goal is a copy of it,
	// Text the line that says it, Level its notice level, and Summary what
	// happened: auto (an automatic turn starts), retry, paused, blocked,
	// not_met, stopped or met.
	EvGoal
	// EvDraft: the reply before the one just written was a draft. Kyro
	// asked about the proof as that reply would have ended the turn (its
	// "Checked:" block last, the approval it needs said, the work proven or
	// said to be unproven, the pictures), and the model wrote its reply
	// again, whole and with no calls: a screen may fold the draft, as the
	// reply that ends the turn says it all again.
	EvDraft
	// EvToolOutput: output of the command now running, whole as it comes
	// (Config.RawOutput): Tool and Text, one or more finished lines, each
	// ending in a newline, with kept passwords hidden. EvToolProgress is
	// the sampled line a screen shows.
	EvToolOutput
	// EvCompaction: a compaction starts, ends or fails; Compaction says
	// which and how far it went. EvCompacted follows one that ended.
	EvCompaction
)

// Compaction is a compaction's phase for EvCompaction: "start", "end" or
// "failed"; Auto when Kyro started it (the window filled) rather than a
// request; the context's estimated size before and after (after only at
// the end); Err why it failed.
type Compaction struct {
	Phase         string
	Auto          bool
	Before, After int
	Err           string
}

// CompactProgress is how far a compaction has come: the conversation is
// read (from the server's cache, mostly), the model thinks, then writes
// the summary.
type CompactProgress struct {
	Phase    string // "reading", "thinking" or "writing"
	Tokens   int    // the size of the conversation being read
	Written  int    // tokens written so far, thinking and summary
	Summary  int    // of them, the summary's own
	Expected int    // tokens the summary is expected to take
}

// Event is something the screen should show.
type Event struct {
	Kind    Kind
	Text    string
	Tool    string
	Summary string // one-line description of a tool call
	Display string
	Diff    string
	Output  string // the tool output (for expanding)
	IsError bool
	Sub     string // subagent role when the event comes from a subagent
	Auto    bool   // a tool Kyro ran by itself (the project's checks), not the model
	Level   string // notice level: info, warn, error, ok
	Stats   Stats
	// TurnEnd details
	Unverified   bool
	NoChecks     bool // the project has no checks Kyro can run: not checked, not failing
	ChecksFailed bool // the checks failed on the files as they are now
	Evidence     []string
	Unpictured   []string          // the pictures a changed screen still needs (tools.ShotsMissing), and the reviews of those taken
	Pictures     []string          // the pictures the turn took, as tools.Pic.Line gives them, with whether each counts
	Changed      []snapshot.Change // the files this turn changed, by any means (nil when unknown)
	// Background is the item an EvBackground event is about.
	Background *BackgroundItem
	Size       int    // EvToolArgs: characters of the call written so far
	DiffMore   int    // diff lines left out of Diff (a printed line keeps the first ones)
	OutMore    int    // output lines left out of Output
	Suggest    string // EvTurnEnd: the message the user is most likely to send next ("" for none)
	// Refusal, on EvReplyDone: the model declined to answer, in one line.
	// What the reply streamed is not a reply and is dropped.
	Refusal string
	Compact *CompactProgress // EvCompactProgress
	Goal    *tools.Goal      // EvGoal
	Turn    int              // EvGoal auto: the number of the turn it starts (see Turns)

	// ModelSummary is Summary with the call's path as the model is told
	// it (see tools.Rel), where the screen shows it in its own form
	// (EvToolStart).
	ModelSummary string

	// Link, on EvToolEnd, is a file or an address the call's line links
	// to: the picture a screenshot saved ("" for none).
	Link string
	// Images, on EvToolEnd, are the pictures the call gave the model.
	Images []tools.Image
	// Media, on EvToolEnd, are the files the call made for the user (Kyro
	// Cloud's pictures and songs): shown and kept, never sent to the model.
	Media []tools.Media

	// ChangedFile, on a subagent's EvToolEnd, is the project file the call
	// changed, as the model is told it ("" for none), with the lines it
	// added and removed: its progress view counts them.
	ChangedFile    string
	Added, Removed int

	// Flags, on EvToolStart and EvToolEnd, are the danger flags the
	// permission check found in the call, in permission.FlagOrder, as
	// "delete", "leave", "stop", "system", "discard", "secrets" and
	// "disaster": the same in every mode. Unasked says it ran in Bypass
	// where Auto would have asked about it.
	Flags   []string
	Unasked bool

	// CallID, on EvToolArgs, EvToolStart, EvToolProgress and EvToolEnd,
	// is the call's id: the same on every event of one call ("auto-N" for
	// the checks Kyro runs itself; "" where no call is known).
	CallID string
	// Args, on EvToolStart, are the call's arguments as the model wrote
	// them: a copy, taken before any secret is put in.
	Args map[string]any
	// Took, on EvToolEnd, is how long the call ran.
	Took time.Duration
	// Exit and Ran, on EvToolEnd of run_shell_command: its exit code (-1
	// when it did not end by itself: stopped, timed out, left running, a
	// background job) and whether it started at all (tools.Result).
	Exit int
	Ran  bool
	// Compaction is the phase of an EvCompaction.
	Compaction *Compaction
	// Run is the subagent's run id when the event is a subagent's (0 for
	// the main agent's).
	Run int
	// Hidden marks an event only remote control shows (a background
	// agent's steps): the screen leaves it out.
	Hidden bool
}

// mirrored is on while remote control shows the session (SetMirrored).
var mirrored atomic.Bool

// SetMirrored turns on or off the events only remote control shows: a
// background agent's steps reach the screen, Hidden, while it is on.
func SetMirrored(on bool) { mirrored.Store(on) }

// Mirrored reports whether remote control shows the session.
func Mirrored() bool { return mirrored.Load() }

// autoCalls numbers the checks Kyro runs itself.
var autoCalls atomic.Int64

func autoCallID() string { return "auto-" + strconv.FormatInt(autoCalls.Add(1), 10) }

// cloneArgs is a deep copy of a call's arguments, so what the screen keeps
// never changes with them.
func cloneArgs(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	return cloneValue(args).(map[string]any)
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cloneValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	}
	return v
}

func anyList(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// Stats are the numbers on the status bar.
type Stats struct {
	Model      string
	Provider   string
	Working    bool
	LiveTPS    float64 // while writing
	LastTPS    float64 // last reply
	PrefillTPS float64
	CtxUsed    int
	CtxMax     int
	CachePct   int
	Phase      string // workflow phase, if any
	Unverified bool
	NoChecks   bool    // the project has no checks Kyro can run
	Stage      string  // what is happening before tokens arrive: "snapshot", "waiting"
	Waiting    string  // while a reply is long in coming: what the server is doing, for the working line
	TTFT       float64 // seconds to the first token of the last reply
	CompactAt  int     // the context size at which Kyro compacts
	// ChecksFailed: the checks failed on the files as they are now. Checks
	// says where they stand: "failing", "shot", "unchecked" or "" (see
	// tools.State.ChecksState).
	ChecksFailed bool
	Checks       string
}

// PermissionRequest asks the user to allow a tool call.
type PermissionRequest struct {
	Tool     string
	Summary  string
	Args     map[string]any
	Verdict  permission.Verdict
	Sub      string
	Remember string // what "don't ask again" would cover, e.g. "`git push`"
	// Preview is the change a write_file or edit would make to a file on a
	// host, worked out before asking; nil for a file on this machine.
	Preview *ChangePreview
}

// ChangePreview is what a write_file or edit would do to its file: the
// changed lines, how many are added and removed, whether the file is new,
// and the file as host:path; Err when it cannot be worked out.
type ChangePreview struct {
	Diff           string
	Added, Removed int
	IsNew          bool
	Path           string
	Err            error
}

// PermissionAnswer is the user's answer.
type PermissionAnswer struct {
	Allow  bool
	Always bool   // allow this exact action in this project from now on
	Reason string // why not, passed to the model
}

// UI is what the agent needs from the screen (or the headless runner).
type UI interface {
	Event(Event)
	Permission(ctx context.Context, r PermissionRequest) PermissionAnswer
	Ask(ctx context.Context, q tools.Question) (string, error)
}
