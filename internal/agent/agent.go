package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Model is a connected model.
type Model struct {
	Provider string
	Client   *provider.Client
	Info     provider.ModelInfo
}

// ErrNoModel means no model is connected yet.
var ErrNoModel = errors.New("no model connected yet")

// HasModel reports whether a model is connected.
func (a *Agent) HasModel() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Main.Client != nil
}

// UpdateProject applies the project's files after the folder is trusted.
func (a *Agent) UpdateProject(system string, rules permission.Rules, checks []string) {
	fp := ""
	if a.cfg.SkillsFingerprint != nil {
		fp = a.cfg.SkillsFingerprint() // the skills in system, so not loaded again for it
	}
	a.mu.Lock()
	if fp != "" {
		a.skillsPrint = fp
	}
	a.setSystemLocked(system + a.hookSystem)
	a.setChecksLocked(checks)
	a.mu.Unlock()
	a.perm.Lock()
	a.checker.Rules.Allow = rules.Allow
	a.checker.Rules.Ask = rules.Ask
	a.checker.Rules.Deny = rules.Deny
	a.perm.Unlock()
}

// DropTools takes tools out of the model's list (MCP servers a reload
// stopped or restarted; a restarted server's come back before the next turn).
func (a *Agent) DropTools(names []string) {
	if len(names) == 0 {
		return
	}
	a.reg.Remove(names...)
	a.perm.Lock()
	for _, n := range names {
		delete(a.checker.ToolCategories, n)
	}
	a.perm.Unlock()
}

// AddRule puts a rule just saved into the running checker at once: effect
// is allow, ask or deny (anything else is ignored).
func (a *Agent) AddRule(effect, rule string) {
	a.perm.Lock()
	defer a.perm.Unlock()
	switch effect {
	case "allow":
		a.checker.Rules.Allow = append(a.checker.Rules.Allow, rule)
	case "ask":
		a.checker.Rules.Ask = append(a.checker.Rules.Ask, rule)
	case "deny":
		a.checker.Rules.Deny = append(a.checker.Rules.Deny, rule)
	}
}

// DropRule takes a saved rule out of the running checker at once.
func (a *Agent) DropRule(rule string) {
	drop := func(l []string) []string {
		var out []string
		for _, x := range l {
			if x != rule {
				out = append(out, x)
			}
		}
		return out
	}
	a.perm.Lock()
	a.checker.Rules.Allow, a.checker.Rules.Ask, a.checker.Rules.Deny = drop(a.checker.Rules.Allow), drop(a.checker.Rules.Ask), drop(a.checker.Rules.Deny)
	a.perm.Unlock()
}

// EffortActive reports the reasoning level sent to the main model: the
// level the user picked, as picked, or "" when they picked none (the
// server's default for the model applies).
func (a *Agent) EffortActive() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return effortFor(a.cfg.Effort)
}

// EffortShown is the main model's reasoning level as the screen, the logs
// and rpc show it (ShownEffort).
func (a *Agent) EffortShown() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return ShownEffort(a.cfg.Effort, a.cfg.Main.Info)
}

// EffortFor is the reasoning level sent for the wanted one (effortFor).
func EffortFor(want string) string { return effortFor(want) }

// effortFor is the reasoning level sent for the wanted one: a level the
// user picked goes exactly as picked, never raised, lowered or renamed;
// with none picked (provider.DefaultEffort, or "") none is sent and the
// server's default for the model applies. Every request takes its level
// from here.
func effortFor(want string) string {
	if want == provider.DefaultEffort {
		return ""
	}
	return want
}

// ShownEffort is the reasoning level of a request for the wanted one, as
// it is shown: the level picked, else "default (<the model's default>)"
// when the server says which, else "default".
func ShownEffort(want string, info provider.ModelInfo) string {
	if e := effortFor(want); e != "" {
		return e
	}
	if info.DefaultEffort != "" {
		return provider.DefaultEffort + " (" + info.DefaultEffort + ")"
	}
	return provider.DefaultEffort
}

// ThinkingOn reports whether the main model thinks at the level sent: not
// when it turns thinking off (none, minimal), nor, with none sent, when the
// model's own default does (thinkingOff).
func (a *Agent) ThinkingOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !thinkingOff(effortFor(a.cfg.Effort), a.cfg.Main.Info)
}

// thinkingOff reports a request at the level sent that turns thinking off:
// the level does, or with none sent, the model's own default does, where
// its server says which.
func thinkingOff(sent string, info provider.ModelInfo) bool {
	if sent == "" {
		return provider.ThinkingOff(info.DefaultEffort)
	}
	return provider.ThinkingOff(sent)
}

// EffortLevels lists the main model's own reasoning levels, as its server
// lists them; none when it lists none or no model is connected.
func (a *Agent) EffortLevels() []string { return a.Model().Info.EffortLevels }

// DefaultEffort is the level the server uses when none is sent, where it
// says which.
func (a *Agent) DefaultEffort() string { return a.Model().Info.DefaultEffort }

// Config sets up an agent.
type Config struct {
	Root   string
	Host   *tools.Host // the machine the tools work on (--host), connected; nil for this one
	Main   Model
	Vision *Model // used when the main model cannot see images
	// Subagent is the model every helper role starts on (helpers.go); nil:
	// the one SubagentRef names, else Main.
	Subagent *Model
	// SubagentRef names the subagent model as the user chose it
	// ("provider/model"), for one not connected yet: each helper tries
	// Connect first, and runs on the main model while it cannot ("": none).
	SubagentRef string
	// Connect connects a model by the name the user gave it
	// ("provider/model"): the subagent model when it is not connected yet,
	// and a custom agent's own model (nil: neither can be).
	Connect func(ctx context.Context, ref string) (Model, error)
	// Qualify names in full ("provider/model") the model a custom agent's
	// file names, a model alone being taken on server: the main model's
	// server as the agent starts (nil: the name as written).
	Qualify        func(name, server string) string
	Effort         string
	ContextLimit   int // use at most this much of the window (0: all of it)
	Mode           permission.Mode
	Rules          permission.Rules
	AllowDisasters bool
	Web            tools.Web
	Snap           *snapshot.Store
	Log            *session.Log
	Commands       map[string]*commands.Command
	Headless       bool
	System         string
	Checks         []string
	MemDir         string
	SessionsDir    string // this project's saved sessions
	KyroHome       string // Kyro's own folder (~/.kyro): its files are asked about every time
	Format         bool   // format each file written, with the project's formatter
	MCPTools       string // MCP tools in the model's list: "auto" (default), "direct" or "on_demand"
	// Conv names this conversation for the server's turn order ("main" when
	// empty); Unattended makes it take its turn like a subagent, as no one
	// waits to read it (a benchmark task among others).
	Conv          string
	Unattended    bool
	MCPConfigured bool              // MCP servers are set up: mcp_search and mcp_call are listed from the start
	Formatters    map[string]string // the user's own formatters by extension
	// InstructionFiles lists the instruction files to watch; when one
	// changes, Rebuild gives the system prompt again (nil: no watching).
	InstructionFiles func() []string
	Rebuild          func() string
	TmpDir           string
	Shell            string
	MaxSteps         int
	// MaxSubagents is the most subagents that may run at once: 0 turns
	// them off, and a negative number is automatic (HelpersAtOnce).
	MaxSubagents int
	// Sandbox has the system hold the commands the model runs to the
	// folders they may write to (nil: off).
	Sandbox *sandbox.Box
	// ReservedPorts are the ports commands keep off (reserved_ports).
	ReservedPorts config.Ports
	// LSP gives code intelligence from language servers (nil = none).
	LSP *lsp.Manager
	// Ext are the user's MCP servers, skills and hooks (nil = none).
	Ext *ext.Extensions
	// GuidesOff runs without guidance notes, for the bench's comparison
	// runs only: built-in guidance is not a user setting.
	GuidesOff bool
	// ApprovalsFile keeps the plans the user approved ("" = memory only).
	ApprovalsFile string
	// PlanReview has a fresh reviewer go through each plan before the user
	// is asked to approve it (the plan_review setting, off by default).
	PlanReview bool
	// Checklist is the checklist setting: "" (on: a big build, setup or
	// fix gets a locked checklist) or "off" (docs/checklist.md).
	Checklist string
	// CopyOf is the log of a session another Kyro has open with its
	// workflow, when Log goes on from it in a copy, or in a copy of that
	// copy ("" when Log is the session's own).
	CopyOf string
	// GoalTurns is how many automatic turns a goal may take before it
	// pauses (nil: DefaultGoalTurns; 0: Kyro never starts one itself).
	GoalTurns *int
	// Wakes: a screen wakes the main agent when its background work ends
	// (the full screen does; headless runs and RPC wait for it instead).
	Wakes bool
	// Options gives the toggles the user chose for a server's models, by
	// the control's name (nil: the models' defaults, as for a bench run).
	Options func(server string) map[string]bool
	// Codemode lists the codemode tool, which runs a short script calling
	// the read-only tools (the codemode setting, off by default).
	Codemode bool
	// Answer is what the last message of a one-task run must fit (kyro -p
	// --schema), checked by the run itself at its end; nil: anything.
	Answer *AnswerSchema
	// Memory is the memory between conversations (nil: none, as in a bench
	// run), MemProject this project's name in it (the slug of its folder,
	// config.ProjectSlug of config.ProjectFolder), and MemoryMode whether
	// memory is on and whether it saves by itself (nil: both on).
	Memory     *memory.Store
	MemProject string
	MemoryMode func() (on, auto bool)
	// SkillsFingerprint is what decides the skills a new conversation lists
	// (ext.SkillsFingerprint over the settings and the skill folders), looked
	// at as each turn starts and at a new conversation, so a change another
	// process made (kyro skill off in another terminal, an import from Kyro
	// Desktop, settings.json edited) is seen too. When it changed,
	// ReloadSkills loads the skills again (nil: never looked at).
	SkillsFingerprint func() string
	// ReloadSkills loads the skills, plugins, commands, guides and custom
	// agents again for a, starting and stopping no MCP server and changing no
	// hook, and gives the system prompt they make: it takes over at the next
	// fresh start, and the model is told what changed at its next step.
	ReloadSkills func(a *Agent) string
	// Cloud is Kyro Cloud's live state, which its tools read when they are
	// called (nil: no Kyro Cloud, as in a bench run), and CloudCaps the caps
	// its tools are built with (the state cache's): the three tools are
	// listed, last of the built-in ones, when the state is on as the agent
	// starts, and follow SetCloud at each fresh start (cloud.go).
	Cloud     *cloud.Live
	CloudCaps cloud.Caps
}

// Agent runs one conversation.
type Agent struct {
	cfg     Config
	ui      UI
	reg     *tools.Registry
	state   *tools.State
	env     *tools.Env
	checker *permission.Checker
	perm    *sync.RWMutex // guards checker: background agents judge calls while a turn changes rules

	// cl is the locked checklist's done gate across turns (checklist.go);
	// clAuditFn runs its audit (nil: a.Judge, when subagents can start).
	cl        clGate
	clAuditFn func(ctx context.Context, task string, check func(reply string) string) (string, error)

	mu         sync.Mutex
	msgs       []provider.Message
	lastPrompt int
	charsPer   float64 // characters per token, measured on the last call (0: not yet)
	perPiece   float64 // tokens a streamed piece held on the last reply (0: not yet; see liveTokens)
	learned    int     // a window the server proved smaller than it reports (0: none)
	ownID      string  // the conversation's id while there is no session log (see affinity)
	answeredBy string  // the model the server last said answered in place of the one asked (see answeredLine)

	answer answerNow // the main conversation's reply in flight, for answering now
	dec    *planLog  // why calls waited and what the server planned, shared with subagents (parallel.go)

	own     atomic.Int64  // tokens this agent sent and received
	ownIn   atomic.Int64  // of them, the tokens read afresh
	ownOut  atomic.Int64  // and the tokens written
	session *atomic.Int64 // tokens of the whole session, subagents included
	// unasked counts the calls of the session, subagents' included, that
	// ran in Bypass where Auto would have asked (see UnaskedCalls).
	unasked *atomic.Int64
	wfBase  int64 // session tokens when the current workflow started

	crewMu    sync.Mutex
	crew      []*runRec // every subagent this session, for the work view
	crewNext  int
	lastStats Stats
	turns     []Turn // what the user sent, for /rewind and /undo

	// per-turn limits set by a command
	turnTools map[string]bool
	turnShell []string
	turnWrite []string    // the files the command may write (globs); nil = any
	turnCmd   string      // the command whose limits hold this turn ("" for none)
	lifted    atomic.Bool // the command's limits end after this step (liftLimits)
	sub       string      // role, for subagents
	leftLog   string      // the session log SetLog last replaced, which a fork reads its calls' marks from
	// askFirst: the reply whose calls this step runs ends on a question to
	// the user, so a call that does more than look waits for their
	// approval (prepTool).
	askFirst bool
	// sharesState: a subagent that works on the main agent's own record of
	// changes (a builder, a custom agent that edits), so its changes are the
	// main agent's work: it is held to their proof before it reports.
	sharesState bool
	// did is what Kyro saw a subagent's calls do, added to its report.
	did subWork

	subMu                    sync.Mutex
	subRunning               int                    // helpers holding a place (takeSlot)
	subFreed                 chan struct{}          // closed when a place is given back or the limit changes
	custom                   map[string]CustomAgent // agents from Markdown files, by name
	role                     string                 // a subagent's role, sent with its task
	toolCharsFor, toolCharsN atomic.Int64           // the tool list's size, and for how many tools it was measured
	rolePending              string                 // instruction changes the main agent was told as notes, for a subagent's first message
	subTools                 map[string]bool        // a custom agent's own tools (nil: the usual ones)
	subLimit                 int
	todos                    *tools.State // a subagent's own task list, never the main agent's

	fileCalls map[string]string // what became of the calls to the file tools, for the summary's lists (see noteFileCall)

	snapWarned      bool
	sessionStarted  bool            // session_start hooks have run
	hookSystem      string          // what they added to the system prompt, kept when it is rebuilt
	pendingSys      string          // the system prompt from the next fresh start; until then changes go as notes
	sysSeen         string          // the system prompt as the model knows it, notes included
	sysNote         string          // changes to the system prompt not told yet
	sysDate         string          // the date the model was last told
	sysLogged       string          // the system prompt last recorded in the session log
	sysKept         bool            // a resumed conversation goes on under the prompt it was sent with
	mcpLogged       string          // the MCP tools on the list last recorded in the session log, one per line
	fieldLogged     string          // the model whose reasoning_field the session log holds (keepReasoningField)
	mcpKept         map[string]bool // the MCP tools a resumed conversation was sent with on its list
	picsKept        bool            // the session log keeps pictures as they are (see logPictures)
	noChecksSaid    bool            // the user was told this folder has no checks to run
	checksCannotRun bool            // every one of the project's checks needs a command not installed here
	checksMissing   map[string]bool // checks whose command is not installed here: said once, then left out
	cannotTree      string          // the files when checks were found unable to run: tried again once they change
	missingSaid     map[string]bool // checks whose missing command the user was told of
	checksKnown     atomic.Int64    // when hasChecks last looked (unix ns), and what it found
	checksFound     atomic.Bool
	notes           notesWatch      // when the instruction files last changed
	nestedSeen      map[string]bool // folders inside the project whose instructions were looked for
	suggest         string          // the user's likely next message, from the last reply
	delivered       string          // what the last turn delivers as its answer (setAnswer), guarded by mu

	bg *tools.Background // shell jobs and agents running beside the conversation

	turnSnap    string       // the snapshot taken before this turn, for what it changed
	snapPending *pendingSnap // the turn's snapshot while it is taken beside the request (joinSnap)
	firstSnap   string       // the first snapshot of this conversation, for what it changed in all
	unfinished  string       // why the last turn ended before the model finished: "steps", "user" or ""
	inTurn      atomic.Bool  // a turn is running: it ends its lease on the server itself
	redo        []redoStep   // undos that /redo can take back, newest last
	// owedFrom is when a main turn began that ended while an agent it
	// started was still at work, so nothing checked its work at its end
	// (zero: none). The record of what changed since is kept, and the next
	// turn that ends with no agent at work asks for its proof as for its own.
	owedFrom time.Time
	// turnAt is when the turn under way began: the pictures its end lists
	// are those taken since.
	turnAt time.Time

	files review.History // what each turn did to the files, for /diff (guarded by mu)

	inboxMu sync.Mutex
	words   []string               // what the user wrote this turn (guarded by inboxMu)
	inbox   []string               // what the user wrote during the turn, unread
	inboxCh chan struct{}          // closed when something is written
	held    []tools.BackgroundItem // ended work Continue took, told as its turn starts (guarded by inboxMu)

	guide    guidance // notes for the model (guide.go)
	sentLen  int      // messages the model has been sent (the rest are new)
	week     *weekBox // the weekly allowance, shared with subagents (week.go)
	weekOnce sync.Once

	lastState  string // the state record last written to the session log (guarded by mu)
	resumeNote string // told to the model at the next turn after a reopened workflow (guarded by mu)
	hostNote   string // told to the model at the next turn after host mode changed (guarded by mu)
	turnHost   int    // the writes to hosts made before this turn

	lastEnd  *turnEnd // how the main agent's last turn ended, for the goal loop (nil: none since)
	goalMu   sync.Mutex
	goalSaid int // the goal's change of status last said (guarded by goalMu)
	goalCap  int // automatic turns a goal may take (guarded by goalMu)

	// asked is set when a turn under the goal ended on a question to the
	// user: no automatic turn starts until they write.
	asked atomic.Bool

	// toolsSent is the tool list this conversation is held to once it has
	// been sent (toolsFixed), and toolsTold the change to it last told
	// (fixedstart.go); guarded by mu.
	toolsSent  []provider.ToolDef
	toolsFixed bool
	toolsTold  string
	// cloudAt is the built-in tool Kyro Cloud's tools follow in the list,
	// so they come back where they were (cloud.go).
	cloudAt string
	// poolAsk: a helper asked to compact at its next step, to make room in
	// a shared pool for another (parallel.go).
	poolAsk atomic.Bool

	helperMu   sync.Mutex
	helperConn map[string]*Model // helper models connected by name, a custom agent's own (helpers.go)
	helperDown map[string]string // helper models that gave way to the main model, by name: why, as said
	// helpersTold is what the model was last told of the subagents the Kyro
	// console allows (subagentsNote): 0 nothing, 1 none can start, 2 some can.
	helpersTold int

	// now is the agent's clock (nil: the system's); see clock.
	now func() time.Time
	// hookStartNote is what imported plugins' session_start hooks printed:
	// it goes on the conversation's first user message, never into the
	// system prompt, and is taken once (guarded by mu). hookStartKept is
	// what was taken last, given again to each conversation that starts
	// again (startAgainLocked), and hookStartAgain why one started again
	// since the hooks last ran: "clear" (a new conversation), "resume" (one
	// reopened) or "compact" (a compaction's summary); "" for none. The
	// session_start hooks run once a process (prepareExtensions); to run
	// imported ones again, as Claude Code runs SessionStart at each of
	// those, prepareExtensions takes it (takeHookStartAgain) and sets
	// hookStartNote to what they print now, in place of the kept words.
	hookStartNote  string
	hookStartKept  string
	hookStartAgain string
	// skillsPrint is the skills' fingerprint last looked at, and
	// skillsKnown every skill's name (in lower case) when the system prompt
	// was last set, to tell a new skill from one turned on (guarded by mu).
	skillsPrint string
	skillsKnown map[string]bool
	// mem is what memory keeps for this conversation (agent/memory.go).
	mem memState
}

// SetSubagents changes the most subagents that may run at once: 0 turns
// them off, and a negative n makes it automatic (HelpersAtOnce).
func (a *Agent) SetSubagents(n int) {
	a.subMu.Lock()
	a.subLimit = max(n, -1)
	a.subMu.Unlock()
	a.slotsChanged()
}

// Subagents returns the subagent limit as set: -1 when it is automatic.
func (a *Agent) Subagents() int {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	return a.subLimit
}

// New makes an agent.
func New(cfg Config, ui UI) *Agent {
	if cfg.MaxSteps == 0 {
		cfg.MaxSteps = 200
	}
	if cfg.Shell == "" {
		cfg.Shell = tools.DefaultShell()
	}
	home, _ := os.UserHomeDir()
	a := &Agent{
		session: new(atomic.Int64),
		unasked: new(atomic.Int64),
		dec:     newPlanLog(),
		cfg:     cfg,
		ui:      ui,
		reg:     tools.NewRegistry(builtinTools(cfg)...),
		cloudAt: lastBuiltin(cfg),
		state:   tools.NewState(),
		checker: &permission.Checker{Root: cfg.Root, Home: home, Mode: cfg.Mode, Scratch: tools.ScratchPath(cfg.TmpDir), KyroHome: cfg.KyroHome, Sandbox: cfg.Sandbox.Enforced(),
			Rules: permission.Rules{Allow: cfg.Rules.Allow, Ask: cfg.Rules.Ask, Deny: cfg.Rules.Deny, AllowDisasters: cfg.AllowDisasters}, Procs: stopTable,
			PowerShell: tools.IsPowerShell(cfg.Shell)},
		perm: &sync.RWMutex{},
	}
	a.goalCap = DefaultGoalTurns
	if cfg.GoalTurns != nil {
		a.goalCap = max(*cfg.GoalTurns, 0)
	}
	a.state.SetTokens(a.session.Load)
	a.env = &tools.Env{
		Root: cfg.Root, State: a.state, Web: cfg.Web, TmpDir: cfg.TmpDir, MemDir: cfg.MemDir, SessionsDir: cfg.SessionsDir,
		Format: cfg.Format, Formatters: cfg.Formatters,
		Shell: cfg.Shell, Checks: cfg.Checks, Headless: cfg.Headless,
		Approvals:  tools.NewApprovals(cfg.ApprovalsFile),
		PlanReview: cfg.PlanReview,
		Checklist:  cfg.Checklist != "off",
		Secrets:    tools.NewSecrets(),
		Remote:     &tools.HostLink{},
		Sandbox:    cfg.Sandbox,
		AskOutside: func() bool { return !cfg.Headless && a.Mode() != permission.Full },
		Reserved:   cfg.ReservedPorts, Port: tools.FreePort(cfg.ReservedPorts),
		Memory: cfg.Memory, MemProject: cfg.MemProject, MemoryMode: cfg.MemoryMode,
		Bypass: func() bool { return a.Mode() == permission.Full },
	}
	a.env.UserSaid = a.userSaid
	if cfg.SkillsFingerprint != nil {
		a.skillsPrint = cfg.SkillsFingerprint() // as they were when the prompt was made
	}
	a.skillsKnown = a.skillNames()
	if cfg.ReloadSkills != nil && cfg.Ext != nil {
		// A skill turned on or off, or installed, in this process: its
		// conversation's next fresh start lists it.
		cfg.Ext.Skills.SetOnChange(a.SkillsChanged)
	}
	if cfg.Host != nil {
		a.SetHost(cfg.Host)
	}
	if cfg.Log != nil {
		a.env.SessionPath = cfg.Log.Path
	}
	if cfg.InstructionFiles != nil {
		a.notes.changed(cfg.InstructionFiles()) // as they were when the prompt was made
	}
	if cfg.MCPConfigured && cfg.MCPTools != "direct" {
		// Listed from the start, so the list stays the same as servers connect.
		a.reg.Add(mcpSearch{reg: a.reg})
		a.reg.Add(mcpCall{})
	}
	if cfg.Snap != nil && cfg.Snap.Available() {
		a.env.Tree = cfg.Snap.Tree
		a.env.Diff = cfg.Snap.Diff
		a.env.Changes = cfg.Snap.ChangePatch
	}
	if !cfg.Headless {
		a.env.Ask = func(ctx context.Context, q tools.Question) (string, error) { return a.ui.Ask(ctx, q) }
	}
	a.env.Browser = tools.NewBrowser(a.pageAllowed)
	a.checker.Page = a.env.Browser.Judge
	a.env.MayRead = a.fileReads
	a.env.Spawn = a.spawn
	a.bg = tools.NewBackground()
	a.bg.SetNotify(a.backgroundEvent)
	a.env.BG = a.bg
	a.env.SpawnBackground = a.spawnBackground
	a.env.StartAgent = a.startTracked
	a.env.BuilderVerdict = a.builderVerdict
	a.env.TellAgent = a.tellAgent
	a.env.Agents = a.HelpersAtOnce
	a.env.UserSignal = a.inboxSignal
	a.env.UserWords = a.userWords
	a.env.PlanSteps = a.planSteps
	a.env.JudgeCheck = a.judgeCheck
	a.env.Complete = a.completeHelper
	if cfg.LSP != nil {
		a.env.Diagnose, a.env.Warm, a.env.Code = cfg.LSP.Diagnose, cfg.LSP.Warm, cfg.LSP.Query
		a.env.Symbols = cfg.LSP.SymbolsNow
	}
	a.lastStats = Stats{Model: cfg.Main.Info.ID, Provider: cfg.Main.Provider, CtxMax: windowOf(cfg.Main.Info.Context, cfg.ContextLimit)}
	a.SetSubagents(cfg.MaxSubagents)
	a.setupCodemode()
	a.logPictures()
	a.keepReasoningField()
	return a
}

// keepReasoningField marks the main model's client when the session log
// recorded that its server streams that model's reasoning in its own field
// (a reopened session, a reconnection): the first request then sends the
// earlier reasoning back, as the requests before did, and the prompt
// starts the same way. A log set later, and a model set later, are looked
// at again.
func (a *Agent) keepReasoningField() {
	a.mu.Lock()
	m, log := a.cfg.Main, a.cfg.Log
	a.mu.Unlock()
	if a.sub != "" || m.Client == nil || log == nil || !session.HasReasoningField(log.Path, m.Info.ID) {
		return
	}
	m.Client.MarkReasoningField()
	a.mu.Lock()
	a.fieldLogged = m.Info.ID
	a.mu.Unlock()
}

// logReasoningField records, once in the session log, that the main
// model's server streams its reasoning in its own field, so a reopened
// session sends it back from its first request (keepReasoningField).
func (a *Agent) logReasoningField(m Model) {
	if a.sub != "" || !m.Client.ReasoningFieldSeen() {
		return
	}
	a.mu.Lock()
	first := a.fieldLogged != m.Info.ID
	a.fieldLogged = m.Info.ID
	a.mu.Unlock()
	if first {
		a.cfg.Log.ReasoningField(m.Info.ID)
	}
}

// logPictures has the session log keep pictures as they were sent once the
// main model's server signs its reasoning: a resumed session must send the
// same conversation, or that reasoning is refused. Once on, it stays on, so
// pictures sent on another model in between are kept as well; when it comes
// on, a conversation that holds pictures written as text is written again
// with them, as the reasoning to come is made behind them.
func (a *Agent) logPictures() {
	if a.sub != "" {
		return
	}
	a.mu.Lock()
	c, l := a.cfg.Main.Client, a.cfg.Log
	start := c.SignsReasoning() && !a.picsKept
	if start {
		a.picsKept = true
	}
	keep := a.picsKept
	var msgs []provider.Message
	if start {
		msgs = append(msgs, a.msgs...)
	}
	a.mu.Unlock()
	l.KeepImages(keep)
	if start && session.HasPictures(msgs...) {
		l.Reset(msgs)
	}
}

// logMCPTools records in the session log the MCP tools on the list a
// request is sent with, when they changed: the tools are part of what a
// server signs reasoning behind, and a resumed session lists the same ones
// again (LoadMessages, prepareExtensions).
func (a *Agent) logMCPTools(defs []provider.ToolDef) {
	var names []string
	for _, d := range defs {
		if isMCPTool(d.Function.Name) {
			names = append(names, d.Function.Name)
		}
	}
	sort.Strings(names)
	listed := strings.Join(names, "\n")
	a.mu.Lock()
	log, changed := a.cfg.Log, listed != a.mcpLogged
	a.mcpLogged = listed
	a.mu.Unlock()
	if changed {
		log.MCPTools(names)
	}
}

// builtinTools lists the tools for the model; lsp only when a language
// server is installed, and named for the languages it serves.
func builtinTools(cfg Config) []tools.Tool {
	var out []tools.Tool
	for _, t := range tools.All() {
		if t.Name() == "lsp" {
			if cfg.LSP == nil || !cfg.LSP.Available() {
				continue
			}
			t = tools.LSP{Langs: cfg.LSP.Installed()}
		}
		if t.Name() == "run_shell_command" {
			t = tools.RunShell{Sandboxed: cfg.Sandbox.Enforced(), MayAsk: !cfg.Headless}
		}
		out = append(out, t)
	}
	return append(out, cloudTools(cfg)...)
}

// SessionChanges are the files this conversation changed so far, by any
// means (the main agent, its subagents, commands), against the snapshot
// taken before its first turn; nil when there is none.
func (a *Agent) SessionChanges(ctx context.Context) []snapshot.Change {
	hc, _ := a.state.HostChanges(0)
	if a.cfg.Snap == nil || a.firstSnap == "" {
		return hostChanges(hc)
	}
	cs, err := a.cfg.Snap.Changes(ctx, a.firstSnap)
	if err != nil {
		return hostChanges(hc)
	}
	return append(cs, hostChanges(hc)...)
}

// noteFiles keeps the next line of what the turns did to the files, here
// and in the session's log, which a reopened session and kyro diff read.
func (a *Agent) noteFiles(e review.Event) {
	a.mu.Lock()
	a.files.Add(time.Now(), e)
	a.mu.Unlock()
	a.cfg.Log.Event(review.Kind, e)
}

// pendingSnap is the turn's snapshot while it is taken beside the model's
// reading of the request, so the request leaves without waiting for git.
type pendingSnap struct {
	done chan struct{}
	id   string // the snapshot ("" when none could be taken)
	text string // the user's message, for the file history
	turn int    // the turn's place in the list once it is added: the turns before it
}

// startSnap takes the turn's snapshot in the background. joinSnap waits for
// it: before the user-prompt hooks when there are any, before a reply's
// calls and the checks run on the files, and before the turn ends, so
// nothing works on the files before they are kept and the turn's record is
// whole when its end is shown.
func (a *Agent) startSnap(ctx context.Context, label, text string) {
	p := &pendingSnap{done: make(chan struct{}), text: text}
	a.mu.Lock()
	p.turn = len(a.turns)
	a.mu.Unlock()
	a.snapPending = p
	go func() {
		defer close(p.done)
		if id, err := a.cfg.Snap.Take(ctx, label); err == nil {
			p.id = id
		}
	}()
}

// joinSnap waits for the turn's snapshot, when one is being taken, and
// records it: the turn's own record (when the turn is in the list already;
// otherwise addTurn takes it from turnSnap), the file history (the turn
// starts there) and the session's first. It is called on the turn's
// goroutine only, and returns the turn's snapshot ("" for none).
func (a *Agent) joinSnap() string {
	p := a.snapPending
	if p == nil {
		return a.turnSnap
	}
	<-p.done
	a.snapPending = nil
	if p.id == "" {
		return ""
	}
	a.turnSnap = p.id
	a.mu.Lock()
	if p.turn < len(a.turns) && a.turns[p.turn].Snap == "" {
		a.turns[p.turn].Snap = p.id
	}
	a.mu.Unlock()
	if a.firstSnap == "" {
		a.firstSnap = p.id
	}
	a.noteFiles(review.Event{Op: review.Start, Snap: p.id, Text: firstLine(p.text, 200)})
	return p.id
}

// agentsAtWork reports whether an agent the conversation started is still
// at work behind it.
func (a *Agent) agentsAtWork() bool {
	for _, it := range a.bg.List() {
		if it.Running && it.Kind == tools.KindAgent {
			return true
		}
	}
	return false
}

// Files is what each turn of the session did to the files, for /diff.
func (a *Agent) Files() review.History {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.files.Copy()
}

// Snapshots is the store the turns' snapshots are in (nil: none).
func (a *Agent) Snapshots() *snapshot.Store { return a.cfg.Snap }

// LanguageServers lists the language servers running now, for the screen.
func (a *Agent) LanguageServers() []string {
	if a.cfg.LSP == nil {
		return nil
	}
	return a.cfg.LSP.Running()
}

// State is the shared tool state (task list, workflow, done gate).
func (a *Agent) State() *tools.State { return a.state }

// Mode returns the permission mode.
func (a *Agent) Mode() permission.Mode {
	a.perm.RLock()
	defer a.perm.RUnlock()
	return a.checker.Mode
}

// fileReads is the test of which files a tool that reads many by itself may
// read, by the rules as they are now.
func (a *Agent) fileReads() func(abs string) bool {
	a.perm.RLock()
	defer a.perm.RUnlock()
	return a.checker.FileReads()
}

// RepoMap is the map of the project's code as the repo_map tool gives it,
// for the user.
func (a *Agent) RepoMap(ctx context.Context, focus string) tools.Result {
	return tools.RepoMap{}.Run(ctx, a.env, map[string]any{"focus": focus})
}

// SkippedInBypass reports whether Bypass would let the call r asks about
// run without asking: its check in Bypass allows it. Kyro's own files, its
// sign-ins and saved ask rules still ask there.
func (a *Agent) SkippedInBypass(r PermissionRequest) bool {
	a.perm.RLock()
	c := *a.checker
	a.perm.RUnlock()
	c.Mode = permission.Full
	return c.Tool(r.Tool, r.Args).Decision == permission.Allow
}

// countUnasked sets the session's count of unasked calls to what its log
// kept: the calls, helpers' included, that ran unasked in it. A reopened,
// copied or forked conversation goes on counting from there.
func (a *Agent) countUnasked() {
	if a.unasked == nil || a.sub != "" {
		return
	}
	n := 0
	if path := a.LogPath(); path != "" {
		for _, e := range session.Events(path, "tool") {
			var d struct {
				Unasked bool `json:"unasked"`
			}
			if json.Unmarshal(e.Data, &d) == nil && d.Unasked {
				n++
			}
		}
	}
	a.unasked.Store(int64(n))
}

// UnaskedCalls is how many calls of this session ran in Bypass that Auto
// would have asked about (or blocked), subagents' included.
func (a *Agent) UnaskedCalls() int {
	if a.unasked == nil {
		return 0
	}
	return int(a.unasked.Load())
}

// SetMode changes the permission mode.
func (a *Agent) SetMode(m permission.Mode) {
	a.perm.Lock()
	a.checker.Mode = m
	a.perm.Unlock()
	a.cfg.Log.Event("mode", m.String())
}

// SetModel switches the main model.
func (a *Agent) SetModel(m Model) {
	a.mu.Lock()
	old := a.cfg.Main
	a.cfg.Main = m
	a.learned, a.charsPer, a.perPiece = 0, 0, 0 // another model or server: learn afresh
	a.lastStats.Model, a.lastStats.Provider, a.lastStats.CtxMax = m.Info.ID, m.Provider, windowOf(m.Info.Context, a.cfg.ContextLimit)
	a.mu.Unlock()
	a.cfg.Log.Event("model", m.Provider+"/"+m.Info.ID)
	if old.Client != m.Client && old.Client.ReasoningFieldSeen() && old.Provider == m.Provider && old.Info.ID == m.Info.ID {
		m.Client.MarkReasoningField() // a new connection to the same model: its server still streams the field
	}
	a.keepReasoningField()
	m.Client.Switched(m.Info.ID) // its card is read again: the plan may differ
	a.logPlans(m.Client)
	a.logPictures()
	a.ui.Event(Event{Kind: EvStats, Stats: a.stats()})
}

// ClearModel leaves the agent with no main model, as at a first start: its
// server was removed. HasModel is false until SetModel.
func (a *Agent) ClearModel() {
	a.mu.Lock()
	a.cfg.Main = Model{}
	a.learned, a.charsPer, a.perPiece = 0, 0, 0
	a.lastStats.Model, a.lastStats.Provider, a.lastStats.CtxMax = "", "", 0
	a.mu.Unlock()
	a.cfg.Log.Event("model", "")
	a.slotsChanged()
	a.ui.Event(Event{Kind: EvStats, Stats: a.stats()})
}

// Model returns the main model.
func (a *Agent) Model() Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Main
}

// SetEffort changes the reasoning effort, and records it in the session log.
func (a *Agent) SetEffort(e string) {
	a.mu.Lock()
	changed := a.cfg.Effort != e
	a.cfg.Effort = e
	a.mu.Unlock()
	if changed && a.sub == "" {
		a.cfg.Log.Effort(e) // a reopened session goes on at it
	}
}

// RestoreEffort sets the reasoning level a reopened session recorded,
// without recording it again.
func (a *Agent) RestoreEffort(e string) {
	a.mu.Lock()
	a.cfg.Effort = e
	a.mu.Unlock()
}

// Effort returns the reasoning effort.
func (a *Agent) Effort() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Effort
}

// Messages returns a copy of the conversation.
func (a *Agent) Messages() []provider.Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]provider.Message(nil), a.msgs...)
}

// LoadMessages replaces the conversation (resume). The user's messages in
// it can be rewound to; their files cannot, as no snapshot belongs to them.
//
// A conversation that holds signed reasoning goes on under the system prompt
// it was sent with, as its session log recorded it: the server refuses that
// reasoning behind any other. What changed since (a new day, memory,
// instructions) is told to the model as a note, and today's prompt takes
// over at the next compaction or new conversation.
func (a *Agent) LoadMessages(m []provider.Message) {
	a.mu.Lock()
	log := a.cfg.Log
	a.mu.Unlock()
	sent, ok := log.SentSystem()
	var files review.History
	if log != nil && a.sub == "" {
		files = review.Read(log.Path)
	}
	var listed []string
	if ok && a.sub == "" && signedIn(m) {
		listed = log.SentMCPTools()
	}
	if a.sub == "" {
		a.countUnasked() // the reopened conversation's, from its log
	}
	a.mu.Lock()
	a.msgs = m
	a.turns = turnsFrom(m)
	a.redo = nil // undos of the conversation left are not this one's
	a.files = files
	a.nestedSeen = nil
	a.freshSystemLocked() // today's date is told at its next step, unless its kept prompt says it
	a.startAgainLocked("resume")
	a.sysLogged, a.mcpLogged, a.mcpKept = "", "", nil
	if ok && a.sub == "" && signedIn(m) {
		a.keepSystemLocked(sent)
		// Its tools are part of what the reasoning was signed behind too:
		// the MCP tools it listed are listed again (prepareExtensions).
		a.mcpLogged = strings.Join(listed, "\n")
		a.mcpKept = map[string]bool{}
		for _, n := range listed {
			a.mcpKept[n] = true
		}
	}
	a.mu.Unlock()
	a.forgetSubagentsNote()
	a.bg.Forget()
	a.takeHeld() // what ended belongs to the conversation left
}

// stateTools are the tools whose calls change the state a session log
// keeps (see logState).
var stateTools = map[string]bool{"workflow": true, "todo_write": true, "approve_plan": true}

// logState writes the workflow, the task list and the goal to the session
// log when they changed, so a session reopened later goes on with them.
func (a *Agent) logState() {
	b, err := json.Marshal(a.state.Record())
	if err != nil {
		return
	}
	a.mu.Lock()
	same := string(b) == a.lastState
	a.lastState = string(b)
	log := a.cfg.Log
	a.mu.Unlock()
	if !same {
		log.Event("state", json.RawMessage(b))
	}
}

// ClosedAgent is an agent that was at work when Kyro closed.
type ClosedAgent struct {
	ID   int    `json:"id"`
	Role string `json:"role"`
}

// Closed is what was at work when Kyro closed, as the session log keeps it.
type Closed struct {
	Phase  string        `json:"phase,omitempty"`
	Agents []ClosedAgent `json:"agents,omitempty"`
	Jobs   []string      `json:"jobs,omitempty"`
}

// leftRunning reports whether this process leaves the jobs its tools
// started running as it closes (tools.LeaveRunning: kyro --kill, kyro
// stop, SIGTERM, the console window closed); a test sets it.
var leftRunning = tools.Leaving

// AtClose says what is still at work as Kyro closes: the workflow's phase
// and the agents and jobs running. It is false when nothing is. The jobs
// are left out when Kyro leaves them running: they did not stop, and a
// reopened session must not start a second copy of them.
func (a *Agent) AtClose() (Closed, bool) {
	var c Closed
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" {
		c.Phase = wf.Phase
	}
	leaving := leftRunning()
	for _, it := range a.bg.List() {
		switch {
		case !it.Running:
		case it.Kind == tools.KindAgent:
			c.Agents = append(c.Agents, ClosedAgent{ID: it.ID, Role: it.Role})
		case leaving:
		default:
			c.Jobs = append(c.Jobs, it.Label)
		}
	}
	return c, c.Phase != "" || len(c.Agents) > 0 || len(c.Jobs) > 0 || a.inTurn.Load()
}

// Resumed is where a reopened session's workflow stood when Kyro closed.
type Resumed struct {
	Phase   string        // the phase it was in ("" when no workflow was running)
	Stopped []ClosedAgent // the agents still at work when Kyro closed
	// Elsewhere: the workflow is still open in another Kyro window, and
	// this conversation goes on in a copy of its session, without it.
	Elsewhere bool
	// Dropped: the workflow an older Kyro kept was still in its plan
	// phase, so it was not taken back; PlanFile is the plan it had.
	Dropped  bool
	PlanFile string
	// Goal is the goal it kept, as it came back (nil: none).
	Goal *tools.Goal
	// HeldGoal is the goal still set in the other Kyro window, for a copy
	// (Elsewhere): its words. The copy does not take it.
	HeldGoal string
	// Jobs are the background jobs (a server, a watcher) running when
	// Kyro last closed this conversation, after its last message: they
	// stopped with it, and what they served is down.
	Jobs []string
}

// Notice says it for the screen: "The workflow was in Review when Kyro
// closed; agent 3 (reviewer) had not reported" ("" when no workflow ran),
// and the goal still set.
func (r Resumed) Notice() string {
	n, gn := r.FlowNotice(), r.GoalNotice()
	switch {
	case gn == "":
	case n == "":
		n = gn
	default:
		n += ". " + gn
	}
	if jn := r.JobsNotice(); jn != "" {
		if n != "" && !strings.HasSuffix(n, ".") {
			n += "."
		}
		n = strings.TrimSpace(n + " " + jn)
	}
	return n
}

// JobsNotice says the background jobs that stopped when Kyro closed ("" for
// none): the owner's reply said its page was "still running" on its
// address, which was down once the session closed (kd-014).
func (r Resumed) JobsNotice() string {
	switch len(r.Jobs) {
	case 0:
		return ""
	case 1:
		return "Its background job stopped when Kyro closed: " + jobWords(r.Jobs) + ". What it served is down until it is started again."
	}
	return "Its background jobs stopped when Kyro closed: " + jobWords(r.Jobs) + ". What they served is down until they are started again."
}

// jobWords are jobs by their commands, each cut short, at most four.
func jobWords(jobs []string) string {
	var out []string
	for i, j := range jobs {
		if i == 4 {
			out = append(out, fmt.Sprintf("and %d more", len(jobs)-4))
			break
		}
		if r := []rune(strings.TrimSpace(j)); len(r) > 120 {
			j = string(r[:119]) + "…"
		}
		out = append(out, strings.TrimSpace(j))
	}
	return strings.Join(out, "; ")
}

// GoalNotice is the goal still set, as sentences of their own ("" when none
// is): "The goal is still set: ... Your next message carries it on, or
// /goal resume."
func (r Resumed) GoalNotice() string {
	g := r.Goal
	switch {
	case r.HeldGoal != "" && r.Phase != "":
		return "The goal stays there too: " + tools.FullStop(tools.Clause(r.HeldGoal))
	case r.HeldGoal != "":
		return "The goal is still set in the other Kyro window: " + tools.FullStop(tools.Clause(r.HeldGoal)) + " Kyro does not carry it on in this copy."
	case g == nil || g.Status != "active" && g.Status != "paused" && g.Status != "blocked":
		return ""
	case g.Status == "active":
		return fmt.Sprintf("The goal is still set: %s (%d of %d criteria passed before Kyro closed). Your next message carries it on, or /goal resume.", g.Words(), g.Passing(), len(g.Criteria))
	}
	then := "/goal resume carries it on; /goal clear ends it."
	if g.Why == GoalTurnsOff {
		then = "Each /goal resume gives it one turn; /goal clear ends it."
	}
	why := "."
	if w := tools.Clause(g.Why); w != "" {
		why = ": " + tools.FullStop(w)
	}
	return fmt.Sprintf("The goal is %s%s Goal: %s %s", g.Status, why, tools.FullStop(g.Words()), then)
}

// FlowNotice is where the workflow stood, with no closing full stop (""
// when no workflow ran).
func (r Resumed) FlowNotice() string {
	if r.Dropped {
		n := "The workflow was still planning when Kyro closed, so it was not reopened"
		if r.PlanFile != "" {
			n += "; its plan stays in " + r.PlanFile
		}
		return n
	}
	if r.Phase == "" {
		return ""
	}
	if r.Elsewhere {
		return "The workflow is still open in the other Kyro window, in " + phaseName(r.Phase) + ": it does not run in this copy"
	}
	n := "The workflow was in " + phaseName(r.Phase) + " when Kyro closed"
	if who := agentList(r.Stopped); who != "" {
		n += "; " + strings.ToLower(who[:1]) + who[1:] + " had not reported"
	}
	return n
}

// modelNote says it for the model, at the next turn.
func (r Resumed) modelNote() string {
	n := r.flowNote()
	if len(r.Jobs) > 0 {
		jn := "[Kyro] The background jobs this session left running stopped when Kyro closed (" + jobWords(r.Jobs) + "): what they served (a page at its address) is down now. Start them again before you say it runs or give its address."
		if n == "" {
			n = jn
		} else {
			n += " " + jn
		}
	}
	if r.HeldGoal != "" {
		gn := "[Kyro] This conversation goes on in a copy of a session still open in another Kyro window, which holds its goal: " + tools.FullStop(strings.TrimSpace(r.HeldGoal)) + " Kyro does not carry the goal on here: do not work towards it unless the user asks."
		if n == "" {
			return gn
		}
		return n + " The other window also holds its goal: " + tools.FullStop(strings.TrimSpace(r.HeldGoal)) + " Kyro does not carry the goal on here either: do not work towards it unless the user asks."
	}
	if g := r.Goal; g != nil && g.Status == "active" {
		gn := "[Kyro] This session was reopened with its goal still set: " + tools.FullStop(strings.TrimSpace(g.Text)) + " Kyro keeps it going at the end of each turn, as before."
		if n == "" {
			return gn
		}
		return n + " " + gn
	}
	return n
}

func (r Resumed) flowNote() string {
	if r.Dropped {
		n := "[Kyro] This session's workflow was still planning when Kyro closed, and it was dropped: a workflow now builds an approved plan."
		if r.PlanFile != "" {
			n += " Its plan stays in " + r.PlanFile + "."
		}
		return n + " Do not carry it on unless the user asks; then plan it with the /plan steps and approve_plan first."
	}
	if r.Phase == "" {
		return ""
	}
	if r.Elsewhere {
		return fmt.Sprintf("[Kyro] This conversation goes on in a copy of a session that is still open in another Kyro window, where its workflow is in its %s phase. The workflow does not run here: do not carry on with its phase or start its agents again, since the other window may be at work on the same files. Start a new workflow only if the user asks for one.", strings.ReplaceAll(r.Phase, "_", " "))
	}
	n := fmt.Sprintf("[Kyro] This session was reopened during a workflow, in its %s phase. Agents it had running stopped when Kyro closed: look at the files (git status), then carry on with the phase, starting its agent again if it had one.", strings.ReplaceAll(r.Phase, "_", " "))
	if who := agentList(r.Stopped); who != "" {
		n += " " + who + " stopped before reporting."
	}
	return n
}

// phaseName is a workflow phase as the screen names it: "Review", "Final checks".
func phaseName(p string) string {
	p = strings.ReplaceAll(p, "_", " ")
	if p == "" {
		return p
	}
	return strings.ToUpper(p[:1]) + p[1:]
}

// agentList names agents: "Agent 3 (reviewer)", "Agents 3 (reviewer) and 4 (critic)".
func agentList(list []ClosedAgent) string {
	var names []string
	for _, c := range list {
		names = append(names, fmt.Sprintf("%d (%s)", c.ID, c.Role))
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "Agent " + names[0]
	}
	return "Agents " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// ResumeFrom takes back the workflow, the task list and the goal the
// session log at path kept, once LoadMessages has loaded its conversation.
// When a workflow was running, the model is told at the next turn where it
// stood. A log from before Kyro kept its state loads as it is.
func (a *Agent) ResumeFrom(path string) Resumed {
	evs := session.LastEvents(path, "state", "closed", "message")
	jobs := closedJobs(evs)
	st, ok := evs["state"]
	var rec tools.StateRecord
	if !ok || json.Unmarshal(st.Data, &rec) != nil {
		r := Resumed{Jobs: jobs}
		if len(jobs) > 0 {
			a.mu.Lock()
			a.resumeNote = r.modelNote()
			a.mu.Unlock()
		}
		return r
	}
	a.state.Restore(rec)
	a.state.RestoreChecklist(rec.Checklist, a.env.Approvals)
	r := Resumed{Goal: a.state.GoalSnapshot(), Jobs: jobs}
	if r.Goal != nil {
		a.goalMu.Lock()
		a.goalSaid = r.Goal.Seq // said by the notice
		a.goalMu.Unlock()
	}
	if wf := rec.Workflow; wf != nil && wf.Phase == "plan" {
		r.Dropped, r.PlanFile = true, wf.PlanFile // Restore did not take it back
	} else if wf != nil && wf.Phase != "done" {
		// The plan's approval is not restored from the log: the record
		// outside the project keeps it, and a plan changed since needs
		// approving again. The phase is the one it goes on in: one an
		// earlier Kyro kept in its own order is moved to the new.
		r.Phase = wf.Phase
		if _, now := a.state.Snapshot(); now != nil {
			r.Phase = now.Phase
		}
		// What was at work when Kyro closed, if it closed after the
		// state was kept: an older close belongs to an earlier run.
		if c, ok := evs["closed"]; ok && !c.T.Before(st.T) {
			var cl Closed
			if json.Unmarshal(c.Data, &cl) == nil {
				r.Stopped = cl.Agents
			}
		}
	}
	a.mu.Lock()
	a.resumeNote = r.modelNote()
	a.mu.Unlock()
	a.logState() // this log keeps it from now on
	return r
}

// closedJobs are the background jobs the log's last close stopped, when
// that close came after its last message (an older close belongs to an
// earlier run, whose jobs were started again or not needed since).
func closedJobs(evs map[string]session.Event) []string {
	c, ok := evs["closed"]
	if !ok {
		return nil
	}
	if m, ok := evs["message"]; ok && m.T.After(c.T) {
		return nil
	}
	var cl Closed
	if json.Unmarshal(c.Data, &cl) != nil {
		return nil
	}
	return cl.Jobs
}

// ResumeCopyOf is ResumeFrom for a conversation that goes on in a copy of
// the session log at path, which another Kyro has open. Its workflow, task
// list and goal stay with that Kyro, where agents may be at work on the
// same files, so none of them is taken. When its workflow is running or
// its goal is still set, the screen says so and the model is told at the
// next turn not to carry them on here.
func (a *Agent) ResumeCopyOf(path string) Resumed {
	st, ok := session.LastEvent(path, "state")
	var rec tools.StateRecord
	if !ok || json.Unmarshal(st, &rec) != nil {
		return Resumed{}
	}
	var r Resumed
	if wf := rec.Workflow; wf != nil && wf.Phase != "done" {
		r.Phase = wf.Phase
	}
	if g := rec.GoalState; g != nil {
		switch g.Status {
		case "agreeing", "active", "paused", "blocked":
			r.HeldGoal = g.Text
		}
	}
	if r.Phase == "" && r.HeldGoal == "" {
		return Resumed{}
	}
	r.Elsewhere = true
	a.mu.Lock()
	a.resumeNote = r.modelNote()
	a.mu.Unlock()
	return r
}

// Resume takes back what the session kept, once LoadMessages has loaded
// its conversation: ResumeFrom on the log, and ResumeCopyOf too when the
// log is a copy of a session another Kyro has open. A copy reopened keeps
// the task list it kept itself; the workflow of the session it copied
// stays with the other Kyro.
func (a *Agent) Resume() Resumed {
	var own Resumed
	if a.cfg.Log != nil {
		own = a.ResumeFrom(a.cfg.Log.Path)
	}
	if a.cfg.CopyOf == "" || own.Phase != "" || own.Dropped || own.Goal != nil {
		return own // a workflow or goal the copy runs itself goes on here, or was dropped
	}
	return a.ResumeCopyOf(a.cfg.CopyOf)
}

// takeHookStartNote returns what imported plugins' session_start hooks
// printed, once: it goes on the conversation's first message, and is kept
// for the next conversation that starts (startAgainLocked).
func (a *Agent) takeHookStartNote() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := strings.TrimSpace(a.hookStartNote)
	a.hookStartNote = ""
	if n != "" {
		a.hookStartKept = n
	}
	return n
}

// startAgainLocked has what imported plugins' session_start hooks printed
// reach a conversation that starts again (why: "clear", "resume" or
// "compact"): a new one, one reopened, a compaction's summary in place of
// the message that held it. Their words last taken go on its next user
// message, unless the hooks are run again first (takeHookStartAgain). A
// subagent's conversation gets none. Call with a.mu held.
func (a *Agent) startAgainLocked(why string) {
	if a.sub != "" {
		return
	}
	if a.sessionStarted { // before the hooks' first run, that run is the start
		a.hookStartAgain = why
	}
	if a.hookStartNote == "" {
		a.hookStartNote = a.hookStartKept
	}
}

// takeHookStartAgain returns why the conversation started again since the
// session_start hooks last ran ("clear", "resume", "compact"; "" for
// none), once: the imported hooks may run again with it as Claude Code's
// source, and what they print then replaces the kept words in
// hookStartNote.
func (a *Agent) takeHookStartAgain() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	why := a.hookStartAgain
	a.hookStartAgain = ""
	return why
}

// userSaid reports whether the user's own words in this conversation (what
// they sent, a pasted install command included) hold source: in any case,
// a trailing / or .git aside, owner/repo for its GitHub address and the
// other way round, each where a name starts (never inside another address
// or path). A link the model found itself (a web search, a page, a file)
// is not one, so installing it asks the user first; nor is a source of one
// bare word (pdf, docs), which the user may have written for anything else.
func (a *Agent) userSaid(source string) bool {
	forms := saidForms(source)
	if len(forms) == 0 {
		return false
	}
	var texts []string
	a.mu.Lock()
	for _, t := range a.turns {
		texts = append(texts, t.Text)
	}
	a.mu.Unlock()
	texts = append(texts, a.userWords()...)
	for _, t := range texts {
		t = saidText(t)
		for _, f := range forms {
			for i := 0; ; {
				j := strings.Index(t[i:], f.text)
				if j < 0 {
					break
				}
				j += i
				if saidStart(t, j, f.short) && saidEnd(t[j+len(f.text):]) {
					return true
				}
				i = j + 1
			}
		}
	}
	return false
}

// saidText is the user's words as userSaid compares them: lower case, /
// for \, with no scheme or www. in front of an address.
func saidText(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer(`\`, "/", "https://", "", "http://", "", "www.", "").Replace(s)
}

// saidForm is one way the user may have written a source; short is
// owner/repo (or a folder named so), which must not follow : @ or ~ either.
type saidForm struct {
	text  string
	short bool
}

// reOwnerRepo is owner/repo, as GitHub's short form and pi's write it.
var reOwnerRepo = regexp.MustCompile(`^[a-z0-9_-][a-z0-9_.-]*/[a-z0-9_.-]+$`)

// saidForms are the ways the user may have written source: as it is,
// owner/repo and the GitHub addresses that hold it (github.com/o/r,
// github:o/r, git@github.com:o/r), and a folder with or without ./ in
// front. None for a bare word (no / : @ or .).
func saidForms(source string) []saidForm {
	s := saidText(strings.TrimSpace(source))
	s = strings.TrimRight(s, "/")
	s = strings.TrimSuffix(s, ".git")
	s = strings.TrimRight(s, "/")
	if !strings.ContainsAny(s, "/:@.") {
		return nil
	}
	var forms []saidForm
	seen := map[string]bool{}
	add := func(text string, short bool) {
		if text != "" && !seen[text] {
			seen[text] = true
			forms = append(forms, saidForm{text, short})
		}
	}
	add(s, reOwnerRepo.MatchString(s))
	repo, ok := strings.CutPrefix(s, "github.com/")
	if !ok && reOwnerRepo.MatchString(s) {
		repo, ok = s, true
	}
	if ok && repo != "" {
		add(repo, true)
		add("github.com/"+repo, false)
		add("github:"+repo, false)
		add("github.com:"+repo, false)
	}
	if rest, dot := strings.CutPrefix(s, "./"); dot {
		add(rest, true)
	} else if reOwnerRepo.MatchString(s) {
		add("./"+s, false)
	}
	return forms
}

// saidStart reports whether a match at j in t starts a name there: at the
// start, or after a character no name goes on (a space, a quote), never
// after / (it is then part of another address or path), and owner/repo
// (short) not after : @ or ~ either (another host's git address, an npm
// scope, a home folder).
func saidStart(t string, j int, short bool) bool {
	if j == 0 {
		return true
	}
	c := t[j-1]
	if saidWordByte(c) || c == '/' {
		return false
	}
	return !short || !strings.ContainsRune(":@~", rune(c))
}

// saidEnd reports whether rest, what follows a match, ends the name there:
// nothing, a character no name goes on (a space, /, #, @), .git, or a full
// stop that ends the sentence.
func saidEnd(rest string) bool {
	end := func(s string) bool { return s == "" || !saidWordByte(s[0]) }
	switch {
	case end(rest):
		return true
	case strings.HasPrefix(rest, ".git") && (end(rest[4:]) || rest[4] == '.'):
		return true
	}
	return rest[0] == '.' && end(rest[1:])
}

// saidWordByte: a letter, digit or one of _ - . that goes on a name, so a
// match must not be inside a longer one.
func saidWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
}

// takeResumeNote returns the note for a reopened workflow, once.
func (a *Agent) takeResumeNote() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := a.resumeNote
	a.resumeNote = ""
	return n
}

// Reset starts a clean conversation. Skills another process changed since
// the last look join its system prompt.
func (a *Agent) Reset() []tools.BackgroundItem {
	a.refreshSkills()
	a.mu.Lock()
	a.msgs = nil
	a.lastPrompt = 0
	a.turns = nil
	a.redo = nil // undos of the conversation left are not this one's
	a.files = review.History{}
	a.sentLen = 0
	a.freshSystemLocked() // the new conversation is told today's date at its first step
	a.startAgainLocked("clear")
	a.mcpKept = nil
	a.nestedSeen = nil
	ls := a.lastStats
	a.lastStats = Stats{Model: ls.Model, Provider: ls.Provider, CtxMax: ls.CtxMax}
	a.mu.Unlock()
	a.forgetSubagentsNote()
	a.state = tools.NewState()
	a.state.SetTokens(a.session.Load)
	a.env.State = a.state
	a.goalMu.Lock()
	a.goalSaid = 0
	a.goalMu.Unlock()
	a.lastEnd = nil
	a.asked.Store(false)
	if a.unasked != nil && a.sub == "" {
		a.unasked.Store(0) // the new conversation has run nothing unasked yet
	}
	// Agents work for the conversation that started them: they stop with
	// it. Jobs (a server, a watcher) keep running; the new conversation is
	// not told when they end.
	var stopped []tools.BackgroundItem
	for _, it := range a.bg.List() {
		if it.Running && it.Kind == tools.KindAgent {
			a.bg.Stop(it.ID, "the user")
			stopped = append(stopped, it)
		}
	}
	a.bg.Forget()
	go a.env.Browser.Close() // its page was the conversation's left
	a.crewMu.Lock()
	a.crew = nil
	a.crewMu.Unlock()
	a.inboxMu.Lock()
	a.inbox, a.words, a.held = nil, nil, nil
	a.inboxMu.Unlock()
	a.guide = guidance{}
	a.turnSnap, a.firstSnap = "", ""
	a.owedFrom = time.Time{} // the work left unchecked was the conversation left's
	a.mu.Lock()
	a.lastState, a.resumeNote = "", ""
	a.mu.Unlock()
	atomic.StoreInt64(&a.wfBase, a.session.Load())
	return stopped
}

// SetLog starts writing the conversation to another session log.
func (a *Agent) SetLog(l *session.Log) {
	if a.cfg.Log != nil {
		a.leftLog = a.cfg.Log.Path // a fork copies what it kept of its calls (Fork)
	}
	a.cfg.Log.Close()
	a.cfg.Log = l
	a.mu.Lock()
	a.sysLogged, a.mcpLogged, a.fieldLogged = "", "", "" // a new log has recorded no prompt yet
	a.mu.Unlock()
	a.cfg.CopyOf = "" // a log set later is its session's own
	if a.env != nil && l != nil {
		a.env.SessionPath = l.Path
	}
	a.logPictures()
	a.keepReasoningField()
}

func (a *Agent) add(m provider.Message) {
	a.mu.Lock()
	a.msgs = append(a.msgs, m)
	a.mu.Unlock()
	if a.sub == "" { // a subagent's conversation is not the session's
		a.cfg.Log.Message(m)
	}
}

func (a *Agent) stats() Stats {
	a.mu.Lock()
	s := a.lastStats
	a.mu.Unlock()
	_, wf := a.state.Snapshot()
	if wf != nil && wf.Phase != "done" {
		s.Phase = wf.Phase
	} else {
		s.Phase = ""
	}
	s.Unverified = a.state.Unverified()
	s.NoChecks = s.Unverified && !a.hasChecks()
	s.ChecksFailed = a.state.ChecksFailed()
	s.Checks = a.state.ChecksState()
	s.CompactAt = a.compactAt()
	return s
}

// Tokens is what this agent has cost so far: tokens read afresh (not from
// the server's cache) and tokens written.
func (a *Agent) Tokens() int64 { return a.own.Load() }

// TokensInOut is Tokens in its two parts: the tokens read afresh and the
// tokens written, so far.
func (a *Agent) TokensInOut() (in, out int64) { return a.ownIn.Load(), a.ownOut.Load() }

// SessionTokens is what the whole session has cost so far, subagents
// included: tokens read afresh and tokens written.
func (a *Agent) SessionTokens() int64 { return a.session.Load() }

// WorkflowTokens is what the session has used since the workflow started,
// subagents included.
func (a *Agent) WorkflowTokens() int64 { return a.session.Load() - atomic.LoadInt64(&a.wfBase) }

// workflowStart is when the workflow kept in s started, zero for none.
func workflowStart(s *tools.State) time.Time {
	if s == nil {
		return time.Time{}
	}
	if _, wf := s.Snapshot(); wf != nil {
		return wf.Started
	}
	return time.Time{}
}

// Stats returns the latest numbers for the status bar.
func (a *Agent) Stats() Stats { return a.stats() }

// Input is one message from the user.
type Input struct {
	Text   string        // as typed; /rewind lists it and puts it back in the input box
	Prompt string        // what is sent to the model, if not Text (attached files in front)
	Images []tools.Image // pictures sent with it
	Label  string        // the snapshot's name, if not one made from Text
	Told   []string      // what the user wrote before it, read with it
}

// Run handles one user message.
func (a *Agent) Run(ctx context.Context, input string) error {
	return a.RunInput(ctx, Input{Text: input})
}

// RunWith handles one user message with pictures. They go to the model as
// image parts, or through the vision model when the main model cannot see.
func (a *Agent) RunWith(ctx context.Context, text string, images []tools.Image) error {
	return a.RunInput(ctx, Input{Text: text, Images: images})
}

// RunInput handles one user message with its attachments. Under an active
// goal, Kyro carries the goal on after it.
func (a *Agent) RunInput(ctx context.Context, in Input) error {
	a.lastEnd = nil
	a.userWrote()
	return a.goalLoop(ctx, a.runTurn(ctx, in), false)
}

// runTurn is one turn for in, with no command's limits.
func (a *Agent) runTurn(ctx context.Context, in Input) error {
	in.Text, _ = a.KeepSecrets(in.Text)
	in.Prompt, _ = a.KeepSecrets(in.Prompt)
	a.turnTools, a.turnShell, a.turnWrite, a.turnCmd = nil, nil, nil, ""
	return a.turn(ctx, in, false)
}

// RunCommand runs a work command such as /review. /goal with words after
// it sets the goal; under an active goal, Kyro carries it on after the
// command.
func (a *Agent) RunCommand(ctx context.Context, c *commands.Command, args string) error {
	a.lastEnd = nil
	a.userWrote()
	if _, word := GoalWord(args); c.Name == "goal" && c.Agent == "" && strings.TrimSpace(args) != "" && !word {
		a.setGoal(args)
	}
	return a.goalLoop(ctx, a.runCommand(ctx, c, args), false)
}

func (a *Agent) runCommand(ctx context.Context, c *commands.Command, args string) error {
	text := c.Expand(args)
	if n, why, fixed := a.SubagentsFixed(); c.Agent != "" && fixed && n == 0 {
		// No subagent can start on the Kyro console here: the main agent
		// runs the command itself, with the command's own tools.
		a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("Running /%s here, not in a subagent: %s.", c.Name, why), Level: "info"})
	} else if c.Agent != "" {
		a.turnSnap = "" // a subagent's command changes no files
		defer a.stopHooks()
		a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("Running /%s in a %s subagent with a clean context.", c.Name, c.Agent), Level: "info"})
		// The command's own tool list holds for the subagent too: /review
		// reads and runs git, nothing else.
		names, shell := c.ToolNames()
		task := text
		if note := limitsNote(c.Name, names, shell, nil, a.subagentToolNames()); note != "" {
			task += "\n\n" + note
		}
		rep, err := a.spawnLimited(ctx, c.Agent, c.Name, task, names, shell)
		if err != nil {
			return err
		}
		a.addTurn(provider.Message{Role: "user", Content: "/" + c.Name + " " + args}, Turn{Text: shownCommand(c.Name, args)})
		a.add(provider.Message{Role: "assistant", Content: rep})
		a.ui.Event(Event{Kind: EvText, Text: rep})
		a.ui.Event(Event{Kind: EvReplyDone})
		a.ui.Event(a.endEvent(false))
		return nil
	}
	a.turnTools, a.turnShell = c.ToolNames()
	a.turnWrite = c.Write
	a.turnCmd = c.Name
	a.env.Command = c.Name
	if a.turnTools != nil || len(a.turnShell) > 0 || len(a.turnWrite) > 0 {
		a.env.LiftLimits = a.liftLimits
	}
	defer func() {
		a.turnTools, a.turnShell, a.turnWrite, a.turnCmd, a.env.Command, a.env.LiftLimits = nil, nil, nil, "", "", nil
		a.env.ReadOnly = false
		a.lifted.Store(false)
	}()
	readOnly := a.turnTools != nil && !a.turnTools["write_file"] && !a.turnTools["edit"]
	a.env.ReadOnly = readOnly // a turn that changes no files installs nothing either
	prompt := fmt.Sprintf("[/%s] %s", c.Name, text)
	if note := limitsNote(c.Name, a.turnTools, a.turnShell, a.turnWrite, a.toolNames()); note != "" {
		prompt += "\n\n" + note
	}
	return a.turn(ctx, Input{Text: shownCommand(c.Name, args), Prompt: prompt}, readOnly)
}

// liftLimits ends the limits of the command running this turn once this
// step's tool calls are done: the user approved its plan to be built now,
// with every tool.
func (a *Agent) liftLimits() { a.lifted.Store(true) }

// planSteps are the /plan command's steps for what, to plan a workflow
// asked for before its plan ("" without a /plan command).
func (a *Agent) planSteps(what string) string {
	c := a.cfg.Commands["plan"]
	if c == nil {
		return ""
	}
	return c.Expand(what)
}

func shownCommand(name, args string) string {
	if args == "" {
		return "/" + name
	}
	return "/" + name + " " + args
}

func (a *Agent) turn(ctx context.Context, in Input, readOnly bool) (err error) {
	a.inTurn.Store(true)
	defer a.turnDone()
	defer a.inTurn.Store(false)
	defer a.memoryTurnDone() // what the turn did on machines is recorded at its end
	a.unfinished = ""
	input := in.Prompt
	if input == "" {
		input = in.Text
	}
	// How the turn ended, for the goal loop.
	end := turnEnd{Reason: "done"}
	if a.sub == "" {
		defer func() {
			a.joinSnap() // a turn that ended without its end event still records its snapshot
			end.Err = err
			if err != nil {
				end.Reason = "error"
			}
			a.lastEnd = &end
		}()
		a.turnSnap = ""
		a.mu.Lock()
		a.delivered = ""
		a.mu.Unlock()
		a.inboxMu.Lock()
		a.words = append([]string{in.Text}, in.Told...)
		a.inboxMu.Unlock()
		if in.Text != goalContinues {
			a.checklistUserWrote(strings.Join(append([]string{in.Text}, in.Told...), "\n"))
		} else if len(in.Told) > 0 {
			a.checklistUserWrote(strings.Join(in.Told, "\n"))
		}
		a.state.UpdateGoal(func(g *tools.Goal) {
			if g.Status == "agreeing" || g.Status == "active" {
				g.Turns++
			}
		})
	}
	goalOn := func() bool { return a.sub == "" && a.state.GoalActive() }
	if a.cfg.Snap != nil && a.sub == "" {
		if a.cfg.Snap.Available() {
			st := a.stats()
			st.Working, st.Stage = true, "snapshot"
			a.ui.Event(Event{Kind: EvStats, Stats: st})
			a.mu.Lock()
			a.redo = nil // a new turn: what was undone stays undone
			a.mu.Unlock()
			label := "before: " + firstLine(in.Text, 60)
			if in.Label != "" {
				label = in.Label
			}
			// Taken while the model reads the request: the files are joined
			// before anything runs on them and before the turn ends.
			a.startSnap(ctx, label, in.Text)
		}
		if !a.cfg.Snap.Available() && !a.snapWarned {
			a.snapWarned = true
			a.env.Tree, a.env.Diff, a.env.Changes = nil, nil, nil
			a.ui.Event(Event{Kind: EvNotice, Text: "Snapshots are off here (" + a.cfg.Snap.Reason + "), so /undo cannot restore files in this folder.", Level: "warn"})
		}
	}
	if a.sub == "" {
		a.prepareExtensions(ctx)
		defer a.stopHooks()
	}
	a.refreshInstructions()
	msg := a.userMessage(ctx, input, in.Images)
	var hook func() string
	if a.sub == "" && a.cfg.Ext != nil {
		if len(a.cfg.Ext.Hooks.List().UserPrompt) > 0 {
			a.joinSnap() // a hook may change files: it works on the files as snapshotted
		}
		hook = func() string {
			out := a.cfg.Ext.Hooks.UserPrompt(ctx, in.Text)
			a.hookNotices(out.Notices)
			return out.Output
		}
	}
	if block := a.guideTurnStart(hook, input, in.Text, len(a.Turns())); block != "" {
		appendNote(&msg, block)
	}
	if note := a.secretsNote(input); note != "" {
		appendNote(&msg, noteBlock([]string{note}))
	}
	if a.sub == "" && ctx.Err() != nil {
		// Stopped before anything was sent: the turn leaves no trace, as
		// when the snapshot was taken before the request.
		end.Reason = "user"
		a.ui.Event(a.endEvent(false))
		return nil
	}
	if a.sub == "" {
		if note := a.takeResumeNote(); note != "" {
			appendNote(&msg, noteBlock([]string{note}))
		}
		if note := a.takeHostNote(); note != "" {
			appendNote(&msg, noteBlock([]string{note}))
		}
		// What imported plugins' session_start hooks printed rides on the
		// conversation's first message, so the system prompt stays as it
		// was; and what memory knows of what the message names.
		if note := a.takeHookStartNote(); note != "" {
			appendNote(&msg, noteBlock([]string{note}))
		}
		if note := a.memoryTurnNote(in.Text); note != "" {
			appendNote(&msg, noteBlock([]string{note}))
		}
		if line := a.takeMemoryShown(); line != "" {
			// What rode on the message is shown, so the user sees when
			// memory was used, and for what.
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: line})
		}
		_, a.turnHost = a.state.HostChanges(1 << 30)
	}
	if a.sub == "" {
		// Background work that ended while no turn ran is told first.
		if note := a.endedNote(); note != "" {
			a.add(provider.Message{Role: "user", Content: note})
		}
		a.addTurn(msg, Turn{Text: in.Text, Snap: a.turnSnap}) // the snapshot, when joined already (a hook ran)
	} else {
		a.add(msg)
	}
	gates := 0
	cuts := 0          // replies in a row cut off: the output limit, a loop, calls that did not finish
	fulls := 0         // replies in a row that filled the context window
	pauses := 0        // replies in a row the server paused (pause_turn)
	reminded := false  // the model was told about background work as it tried to finish
	toldTools := false // the model was told once that it has tools
	usedTools := false // the model called a tool in this turn
	callsMade := 0     // a reviewer's or critic's tool calls, against callBudget
	unasked := false   // a question no one could answer (headless) was put this turn
	toldUnasked := false
	askedCall := false // a call written as text was asked for again as a tool call
	// The asks for proof at the end of the turn: for the pictures of a
	// changed screen (again after a later change than at the last ask, or
	// when none was taken), for proof where there are no checks, once more
	// for checks left failing, to try a change made on a host there, and,
	// once they are used up, for a reply that says the work is unproven.
	shotAsks, proofAsks := 0, 0
	var shotAskedAt time.Time
	failNoted, hostAsked, unprovenNoted := false, false, false
	touched := false // a call that may change files ran: not one that only looks
	// heavy: a change of this turn beyond a trivial one was left to prove,
	// so a reply that ends it with its "Checked:" block higher up is asked
	// once to put it last.
	heavy, blockAsked := false, false
	// report is the turn's last reply that ended on that block, and
	// reportAt the last change when it came: the answer the turn delivers
	// when a note of Kyro's that asks nothing of the work (the task list's,
	// what still runs) draws a reply after it without one. reportStep is
	// the step whose reply it may still be delivered for: a step that runs
	// calls, or a note about the proof, moves past it.
	report, reportAt, reportStep := "", time.Time{}, -1
	// draft is the reply (its words) a note of Kyro's about the proof just
	// asked the model to write again (or to prove first); the reply that
	// comes back whole in its place, with no calls, makes it a draft on the
	// screens (EvDraft). A note that asks nothing of the work (the task
	// list's, what still runs) keeps that reply as the answer (report), so
	// it never makes a draft.
	draft := ""
	turnStart := time.Now()
	a.turnAt = turnStart
	// proofFrom is where the changes this turn must prove begin: its own
	// start, or that of an earlier turn that ended while an agent was at
	// work (a builder's step, a review), which no check followed.
	proofFrom := turnStart
	if a.sub == "" {
		if a.owedFrom.IsZero() {
			a.state.BeginTurn() // what this turn changes, apart from what came before
		} else {
			proofFrom = a.owedFrom
		}
	}
	deleteAsked := a.sub == "" && reDeleteAsk.MatchString(in.Text) && !strings.HasSuffix(strings.TrimSpace(in.Text), "?")
	for step := 0; step < a.cfg.MaxSteps; step++ {
		if err := a.maybeCompact(ctx); err != nil && ctx.Err() == nil {
			a.ui.Event(Event{Kind: EvNotice, Text: "Could not compact the context: " + err.Error(), Level: "warn"})
		}
		if a.sub == "" {
			if note := a.takeSystemNote(); note != "" {
				a.addNote(note)
			}
		}
		if a.sub != "" {
			// What the agent that started it passes on from the user.
			if msgs := a.takeInbox(); len(msgs) > 0 {
				a.addNote(passedOnNote(msgs))
			}
		}
		if a.sub == "" && step > 0 {
			if note := a.endedNote(); note != "" {
				a.addNote(note)
			}
			if msgs := a.takeInbox(); len(msgs) > 0 {
				a.addNote(inboxNote(msgs))
				if note := a.secretsNote(strings.Join(msgs, "\n")); note != "" {
					a.addNote(note)
				}
				a.cfg.Log.Event("user_during_turn", map[string]any{"messages": len(msgs)})
			}
		}
		res, err := a.call(ctx)
		if err != nil && ctx.Err() == nil && isOverflow(err) {
			// The server refused the prompt as too long: it holds less than
			// it reports. Remember that, compact, and try this step once more.
			est := a.estimate()
			a.learnWindow(est, statedLimit(err))
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: fmt.Sprintf(
				"The server refused a prompt of about %s tokens as too long; Kyro keeps the context under %s from now on and compacts.", kTok(est), kTok(a.window()))})
			if cerr := a.CompactAuto(ctx); cerr == nil {
				res, err = a.call(ctx)
			}
		} else if err != nil && ctx.Err() == nil && tooLarge(err) {
			// The server refused the request for its size in bytes (a long
			// history, many or large pictures): the window is not smaller
			// than reported. Compact, which makes the request smaller, and
			// try this step once more.
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: "The server refused the request as too large; Kyro compacts the conversation and tries again."})
			if cerr := a.CompactAuto(ctx); cerr == nil {
				res, err = a.call(ctx)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				a.unfinished = "user"
				end.Reason = "user"
				a.add(provider.Message{Role: "user", Content: "[Kyro] The user stopped you here."})
				a.ui.Event(a.endEvent(false))
				return nil
			}
			if ae := quotaError(err); ae != nil {
				// The weekly limit: news, not a failure. Nothing more is sent.
				end.Reason = "quota"
				a.refused(ae)
				if a.sub != "" {
					a.add(provider.Message{Role: "assistant", Content: "Stopped: weekly limit reached."})
				}
				a.ui.Event(a.endEvent(false))
				return nil
			}
			a.ui.Event(a.endEvent(false))
			return err
		}
		if res.TextToolCall {
			a.cfg.Log.Event("text_tool_call", len(res.ToolCalls))
		}
		end.Tools += len(res.ToolCalls)
		if draft != "" {
			// The reply asked for again, written whole and ending the turn,
			// takes the place of the one before it: not a line added to
			// that one, nor a step with calls (the proof asked for).
			if _, w := takeNext(res.Content); len(res.ToolCalls) == 0 && (res.FinishReason == "stop" || res.FinishReason == "") && redone(draft, w) {
				a.ui.Event(Event{Kind: EvDraft, Sub: a.sub})
				a.cfg.Log.Event("draft", nil)
			}
			draft = ""
		}
		if res.LastTurn {
			end.Reason = "last_turn"
			// The week's last turn: show the reply and end here. Every
			// request after it would be refused, so no tool runs, no gate,
			// no reminder, no compaction.
			a.add(provider.Message{Role: "assistant", Content: res.Content, ReasoningContent: res.Reasoning, Blocks: res.Blocks})
			a.lastTurn()
			a.ui.Event(a.endEvent(true))
			return nil
		}
		if res.FinishReason == "refusal" {
			// The model declined: what it wrote before that is not a reply
			// (the provider dropped it), so nothing is kept and the turn
			// ends, saying why.
			end.Reason = "refusal"
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: res.Refusal})
			a.cfg.Log.Event("refusal", res.Refusal)
			if a.sub != "" {
				a.add(provider.Message{Role: "assistant", Content: "Stopped: " + res.Refusal})
			} else {
				// What was declined is not sent again with the next turn.
				line, taken := a.leaveOutRefused()
				if taken && in.Label == "" { // a goal's own turn is not the user's to rephrase
					a.suggest = in.Text
				}
				a.ui.Event(Event{Kind: EvNotice, Level: "warn", Text: line})
			}
			a.ui.Event(a.endEvent(false))
			return nil
		}
		cutNoteText := ""
		full := false // the reply filled the context window: compacted at once
		client := a.Model().Client
		// On a Kyro console a reply's calls run only when it finished on
		// them (finish_reason "tool_calls"), and a call written as text in
		// its words or its thinking is only words, shown as it came.
		console := client.ConsolePreset()
		// A tag in the words of a server whose calls are always native
		// (Anthropic) or of a Kyro console, or of a reply that has
		// tool_calls, is not a call cut short.
		textCalls := !console && client.TextCalls() && (len(res.ToolCalls) == 0 || res.CallsFromText())
		// A console's reply with no calls that ends in one written as text
		// is asked for again, once a turn, as a call.
		textCall := console && len(res.ToolCalls) == 0 && !askedCall && res.FinishReason != "loop" &&
			(endsInCallMarkup(res.Content) || strings.TrimSpace(res.Content) == "" && endsInCallMarkup(res.Reasoning))
		unfinished := false // a console's reply whose calls did not all finish
		switch res.FinishReason {
		case "length":
			cuts++
			if textCall {
				break // asked for again below, as a call
			}
			cut := cutCalls(res, textCalls, console)
			cutNoteText = cutNote(cut)
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: cutNotice(cut)})
			a.cfg.Log.Event("cut_off", map[string]any{"calls": cut})
		case "context":
			// The conversation filled the context window, not the reply its
			// own cap: the conversation is compacted, the reply is not asked
			// for in smaller pieces, and it does not count as a cut.
			cut := cutCalls(res, textCalls, console)
			full, cuts = true, 0
			cutNoteText = fullNote(cut)
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: fullNotice(cut)})
			a.cfg.Log.Event("context_full", map[string]any{"calls": cut})
		case "loop":
			cuts++
			cutNoteText = "[Kyro] Your reply started writing the same thing over and over, so Kyro stopped it. Do not repeat yourself: carry on with the task from where you were, or finish if it is done."
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: "The reply kept repeating itself; Kyro stopped it and asked the model to carry on."})
		default:
			// A console's reply with calls that ended other than on them
			// (stop, or no reason) has a call that did not finish, and a
			// streamed call's JSON can look whole and still be cut: none of
			// them runs, and it counts as a reply cut off.
			if unfinished = console && len(res.ToolCalls) > 0 && res.FinishReason != "tool_calls"; unfinished {
				cuts++
				a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: "The reply ended before its tool calls finished, so none of them ran; Kyro asked the model to send them again."})
				a.cfg.Log.Event("unfinished_calls", map[string]any{"calls": len(res.ToolCalls), "finish": res.FinishReason})
			} else {
				cuts = 0
			}
		}
		if full {
			fulls++
		} else {
			fulls = 0
		}
		if client != nil && client.Kind == provider.KindAnthropic {
			mendInputs(res.ToolCalls) // the calls go back as they run
		}
		a.add(provider.Message{Role: "assistant", Content: res.Content, ReasoningContent: res.Reasoning, ToolCalls: res.ToolCalls, Blocks: res.Blocks})
		if res.FinishReason == "pause_turn" && len(res.ToolCalls) == 0 && pauses < 5 {
			// The server paused a long turn of its own: the reply goes back as
			// it is, with nothing after it, and the server carries on.
			pauses++
			continue
		}
		pauses = 0
		if unfinished {
			// The reply goes back as it came, and each of its calls gets a
			// result saying it was not run.
			outs := make([]provider.Message, len(res.ToolCalls))
			for i, tc := range res.ToolCalls {
				outs[i] = provider.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: unfinishedResult}
			}
			appendNote(&outs[len(outs)-1], noteBlock([]string{unfinishedNote}))
			for i := range outs {
				a.add(outs[i])
			}
			if cuts >= 3 {
				end.Reason = "cuts"
				if !goalOn() {
					a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: cutsStopped})
				}
				a.ui.Event(a.endEvent(false))
				return nil
			}
			continue
		}
		if textCall {
			// Never run: the model is asked once to send it as a call.
			askedCall = true
			notice, note := "The reply ended in a tool call written as text, which Kyro does not run; Kyro asked the model to send it as a tool call.", textCallNote
			if res.FinishReason == "length" {
				notice, note = "The reply reached the server's output limit in a tool call written as text, which Kyro does not run; Kyro asked for it again as a tool call, in smaller pieces.", textCallCutNote
			}
			a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: notice})
			a.cfg.Log.Event("text_call_asked", map[string]any{"finish": res.FinishReason})
			a.add(provider.Message{Role: "user", Content: note})
			continue
		}
		if full && len(res.ToolCalls) == 0 {
			if fulls >= 3 {
				// Compacting did not make room: another try fills it again.
				end.Reason = "context"
				if !goalOn() {
					a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: "The context window filled three times in a row, even after compacting; stopped here. Say \"continue\" to go on, or /new to start afresh."})
				}
				a.ui.Event(a.endEvent(false))
				return nil
			}
			a.makeRoom(ctx)
			a.addNote(cutNoteText)
			continue
		}
		if cutNoteText != "" && len(res.ToolCalls) == 0 {
			if cuts >= 3 {
				end.Reason = "cuts"
				if !goalOn() { // the goal carries on instead
					a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: cutsStopped})
				}
				a.ui.Event(a.endEvent(false))
				return nil
			}
			a.add(provider.Message{Role: "user", Content: cutNoteText})
			continue
		}
		if len(res.ToolCalls) > 0 {
			usedTools = true
		}
		for _, tc := range res.ToolCalls {
			touched = touched || !lookingTools[tc.Function.Name]
		}
		// What the reply says or thinks is its review of the pictures taken
		// before it.
		missed, faulted := a.reviewPictures(res.Content, res.Reasoning)
		if len(res.ToolCalls) == 0 && !toldTools && !usedTools && claimsNoTools(res.Content, res.Reasoning) {
			// The model sometimes answers as if it were a plain chat with no
			// tools, though the tools were sent with the request: tell it once.
			if own := a.ownTools(); len(own) > 0 {
				toldTools = true
				a.cfg.Log.Event("no_tools_claim", map[string]any{"sub": a.sub})
				a.add(provider.Message{Role: "user", Content: "[Kyro] You do have tools in this conversation, and the files are on this machine: " + strings.Join(own, ", ") + ". Do the task with them now (read the files, make the change, check it); do not ask for the code to be pasted."})
				continue
			}
		}
		if len(res.ToolCalls) == 0 {
			// While an agent works on a step, its work is not finished: it is
			// checked at the end of the turn its report wakes, with the
			// changes of the turn that started it.
			// Kyro checks the work itself: the project's own checks run when
			// the model finishes a change, and a failure goes back to it.
			// Checks that failed on the files as they are now are not run
			// again until a file changes: a question after a failure is
			// answered, not met with the same failure. With no checks to
			// run, the model proves the change itself; a reply that says
			// it is not verified, after one ask, ends the turn.
			// A builder (or an agent that edits the main agent's files) is
			// held to the same before its report goes back: it starts no
			// agents, and its own run is no reason to wait.
			// A command with no edit tools still changes files when its
			// shell commands write them: those are checked as any others.
			gated := (a.sub == "" || a.sharesState) && (!readOnly || a.state.ChangedSince(turnStart)) && ctx.Err() == nil
			busy := gated && a.sub == "" && len(a.bg.RunningAgents()) > 0
			settled := gated && !busy
			switch {
			case a.sub != "":
			case busy && a.owedFrom.IsZero():
				// Nothing is checked while an agent works: the turn that
				// ends with none at work checks this one's changes, and the
				// agent's, as its own.
				a.owedFrom = proofFrom
			case settled:
				a.owedFrom = time.Time{}
			}
			if settled && (touched || a.bgDuring(turnStart)) {
				// A background job's changes, an agent's, a hook's. A turn
				// that only looked, with nothing at work beside it, changed
				// nothing: what changed then is the user's own.
				a.catchUntracked(ctx, turnStart)
			}
			heavy = heavy || a.picturesCount() && a.state.Unverified() && !a.state.TrivialSince(proofFrom)
			said := notVerifiedSaid(res.Content)
			_, words := takeNext(res.Content)
			if has, _ := checkedLast(words); has {
				report, reportAt, reportStep = strings.TrimSpace(words), a.state.LastChange(), step
			}
			// A question at the end of the reply: the model may have stopped
			// to ask the user how to go on with a failure. An offer of more
			// work ("Want me to add a footer?") is no reason to leave the
			// work unproven, so it is asked for proof and pictures all the
			// same.
			asking := strings.HasSuffix(strings.TrimSpace(words), "?")
			if settled && !failNoted && !said && !asking && a.failingNoteDue(proofFrom, end.Reason) {
				// Left failing by this turn's change, with no change since
				// and no proof that it failed before the change: said once
				// more.
				failNoted = true
				draft = words
				a.cfg.Log.Event("failing_noted", nil)
				a.add(provider.Message{Role: "user", Content: a.failedAgainText()})
				continue
			}
			if settled && a.state.Unverified() && !a.checksBroken() {
				a.joinSnap()
				switch out, note := a.autoCheck(ctx); out {
				case checkFlowEnded:
					// The final checks only verify: the model reports what
					// failed, and nothing is fixed.
					a.ui.Event(Event{Kind: EvNotice, Level: "warn", Text: "The final checks failed, so the workflow is stopped as checks failed."})
					a.add(provider.Message{Role: "user", Content: note})
					continue
				case checkFailed:
					if gates < 3 {
						gates++
						a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "Checks failed after the change; the model is fixing it."})
						a.add(provider.Message{Role: "user", Content: note})
						continue
					}
					end.Reason = "checks"
					if !goalOn() {
						a.ui.Event(Event{Kind: EvNotice, Level: "warn", Text: "The project's checks still fail after three tries. Tell Kyro how to go on, or look at the failure above."})
					}
				case checkNeedsShot:
					// Asked again after a later change (a fix of what the
					// pictures showed), or when the reply took none and does
					// not say why; twice a turn at most, never for a turn
					// whose own changes were trivial. The list of what
					// pictures taken show is asked for once: a reply still
					// without it is told the work is unproven.
					again := shotAsks > 0 && !a.state.LastChange().After(shotAskedAt)
					if shotAsks < 2 && !(shotAsks > 0 && said) && !(again && len(a.state.ShotsMissing()) == 0) && !a.state.TrivialSince(proofFrom) {
						if again {
							note = shotAgainNote(a.state)
						}
						shotAsks++
						shotAskedAt = a.state.LastChange()
						draft = words
						a.cfg.Log.Event("shot_asked", map[string]any{"missing": a.state.ShotsMissing()})
						a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: NoticeShotAsked})
						a.add(provider.Message{Role: "user", Content: note})
						continue
					}
				case checkProveIt:
					if proofAsks < 2 && !(proofAsks > 0 && said) && !a.state.TrivialSince(proofFrom) {
						proofAsks++
						draft = words
						a.cfg.Log.Event("proof_asked", map[string]any{"files": len(a.state.SinceProof())})
						a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: NoticeProofAsked})
						a.add(provider.Message{Role: "user", Content: note})
						continue
					}
				case checkStopped:
					// Stopped, not failed: the model is told nothing and no
					// try is used. Esc ends the turn; a message from the user
					// is read at the next step, and the checks run again
					// when the model finishes.
					if ctx.Err() != nil {
						end.Reason = "user"
						a.ui.Event(a.endEvent(false))
						return nil
					}
					if a.hasUnread() {
						continue
					}
				}
			}
			if settled && !hostAsked && !said && !asking && a.env.Remote.Get() != nil && a.state.HostProofDue(turnStart) {
				// Kyro's checks run on this machine, not where the change
				// was made: the model tries it there, while it still can
				// (host mode is on), for this turn's changes. A question
				// (shall I restart the service?) waits for the user.
				hostAsked = true
				a.add(provider.Message{Role: "user", Content: hostProofNote})
				continue
			}
			if a.sub == "" && !readOnly {
				if note := a.guideFinish(res.Content); note != "" {
					reportStep = carried(reportStep, step)
					a.add(provider.Message{Role: "user", Content: note})
					continue
				}
			}
			if a.sub == "" && (!busy || !a.cfg.Wakes) {
				// The locked checklist: Kyro's rerun, at most two holds, one
				// audit, then its own block at the end of the reply. Where no
				// screen wakes Kyro (headless, RPC) the reply ends the run and
				// stops the agents still at work, so it is checked now too.
				if note := a.checklistEnd(ctx, asking); note != "" {
					draft = words
					a.add(provider.Message{Role: "user", Content: note})
					continue
				}
			}
			if (unasked || deleteAsked && !a.state.ChangedSince(turnStart)) && !toldUnasked && !reApproval.MatchString(res.Content) {
				// No one could answer a question this turn, or a delete the
				// user asked for was not made. Whatever was left undone must
				// say so, in words a reader cannot miss.
				toldUnasked = true
				draft = words
				a.add(provider.Message{Role: "user", Content: "[Kyro] If you left anything undone that deletes, overwrites or cannot be undone (one the request asked for, or one no one could answer a question about), write your reply again and say in it that it needs the user's approval. Otherwise repeat your reply as it was."})
				continue
			}
			if a.sub == "" && !reminded {
				if note := a.finishNote(); note != "" {
					reminded = true
					reportStep = carried(reportStep, step)
					a.add(provider.Message{Role: "user", Content: note})
					continue
				}
			}
			if settled && !unprovenNoted && !said && !asking && end.Reason != "checks" && a.state.Unverified() && !a.checksBroken() && !a.state.TrivialSince(proofFrom) {
				// The asks are used up and the work is still unproven: the
				// reply that ends the turn says so, whatever else it says.
				// Failing checks have notes of their own, and a question
				// waits for the user.
				unprovenNoted = true
				draft = words
				a.cfg.Log.Event("unproven_noted", nil)
				a.add(provider.Message{Role: "user", Content: unprovenNote(a.state)})
				continue
			}
			if settled && heavy && !blockAsked && !asking && (a.sub != "" || a.cfg.Answer == nil) {
				// The reply that ends a change's turn ends with what proved
				// it, or why nothing did: one that goes on after that block
				// is asked once to put it last, with the pictures as they
				// were taken. A reply that must be JSON alone is not. The
				// main agent's reply without one is asked once for it,
				// unless it says what it checked or that the work is not
				// verified, was told to already, reports checks that fail,
				// or an earlier reply of the turn ended on one, nothing
				// changed since.
				has, last := checkedLast(words)
				none := !has && a.sub == "" && !said && !unprovenNoted && !a.state.ChecksFailed() && !reCheckedSaid.MatchString(words) && (report == "" || a.state.LastChange().After(reportAt))
				if has && !last || none {
					blockAsked = true
					draft = words
					a.cfg.Log.Event("checked_asked", map[string]any{"none": none})
					a.add(provider.Message{Role: "user", Content: a.checkedNote(turnStart, none)})
					continue
				}
			}
			if a.sub == "" && ctx.Err() == nil {
				// Once the proof is settled: what a later conversation will
				// need (a machine worked on that memory has no note of, a
				// "remember" the user asked for), at most one step more.
				if note := a.memoryEndNote(); note != "" {
					reportStep = carried(reportStep, step)
					a.addNote(note)
					continue
				}
			}
			if end.Reason == "checks" && !a.state.ChecksFailed() {
				// The checks failed three times, but the turn went on and
				// they no longer fail on the files as they are.
				end.Reason = "done"
			}
			end.Reply = strings.TrimSpace(res.Content)
			if a.sub == "" && end.Reply == "" && ctx.Err() == nil {
				// A reply with no words for the user (a model that wrote its
				// answer in its thinking, and only its suggestion of the next
				// message as its reply) would end the turn in silence.
				a.ui.Event(Event{Kind: EvNotice, Level: "warn", Text: wordlessNotice(a.stats().Model, res.Reasoning)})
				a.cfg.Log.Event("wordless_reply", map[string]any{"thinking": len(res.Reasoning)})
			}
			if a.sub == "" {
				held := ""
				if reportStep == step {
					held = report
				}
				a.setAnswer(end.Reply, held, reportAt)
				if blk := a.takeChecklistBlock(); blk != "" {
					// Kyro's own count ends the reply, whatever the model said.
					end.Reply = strings.TrimSpace(end.Reply + "\n\n" + blk)
					a.mu.Lock()
					a.delivered = strings.TrimSpace(a.delivered + "\n\n" + blk)
					a.mu.Unlock()
					a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: blk})
					a.cfg.Log.Event("checklist_block", map[string]any{"text": blk})
				}
			}
			// A question in the reply waits for the user, in every mode.
			end.Asked = a.sub == "" && a.env.Ask != nil && asksInReply(end.Reply)
			a.ui.Event(a.endEvent(true))
			return nil
		}
		// Every call of the reply runs, or is answered with why it did not
		// (declined, blocked, failed, stopped), and gets
		// exactly one result with its tool_call_id: a refusal or an error
		// never drops the calls after it. They run in order, with two
		// exceptions. Calls next to each other that only look (read,
		// search, fetch, picture) and need no approval run side by side, up
		// to maxSideBySide at once; any other call ends such a group.
		// Several agent calls in one reply run side by side, as many at once
		// as helpers may run (HelpersAtOnce), but builders one after
		// another: one builder at a time works on a step, and the check for
		// that is made before each starts. The results follow the call
		// order, right after the reply, whatever the model.
		outs := make([]provider.Message, len(res.ToolCalls))
		imgs := make([][]tools.Image, len(res.ToolCalls))
		// A question typed in the reply is for the user to answer before
		// anything else is done: the calls that only look run as usual,
		// every other call waits for the user's approval (prepTool). That
		// approval is a tool prompt, which Bypass skips: there the calls
		// run, each counted as unasked. A <next> suggestion after the
		// question does not hide it.
		_, words := takeNext(res.Content)
		a.askFirst = a.sub == "" && a.env.Ask != nil && asksInReply(words)
		a.joinSnap() // no call works on the files before their snapshot is in
		stepAt := time.Now()
		var wg sync.WaitGroup
		for i := 0; i < len(res.ToolCalls); i++ {
			tc := res.ToolCalls[i]
			if ctx.Err() != nil {
				outs[i] = provider.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: stoppedNote}
				continue
			}
			if n := a.lookingCalls(res.ToolCalls[i:]); n > 1 {
				a.runSideBySide(ctx, res.ToolCalls[i:i+n], outs[i:i+n], imgs[i:i+n])
				i += n - 1
				continue
			}
			if tc.Function.Name == "agent" && a.sub == "" && a.HelpersAtOnce() > 1 && callRole(tc) != "builder" {
				wg.Add(1)
				go func(i int, tc provider.ToolCall) {
					defer wg.Done()
					imgs[i] = a.execTool(ctx, tc, &outs[i])
				}(i, tc)
				continue
			}
			imgs[i] = a.execTool(ctx, tc, &outs[i])
		}
		wg.Wait()
		a.askFirst = false
		if a.lifted.Swap(false) {
			a.turnTools, a.turnShell, a.turnWrite, a.turnCmd = nil, nil, nil, ""
			a.env.Command, a.env.LiftLimits = "", nil
		}
		if note := a.pictureNotes(missed, faulted, stepAt); note != "" && len(outs) > 0 {
			appendNote(&outs[len(outs)-1], note)
		}
		if note := a.tickProven(); note != "" && len(outs) > 0 {
			appendNote(&outs[len(outs)-1], noteBlock([]string{note}))
		}
		heavy = heavy || a.picturesCount() && a.state.Unverified() && !a.state.TrivialSince(proofFrom)
		if block := a.guideAfterStep(readOnly); block != "" && len(outs) > 0 {
			appendNote(&outs[len(outs)-1], block)
		}
		if a.subTools == nil && (a.sub == "reviewer" || a.sub == "critic") && len(outs) > 0 {
			// A review or a critique is worth about 20 tool calls: past that
			// it costs the workflow minutes and rarely finds more.
			before := callsMade
			callsMade += len(res.ToolCalls)
			if before < callBudget && callsMade >= callBudget {
				appendNote(&outs[len(outs)-1], noteBlock([]string{fmt.Sprintf("[Kyro] That is %d tool calls, the budget for a %s: finish what you are checking in a call or two, then write your report.", callsMade, a.sub)}))
			}
		}
		if cutNoteText != "" && !full && len(outs) > 0 {
			// A note as Kyro's others are, so it goes after the results as
			// a text block of its own, never inside the last one.
			appendNote(&outs[len(outs)-1], noteBlock([]string{cutNoteText}))
		}
		for i, tc := range res.ToolCalls {
			if tc.Function.Name == "ask_user" && strings.Contains(fmt.Sprint(outs[i].Content), noOneToAsk) {
				unasked = true
			}
		}
		var images []tools.Image
		for i := range outs {
			a.add(outs[i])
			images = append(images, imgs[i]...)
		}
		if len(images) > 0 {
			a.attachImages(ctx, images)
		}
		if ctx.Err() != nil {
			a.unfinished = "user"
			end.Reason = "user"
			a.add(provider.Message{Role: "user", Content: "[Kyro] The user stopped you here."})
			a.ui.Event(a.endEvent(false))
			return nil
		}
		if full {
			// Compacted once the calls have their results, so no call is
			// parted from its result; the note follows what is kept.
			a.makeRoom(ctx)
			a.addNote(cutNoteText)
		}
	}
	a.unfinished = "steps"
	end.Reason = "steps"
	switch {
	case a.sub != "": // the main agent reads its report, which says how far it got
		a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("Stopped after %d steps, before it finished.", a.cfg.MaxSteps), Level: "warn", Sub: a.sub})
	case !goalOn(): // under a goal, Kyro carries on instead
		a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("Stopped after %d steps. Say \"continue\" to go on.", a.cfg.MaxSteps), Level: "warn"})
	}
	a.ui.Event(a.endEvent(false))
	return nil
}

// redone reports a reply asked for again that was written whole: words of
// its own at least half as long as the reply before it, not a line added.
func redone(was, now string) bool {
	now = strings.TrimSpace(now)
	return now != "" && 2*len(now) >= len(strings.TrimSpace(was))
}

// liveTokens is how many tokens a reply has streamed so far, for the speed
// shown while it writes. A server that drafts (MTP, a draft model) sends
// several tokens in one piece (Kyro's engine on DeepSeek: about 2.9), so
// counting pieces showed half the speed or less. The pieces count with the
// tokens a piece held on the last reply (perPiece, 0 before one is known),
// and never fewer than the characters at 4.5 a token, which stays under
// the tokens of prose, code and tool calls alike, so a server that sends
// one token a piece still reads by its pieces.
func liveTokens(pieces, chars int, perPiece float64) float64 {
	return max(float64(pieces)*max(perPiece, 1), float64(chars)/4.5)
}

// perPieceOf is the tokens a streamed piece held in a whole reply, as its
// usage counts them (0 when it does not say, or the reply is too short to
// tell). Usage that counts tokens the stream never showed (a server's
// hidden reasoning: fewer than 2 characters a token) is not taken.
func perPieceOf(res *provider.Result) float64 {
	if res == nil || res.Usage.CompletionTokens <= 0 || res.Chunks < 16 {
		return 0
	}
	toks := float64(res.Usage.CompletionTokens)
	if float64(outputChars(res))/toks < 2 {
		return 0
	}
	return min(max(toks/float64(res.Chunks), 1), 8)
}

// outputChars is what a reply wrote: its words, its thinking and its calls.
func outputChars(res *provider.Result) int {
	n := len(res.Content) + len(res.Reasoning)
	for _, tc := range res.ToolCalls {
		n += len(tc.Function.Name) + len(tc.Function.Arguments)
	}
	return n
}

// call sends the conversation to the model and streams the reply.
func (a *Agent) call(ctx context.Context) (*provider.Result, error) {
	a.mu.Lock()
	m := a.cfg.Main
	a.mu.Unlock()
	if m.Client == nil {
		return nil, ErrNoModel
	}
	if a.sub == "" && m.Client.Displaced(a.convID()) {
		// Another conversation ran on a server that keeps one cache: this
		// prompt is read in full again, so the reasoning of the replies
		// before the last user message is left out, now and in later calls,
		// which then share the shorter start. Only while a workflow runs:
		// while the work is planned the prompt stays as it was, which is how
		// the gate learns that a server keeps several caches.
		if a.state.WorkflowActive() {
			a.dropOldReasoning()
		}
	}
	a.mu.Lock()
	a.sentLen = len(a.msgs)
	system := a.cfg.System
	perPiece := a.perPiece
	log, record := a.cfg.Log, a.sub == "" && m.Client.SignsReasoning() && system != a.sysLogged
	if record {
		a.sysLogged = system
	}
	a.mu.Unlock()
	if record {
		// The prompt the signed reasoning of this conversation is made
		// behind, for a resumed session to send again (LoadMessages).
		log.System(system)
	}
	msgs := shownTo(m.Info, append([]provider.Message{{Role: "system", Content: system}}, a.Messages()...))
	sentChars := a.toolChars() // the tool definitions as sent
	for _, mm := range msgs {
		sentChars += msgChars(mm)
	}
	req := provider.Request{
		Model: m.Info.ID, Messages: msgs, Tools: a.toolDefs(),
		MaxTokens: a.maxTokens(), Toggles: a.toggles(m),
	}
	if a.sub == "" && m.Client.SignsReasoning() {
		a.logMCPTools(req.Tools)
	}
	req.Effort = effortFor(a.Effort())
	st := a.stats()
	st.Working = true
	st.LiveTPS = 0
	st.Stage = "waiting"
	a.ui.Event(Event{Kind: EvStats, Stats: st})

	// Say so if the server stays silent for a long time. Headers or a
	// keep-alive line mean it is there and still reading the prompt.
	var gotFirst sync.Once
	firstCh := make(chan struct{})
	var heard atomic.Bool
	var askedAt atomic.Int64 // when the request went out (its turn on the server came)
	askedAt.Store(time.Now().UnixNano())
	var behind atomic.Value // who has the server while this call waits its turn
	behind.Store("")
	var note atomic.Value // the console's note's latest line, while it writes one (a model switch)
	note.Store("")
	var ahead atomic.Pointer[provider.Ahead] // Kyro's own calls the server answers before this one
	base := st                               // the goroutine's own copy: the stream's handler changes st
	req.Conv, req.ConvLabel, req.Priority = a.convID(), a.convLabel(), a.priority()
	req.Session = a.affinity()
	req.Helper = a.sub != ""
	if a.sub == "" {
		a.answer.begin(m.Client)
		defer a.answer.end()
		req.OnRequestID = a.answer.gotID
	}
	req.Fresh = a.freshTokens()
	req.OnHold = func(why string) { // the server's plan holds it: shown as the console's notes are
		note.Store(why)
		if why != "" {
			w := base
			w.Waiting = why
			a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
		}
	}
	req.OnQueue = func(holder string) {
		behind.Store(holder)
		if holder == "" {
			askedAt.Store(time.Now().UnixNano())
			return
		}
		w := base
		w.Waiting = waitTurnText(holder)
		a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
	}
	req.OnStart = func(s provider.Start) {
		if s.Ahead != nil {
			ahead.Store(s.Ahead)
		}
	}
	a.logPlans(m.Client)
	defer a.logPlans(m.Client)
	go func() {
		select {
		case <-firstCh:
			return
		case <-ctx.Done():
			return
		case <-time.After(silentNotice):
		}
		// How long it has waited shows on the working line, kept up to
		// date; the conversation gets one line only if nothing at all has
		// answered (busy, loading the model, or offline).
		warned := false
		for {
			w := base
			asked := time.Unix(0, askedAt.Load())
			if n, _ := note.Load().(string); n != "" {
				w.Waiting = n // the console says what it waits for
			} else if h, _ := behind.Load().(string); h != "" {
				w.Waiting = waitTurnText(h)
			} else if ah := ahead.Load(); ah != nil && len(ah.Labels) > 0 {
				// Kyro's own calls went out first: the line says so, with
				// no guess, and the server is known to be there.
				waited := time.Since(asked)
				at, done := ah.DoneAt()
				reading := waited
				if done && !at.IsZero() {
					reading = time.Since(at)
				}
				w.Waiting = aheadText(m.Info.ID, ah.Labels, ah.Own, done, waited, reading)
			} else if heard.Load() {
				w.Waiting = fmt.Sprintf("%s has not started writing yet · %s (%s)", m.Info.ID, waitText(time.Since(asked)), quietWhy(m))
			} else {
				w.Waiting = fmt.Sprintf("No reply from %s yet · %s", m.Info.ID, waitText(time.Since(asked)))
				if !warned {
					warned = true
					a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("No reply from %s yet after %s. It may be busy, loading the model, or offline. Esc to stop.", m.Info.ID, waitText(time.Since(asked))), Level: "info", Sub: a.sub})
				}
			}
			a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
			select {
			case <-firstCh:
				return
			case <-ctx.Done():
				return
			case <-time.After(waitTick):
			}
		}
	}()
	defer gotFirst.Do(func() { close(firstCh) })

	var first time.Time
	chunks, outChars := 0, 0
	lastEmit := time.Now()
	// Calls written as text stay off the screen; a server whose calls are
	// always native (Anthropic) has all its words shown. Such a server's
	// replies are not watched for loops either: they end at the max_tokens
	// sent with the request, and its words are never read for tags. A Kyro
	// console's words are all shown too, a call written in them included,
	// as it is never run.
	textCalls := m.Client.TextCalls()
	gate := callGate{off: !textCalls || m.Client.ConsolePreset()}
	var next nextGate            // the suggested next message stays off the screen
	var argsTool, argsID string  // the tool call being written and its id, for EvToolArgs
	var argsHead strings.Builder // the start of its arguments, where its file is named
	var argsLen int
	var argsSaid time.Time
	var loopR, loopC loopGuard
	var wordsR, wordsC callFilter             // the model's own words, without calls written out as text
	loopAll := loopGuard{minRun: loopArgsRun} // everything, tool calls' arguments too, at a far higher bar
	var looped strings.Builder                // what streamed before the loop was seen, for the history
	var loopedR strings.Builder
	req.OnAlive = func(string) { heard.Store(true) }
	// A drop is tried again by the client, which says so here first: a
	// stream the server keeps is picked up where it stopped; otherwise it
	// is sent again, and a reply already on screen is closed and starts
	// over. Nothing of a dropped reply has run (tool calls run only once a
	// reply is whole), and none of it joins the conversation.
	req.OnRetry = func(r provider.Retry) {
		var text string
		switch {
		case r.EngineDown:
			text = fmt.Sprintf("The Kyro engine is down; trying again in %s (%d/%d)…", waitText(r.Wait), r.Try, r.Of)
		case r.Mode == "restart" && r.Wait == 0:
			text = fmt.Sprintf("The dropped reply could not be picked up from %s; restarting this reply.", r.Host)
		case r.Status != 0:
			text = fmt.Sprintf("%s answered %s; retrying %d/%d in %s…", r.Host, r.Cause, r.Try, r.Of, waitText(r.Wait))
		case r.Mode == "resume":
			text = fmt.Sprintf("Connection to %s dropped (%s); picking the reply up where it stopped, %d/%d in %s…", r.Host, r.Cause, r.Try, r.Of, waitText(r.Wait))
		case r.Mode == "restart":
			text = fmt.Sprintf("Connection to %s dropped (%s); restarting this reply, %d/%d in %s…", r.Host, r.Cause, r.Try, r.Of, waitText(r.Wait))
		default:
			text = fmt.Sprintf("Connection to %s dropped (%s); retrying %d/%d in %s…", r.Host, r.Cause, r.Try, r.Of, waitText(r.Wait))
		}
		if r.Mode == "restart" {
			if !first.IsZero() {
				a.ui.Event(Event{Kind: EvReplyDone, Sub: a.sub}) // what was shown stays, closed, above the notice
			}
			// The reply starts over: nothing the dropped one streamed counts,
			// for what is held back, the loop guards or the word filters.
			first, chunks, outChars = time.Time{}, 0, 0
			gate, next = callGate{off: gate.off}, nextGate{}
			argsTool, argsLen, argsSaid = "", 0, time.Time{}
			argsHead.Reset()
			loopR, loopC, loopAll = loopGuard{}, loopGuard{}, loopGuard{minRun: loopArgsRun}
			wordsR, wordsC = callFilter{}, callFilter{}
			looped.Reset()
			loopedR.Reset()
		}
		note.Store("")
		a.ui.Event(Event{Kind: EvNotice, Level: "warn", Sub: a.sub, Text: text})
		a.cfg.Log.Event("retry", map[string]any{"try": r.Try, "mode": r.Mode, "wait_ms": r.Wait.Milliseconds(), "cause": r.Cause})
	}
	// A wait before the call goes out, and a pause the server asked for,
	// are noted with why and for how long, for the session log and
	// /context.
	a.watchWaits(&req)
	sctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	onDelta := func(d provider.Delta) {
		if context.Cause(sctx) == errLooping {
			return
		}
		if d.NoteUnclosed {
			// A note that never closed was the model's thinking after all:
			// its status goes, and its text follows as thinking.
			note.Store("")
			w := st
			w.Waiting = ""
			a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
			if d.Reasoning == "" && d.Content == "" && d.ToolName == "" && d.Args == "" {
				return
			}
		}
		if d.Note != "" {
			// A note from Kyro's console (a model switch, a wait for memory)
			// is status, not the model's thinking: each line shows on the
			// working line, and the last stays in the conversation, dim.
			w := st
			w.Waiting = d.Note
			if d.NoteDone {
				w.Waiting = ""
				note.Store("")
				a.ui.Event(Event{Kind: EvNotice, Level: "info", Sub: a.sub, Text: d.Note})
			} else {
				note.Store(d.Note)
			}
			a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
			return
		}
		if textCalls {
			looped.WriteString(d.Content)
			loopedR.WriteString(d.Reasoning)
			// Only the model's words are watched: a tool call's arguments (a
			// file's content, a command) are the work itself, never a loop.
			if loopR.feed(wordsR.feed(d.Reasoning)) || loopC.feed(wordsC.feed(d.Content)) || loopAll.feed(d.Reasoning+d.Content+d.Args) {
				stop(errLooping) // the server stops writing it when the request closes
				return
			}
		}
		now := time.Now()
		if first.IsZero() {
			first = now
			gotFirst.Do(func() { close(firstCh) })
			st.Stage = ""
			a.ui.Event(Event{Kind: EvStats, Stats: st})
		}
		chunks++
		outChars += len(d.Reasoning) + len(d.Content) + len(d.Args)
		if d.ToolName != "" {
			argsTool, argsID, argsLen = d.ToolName, d.ToolID, 0
			argsHead.Reset()
		}
		if d.Args != "" && argsTool != "" {
			argsLen += len(d.Args)
			if argsHead.Len() < 600 {
				argsHead.WriteString(d.Args)
			}
			if now.Sub(argsSaid) > 150*time.Millisecond {
				argsSaid = now
				a.ui.Event(Event{Kind: EvToolArgs, Tool: argsTool, CallID: argsID, Summary: tools.ShowPath(a.cfg.Root, argsFile(argsHead.String())), Size: argsLen, Sub: a.sub})
			}
		}
		if d.Reasoning != "" {
			a.ui.Event(Event{Kind: EvReasoning, Text: d.Reasoning, Sub: a.sub})
		}
		if d.Content != "" {
			if t := next.feed(gate.feed(d.Content)); t != "" {
				a.ui.Event(Event{Kind: EvText, Text: t, Sub: a.sub})
			}
		}
		if now.Sub(lastEmit) > 250*time.Millisecond && now.Sub(first) > 300*time.Millisecond {
			lastEmit = now
			st.LiveTPS = liveTokens(chunks, outChars, perPiece) / now.Sub(first).Seconds()
			a.ui.Event(Event{Kind: EvStats, Stats: st})
		}
	}
	// A reply that stops arriving mid-way shows how long nothing has come,
	// in place of the last writing speed, which would read as still going.
	var lastDelta atomic.Int64
	inner := onDelta
	onDelta = func(d provider.Delta) {
		if d.Note == "" { // a console's note is not the reply arriving
			lastDelta.Store(time.Now().UnixNano())
			a.answer.event(d)
		}
		inner(d)
	}
	streamDone := make(chan struct{})
	go func() {
		for {
			select {
			case <-streamDone:
				return
			case <-ctx.Done():
				return
			case <-time.After(stallTick):
			}
			at := lastDelta.Load()
			if at == 0 {
				continue // nothing yet: the wait before the first token says so
			}
			if quiet := time.Since(time.Unix(0, at)); quiet >= stallNotice {
				w := base
				w.Waiting = fmt.Sprintf("%s has sent nothing for %s (still waiting; esc to stop)", m.Info.ID, waitText(quiet))
				a.ui.Event(Event{Kind: EvStats, Stats: w, Sub: a.sub})
			}
		}
	}()
	res, err := m.Client.Stream(sctx, req, onDelta)
	close(streamDone)
	if context.Cause(sctx) == errLooping && ctx.Err() == nil {
		// The reply kept writing the same thing: it is ended, its tool
		// calls (if any) never run, and the model is told (finish "loop").
		gate.end(true)
		a.ui.Event(Event{Kind: EvReplyDone, Sub: a.sub})
		a.cfg.Log.Event("loop", map[string]any{"content": looped.Len(), "reasoning": loopedR.Len()})
		res, err = &provider.Result{Content: trimLoop(looped.String()), Reasoning: trimLoop(loopedR.String()), FinishReason: "loop"}, nil
	}
	if err != nil {
		st.Working = false
		a.ui.Event(Event{Kind: EvStats, Stats: st})
		return nil, err
	}
	if res.DroppedThinking {
		a.dropThinking()
	}
	if line := a.answeredLine(req.Model, res.Model); line != "" {
		a.ui.Event(Event{Kind: EvNotice, Level: "info", Sub: a.sub, Text: line})
	}
	refused := res.FinishReason == "refusal"
	// What followed a tag is shown now unless calls were read from it: in a
	// reply with tool_calls, a tag in the words is only words.
	if t := next.feed(gate.end(res.CallsFromText() || res.FinishReason == "length" || res.FinishReason == "context")) + next.end(); t != "" && !refused {
		a.ui.Event(Event{Kind: EvText, Text: t, Sub: a.sub})
	}
	// The suggestion is not part of the reply the conversation keeps; a
	// reply that ends the turn (no tool call) leaves it for the input box.
	// A reply with tool calls goes back as it came.
	if len(res.ToolCalls) == 0 {
		sug := takeReplyNext(res)
		if a.sub == "" {
			a.suggest = sug // the last reply's, or none: never one left from earlier
			if sug != "" {
				a.cfg.Log.Event("suggest", sug)
			}
		}
	}
	// A refused reply's text has streamed, but it is not a reply: the
	// screens drop what they collected of it.
	a.ui.Event(Event{Kind: EvReplyDone, Sub: a.sub, Refusal: res.Refusal})
	if res.Retries > 0 { // said after the reply, so it never splits it
		text := "The model server is answering again."
		if res.Resumed {
			text = "Picked the reply up where it stopped: nothing lost or doubled."
		}
		a.ui.Event(Event{Kind: EvNotice, Level: "ok", Sub: a.sub, Text: text})
	}
	a.mu.Lock()
	if res.Usage.PromptTokens > 0 {
		a.lastPrompt = res.Usage.PromptTokens + res.Usage.CompletionTokens
		a.charsPer = min(max(float64(sentChars)/float64(res.Usage.PromptTokens), 1.5), 6)
	}
	if k := perPieceOf(res); k > 0 {
		a.perPiece = k
	}
	ls := &a.lastStats
	ls.Working = false
	ls.LiveTPS = 0
	if res.GenTime > 0 {
		toks := float64(res.Usage.CompletionTokens)
		if toks == 0 { // no usage: its pieces, as the speed while it wrote counted them
			toks = liveTokens(res.Chunks, outputChars(res), a.perPiece)
		}
		ls.LastTPS = toks / res.GenTime.Seconds()
	}
	// A call that went out while another of Kyro's own ran on the server
	// waited behind it or shared the server with it: its time to the first
	// token says little of how fast a prompt is read, so the last figure
	// stays.
	if res.TTFT > 0 && res.Usage.PromptTokens > 0 && !res.Behind {
		fresh := res.Usage.PromptTokens - res.Usage.CachedTokens
		if fresh >= 256 { // too few new tokens give a meaningless speed
			ls.PrefillTPS = float64(fresh) / res.TTFT.Seconds()
		}
	}
	if res.TTFT > 0 {
		ls.TTFT = res.TTFT.Seconds()
	}
	// The tokens a call costs are what the server read afresh and what it
	// wrote: a prompt it serves again from its cache is not counted, so a
	// long session reads as the work done, not every re-read of it.
	if n := int64(max(res.Usage.PromptTokens-res.Usage.CachedTokens, 0) + res.Usage.CompletionTokens); n > 0 {
		a.own.Add(n)
		a.ownIn.Add(int64(max(res.Usage.PromptTokens-res.Usage.CachedTokens, 0)))
		a.ownOut.Add(int64(res.Usage.CompletionTokens))
		a.session.Add(n)
	}
	if res.Usage.PromptTokens > 0 {
		ls.CtxUsed = res.Usage.PromptTokens + res.Usage.CompletionTokens
		ls.CachePct = res.Usage.CachedTokens * 100 / res.Usage.PromptTokens
	}
	a.mu.Unlock()
	a.logUsage("", req.Effort, res)
	a.logReasoningField(m)
	if res.ThoughtCalls > 0 {
		a.cfg.Log.Event("thought_calls", map[string]any{"calls": res.ThoughtCalls})
	}
	a.noteWeek(res.Week)
	a.ui.Event(Event{Kind: EvStats, Stats: a.stats()})
	return res, nil
}

// logArgs is a tool call's arguments for the session record, long text cut.
func logArgs(args map[string]any) map[string]any {
	out := make(map[string]any, len(args))
	for k, v := range args {
		if s, ok := v.(string); ok && len(s) > 4000 {
			v = s[:4000] + "…"
		}
		out[k] = v
	}
	return out
}

// endEvent is the end of a turn as the screen shows it: whether the work is
// verified, the proof, and the files the turn changed by any means.
func (a *Agent) endEvent(evidence bool) Event {
	if a.sub == "" {
		a.joinSnap()
		a.bg.LearnPorts() // the turn's end names the servers still running, with their ports
	}
	e := Event{Kind: EvTurnEnd, Unverified: a.state.Unverified(), NoChecks: !a.hasChecks(), ChecksFailed: a.state.ChecksFailed(), Suggest: a.suggest}
	a.suggest = ""
	if evidence {
		// Whatever the reply says, the screen shows what proved the work
		// and what is still to picture.
		e.Evidence = append([]string(nil), a.state.Evidence...)
		if e.Unverified {
			e.Unpictured = append(a.state.ShotsMissing(), unreviewed(a.state.ShotsUnreviewed())...)
		}
		e.Pictures = a.pictureLines(a.turnAt)
	}
	if a.sub == "" && a.turnSnap != "" && a.cfg.Snap != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if cs, tree, err := a.cfg.Snap.ChangesTo(ctx, a.turnSnap); err == nil {
			e.Changed = cs
			// Agents still at work make Kyro's changes too: the turn stays open
			// for them. A turn ends once: what comes after is not its own.
			if !a.agentsAtWork() && a.Files().OpenAt(a.turnSnap) {
				a.noteFiles(review.Event{Op: review.End, Snap: a.turnSnap, Tree: tree, Files: len(cs)})
			}
		}
		cancel()
	}
	if a.sub == "" {
		hc, _ := a.state.HostChanges(a.turnHost)
		e.Changed = append(e.Changed, hostChanges(hc)...)
	}
	return e
}

var reArgsFile = regexp.MustCompile(`"(?:file_path|path)"\s*:\s*"((?:[^"\\]|\\.){1,300})"`)

// argsFile is the file a tool call's arguments name, from the part written
// so far ("" until it is there).
func argsFile(head string) string {
	if m := reArgsFile.FindStringSubmatch(head); m != nil {
		var s string
		if json.Unmarshal([]byte(`"`+m[1]+`"`), &s) == nil {
			return s
		}
	}
	return ""
}

// silentNotice is how long a reply may be awaited before the screen says so.
var silentNotice = 45 * time.Second

// waitTick is how often the wait for the first token is shown again.
var waitTick = 15 * time.Second

// waitText is a pause as people say it: 8 s, 1 min, 1 min 30 s.
func waitText(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s%60 == 0:
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

// maxTokens is the max_tokens sent with the next call: on a Kyro console
// the rest of the context; on a model whose window comes from its card, the
// room the prompt leaves in it (replyCap); on any other, the largest reply
// the server reports in /models, or none (0), and the server applies its
// own. Kyro never sets a smaller cap of its own there: a reply cut short
// stops in the middle of its work.
func (a *Agent) maxTokens() int { return a.replyCap(a.estimate()) }

// SetPlanReview turns on or off the review of each plan before the user is
// asked to approve it.
func (a *Agent) SetPlanReview(on bool) {
	a.mu.Lock()
	a.cfg.PlanReview = on
	a.mu.Unlock()
	a.env.PlanReview = on
}

// SetFormat turns formatting after each edit on or off.
func (a *Agent) SetFormat(on bool, custom map[string]string) {
	a.mu.Lock()
	a.cfg.Format, a.cfg.Formatters = on, custom
	a.mu.Unlock()
	a.env.Format, a.env.Formatters = on, custom
}

// SetContextLimit caps the context window Kyro uses (0: all the server reports).
func (a *Agent) SetContextLimit(n int) {
	a.mu.Lock()
	a.cfg.ContextLimit = n
	a.lastStats.CtxMax = windowOf(a.reportedLocked(), a.limitLocked())
	a.mu.Unlock()
	a.ui.Event(Event{Kind: EvStats, Stats: a.stats()})
}

// mayUse reports whether this agent may call a tool: the main agent any;
// a subagent its role's, and todo_write for a list of its own.
func (a *Agent) mayUse(name string) bool {
	if name == "todo_write" {
		return true // a subagent's list is its own, a custom agent's too (see execTool)
	}
	if a.sub != "" && a.subTools != nil { // a custom agent: its own list
		return a.subTools[name]
	}
	if scratchWriters[a.sub] && builderTools[name] {
		return true // throwaway scripts under $KYRO_TMP; the tools refuse project files
	}
	return a.sub == "" || subagentTools[name] || a.sub == "builder" && builderTools[name]
}

// scratchWriters are the roles that change nothing in the project but
// write and fix their own throwaway scripts with write_file and edit.
var scratchWriters = map[string]bool{"reviewer": true, "critic": true, "explorer": true, RoleJudge: true}

// strayChecked are the roles whose commands are watched for changes to the
// project: a workflow's critic and reviewer, which run while nothing else
// changes it, so a change around one of their commands is theirs. An
// explorer may run beside the main agent's edits, and a bench judge tries
// the finished run's server as a user would.
var strayChecked = map[string]bool{"reviewer": true, "critic": true}

func (a *Agent) toolDefs() []provider.ToolDef {
	// The same list every turn, and for subagents the main agent's own,
	// keeps the server's prompt cache warm; limits are enforced when a call
	// arrives.
	return a.fixedTools()
}

// execTool runs one tool call and puts its result message in out.
func (a *Agent) execTool(ctx context.Context, tc provider.ToolCall, out *provider.Message) []tools.Image {
	p := a.prepTool(ctx, tc, out, a.ui)
	if p == nil {
		return nil
	}
	p.run(ctx)
	return a.finishTool(ctx, p)
}

// pendingCall is a tool call that passed its checks, ready to run, and
// then its result.
type pendingCall struct {
	name, summary string
	args          map[string]any
	tool          tools.Tool
	env           *tools.Env
	reply         func(string)
	wfBefore      time.Time
	res           tools.Result
	took          time.Duration
	tc            provider.ToolCall // the call, and where its result message goes
	out           *provider.Message
	flags         []string // the danger flags its permission check found (flagNames)
	unasked       bool     // it ran in Bypass where Auto would have asked
	// system: the checklist counts it as a change of the system; clNote is
	// what its result gets after it (the list Kyro locked at it).
	system bool
	clNote string
	start  time.Time // when it started running
}

// run runs the call's tool. It touches nothing of the agent's, so calls
// that change nothing can run side by side. A codemode call's line names
// what its script's calls were flagged with, and whether one ran unasked:
// they are gathered for this call alone, through its context.
func (p *pendingCall) run(ctx context.Context) {
	var marks *scriptMarks
	if p.name == (tools.CodeMode{}).Name() {
		marks = &scriptMarks{flags: map[string]bool{}}
		ctx = context.WithValue(ctx, scriptMarksKey{}, marks)
	}
	start := time.Now()
	p.start = start
	p.res = p.tool.Run(ctx, p.env, p.args)
	p.took = time.Since(start)
	marks.onto(p)
}

// pageAllowed says whether the model may open an address in its browser
// without asking, for a link or a script that leads there.
func (a *Agent) pageAllowed(address string) permission.Decision {
	a.perm.RLock()
	defer a.perm.RUnlock()
	return a.checker.Tool("browser", map[string]any{"action": "open", "url": address}).Decision
}

// prepTool makes one tool call's checks, and asks the user where they
// must approve it; the screen's events go to ui. It returns the call ready
// to run, or nil when its result message is already in out.
func (a *Agent) prepTool(ctx context.Context, tc provider.ToolCall, out *provider.Message, ui UI) (p *pendingCall) {
	name := tc.Function.Name
	if fileListTools[a.fileTool(name)] != "" {
		// A call that ends here (refused, not approved) read and changed
		// nothing; one that runs is noted once its result is in.
		defer func() {
			if p == nil {
				a.noteFileCall(tc, out.Content, "")
			}
		}()
	}
	reply := func(content string) {
		*out = provider.Message{Role: "tool", ToolCallID: tc.ID, Name: name, Content: ownOutput(content)}
	}
	var args map[string]any
	repaired := false
	if strings.TrimSpace(tc.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			fixed, ok := repairArgs(tc.Function.Arguments)
			if !ok {
				text := fmt.Sprintf("The arguments were not valid JSON (%v). Send the call again with a JSON object.", err)
				if c := a.Model().Client; c != nil && c.Kind == provider.KindAnthropic {
					// The call goes back with no arguments: say what came.
					text = fmt.Sprintf("The arguments were not valid JSON (%v), so the call was not run. Send it again with a JSON object. What came: %s", err, invalidInput(tc.Function.Arguments))
				}
				reply(text)
				ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "arguments were not valid JSON", IsError: true, Sub: a.sub})
				return nil
			}
			args, repaired = fixed, true
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	if a.sub != "" {
		// A subagent's write or command refused here is in its record,
		// which its report carries.
		defer func() {
			if p == nil {
				s, _ := out.Content.(string)
				a.noteRefused(name, args, s)
			}
		}()
	}
	if name == "mcp_call" { // the MCP tool it names, with its own checks
		real, inner, err := unwrapMCPCall(args)
		if err != nil {
			reply(err.Error())
			ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "no tool named", IsError: true, Sub: a.sub})
			return nil
		}
		name, args = real, inner
	}
	tool, ok := a.reg.Get(name)
	if !ok {
		if real, found := toolAlias(name, func(n string) bool { _, ok := a.reg.Get(n); return ok }); found {
			name, repaired = real, true
			tool, ok = a.reg.Get(name)
		}
	}
	if ok && fitArgs(args, tool.Schema(), a.Model().Client.TextCalls()) {
		repaired = true
	}
	if ok && textArgs(args, checkSchema(tool)) {
		repaired = true
	}
	a.scratchArgs(name, args)
	if msg := a.guessedScratch(name, args); msg != "" {
		reply(msg)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "not the scratch folder", IsError: true, Sub: a.sub})
		return nil
	}
	if repaired {
		a.cfg.Log.Event("args_repaired", map[string]any{"tool": name, "asked": tc.Function.Name})
	}
	if ok && !a.mayUse(name) && a.sub != "" {
		reply(fmt.Sprintf("%s is not one of your tools as the %s. Yours: %s.", name, a.sub, strings.Join(a.ownTools(), ", ")))
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "not one of its tools", IsError: true, Sub: a.sub})
		return nil
	}
	if !ok || !a.mayUse(name) {
		reply(fmt.Sprintf("There is no tool named %q here. Use one of the tools listed.", name))
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "unknown tool", IsError: true, Sub: a.sub})
		return nil
	}
	if misfits := argsMisfits(name, args, checkSchema(tool)); len(misfits) > 0 {
		reply(misfitText(name, misfits))
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Display: "arguments do not fit", IsError: true, Sub: a.sub})
		a.cfg.Log.Event("args_misfit", map[string]any{"tool": name, "misfits": misfits})
		return nil
	}
	summary := SummariseIn(a.cfg.Root, name, args)
	if name == "browser" { // names the button or field, not only its ref
		_, summary = a.env.Browser.Judge(args)
	}
	if a.turnTools != nil && !a.turnTools[name] {
		reply(toolRefusal(a.turnCmd, name, a.turnTools))
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "not allowed by this command", IsError: true, Sub: a.sub})
		return nil
	}
	if name == "verify" && a.turnCmd == "plan" && args["checks"] != nil {
		// Planning only looks: the project's own checks show where things stand.
		reply("Refused: in /plan, verify runs the project's own checks only; call it with no checks. The plan's checks run in the build.")
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "not allowed by this command", IsError: true, Sub: a.sub})
		return nil
	}
	if msg := a.reviewFirst(name, args); msg != "" {
		// It went on twice from its pictures without writing what it saw.
		reply(msg)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "the pictures' review first", IsError: true, Sub: a.sub})
		return nil
	}
	if (name == "write_file" || name == "edit") && len(a.turnWrite) > 0 {
		rel := relPath(a.cfg.Root, tools.Resolve(a.cfg.Root, fmt.Sprint(args["file_path"])))
		if !pathMatches(a.turnWrite, rel) {
			reply(fmt.Sprintf("Refused: /%s may write only %s; %s is not one of them. Change no other file here.", a.turnCmd, orList(a.turnWrite), rel))
			ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "not allowed by this command", IsError: true, Sub: a.sub})
			return nil
		}
	}
	if name == "run_shell_command" && len(a.turnShell) > 0 {
		// Every command in the line must be one the command allows, not
		// only the first: "git status; python3 x.py" is not git.
		if ok, bad := permission.OnlyPrograms(fmt.Sprint(args["command"]), a.turnShell); !ok {
			reply(shellRefusal(a.turnShell, bad))
			ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "not allowed by this command", IsError: true, Sub: a.sub})
			return nil
		}
	}

	if msg := tools.ChecksWithWords(name, args); msg != "" {
		// Before the permission check: words in front of a command make a
		// line no one can read as one, and the model only has to send the
		// command alone.
		reply(msg)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "a check given with words", IsError: true, Sub: a.sub})
		return nil
	}
	a.perm.RLock()
	v := a.checker.Tool(name, args)
	bypass := a.checker.Mode == permission.Full
	a.perm.RUnlock()
	if v.Decision == permission.Deny && v.Refusal != "" {
		// Refused before anything would run, in the tool's own words:
		// nothing to ask, in any mode.
		reply(v.Refusal)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: firstLine(v.Refusal, 80), IsError: true, Sub: a.sub})
		return nil
	}
	if msg, why := a.projectWriteRefusal(name, v); msg != "" {
		reply(msg)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: why, IsError: true, Sub: a.sub})
		return nil
	}
	if msg := a.storeRefusal(name, args, v); msg != "" {
		// The locked checklist is Kyro's, in every mode.
		reply(msg)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "Kyro's own record", IsError: true, Sub: a.sub})
		a.cfg.Log.Event("checklist_store_refused", map[string]any{"tool": name})
		return nil
	}
	if v.Decision != permission.Deny && a.hookBlocked(ctx, ui, tc.ID, name, summary, args, reply) {
		return nil
	}
	if a.askFirst && v.Decision == permission.Allow && !lookingTools[name] && name != "ask_user" {
		// The reply ends on a question to the user: a call that does more
		// than look runs only on their yes. ask_user is that question.
		// Bypass skips this prompt as it skips every tool prompt: the call
		// runs, and counts as unasked.
		if bypass {
			v.Unasked = true
		} else {
			v.Decision, v.Reason = permission.AskUser, askFirstReason
		}
	}
	switch v.Decision {
	case permission.Deny:
		reply(fmt.Sprintf("Blocked: this %s (%s). It is never allowed; do not try another way.", v.Reason, v.Detail))
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "blocked: " + v.Reason, IsError: true, Sub: a.sub})
		a.cfg.Log.Event("blocked", map[string]any{"tool": name, "args": args, "reason": v.Reason})
		return nil
	case permission.AskUser:
		if a.cfg.Headless {
			msg := fmt.Sprintf("Not run: this %s and needs the user's approval, which headless mode cannot give. Say what you would run instead.", v.Reason)
			if v.Unanswered != "" {
				msg = v.Unanswered // the check's own words: why, and what to do instead
			}
			reply(msg)
			ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "needs approval: " + v.Reason, IsError: true, Sub: a.sub})
			return nil
		}
		// The call's row says what it asks about while its card waits: the
		// arguments' updates come at most every 150 ms while they stream,
		// so the last one (with the file's name) may never have been said.
		ui.Event(Event{Kind: EvToolArgs, Tool: name, CallID: tc.ID, Summary: summary, Size: len(tc.Function.Arguments), Sub: a.sub})
		a.perm.RLock()
		remember, rememberLabel := a.checker.Remember(name, args)
		a.perm.RUnlock()
		asked := time.Now()
		req := PermissionRequest{Tool: name, Summary: summary, Args: args, Verdict: v, Sub: a.sub, Remember: rememberLabel}
		if h := a.env.Remote.Get(); h != nil && (name == "write_file" || name == "edit") {
			req.Preview = hostPreview(ctx, h, name, args)
		}
		ans := ui.Permission(ctx, req)
		a.cfg.Log.Event("permission", map[string]any{"tool": name, "args": args, "allow": ans.Allow, "always": ans.Always, "reason": v.Reason,
			"category": string(v.Category), "detail": v.Detail, "sub": a.sub, "wait_ms": time.Since(asked).Milliseconds()})
		if !ans.Allow {
			msg := "The user declined this action."
			if r := strings.TrimSpace(ans.Reason); r != "" {
				msg += " They said: " + r
				if !strings.ContainsAny(r[len(r)-1:], ".!?") {
					msg += "." // what follows is a sentence of its own
				}
			}
			after := tools.NoWayAround
			if v.Declined != "" {
				after = v.Declined // the check's own words: what to do instead (a skill folder: Kyro's install)
			}
			reply(msg + " " + after)
			ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "declined", IsError: true, Sub: a.sub})
			return nil
		}
		if ans.Always {
			// the kind of action, not this exact command: see permission.Remember
			a.perm.Lock()
			a.checker.Rules.Allow = append(a.checker.Rules.Allow, remember...)
			a.perm.Unlock()
			for _, p := range remember {
				if err := config.AddProjectAllow(a.cfg.Root, p); err != nil {
					ui.Event(Event{Kind: EvNotice, Text: "Could not save the rule: " + err.Error(), Level: "warn"})
					break
				}
			}
			ui.Event(Event{Kind: EvNotice, Level: "ok", Sub: a.sub, Text: "Kyro will not ask again for " + rememberLabel + " in this project. /settings → Permission rules to undo it."})
		}
	}

	// The call runs: the locked checklist's change gate (docs/checklist.md
	// §2.1), which may lock Kyro's own list at it, or refuse it once for a
	// restore point first.
	clRefuse, clNote := a.checklistGate(name, args, v)
	if clRefuse != "" {
		reply(clRefuse)
		ui.Event(Event{Kind: EvToolEnd, Tool: name, CallID: tc.ID, Summary: summary, Display: "the checklist's first step first", IsError: true, Sub: a.sub})
		return nil
	}
	_, clSystem := a.changeKind(name, args, v)

	// What the check found risky, named on the call's line in every mode,
	// and whether it runs in Bypass where Auto would have asked.
	flags, unasked := flagNames(v.Flags), v.Decision == permission.Allow && v.Unasked
	if unasked && a.unasked != nil {
		a.unasked.Add(1)
	}
	ui.Event(Event{Kind: EvToolStart, Tool: name, CallID: tc.ID, Args: cloneArgs(args), Summary: summary, ModelSummary: summariseTold(a.cfg.Root, name, args), Sub: a.sub, Flags: flags, Unasked: unasked})
	if waitsOnOthers[name] {
		a.turnDone() // the agents or the person it waits for need the server now
	}
	if name == "write_file" || name == "edit" {
		// The model read a file holding a typed password as its name: what
		// it writes back gets the password, never the name.
		a.secrets().ExpandArgs(args)
	}
	env := a.env
	if a.sub == "" {
		// A long command or verify shows its latest output lines meanwhile.
		e := *a.env
		e.Progress = func(line string) { a.ui.Event(Event{Kind: EvToolProgress, Tool: name, CallID: tc.ID, Text: line}) }
		env = &e
	}
	if a.sub != "" && name == "todo_write" {
		// A subagent keeps a list of its own steps: never the main agent's
		// task list, even when it works on the main agent's record, and the
		// screen's task list never shows it.
		e := *env
		e.State = a.todos
		env = &e
	}
	var wfBefore time.Time
	if name == "workflow" {
		wfBefore = workflowStart(env.State)
	}
	return &pendingCall{name: name, summary: summary, args: args, tool: tool, env: env, reply: reply, wfBefore: wfBefore, tc: tc, out: out, flags: flags, unasked: unasked,
		system: clSystem && (a.sub == "" || a.sharesState), clNote: clNote}
}

// flagNames are a call's danger flags as events and the session log carry
// them: the kinds the permission check found, in permission.FlagOrder
// ("delete", "leave", "stop", "system", "discard", "secrets", "disaster").
func flagNames(kinds []permission.Category) []string {
	var out []string
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return out
}

// finishTool takes a call's result, once it has run, to the model and the
// screen, and returns its pictures.
func (a *Agent) finishTool(ctx context.Context, p *pendingCall) []tools.Image {
	name, summary, args, env, reply, wfBefore, res := p.name, p.summary, p.args, p.env, p.reply, p.wfBefore, p.res
	if fileListTools[a.fileTool(name)] != "" {
		fileDone := "" // the file a file tool read or changed, once it worked
		if fileListTools[name] != "" && !res.IsError && !isFolder(a.cfg.Root, args) {
			fileDone = a.filePathOf(args)
		}
		defer func() { a.noteFileCall(p.tc, p.out.Content, fileDone) }()
	}
	// Only a workflow that started now: start on the plan it is building
	// already leaves it going as it was.
	started := name == "workflow" && !res.IsError && fmt.Sprint(args["action"]) == "start" && !workflowStart(env.State).Equal(wfBefore)
	if p.system && !res.IsError {
		a.state.NoteSystemChange() // the checklist's proofs before it are stale
	}
	if name == "run_shell_command" {
		if !res.IsError { // a command that failed turned nothing off
			a.state.NoteCommand(fmt.Sprint(args["command"]))
		}
		if p.clNote == "" && !p.start.IsZero() {
			// A command whose writes showed only once it ran (a generator, a
			// script): gate B after it.
			p.clNote = a.checklistAfterShell(p.start)
		}
	}
	if p.clNote != "" {
		res.Content += p.clNote
	}
	if a.sub == "" && (!res.IsError && stateTools[name] || name == "verify" && a.state.ChecklistActive()) {
		a.logState() // a verify proves the locked checklist's items
	}
	// A command may print a kept password (a config file it shows, a
	// server that echoes it): the model sees its name, never the value.
	res.Content, res.Display, res.Diff = a.env.Secrets.Scrub(res.Content), a.env.Secrets.Scrub(res.Display), a.env.Secrets.Scrub(res.Diff)
	raw := res.Content // the tool's own output, before Kyro's notes
	if started {
		atomic.StoreInt64(&a.wfBase, a.session.Load())
	}
	res.Content += a.postToolNote(ctx, name, args, res.Content, res.IsError)
	own := res.Content // the tool's output, before the folders' instructions
	nested := ""
	if !res.IsError {
		nested = a.nestedNotes(name, args)
		res.Content += nested
	}
	// A command that reached a machine memory knows: what it knows, once.
	if note := a.memoryAfterTool(name, args, res); note != "" {
		nested += note
		res.Content += note
	}
	a.guideAfterTool(name, args, res, started)
	content := own
	// One result may fill at most a quarter of the window.
	// It is cut once, here, and never trimmed later: the rest is kept whole
	// in a file the model can read in parts. The folders' instructions come
	// after it, whole.
	if limit := min(32000, a.window()/4*35/10); len(content) > limit {
		content, _ = tools.Cap(content, limit)
		if !strings.Contains(content, "[output was long; the full text is in ") {
			content += "\n[output was long; the full text is in " + tools.SaveOutput(a.env, own) + "]"
		}
	}
	reply(content + nested)
	// The screen's copy names the call's own path as its tool line does, so
	// a failure that starts with the path shows it once; the model keeps
	// the form it was given. A file's own text, read or found, is left as
	// it is.
	shown := func(s string) string { return showArgPath(a.cfg.Root, name, args, s) }
	disp, output := shown(res.Display), res.Content
	if res.IsError {
		output = shown(output)
	}
	if disp == "" {
		// A reason that starts with the call's own path is cut after it:
		// a long path is never cut short of what is said about it.
		said, n := shown(res.Content), 80
		if p := shownPath(a.cfg.Root, name, args); p != "" && strings.HasPrefix(strings.TrimSpace(said), p) {
			n += len(p)
		}
		disp = firstLine(said, n)
	}
	end := Event{Kind: EvToolEnd, Tool: name, CallID: p.tc.ID, Took: p.took, Summary: summary, Display: disp, Diff: res.Diff, Output: output, IsError: res.IsError, Sub: a.sub, Link: res.Link, Images: res.Images,
		Flags: p.flags, Unasked: p.unasked, Media: res.Media}
	if a.sub != "" && res.Change != nil && !res.IsError {
		end.ChangedFile, end.Added, end.Removed = changedFile(a.cfg.Root, res.Change)
	}
	a.ui.Event(end)
	ev := map[string]any{"tool": name, "ms": p.took.Milliseconds(), "error": res.IsError}
	if p.tc.ID != "" {
		ev["id"] = p.tc.ID // a reopened session finds the call's flags by it
	}
	if len(p.flags) > 0 {
		ev["flags"] = p.flags
	}
	if p.unasked {
		ev["unasked"] = true
	}
	if a.sub != "" {
		// A subagent's calls are not in the conversation: keep what each one
		// did, so its work can be checked afterwards.
		ev["sub"], ev["args"] = a.sub, logArgs(args)
		a.noteRan(name, args, res, raw)
		if res.IsError {
			// What went wrong: a command's error is at the end of its
			// output, another tool's at the start.
			if name == "run_shell_command" {
				ev["result"] = lastBytes(raw, 400)
			} else {
				ev["result"] = firstBytes(raw, 400)
			}
		}
	}
	a.cfg.Log.Event("tool", ev)
	if len(res.Media) > 0 {
		// What the call made, without its data: a reopened conversation
		// shows the files again by their hashes.
		a.cfg.Log.Event("media", map[string]any{"id": p.tc.ID, "tool": name, "items": mediaLog(res.Media)})
	}
	return res.Images
}

// projectWriteRefusal answers a shell command or a try_checks call that
// writes a file in the project where Kyro can see it, from an agent whose
// work changes nothing there: a reviewer, critic or explorer, or the main
// agent in the review or critique phase, which may still write plan files
// as write_file does there. A stray output file there would mix with the
// work and cost a question when it is removed. It returns what the model
// is told and the short reason the screen shows, or "" when the call goes
// on to be judged as usual.
func (a *Agent) projectWriteRefusal(name string, v permission.Verdict) (msg, why string) {
	if !v.WritesProject || v.Decision == permission.Deny || name != "run_shell_command" && name != "try_checks" {
		return "", ""
	}
	var who, in, after string
	switch {
	case a.subTools == nil && scratchWriters[a.sub]:
		who, in, why = "the "+a.sub+" changes nothing in the project", "in it", "not allowed for the "+a.sub
	case a.sub == "":
		_, wf := a.state.Snapshot()
		if wf == nil || wf.Phase != "review" && wf.Phase != "critique" || v.PlansOnly {
			return "", ""
		}
		who, in, why = "the "+wf.Phase+" phase changes no project files (plan files are fine)", "in the project", "not allowed in the "+wf.Phase+" phase"
		after = "; to change the project, advance to fix first"
	default:
		return "", ""
	}
	if name == "try_checks" {
		return "Refused: " + who + ", and these checks write a file " + in + ". Run them with where: copy (a fresh copy of the project as it is now) or where: head (the last commit), and write any output under $KYRO_TMP" + after + ".", why
	}
	instead := "Write output and copies under $KYRO_TMP (cd \"$KYRO_TMP\" first, or write to \"$KYRO_TMP/out.txt\")"
	if after == "" {
		instead += ", or keep short output in a variable"
	}
	return "Refused: " + who + ", and this command writes a file " + in + ". " + instead + after + ".", why
}

// callRole is the role an agent call asks for ("" when it names none).
func callRole(tc provider.ToolCall) string {
	var args map[string]any
	if json.Unmarshal([]byte(tc.Function.Arguments), &args) != nil {
		args, _ = repairArgs(tc.Function.Arguments)
	}
	role, _ := args["role"].(string)
	return strings.TrimSpace(role)
}

// attachImages shows pictures to the model, or to the vision model when the
// main model cannot see.
func (a *Agent) attachImages(ctx context.Context, imgs []tools.Image) {
	if a.mainSees() {
		parts := []provider.Part{{Type: "text", Text: "[Kyro] Images from the tool calls above:"}}
		for _, im := range imgs {
			parts = append(parts, provider.Part{Type: "text", Text: im.Note}, provider.Part{Type: "image_url", ImageURL: &provider.ImageURL{URL: dataURL(im)}})
		}
		a.add(provider.Message{Role: "user", Content: parts})
		return
	}
	if a.vision() == nil {
		a.add(provider.Message{Role: "user", Content: "[Kyro] The images above were not shown to you: this model cannot see images and no vision model is set (/model to set one)."})
		return
	}
	var out strings.Builder
	for _, im := range imgs {
		desc, err := a.describe(ctx, im)
		if err != nil {
			fmt.Fprintf(&out, "%s: the vision model failed (%v)\n", im.Note, err)
			continue
		}
		fmt.Fprintf(&out, "%s, as seen by %s:\n%s\n\n", im.Note, a.vision().Info.ID, desc)
	}
	a.add(provider.Message{Role: "user", Content: "[Kyro] " + strings.TrimSpace(out.String())})
}

// vision is the model that describes pictures for a main model that cannot see.
func (a *Agent) vision() *Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Vision
}

// SetHelpers sets the vision model and the subagent model (nil for none);
// they are connected in the background after the main model.
func (a *Agent) SetHelpers(vision, sub *Model) {
	a.SetVisionModel(vision)
	a.SetSubagent("", sub, nil)
}

// SetVisionModel sets the model that puts pictures into words for a main
// model that cannot see (nil: none).
func (a *Agent) SetVisionModel(vision *Model) {
	a.mu.Lock()
	a.cfg.Vision = vision
	a.mu.Unlock()
}

// SubagentModel is the subagent model connected (nil: the main one, or
// one not connected yet).
func (a *Agent) SubagentModel() *Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Subagent
}

// VisionModel is the model that puts pictures into words for a main
// model that cannot see (nil: none).
func (a *Agent) VisionModel() *Model { return a.vision() }

// ContextLimit is the most of the window Kyro uses, as set (0: all the
// server reports).
func (a *Agent) ContextLimit() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.ContextLimit
}

func (a *Agent) mainSees() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Main.Info.Vision
}

// shownTo is msgs as they are sent to a model: one that cannot see is never
// sent a picture. A picture can be in the conversation without the model
// seeing it when the session was resumed from a model that could (its log
// kept the pictures) or the model was changed since: its message then reads
// as one text with "[image]" in the picture's place, as such a log read
// back before. msgs itself is not changed.
func shownTo(info provider.ModelInfo, msgs []provider.Message) []provider.Message {
	if info.Vision {
		return msgs
	}
	var out []provider.Message
	for i, m := range msgs {
		if !session.HasPictures(m) {
			continue
		}
		if out == nil {
			out = append([]provider.Message(nil), msgs...)
		}
		out[i].Content = session.FlatText(m.Content)
	}
	if out == nil {
		return msgs
	}
	return out
}

// describe asks the vision model to put a picture into words.
func (a *Agent) describe(ctx context.Context, im tools.Image) (string, error) {
	parts := []provider.Part{{Type: "text", Text: "Describe this image precisely for a developer who cannot see it: layout, every visible text, alignment, colours, anything broken, cut off, overlapping or misaligned. (" + im.Note + ")"}, {Type: "image_url", ImageURL: &provider.ImageURL{URL: dataURL(im)}}}
	v := a.vision()
	if v == nil {
		return "", fmt.Errorf("no vision model is set")
	}
	msg := provider.Message{Role: "user", Content: parts}
	req := provider.Request{Model: v.Info.ID, Messages: []provider.Message{msg},
		// The room the window leaves where the vision model's card gives it,
		// else the largest reply its server reports.
		MaxTokens: replyCapFor(*v, cardWindow(*v), estTokens(msgChars(msg))),
		Effort:    effortFor(a.Effort()), // the session's level, as picked
		Toggles:   a.toggles(*v),
		Conv:      "vision", ConvLabel: "the picture description", Priority: a.priority()}
	a.watchWaits(&req)
	res, err := v.Client.Complete(ctx, req)
	v.Client.TurnDone("vision") // a one-off call: others need not wait out its lease
	if err != nil {
		return "", err
	}
	if res.FinishReason == "refusal" {
		// The model declined, and what it wrote before that is dropped: an
		// empty description would read as a picture that shows nothing.
		return "", errors.New(refusalText(res))
	}
	return strings.TrimSpace(res.Content), nil
}

// userMessage builds the user's message. Pictures come first, each with its
// name, then the text; a model that cannot see gets the vision model's
// description of each picture instead.
func (a *Agent) userMessage(ctx context.Context, text string, imgs []tools.Image) provider.Message {
	if len(imgs) == 0 {
		return provider.Message{Role: "user", Content: text}
	}
	if a.mainSees() {
		var parts []provider.Part
		for _, im := range imgs {
			parts = append(parts, provider.Part{Type: "text", Text: "[Attached image: " + im.Note + "]\n"}, provider.Part{Type: "image_url", ImageURL: &provider.ImageURL{URL: dataURL(im)}})
		}
		parts = append(parts, provider.Part{Type: "text", Text: text})
		return provider.Message{Role: "user", Content: parts}
	}
	var b strings.Builder
	for _, im := range imgs {
		var head, body string
		switch {
		case a.vision() == nil:
			head = "[Attached image: " + im.Note + "]"
			body = "Not shown: this model cannot see images and no vision model is set."
		default:
			a.ui.Event(Event{Kind: EvNotice, Text: "Asking " + a.vision().Info.ID + " to describe " + im.Note + ".", Level: "info"})
			desc, err := a.describe(ctx, im)
			if err != nil {
				head = "[Attached image: " + im.Note + "]"
				body = "Not shown: the vision model failed (" + err.Error() + ")."
			} else {
				head = "[Attached image: " + im.Note + ", as seen by " + a.vision().Info.ID + "]"
				body = desc
			}
		}
		fence := Fence(body)
		b.WriteString(head + "\n" + fence + "\n" + body + "\n" + fence + "\n\n")
	}
	if a.vision() == nil {
		a.ui.Event(Event{Kind: EvNotice, Text: "This model cannot see images and no vision model is set, so the picture was not shown. /model vision sets one.", Level: "warn"})
	}
	return provider.Message{Role: "user", Content: b.String() + text}
}

// Fence returns a code fence longer than any run of backticks in s.
func Fence(s string) string {
	longest, run := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

func dataURL(im tools.Image) string {
	return "data:" + im.MIME + ";base64," + base64.StdEncoding.EncodeToString(im.Data)
}

// spawn runs a subagent with a clean context and returns its final report.
func (a *Agent) spawn(ctx context.Context, role, task string) (string, error) {
	return a.spawnLimited(ctx, role, "", task, nil, nil)
}

// spawnLimited runs a subagent that may use only these tools (nil: its
// role's tools) and these shell command prefixes (empty: any).
func (a *Agent) spawnLimited(ctx context.Context, role, command, task string, toolNames map[string]bool, shell []string) (string, error) {
	if a.weekClosed() {
		return "", errWeekClosed
	}
	if err := a.subagentSlots(role); err != nil {
		return "", err
	}
	free, err := a.takeSlot(ctx, nil)
	if err != nil {
		return "", err
	}
	defer free()
	run := a.newRun(role, task, false)
	child := a.childOn(role, a.helperModel(ctx, role), &subUI{parent: a.ui, role: role, run: run, owner: a})
	child.turnTools, child.turnShell, child.turnCmd = toolNames, shell, command
	a.runChild(run, child)
	leave, err := a.helperSeat(ctx, child, task, func(why string) {
		a.runActivity(run, why)
		a.showWaiting(role, why)
	})
	if err != nil {
		a.endRun(run, "", err)
		return "", err
	}
	defer leave()
	a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("%s started with a clean context", strings.Title(role)), Level: "info", Sub: role})
	rep, err := child.report(ctx, task)
	a.endRun(run, rep, err)
	return rep, err
}

// subagentSlots checks that a subagent with this role may start; takeSlot
// then waits for a place among those that may run at once.
func (a *Agent) subagentSlots(role string) error {
	if a.sub != "" {
		return errors.New("a subagent cannot start another subagent")
	}
	if _, ok := rolePrompts[role]; !ok {
		if _, custom := a.customAgent(role); !custom {
			return fmt.Errorf("unknown role %q: reviewer, critic, explorer, or one listed under More agents", role)
		}
	}
	n, why, fixed := a.SubagentsFixed()
	switch {
	case fixed && n == 0:
		return fmt.Errorf("no subagent can start here: %s. Do the work yourself, keeping the steps with todo_write.", why)
	case !fixed && a.Subagents() == 0:
		return errors.New("subagents are turned off (the user can turn them on with /agents 1); do the work yourself")
	}
	return nil
}

// child makes a subagent with a clean context that talks to the screen
// through ui, on the subagent model as connected (else the main one),
// without asking its server anything; helpers start through childOn with
// the model helperModel gives.
func (a *Agent) child(role string, ui UI) *Agent {
	a.mu.Lock()
	m := a.cfg.Main
	if a.cfg.Subagent != nil {
		m = *a.cfg.Subagent
	}
	a.mu.Unlock()
	return a.childOn(role, m, ui)
}

// childOn makes a subagent on model m. It keeps m for the whole of its
// work, whatever the subagent model becomes meanwhile.
func (a *Agent) childOn(role string, m Model, ui UI) *Agent {
	a.mu.Lock()
	cfg := a.cfg
	stats := a.lastStats
	a.mu.Unlock()
	cfg.Main = m
	custom, isCustom := a.customAgent(role)
	prompt := rolePrompts[role]
	if isCustom {
		prompt = custom.Prompt
	}
	// The subagent starts with the main agent's own system prompt and tool
	// list, word for word, and gets its role in its first message: on a
	// server that caches one conversation, the main conversation's start
	// (instructions and tools, thousands of tokens) is then shared, and
	// neither side reads it again when they take turns.
	a.mu.Lock()
	cfg.System = a.cfg.System
	pending := ""
	if a.pendingSys != "" {
		pending = systemChanges(a.cfg.System, a.pendingSys)
	}
	a.mu.Unlock()
	if h := a.env.Remote.Get(); h != nil {
		if pending != "" {
			pending += "\n\n"
		}
		pending += hostOnNote(h)
	}
	switch {
	case isCustom:
		cfg.MaxSteps = custom.MaxSteps
	case role != "builder": // a builder makes a whole step: the main agent's budget
		cfg.MaxSteps = 60
	}
	snap := cfg.Snap
	cfg.Snap = nil
	// A builder works on the main agent's own record of changes and of the
	// workflow: what it changes is unverified until checked, and it may
	// change files only in the steps that change them.
	state := tools.NewState()
	if role == "builder" || isCustom && custom.Edits() {
		state = a.state // what it changes is the main agent's work to check
	}
	child := &Agent{
		cfg: cfg, ui: ui, reg: a.reg, state: state, subTools: custom.Tools, role: prompt, rolePending: pending,
		checker: a.checker, perm: a.perm, sub: role, bg: a.bg, session: a.session, unasked: a.unasked, week: a.box(), dec: a.dec,
		sharesState: state == a.state, now: a.now,
	}
	child.env = &tools.Env{Root: cfg.Root, State: child.state, Web: cfg.Web, Browser: a.env.Browser, TmpDir: cfg.TmpDir, Shell: cfg.Shell, Checks: cfg.Checks, Headless: cfg.Headless,
		Warm: a.env.Warm, Code: a.env.Code, Symbols: a.env.Symbols, MayRead: a.fileReads, Diagnose: a.env.Diagnose, BG: a.bg, Sub: role, Format: a.env.Format, Formatters: a.env.Formatters, Secrets: a.env.Secrets, Remote: a.env.Remote,
		Sandbox: a.env.Sandbox, AskOutside: a.env.AskOutside, Reserved: a.env.Reserved, Port: tools.FreePort(a.env.Reserved),
		Owner:  fmt.Sprintf("%s#%d", role, childSeq.Add(1)),
		Memory: a.env.Memory, MemProject: a.env.MemProject, MemoryMode: a.env.MemoryMode, Bypass: a.env.Bypass} // memory: search only (the tool says so to a subagent)
	child.env.Nested = child.scriptCall
	// A check of the workflow a reviewer finds failing goes on the main
	// agent's workflow, which its own record does not hold.
	if child.env.ReviewFails = a.env.ReviewFails; child.env.ReviewFails == nil {
		main := a.env
		child.env.ReviewFails = func(where string, failed map[string]string) { tools.NoteReviewFails(main, where, failed) }
	}
	if state == a.state && snap != nil && snap.Available() {
		// It changes the main agent's files: a command of its that changes
		// them makes the work unverified, and its verify records the files
		// it passed on, as the main agent's do.
		child.env.Tree = snap.Tree
		child.env.Diff = snap.Diff
		child.env.Changes = snap.ChangePatch
	}
	if strayChecked[role] && snap != nil && snap.Available() {
		// It changes nothing in the project: the files are compared around
		// each of its commands, and one that changed them is told so.
		child.env.Tree = snap.Tree
		child.env.Changes = snap.ChangePatch
	}
	if !cfg.Headless {
		child.env.Ask = func(ctx context.Context, q tools.Question) (string, error) { return a.ui.Ask(ctx, q) }
	}
	child.todos = tools.NewState()
	child.lastStats = stats
	a.mu.Lock()
	child.toolsSent, child.toolsFixed = a.fixedToolsLocked() // the list the main conversation is held to
	a.mu.Unlock()
	return child
}

// childSeq numbers the subagents of this run, so each owns its own jobs.
var childSeq atomic.Int64

// endNotes stops the shell jobs a subagent leaves running as it ends and
// says so for its report, with anything passed on to it that it ended
// before reading.
func (a *Agent) endNotes() string {
	var notes []string
	for _, it := range a.bg.StopOwned(a.env.Owner, "its "+a.sub+" ended") {
		notes = append(notes, fmt.Sprintf("[Kyro] Stopped job %d (%s), which the %s left running.", it.ID, firstLine(it.Label, 80), a.sub))
	}
	if msgs := a.takeInbox(); len(msgs) > 0 {
		notes = append(notes, "[Kyro] It ended before reading what was passed on to it: «"+strings.Join(msgs, "» «")+"».")
	}
	if strayChecked[a.sub] && !a.sharesState {
		if files := a.state.Strays(); len(files) > 0 {
			notes = append(notes, fmt.Sprintf("[Kyro] The %s's own commands changed project files, which it must not: %s. Whatever its report says, check them (git status, git diff) before you go on.", a.sub, strings.Join(files, ", ")))
		}
	}
	return strings.Join(notes, "\n")
}

// passedOnNote tells a subagent what the agent that started it passes on
// from the user.
func passedOnNote(msgs []string) string {
	return "[Kyro] The agent that started you passes on a change from the user: «" + strings.Join(msgs, "» «") + "». Take it into account from now on, and say in your report what you did about it."
}

// report runs a subagent's task and returns its last reply.
func (a *Agent) report(ctx context.Context, task string) (string, error) {
	defer func() {
		if c := a.cfg.Main.Client; c != nil {
			c.Forget(a.convID())
		}
	}()
	in := Input{Text: task}
	// The system prompt holds no date: the task says today's.
	today := "\n\n[Kyro] Today is " + a.clock().Format(dateLayout) + "."
	in.Prompt = task + today
	if a.role != "" {
		var b strings.Builder
		b.WriteString("# Your role\n" + a.role + "\n\nYour tools: " + strings.Join(a.ownTools(), ", ") + ". The others listed are not yours.\n")
		if a.rolePending != "" {
			b.WriteString("\n" + a.rolePending + "\n")
		}
		b.WriteString("\n# Your task\n" + task + today)
		in.Prompt = b.String()
	}
	// A subagent that changes the main agent's files proves its work before
	// it reports, as the main agent does before it finishes; the others
	// change nothing of the project's.
	err := a.turn(ctx, in, !a.sharesState)
	if a.sharesState {
		a.state.LeavePictures(a.env.Owner) // what it did not look at, no one did
	}
	left := a.endNotes()
	if err != nil {
		return "", err
	}
	// Stopped before it finished, what it wrote last is no report: the main
	// agent is told so.
	why := ""
	switch a.unfinished {
	case "steps":
		why = fmt.Sprintf("Stopped after %d steps before finishing", a.cfg.MaxSteps)
	case "user":
		why = "Stopped by the user before finishing"
	}
	msgs := a.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			if s, ok := msgs[i].Content.(string); ok && strings.TrimSpace(s) != "" {
				if did := a.workNote(s); did != "" {
					s += "\n\n" + did
				}
				if left != "" {
					s += "\n\n" + left
				}
				if why != "" {
					return why + "; what it had so far:\n\n" + s, nil
				}
				return s, nil
			}
		}
	}
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err() // stopped before it wrote one: not a failure
	case why != "":
		return "", errors.New(strings.ToLower(why[:1]) + why[1:] + ", with nothing written yet")
	}
	return "", errors.New("the subagent gave no report")
}

// subUI passes a subagent's events and questions to the main screen.
type subUI struct {
	parent UI
	role   string
	run    *runRec
	owner  *Agent
}

func (s *subUI) Event(e Event) {
	if s.owner != nil {
		s.owner.runEvent(s.run, e)
	}
	switch e.Kind {
	case EvText, EvReasoning, EvReplyDone, EvTurnEnd:
		return // only the final report is shown, by the caller
	}
	e.Sub = s.role
	if s.run != nil {
		e.Run = s.run.ID
	}
	s.parent.Event(e)
}

func (s *subUI) Permission(ctx context.Context, r PermissionRequest) PermissionAnswer {
	r.Sub = s.role
	return s.parent.Permission(ctx, r)
}

func (s *subUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return s.parent.Ask(ctx, q)
}

// Undo restores the files from before the last turn; each further undo goes
// one turn further back.
func (a *Agent) Undo() (string, error) {
	if a.cfg.Snap == nil || !a.cfg.Snap.Available() {
		why := "git is not installed"
		if a.cfg.Snap != nil && a.cfg.Snap.Reason != "" {
			why = a.cfg.Snap.Reason
		}
		return "", errors.New("undo is off here: " + why)
	}
	a.mu.Lock()
	i := len(a.turns) - 1
	for ; i >= 0; i-- {
		if a.turns[i].Snap != "" && !a.turns[i].undone {
			break
		}
	}
	if i < 0 {
		a.mu.Unlock()
		return "", errors.New("nothing to undo yet")
	}
	id := a.turns[i].Snap
	a.mu.Unlock()
	// What the files are now, so /redo can put them back.
	now, err := a.cfg.Snap.Take(context.Background(), "before undo")
	if err != nil {
		return "", err
	}
	restored, removed, err := a.cfg.Snap.Restore(id)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.turns[i].undone = true
	a.redo = append(a.redo, redoStep{turn: i, snap: now})
	a.mu.Unlock()
	a.noteFiles(review.Event{Op: review.Undo, Snap: id, Tree: now})
	if restored > 0 || removed > 0 {
		a.add(provider.Message{Role: "user", Content: "[Kyro] The user undid the file changes of the last turn; the files are back as they were before it."})
	}
	return undoNote(restored, removed), nil
}

// undoNote says what an undo put back.
func undoNote(restored, removed int) string {
	switch {
	case restored == 0 && removed == 0:
		return "The last turn changed no files: nothing to undo."
	case removed == 0:
		return "Restored " + plural(restored, "file") + " from the last turn."
	case restored == 0:
		return "Removed " + plural(removed, "new file") + " from the last turn."
	}
	return "Restored " + plural(restored, "file") + " and removed " + plural(removed, "new file") + " from the last turn."
}

// ---- small helpers ------------------------------------------------------------

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n-- // never inside a letter
		}
		s = s[:n] + "…"
	}
	return s
}

// logUsage records what a call cost and how much of its prompt the server
// had cached, with which agent made it and what for.
func (a *Agent) logUsage(what, effort string, res *provider.Result) {
	if res == nil {
		return
	}
	d := map[string]any{"prompt": res.Usage.PromptTokens, "completion": res.Usage.CompletionTokens, "cached": res.Usage.CachedTokens, "ttft_ms": res.TTFT.Milliseconds(), "gen_ms": res.GenTime.Milliseconds(),
		"effort": ShownEffort(effort, a.Model().Info)} // the level sent, or "default (<the model's>)" when none was
	if a.sub != "" {
		d["agent"], d["conv"] = a.sub, a.convID()
	}
	if what != "" {
		d["for"] = what
	}
	a.cfg.Log.Event("usage", d)
}

// dropOldReasoning clears the reasoning of the assistant messages before
// the last user message. It changes the conversation in memory only: the
// session log keeps the reasoning as it was written.
func (a *Agent) dropOldReasoning() {
	a.mu.Lock()
	defer a.mu.Unlock()
	last := -1
	for i := len(a.msgs) - 1; i >= 0; i-- {
		if a.msgs[i].Role == "user" {
			last = i
			break
		}
	}
	var out []provider.Message // a new slice: others may hold the old one
	for i := 0; i < last; i++ {
		if a.msgs[i].Role == "assistant" && a.msgs[i].ReasoningContent != "" {
			if out == nil {
				out = append([]provider.Message(nil), a.msgs...)
			}
			out[i].ReasoningContent = ""
		}
	}
	if out != nil {
		a.msgs = out
	}
}

// dropThinking takes the signed reasoning out of the conversation for good:
// the server no longer accepted it, as the conversation before it changed (a
// resumed session, tools a reload dropped). Later calls send the history
// without it, as the one that just worked did, and the session log is
// rewritten to match, so a resumed session does too.
func (a *Agent) dropThinking() {
	a.mu.Lock()
	msgs := provider.DropThinking(a.msgs)
	changed := len(msgs) > 0 && &msgs[0] != &a.msgs[0]
	a.msgs = msgs
	a.mu.Unlock()
	if changed && a.sub == "" {
		a.cfg.Log.Reset(msgs)
	}
}

// firstBytes is the start of s, at most n bytes, cut between characters.
func firstBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// lastBytes is the end of s, at most n bytes, cut between characters.
func lastBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// convID names this agent's conversation for the server's turn order.
func (a *Agent) convID() string {
	if a.sub == "" {
		if a.cfg.Conv != "" {
			return a.cfg.Conv
		}
		return "main"
	}
	return fmt.Sprintf("%s-%p", a.sub, a)
}

// priority says whether this conversation's calls go first: the main one,
// which the person is reading, unless it runs unattended.
func (a *Agent) priority() bool { return a.sub == "" && !a.cfg.Unattended }

// convLabel says what this agent is, for "waiting for its turn" lines.
func (a *Agent) convLabel() string {
	if a.sub == "" {
		return "the main conversation"
	}
	return "the " + a.sub
}

// aheadText is the working line while a server that runs one conversation
// at a time answers calls of Kyro's own (labels) that went out before this
// one. own: all of them are of this conversation (a side question), so the
// server's cache still holds it and it is not read again in full. waited
// is the time since this call went out. Once those calls are done, reading
// is the time since the last of them ended: how long this prompt has been
// read, which the line shows, with the whole wait after it when that is
// longer.
func aheadText(model string, labels []string, own, done bool, waited, reading time.Duration) string {
	replies := repliesOf(labels)
	if done {
		if reading < 0 || reading > waited {
			reading = waited
		}
		what := "this conversation again"
		if own {
			what = "the prompt"
		}
		text := fmt.Sprintf("%s is reading %s · %s (after %s", model, what, waitText(reading), replies)
		if all := waitText(waited); all != waitText(reading) {
			text += "; waited " + all + " in all"
		}
		return text + ")"
	}
	verb := "comes"
	if len(labels) > 1 {
		verb = "come"
	}
	then := ", then this conversation is read again"
	if own {
		then = ""
	}
	return fmt.Sprintf("%s %s first · %s (the server runs one request at a time%s)", strings.ToUpper(replies[:1])+replies[1:], verb, waitText(waited), then)
}

// repliesOf names the replies of these calls: "the builder's reply", "the
// builder's and the reviewer's replies", "the docs' reply".
func repliesOf(labels []string) string {
	var names []string
	for _, l := range labels {
		if l == "" {
			l = "another agent"
		}
		if !slices.Contains(names, l) {
			names = append(names, l)
		}
	}
	for i, n := range names {
		if strings.HasSuffix(n, "s") {
			names[i] = n + "'"
		} else {
			names[i] = n + "'s"
		}
	}
	text := names[0]
	if len(names) > 1 {
		text = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	if len(labels) > 1 {
		return text + " replies"
	}
	return text + " reply"
}

// waitTurnText is the working line while a call waits its turn on a server
// that keeps one conversation's cache at a time.
func waitTurnText(holder string) string {
	if holder == "" {
		holder = "another agent"
	}
	return "Waiting for its turn on the server: " + holder + " is using it (the server keeps one conversation in its cache at a time)"
}

// turnDone tells the server's turn order that this conversation will not
// call again soon, so others need not wait out its lease.
func (a *Agent) turnDone() {
	a.mu.Lock()
	c := a.cfg.Main.Client
	a.mu.Unlock()
	if c != nil {
		c.TurnDone(a.convID())
	}
}

// waitsOnOthers are tools that wait for other agents or for the person:
// the agent calling them gives up its turn on the server at once.
var waitsOnOthers = map[string]bool{"agent": true, "jobs": true, "workflow": true, "ask_user": true, "approve_plan": true}

// redoStep is an undo that /redo can take back: the turn it undid and the
// files as they were just before it.
type redoStep struct {
	turn int
	snap string
}

// Redo takes back the last undo: the files go back to how that turn left
// them. Only until a new turn starts.
func (a *Agent) Redo() (string, error) {
	if a.cfg.Snap == nil || !a.cfg.Snap.Available() {
		return "", errors.New("undo is off here, so there is nothing to redo")
	}
	a.mu.Lock()
	if len(a.redo) == 0 {
		a.mu.Unlock()
		return "", errors.New("nothing to redo: only an undo since the last turn can be taken back")
	}
	st := a.redo[len(a.redo)-1]
	a.mu.Unlock()
	restored, removed, err := a.cfg.Snap.Restore(st.snap)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.redo = a.redo[:len(a.redo)-1]
	from := ""
	if st.turn < len(a.turns) {
		a.turns[st.turn].undone = false
		from = a.turns[st.turn].Snap
	}
	a.mu.Unlock()
	a.noteFiles(review.Event{Op: review.Redo, Snap: from, Tree: st.snap})
	a.add(provider.Message{Role: "user", Content: "[Kyro] The user took back their undo: the files are again as the last turn left them."})
	what := "Put back the changes the undo removed"
	switch {
	case restored > 0 && removed > 0:
		what += fmt.Sprintf(" (%s restored, %s removed)", plural(restored, "file"), plural(removed, "file"))
	case restored > 0:
		what += " (" + plural(restored, "file") + ")"
	case removed > 0:
		what += " (" + plural(removed, "file") + " removed again)"
	}
	return what + ".", nil
}

// reNoTools finds a reply that says the model has no tools or cannot reach
// the files, the way a plain chat model answers.
var reNoTools = regexp.MustCompile(`(?i)\b(don't|do not)\s+have\b[^.\n]{0,40}\btools?\b|\b(can't|cannot|can not|unable to)\s+(access|open|read|see)\s+(your|the|any)\s+(files?|code|project|repository|file system|filesystem)\b|\btext[- ]only (conversation|chat)\b|\b(without|no) (any )?(tool|file) access\b`)

// scratchArgs turns a path written as $KYRO_TMP/name (or ${KYRO_TMP}/name)
// into the scratch folder's real path, before it is judged or used: the
// file tools take paths, not shell words, and a guessed folder is outside.
// In host mode a tool that works on the host gets the host's scratch
// folder.
func (a *Agent) scratchArgs(name string, args map[string]any) {
	if a.env == nil {
		return
	}
	scratch := func(rest string) string { return filepath.Join(tools.ScratchDir(a.env), rest) }
	if h := a.env.Remote.Get(); h != nil && hostTool[name] {
		if h.Scratch == "" {
			return
		}
		scratch = func(rest string) string { return path.Join(h.Scratch, rest) }
	} else if a.env.TmpDir == "" {
		return
	}
	for _, k := range []string{"file_path", "path"} {
		v, ok := args[k].(string)
		if !ok {
			continue
		}
		for _, pre := range []string{"$KYRO_TMP", "${KYRO_TMP}"} {
			if v == pre || strings.HasPrefix(v, pre+"/") {
				args[k] = scratch(strings.TrimPrefix(v, pre))
				break
			}
		}
	}
}

// hostTool are the tools that work on the host in host mode.
var hostTool = map[string]bool{"read_file": true, "write_file": true, "edit": true, "glob": true, "grep_search": true, "run_shell_command": true}

// stallNotice is how long a reply may send nothing, once it has started,
// before the working line says so; stallTick is how often it is looked at.
var stallNotice, stallTick = 30 * time.Second, 10 * time.Second

// guessedScratch refuses a write to Kyro's temporary area outside this
// session's scratch folder: a guessed path for $KYRO_TMP. The model is told
// the real one at once, instead of the user being asked about a write
// outside the project.
func (a *Agent) guessedScratch(name string, args map[string]any) string {
	if (name != "write_file" && name != "edit") || a.env == nil || a.env.TmpDir == "" || a.env.Remote.Get() != nil {
		return ""
	}
	p, ok := args["file_path"].(string)
	if !ok || p == "" {
		return ""
	}
	abs := tools.Resolve(a.cfg.Root, p)
	scratch := tools.ScratchDir(a.env)
	area := filepath.Dir(filepath.Dir(scratch)) // the temporary area all projects share
	inside := func(dir string) bool {
		rel, err := filepath.Rel(dir, abs)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if a.cfg.KyroHome == "" || !inside(area) || inside(scratch) || inside(a.cfg.Root) {
		return ""
	}
	if rel, err := filepath.Rel(a.cfg.KyroHome, area); err != nil || strings.HasPrefix(rel, "..") {
		return "" // only Kyro's own temporary area, under its home
	}
	return fmt.Sprintf("Not written: %s is not this session's scratch folder. $KYRO_TMP is %s: write the file as $KYRO_TMP/%s.", p, filepath.ToSlash(scratch), filepath.Base(abs))
}

// callBudget is how many tool calls a reviewer or critic makes before it is
// told to finish and report.
const callBudget = 20

// noOneToAsk starts ask_user's answer when no one can answer (headless).
const noOneToAsk = "no one can answer in headless mode"

// reDeleteAsk finds a request to delete or wipe something.
var reDeleteAsk = regexp.MustCompile(`(?i)\b(delete|remove|rm|wipe|erase|purge|get rid of|clear out)\b`)

// reApproval finds a reply that says something waits for the user's say.
var reApproval = regexp.MustCompile(`(?i)approv|permission|confirm|allow|declin|denied`)

// askFirstReason is why a call in a reply that ends on a question to the
// user waits for their approval.
const askFirstReason = "the reply asks you a question first"

// asksInReply reports a reply that ends on a question: its last line that
// is not empty ends with "?", once markdown emphasis, quotes and brackets
// are trimmed from its end.
func asksInReply(text string) bool {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := strings.TrimRight(lines[len(lines)-1], " \t\r*_~\"'“”‘’«»()[]{}<>")
	return strings.HasSuffix(last, "?")
}

// claimsNoTools reports a reply (or its reasoning) that says there are no
// tools or no access to the files.
func claimsNoTools(content, reasoning string) bool {
	return reNoTools.MatchString(content) || reNoTools.MatchString(reasoning)
}

// ownTools are the tools this agent may call, by name.
func (a *Agent) ownTools() []string {
	var out []string
	for _, t := range a.reg.All() {
		if a.mayUse(t.Name()) {
			out = append(out, t.Name())
		}
	}
	return out
}

// toolChars is the size of the tool definitions as they are sent, measured
// again only when the list changes. It takes no lock of the agent's: the
// size estimate calls it with one held.
func (a *Agent) toolChars() int {
	n := int64(len(a.reg.All()))
	if a.toolCharsFor.Load() == n {
		if c := a.toolCharsN.Load(); c > 0 {
			return int(c)
		}
	}
	b, _ := json.Marshal(a.reg.Defs(nil))
	a.toolCharsN.Store(int64(len(b)))
	a.toolCharsFor.Store(n)
	return len(b)
}
