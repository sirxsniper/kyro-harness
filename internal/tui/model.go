package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/worktree"
)

// ModelChoice is one model offered by /model.
type ModelChoice struct {
	Provider string
	Info     provider.ModelInfo
	// Console: its server was added as Kyro (an account sign-in or a Kyro
	// API key), where the console sets the subagents; Member: the account
	// there is a member's.
	Console, Member bool
}

// ConnRow is one line of /connect.
type ConnRow struct {
	Name, Kind, Address, Ping, Account string
	OK                                 bool
	Detail                             string
}

// Options wire the screen to the rest of Kyro.
type Options struct {
	// FullWindow lays the screen out in three parts that fill the window;
	// false prints the conversation into the terminal's own scrollback.
	FullWindow  bool
	Agent       *agent.Agent
	Root        string
	Settings    *config.Settings
	Commands    map[string]*commands.Command
	Version     string
	NotesName   string
	MemoryCount int
	MemDir      string // the project's memory notes, for /memory
	// Memory is the memory between conversations and MemProject this
	// project's name in it (the slug of its folder), for /memory; nil: none.
	Memory     *memstore.Store
	MemProject string
	// NoMemory: --no-memory, memory is off for this session whatever the
	// settings say.
	NoMemory bool
	// ReloadSkills loads the skills, plugins, commands, guides and agents
	// again after a skill was turned on or off or installed here (no MCP
	// server started or stopped, no hook changed): the next new conversation
	// lists them; nil: /reload does it.
	ReloadSkills func() (Reloaded, error)
	// Importer installs skills from a link or another app (/skills add);
	// nil: none.
	Importer *skillimport.Engine
	// FirstMessage is written after kyro on the command line: sent once
	// the screen is up.
	FirstMessage string
	MCPCount     int             // built-in servers; connected ones are added from Ext
	SkillCount   int             // used when there is no Ext
	Ext          *ext.Extensions // the user's MCP servers, skills and hooks
	ListModels   func(ctx context.Context) []ModelChoice
	UseModel     func(c ModelChoice) (agent.Model, error)
	SetVision    func(c ModelChoice) error
	// ConnectSubagent connects the subagent model chosen in the session
	// (nil: the main model's, which needs nothing connected); it may take
	// seconds, so the screen calls it in the background.
	ConnectSubagent func(c *ModelChoice) (*agent.Model, error)
	Connections     func(ctx context.Context) []ConnRow
	SessionsDir     string
	Resume          func(path string) (string, error)
	NewSession      func() error             // start writing to a new session log
	Reload          func() (Reloaded, error) // load skills, plugins, commands, servers and notes again
	SaveMode        func(m permission.Mode)
	Left            func(Left) // the user left the screen (nil: nobody asks)
	SaveAgents      func(n int)
	TestServer      func(ctx context.Context, kind, baseURL, key string) ([]provider.ModelInfo, error)
	Web             tools.Web // the web, for the tests /bench runs (nil: none)

	// LoadModel asks c's server to load it in place of the model it runs,
	// telling progress each step (nil: the screen never offers it).
	LoadModel func(ctx context.Context, c ModelChoice, progress func(text string)) error

	// Start-up inside the screen
	Untrusted   bool                        // ask to trust the folder first
	OnTrust     func() (TrustResult, error) // loads the folder's files once trusted
	NeedsModel  bool                        // no server set up yet: open the connect step
	StartNotice string                      // e.g. why the saved server could not be reached
	// WorktreeNote says which git worktree kyro -w opened and what is not in
	// it ("" without one).
	WorktreeNote string
	Locals       []LocalServer               // servers found on this computer
	Reconnect    func() (agent.Model, error) // try the saved model again
	Connect      func() (agent.Model, error) // connect the saved model in the background at start
	ConnectName  string                      // the server being connected, for the header
	Helpers      func(agent.Model)           // connect the vision and subagent models, after the main one
	Resumed      bool                        // the last session was reopened
	OpenResume   bool                        // open the session picker at start (--resume)
	// AgentsFlag: kyro --agents set the subagents for this session, which
	// the Kyro console's number overrides (the screen says so once).
	AgentsFlag bool
	// UpdateCheck looks for a newer Kyro (and, set to automatic, installs
	// it): at start with startup set, then every 2 hours (updates.go).
	UpdateCheck func(ctx context.Context, startup bool) UpdateState
	// ResumeNote is said at start, as an info notice, and ResumeSuggest
	// offered as the next message ("" for none).
	ResumeNote, ResumeSuggest string
	// Headless: no screen (a background session, kyro --rc --fg). Nothing
	// is drawn and the terminal is never asked anything (headless.go).
	Headless bool
	// Desktop: a session of Kyro Desktop's (desktop.go). Nothing is drawn
	// either; the window is the way in, through the view it watches.
	Desktop bool
	// Registry is this process's entry among the Kyro Code processes
	// (nil: none), kept up to date with the conversation and remote
	// control, so kyro ps and kyro --rc see them.
	Registry *bg.Reg

	// Cloud is Kyro Cloud as the session started (the state last
	// answered), and CloudRefresh asks the console again and hands the
	// answer to the agent (its calls at once, its tool list at the next
	// fresh start), giving the status to show; nil: no Kyro Cloud here.
	// The screen calls it at its start, after a sign-in or sign-out, on
	// /reload and after a Kyro Cloud call fails (cloud.go).
	Cloud        cloud.Status
	CloudRefresh func(ctx context.Context) cloud.Status
}

type evMsg agent.Event
type permMsg struct {
	req   agent.PermissionRequest
	reply chan agent.PermissionAnswer
}
type askMsg struct {
	q     tools.Question
	reply chan string
}
type turnDoneMsg struct {
	err error
	id  int
}
type forceStopMsg struct{ id int }
type resizeDoneMsg struct{ seq int }

// block is one printed item, drawn for a given width so it can be redrawn
// when the terminal is resized.
type block func(width int) string

func static(s string) block { return func(int) string { return s } }

type tickMsg time.Time
type printMsg string
type pickerMsg *picker

type model struct {
	keptNote      string                      // what was kept out of the message being sent, said after it
	compact       *compactState               // a compaction under way, for its progress bar
	full          bool                        // the window is Kyro's: header, conversation, input (see fullscreen.go)
	fv            fullView                    // the full window's conversation view
	paint         paintState                  // when the screen is next drawn in full
	hw            hwInfo                      // the machine, as last sampled
	sessName      string                      // the name /name gave this session
	sessStart     time.Time                   // when this conversation began, for the sidebar
	sessChanges   map[string]*snapshot.Change // the files this session changed, by path
	sessOrder     []string                    // their paths, in the order they first changed
	git           gitState                    // the project's branch and what is not committed
	logo          logoTimes                   // when the logo's intro and its last done wave began
	bp            bypassExtra                 // Bypass's toast, the pill's brightening and the unasked count seen
	sideRows      []string                    // the sidebar as last drawn, when, and at what size
	sideAt        time.Time
	sideKey       int
	sideNoCtx     bool // the sidebar as last drawn had no room for the context: the status bar keeps its gauge
	wave          int  // Ultracode's chip: its frame, ten a second while it is on
	waving        bool // and its timer is running
	o             Options
	a             *agent.Agent
	width         int
	ta            textarea.Model
	running       bool
	agentTurn     bool // the running work is the agent's turn: what is typed goes to it at its next step
	noWake        bool // the user stopped Kyro: background work that ends waits for their next message
	cancel        context.CancelFunc
	started       time.Time
	frame         int
	live          strings.Builder
	thinking      bool
	activeTool    *agent.Event
	stats         agent.Stats
	perm          *permState
	ask           *askState
	pick          *picker
	menuSel       int
	menuFor       string // what was typed when menuSel was chosen
	history       []string
	histPath      string // where the sent messages are kept between sessions
	histIdx       int
	lastTool      *agent.Event
	quitArmed     time.Time
	queued        []string
	keys          keyMap            // the user's own keys (keybindings.json)
	userKeys      map[string]string // action → key, as the user set them
	turnPrefix    string            // put before the next message for the model (a skill's instructions)
	sentInput     agent.Input       // the last message as it went to the model
	connecting    bool              // the saved model is being connected in the background
	afterConnect  string            // a message sent while connecting, sent once connected
	toolCount     int
	turnStart     time.Time
	waiting       []tea.Msg // questions from parallel subagents, shown one at a time
	input         *inputState
	work          *workView   // the full-screen work view, when open
	ticking       bool        // the screen timer is running
	fromSettings  bool        // a model picker opened from /settings returns there
	skillsWait    bool        // a skill turned on or off while Kyro worked: loaded again once it finishes (skills.go)
	skillBusy     bool        // an install from /skills is under way
	multi         *multiPick  // the import engine's pick list on the screen, answered when it leaves it (skills.go)
	altOn         atomic.Bool // the work view is on the alternate screen: hold prints
	height        int
	printMu       sync.Mutex
	pending       []string // lines emitted but not yet printed
	reflowing     int      // full redraws on their way: new lines wait for the last (guarded by printMu)
	turnID        int
	stopping      bool
	stopSaid      bool      // "Stopped." is on screen for this turn already
	focusKnown    bool      // the terminal reports focus
	focused       bool      // and the user is looking at it
	lastAlert     time.Time // the last bell or notification
	lastAlertText string    // and what it said
	lastInput     time.Time // the last key or click: whether you are here
	compacting    bool      // /compact is running: its notice is not an automatic one
	printed       []block   // everything printed, kept so a resize can redraw it
	bridge        *Bridge   // the agent's ordered queue to the screen
	pics          *picStore // pictures in the conversation (nil: none drawn)
	stream        streamState
	reason        reasonState
	toolStart     time.Time
	sized         bool
	resizeSeq     int
	mention       mentionState   // the @ file list
	turnAt        map[int]int    // agent turn → where its user line starts in printed (counting dropped blocks)
	dropped       int            // blocks dropped from the front of printed
	drawnWidth    int            // the width everything on screen was drawn at
	drawnHeight   int            // the height the last full redraw filled (0 once the window got shorter since)
	guidesGiven   map[string]int // guidance notes given this session, by guide
	lastActive    time.Time      // the last key, message or turn, for compacting when idle
	idleGen       int            // the idle wait that is current
	idleCompact   bool           // the compaction running is the idle one
	noting        *rewindNoting  // a rewind waits for its note of what was tried
	loading       *modelLoad     // the console loads a model chosen in /model
	onScreen      int            // rows printed since the screen was last cleared
	viewTop       int            // rows of the window above the input area, as the renderer lays them out
	viewSeen      int            // onScreen when viewTop was last worked out
	lastReflow    time.Time      // the last full redraw
	escAt         time.Time      // the last Esc while idle, for Esc Esc → /rewind
	statusGen     int            // the status command loop that is current
	statusText    string         // the status command's last line
	lastKind      spaceKind      // the model's words or its work, last printed: a turn between them gets a blank line
	argsTool      *agent.Event   // a tool call the model is still writing, with its size so far
	suggest       string         // the user's likely next message, shown in the empty input box
	lastBlank     bool           // the last line printed was a blank one
	panelAt       time.Time      // when the pinned panel was last drawn
	panelText     string
	panelW        int
	statusAt      time.Time // and the status bar
	statusTextBar string
	statusW       int
	statusSays    headParts // what the header showed when the bar was drawn
	mainTool      string    // the main agent's tool now running ("" for none)
	sentAt        time.Time // when the user last sent something
	bx            boxExtra
	guard         seqGuard // pieces of escape sequences kept out of the input (seqguard.go)
	cv            convoExtra
	fr            frameExtra
	bn            *benchState         // the bench running, or the last one (bench.go)
	bnLast        *bench.PromptResult // the last bench that ended in this window, for /bench rate
	bnApp         int                 // the job serving what the last bench made (0: none)

	// The message being written
	draft      string            // the message being written when Up went to the history, or cleared with Ctrl+C
	draftBack  bool              // the box was cleared with Ctrl+C: the next Up brings draft back
	boxNote    bool              // the empty box says what just happened to it, until the next key
	pastes     map[int]string    // long pastes, by the number their token in the box shows
	histBox    map[string]string // messages sent in this session, from the history's text to what the box held
	recalled   map[int]bool      // pastes that stand for a message brought back from the history
	told       []toldMsg         // messages told while Kyro works, in the order told
	slashShown string            // a command being run as the box held it, its pastes as tokens, for the line that shows it
	tipNewline bool              // the tip on making a new line with Shift+Enter was given
	fitRows    int               // the rows the box's text took when it was last sized
	fitWidth   int               // and the width it was sized at
	edits      boxEdits          // the box's undo and redo, and the text last cut (inputundo.go)
	lastFrame  string            // the last frame View drew: what /debug saves, where a click finds a link

	// Quitting while work runs
	quitWarnKey string    // the key that was told work is running
	quitWarnAt  time.Time // and when
	left        *Left     // the user left the screen, and how (nil: Kyro ended it)

	// The worktree of Kyro's the session works in, read once (worktreeOf)
	tree     *worktree.Tree
	treeRead bool

	// The piece of work since the person last wrote, for the alert at its end
	workStart time.Time       // when they sent the message it began with
	workFiles map[string]bool // the files it changed
	workEnd   agent.Event     // the last turn end it had
	chained   bool            // the next turn carries on the same work (a message kept for after a turn)

	// What the terminal itself was last told (title.go)
	lastTitle    string
	lastProgress string
	sigKey       sigState
	sigAt        time.Time
	wasWorking   bool
	doneAt       time.Time // when the work ended, for the title until the next key
	idleEnded    bool      // what just ended was a compaction Kyro started while you were away

	// The mouse and links (selection.go, links.go)
	jobAddrs jobAddrs // the addresses running jobs said they answer at

	// The server whose model is connected again once the turn ends (see
	// reconnect in signin.go).
	reconnectAfter string

	// Remote control (remote.go): the transcript and state the console's
	// page shows, and the link to it while it is on.
	rc rcState

	hl    *headless   // the session without a screen, while it runs (headless.go)
	desk  *deskState  // the session of Kyro Desktop's, while it runs (desktop.go)
	upd   updateState // a newer Kyro, as the last check found (updates.go)
	intro *introState // the start banner's opening in the inline screen, while it plays (intro.go)

	// cloudSt is Kyro Cloud as the console last said (cloud.go).
	cloudSt cloud.Status
}

// placeholder is what the empty input box says when there is no suggestion.
const placeholder = "Ask Kyro to do something · / commands · @ files · ctrl+j new line"

// setSuggest offers the user's likely next message in the empty input box
// ("" takes it away): greyed, with the key that writes it in.
func (m *model) setSuggest(s string) {
	s = drawableLine(s)
	m.suggest = strings.TrimSpace(s)
	if m.suggest == "" {
		m.ta.Placeholder = placeholder
		return
	}
	key := "tab"
	if len(m.workItems()) > 0 {
		key = "→" // tab opens the work while it runs
	}
	m.ta.Placeholder = m.suggest + "   · " + key + " to use it"
}

// takeSuggest writes the suggestion into the input box, to send or change.
func (m *model) takeSuggest() {
	m.ta.SetValue(m.suggest)
	m.ta.CursorEnd()
	m.setSuggest("")
	m.fitInput()
}

// cachedPanel is the pinned panel above the input, drawn again at most ten
// times a second (and at once after a tool call or a size change): the
// screen is drawn after every event, hundreds a second while the model
// writes, and the panel reads the whole session's agents and jobs.
func (m *model) cachedPanel() string {
	if m.panelW != m.width*1000+m.height || time.Since(m.panelAt) > 100*time.Millisecond {
		m.panelText, m.panelAt, m.panelW = m.flowPanel(), time.Now(), m.width*1000+m.height
	}
	return m.panelText
}

// cachedStatus is the status bar, drawn the same way.
func (m *model) cachedStatus() string {
	if says := m.barSays(); m.statusW != m.width || m.statusSays != says || time.Since(m.statusAt) > 100*time.Millisecond {
		m.statusTextBar, m.statusAt, m.statusW, m.statusSays = m.statusBar(), time.Now(), m.width, says
	}
	return m.statusTextBar
}

// barSays is what the header above the status bar shows whole, which the
// bar need not say again: nothing without the full window's header.
func (m *model) barSays() headParts {
	if !m.full {
		return headParts{}
	}
	return m.fv.says
}

// dirty has the panel and the status bar drawn afresh at the next frame.
func (m *model) dirty() { m.panelAt, m.statusAt = time.Time{}, time.Time{} }

// spaceKind is what was last printed, for the space between the model's
// words and its work.
type spaceKind int

const (
	kindOther spaceKind = iota
	kindText
	kindWork
)

// nextQuestion shows the next waiting permission or ask question.
func (m *model) nextQuestion() {
	if m.perm != nil || m.ask != nil || len(m.waiting) == 0 {
		return
	}
	next := m.waiting[0]
	m.waiting = m.waiting[1:]
	switch q := next.(type) {
	case permMsg:
		m.perm = &permState{req: q.req, reply: q.reply, shown: time.Now()}
	case askMsg:
		m.ask = newAsk(q.q, q.reply)
	}
}

func newModel(o Options) *model {
	if o.Ext != nil {
		pluginThemes = o.Ext.Plugins.ThemeFiles
	}
	if o.Settings != nil {
		setMotion(o.Settings.Motion)
	}
	if o.Settings != nil && o.Settings.Theme != "" {
		if err := setTheme(o.Settings.Theme); err != nil {
			o.StartNotice = strings.TrimSpace(o.StartNotice + " " + err.Error() + "; using the kyro theme.")
		}
	}
	ta := textarea.New()
	ta.Placeholder = placeholder
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.MaxHeight = 0 // no line limit: fitInput keeps the box at most inputRows tall
	ta.SetHeight(1)
	st := textarea.Style{
		Base:        lipgloss.NewStyle(),
		CursorLine:  lipgloss.NewStyle(),
		Placeholder: sDim,
		Text:        lipgloss.NewStyle(),
		EndOfBuffer: lipgloss.NewStyle(),
		Prompt:      lipgloss.NewStyle(),
	}
	ta.FocusedStyle, ta.BlurredStyle = st, st
	km, userKeys, keyProblems := loadKeys()
	if len(keyProblems) > 0 {
		o.StartNotice = strings.TrimSpace(o.StartNotice + " " + strings.Join(keyProblems, "; ") + ".")
	}
	ta.KeyMap.InsertNewline = newlineBinding(userKeys)
	ta.Focus()
	m := &model{o: o, a: o.Agent, ta: ta, width: 100, stats: o.Agent.Stats(), histIdx: -1, guidesGiven: map[string]int{}, keys: km, userKeys: userKeys, full: o.FullWindow, sessStart: time.Now()}
	m.cloudSt = o.Cloud
	m.bp.seen = o.Agent.UnaskedCalls() // a reopened session's unasked calls: counted, never a pulse
	m.histPath = historyPath(o.SessionsDir)
	m.history = loadHistory(m.histPath)
	switch {
	case o.Untrusted:
		m.pick = m.trustPicker()
	case o.NeedsModel && !o.Agent.HasModel():
		m.pick = m.connectPicker()
	case o.OpenResume:
		m.cmdResume()
	}
	return m
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	if m.o.Desktop {
		// The size, the window's view and the first message (desktop.go).
		return func() tea.Msg { return deskStartMsg{} }
	}
	if m.o.Headless {
		// The size, remote control and the first message, in that order
		// (headless.go).
		return func() tea.Msg { return hlStartMsg{} }
	}
	// The logo's opening starts with the first frame drawn (the first
	// size), not here: on Windows that can come hundreds of ms later.
	if t := strings.TrimSpace(m.o.FirstMessage); t != "" {
		return tea.Batch(textarea.Blink, func() tea.Msg { return firstMsg{text: t} }, m.cloudRefresh(false))
	}
	return tea.Batch(textarea.Blink, m.cloudRefresh(false)) // Kyro Cloud asked again; the start had the state last answered
}

// firstMsg is the message written after kyro on the command line.
type firstMsg struct{ text string }

// sendFirst sends the command line's message once the screen is up: after
// connecting, and never past the folder-trust question (it then waits in
// the input box).
func (m *model) sendFirst(text string) tea.Cmd {
	switch {
	case m.connecting:
		m.afterConnect = text
		return nil
	case m.pick != nil || m.o.Untrusted || !m.a.HasModel() || m.running:
		m.setInput([]rune(text), len([]rune(text)))
		return nil
	case strings.HasPrefix(text, "/"):
		return m.slash(text)
	}
	return m.startTurn(text)
}

// emit prints an item and keeps it for redrawing. Remote control gets it
// as text when no item of its own shows it.
func (m *model) emit(b block) tea.Cmd {
	m.rcPrinted(b)
	m.printed = append(m.printed, b)
	if n := len(m.printed) - 4000; n > 0 {
		m.printed = m.printed[n:]
		m.dropped += n
	}
	var p string
	if m.full {
		// Drawn in the middle part: rendered once, at the column's width,
		// straight into its lines, which the next frame shows.
		m.fullLines(m.contentWidth())
		p = m.fv.last
	} else {
		p = b(m.width)
	}
	if p == hiddenBlock {
		return nil // nothing to show now (a short thought); a redraw may show it
	}
	p = balanceLinks(p)
	m.lastBlank = p == "" || strings.HasSuffix(p, "\n") // a block may end in its own empty row
	if m.full {
		return nil
	}
	if m.intro != nil {
		m.intro.held = append(m.intro.held, p) // printed once the opening ends
		return nil
	}
	m.onScreen += printedHeight(p)
	m.printMu.Lock()
	m.pending = append(m.pending, p)
	m.printMu.Unlock()
	return m.flushPrints
}

// flushPrints prints every line waiting, in the order they were emitted.
// Commands run in the background and may finish in any order, so each one
// takes whatever is waiting when it runs: the first prints all of it, later
// ones find nothing. Lines can never overtake each other.
func (m *model) flushPrints() tea.Msg {
	if m.full || m.altOn.Load() {
		return nil // printed once the work view closes
	}
	m.printMu.Lock()
	if m.reflowing > 0 {
		m.printMu.Unlock()
		return nil // the redraw prints them after everything before them
	}
	lines := m.pending
	m.pending = nil
	m.printMu.Unlock()
	if len(lines) == 0 {
		return nil
	}
	return tea.Println(strings.Join(lines, "\n"))()
}

// reflow clears the terminal and redraws everything at the current width.
func (m *model) reflow() tea.Cmd {
	m.intro = nil // the redraw prints everything, the header settled
	m.drawnWidth, m.drawnHeight = m.width, m.height
	if m.full {
		m.fullRedraw()
		return nil
	}
	m.printMu.Lock()
	m.pending = nil // everything waiting is in the full redraw below
	m.reflowing++
	m.printMu.Unlock()
	parts := make([]string, 0, len(m.printed))
	m.onScreen, m.viewTop, m.viewSeen, m.lastReflow = 0, 0, 0, time.Now()
	for _, b := range m.printed {
		p := b(m.width)
		if p == hiddenBlock {
			continue
		}
		p = balanceLinks(p)
		m.onScreen += printedHeight(p)
		parts = append(parts, p)
	}
	all := strings.Join(parts, "\n")
	clear := func() tea.Msg {
		// Lines handed to the renderer before this redraw are written on its
		// next frame (60 a second); new ones wait (reflowing). Let those
		// frames pass first, so none lands after the clear, where it would
		// show twice, or above everything.
		time.Sleep(50 * time.Millisecond)
		termWrite("\x1b[H\x1b[2J\x1b[3J")
		return nil
	}
	return tea.Sequence(clear, tea.ClearScreen, m.reprint(all))
}

// reprint prints the redrawn conversation, then whatever was emitted while
// the screen was being cleared, so a line can never land above the rest.
func (m *model) reprint(all string) tea.Cmd {
	return func() tea.Msg {
		m.printMu.Lock()
		text := all
		if m.reflowing > 0 {
			m.reflowing--
		}
		if m.reflowing == 0 && len(m.pending) > 0 {
			text += "\n" + strings.Join(m.pending, "\n")
			m.pending = nil
		}
		m.printMu.Unlock()
		return tea.Println(text)()
	}
}

// header is the start screen: logo, model, folder and mode.
func (m *model) header(w int) string {
	if m.full {
		return hiddenBlock // the header is the window's top part
	}
	return m.headerAt(w, logoIdle, 0)
}

// headerAt is the start screen with the logo in state s, t ms after it
// began: what header prints, as the inline opening draws it.
func (m *model) headerAt(w int, s logoState, t int) string {
	home, _ := os.UserHomeDir()
	shown := m.o.Root
	if home != "" && strings.HasPrefix(shown, home) {
		shown = "~" + strings.TrimPrefix(shown, home)
	}
	if h := m.a.Host(); h != nil {
		shown = h.Label()
	}
	modeName := map[permission.Mode]string{permission.Ask: "Ask", permission.Auto: "Auto", permission.Full: "Bypass"}[m.a.Mode()]
	modelLine := sWarn.Render(m.noModelShown())
	if m.connecting {
		modelLine = sDim.Render(m.connectingShown())
	}
	if m.a.HasModel() {
		mm := m.a.Model()
		modelLine = drawableLine(mm.Info.Shown())
		if mm.Provider != "" && m.o.Settings != nil && len(m.o.Settings.Providers) > 1 {
			modelLine += sDim.Render(" on " + mm.Provider)
		}
		if w := m.a.Window(); mm.Info.Context > 0 && w < mm.Info.Context {
			modelLine += sDim.Render(" · " + provider.ContextSize(w) + " of " + provider.ContextSize(mm.Info.Context) + " context")
		} else if mm.Info.Context > 0 {
			modelLine += sDim.Render(" · " + provider.ContextSize(mm.Info.Context) + " context")
		}
	}
	mode := sDim.Render(modeName)
	if m.a.Mode() == permission.Full {
		mode = bypassWord(modeName)
	}
	info := []string{sBold.Render(product.Name()) + "  " + sDim.Render(m.o.Version), modelLine, shown + sDim.Render(" · ") + mode}
	// The hints keep to the window's width, whole ones only, so the line
	// never wraps: the opening draws the banner in the live area and hands
	// it over printed, and both must take the same rows.
	tips := []string{"/ commands", "@ files", "! shell", "shift+tab mode", "esc stop", "esc esc rewind"}
	if m.o.Resumed {
		tips = append([]string{"Reopened the last session"}, tips...)
	}
	return "\n" + BannerAt(info, w, s, t) + "\n\n  " + sDim.Render(joinFit(tips, " · ", w-2)) + "\n"
}

// Update takes in a message. A step of the message box's border has its
// own timer, armed once whatever the message was has set the border
// flowing (flowOn).
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(flowMsg); ok {
		return m, m.onFlow()
	}
	next, cmd := m.takeIn(msg)
	if flow := m.flowOn(); flow != nil {
		cmd = tea.Batch(cmd, flow)
	}
	return next, cmd
}

func (m *model) takeIn(msg tea.Msg) (tea.Model, tea.Cmd) {
	var ended tea.Cmd
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		m.lastInput = time.Now()
		endNotice(0)
		ended = m.endIntro() // a key or a click ends the opening at once
	}
	if _, key := msg.(tea.KeyMsg); key && m.boxNote {
		m.boxNote = false // what the empty box said holds until the next key
		m.setSuggest(m.suggest)
	}
	first := m.heldFirst(msg)
	_, cmd := m.update(msg)
	m.multiLeft()      // the engine's pick list closed some other way than its own rows: its install ends
	m.rcWatchPrompts() // a prompt opened or closed: the page's card follows
	cmd = tea.Batch(ended, first, cmd, m.signals(), m.startPickLater())
	since := time.Since(m.lastReflow)
	// While Kyro works, only a large gap is filled (a subagent's rows or a
	// panel that went away), never in the middle of streamed text and at
	// most every two seconds, so the screen never flickers.
	working := m.running && (m.live.Len() > 0 || since < 2*time.Second)
	// Not on the model's own events: hundreds a second while it writes, and
	// each would draw the whole screen once more; the timer (ten a second)
	// and keys look for a gap just as well.
	_, event := msg.(evMsg)
	if !m.full && m.sized && m.work == nil && since > 300*time.Millisecond && !working && !event && !m.o.Headless && !m.o.Desktop {
		need := 3
		if m.running {
			need = 5
		}
		if m.gapRows(viewRows(m.view())) > need {
			// A menu or panel that pushed the conversation into the
			// scrollback has closed: redraw so it fills the window again.
			cmd = tea.Batch(cmd, m.reflow())
		}
	}
	return m, cmd
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case hlMsg:
		return m, m.hlUpdate(msg)
	case deskMsg:
		return m, m.deskUpdate(msg)
	case screenStopMsg:
		return m, tea.Quit // saved as at /exit; the goodbye says why

	case connectedMsg:
		return m, m.connected(msg)
	case tea.WindowSizeMsg:
		var ended tea.Cmd
		if m.sized {
			ended = m.endIntro() // the window changed: the opening ends where it is
		}
		widthChanged := msg.Width != m.width
		shorter := m.height > 0 && msg.Height < m.height
		if m.height > 0 {
			// the terminal keeps its bottom row where it is
			m.viewTop = max(m.viewTop+msg.Height-m.height, 0)
		}
		m.width, m.height = msg.Width, msg.Height
		if shorter && !m.full {
			// The terminal keeps its bottom row: the rows above the new top
			// went into its scrollback, rows of the view among them when it
			// reached that high (the / menu or a box open in a narrow
			// window, a frame taller than the window), where they would
			// stay. The redraw clears the scrollback, whatever height the
			// window settles at.
			m.drawnHeight = 0
		}
		if m.work != nil {
			m.ta.SetWidth(max(msg.Width-8, 20))
			m.fitInput()
			return m, nil // the conversation is redrawn when the work view closes
		}
		m.ta.SetWidth(max(msg.Width-8, 20))
		m.fitInput()
		if !m.sized {
			m.sized = true
			if m.bridge != nil && m.bridge.p != nil {
				// The screen is up: what is written for the terminal goes
				// between its frames from now on.
				screenProgram.Store(m.bridge.p)
			}
			m.drawnWidth = msg.Width
			// The logo's opening starts with this first frame; in the
			// inline screen it plays in the live area (intro.go).
			if openingPlays && !m.o.Headless && !m.o.Desktop {
				m.logo.opened = m.logoClock()
				m.startIntro()
			}
			// The screen fills the window: the logo on the top row, the
			// input on the bottom row.
			m.rc.cover++
			cmds := []tea.Cmd{tea.FillWindow, m.emit(m.header)}
			if m.full {
				cmds = append(m.fullStart(), m.emit(m.header))
			}
			if m.o.Resumed {
				if h := m.reopenedHistory(); h != nil {
					cmds = append(cmds, m.emit(h))
					if m.mirror().Keeping() {
						if fields := m.rcHistory(); fields != nil {
							m.mirror().Add("h", "history", "", fields)
						}
					}
				}
			}
			m.rc.cover--
			if m.a.Mode() == permission.Full {
				// Started in Bypass (kyro --mode bypass): its toast and its
				// faint line, as when it is turned on.
				m.bp.toastAt = m.bp.clock()
				cmds = append(cmds, m.emit(faintLine("Bypass on")))
			}
			if m.o.WorktreeNote != "" {
				cmds = append(cmds, m.say(m.o.WorktreeNote, "info"))
			}
			if m.o.StartNotice != "" {
				cmds = append(cmds, m.say(m.o.StartNotice, "warn"))
			}
			if m.o.ResumeNote != "" {
				cmds = append(cmds, m.say(m.o.ResumeNote, "info"))
			}
			if m.o.ResumeSuggest != "" {
				m.setSuggest(m.o.ResumeSuggest)
			}
			m.drawnHeight = m.height
			m.lastActive = time.Now()
			batch := []tea.Cmd{tea.Sequence(cmds...), m.extWatch(), m.statusStart(), m.armIdle(), m.weekRefresh(true), listTick(), m.waveOn(), m.updateCheck(true), m.updateTick()}
			if m.bpMoving() || m.logoMoving() {
				batch = append(batch, m.startTick()) // the toast fades, and the logo opens, on the screen timer
			}
			if connect := m.o.Connect; connect != nil && !m.a.HasModel() {
				m.connecting = true
				batch = append(batch, func() tea.Msg {
					mm, err := connect()
					return connectedMsg{mm, err}
				})
			}
			return m, tea.Batch(batch...)
		}
		if m.full {
			if widthChanged {
				m.fullRedraw()
			}
			return m, nil
		}
		if !widthChanged && !shorter && !m.shortConversation() {
			return m, ended // only the height grew and the screen is full: nothing to redraw
		}
		m.resizeSeq++
		seq := m.resizeSeq
		return m, tea.Batch(ended, tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return resizeDoneMsg{seq: seq} }))
	case resizeDoneMsg:
		// A work view opened since waits: drawn on its alternate screen,
		// the redraw would print nothing, and the view closing would find
		// nothing left to redraw. closeWork redraws instead.
		if msg.seq != m.resizeSeq || m.work != nil || (m.width == m.drawnWidth && m.height == m.drawnHeight) {
			return m, nil
		}
		return m, m.reflow()
	case shellDoneMsg:
		return m, m.shellDone(msg)
	case statusOutMsg, statusTickMsg:
		return m, m.onStatus(msg)
	case tickMsg:
		m.frame++
		var ended tea.Cmd
		if s, _ := m.logoNow(); m.intro != nil && s != logoStart {
			ended = m.endIntro() // the opening has settled: the header is printed
		}
		pulse := tea.Batch(ended, m.noteUnasked()) // a helper's call can run unasked between events
		if m.running || m.work != nil || m.bgRunning() || m.logoMoving() || m.bpMoving() {
			return m, tea.Batch(tick(), pulse)
		}
		m.ticking = false
		return m, ended
	case printMsg:
		return m, m.emit(static(string(msg)))
	case updateMsg:
		return m, m.onUpdate(msg.st)
	case updateTickMsg:
		return m, tea.Batch(m.updateCheck(false), m.updateTick())
	case benchDoneMsg:
		return m, m.benchDone(msg)
	case benchAppMsg:
		return m, m.benchAppReady(msg)
	case pickerMsg:
		m.pick = msg
		return m, nil
	case skillAddedMsg:
		return m, m.skillAdded(msg)
	case funcMsg:
		return m, msg(m)
	case workAltMsg:
		return m, m.workOnAlt(msg.w)
	case rcStatusMsg:
		if msg.gen != m.rc.gen {
			return m, nil // a link turned off that is still ending: the one on now is another
		}
		return m, m.rcOnStatus(msg.st)
	case rcCmdMsg:
		return m, m.rcCommand(msg)
	case rcTickMsg:
		return m, m.rcOnTick()
	case evMsg:
		m.rcEvent(agent.Event(msg)) // the page's items, before the screen takes it
		if agent.Event(msg).Hidden {
			return m, nil // for the page only
		}
		m.rc.cover++
		defer func() { m.rc.cover-- }()
		if e := agent.Event(msg); e.Kind == agent.EvTurnEnd && e.Sub == "" {
			m.noteWorkEnd(e)
			m.logo.done = m.logoClock() // the logo's done wave, on the screen timer
			if m.logoMoving() {
				return m, tea.Batch(m.onEvent(e), m.startTick())
			}
		}
		return m, tea.Batch(m.onEvent(agent.Event(msg)), m.noteUnasked())
	case permMsg:
		msg.req.Summary, msg.req.Remember = drawable(msg.req.Summary), drawableLine(msg.req.Remember)
		if m.perm != nil || m.ask != nil {
			m.waiting = append(m.waiting, msg)
			return m, nil
		}
		m.perm = &permState{req: msg.req, reply: msg.reply, shown: time.Now()}
		call := m.alertAsk("Allow it? " + truncate(msg.req.Summary, 80))
		if m.work != nil {
			return m, tea.Batch(call, m.closeWork()) // the question needs the conversation screen
		}
		return m, call
	case tea.FocusMsg:
		back := m.away()
		m.focusKnown, m.focused = true, true
		if m.desk != nil {
			m.desk.unseen = false // Kyro Desktop's window shows the session: its work is seen
		}
		endNotice(0) // you are here
		if back {
			return m, m.focusBack()
		}
		return m, nil
	case tea.BlurMsg:
		m.focusKnown, m.focused = true, false
		return m, nil
	case askMsg:
		msg.q = drawableQuestion(msg.q)
		var show tea.Cmd
		if msg.q.Show != "" {
			// The window and the console read a document as Markdown: a
			// plain one (an import's preview, its hooks' commands) goes as
			// one code block, so a * or a [x](y) in it shows as written.
			text := msg.q.Show
			if msg.q.Plain {
				text = remote.Verbatim(text)
			}
			f := remote.Fields{"text": remote.Text(text, "document.md")}
			if msg.q.Header != "" {
				f["header"] = msg.q.Header
			}
			m.rc.ask.doc = m.mirror().Add("d", "document", "", f)
			m.rc.cover++
			show = m.emit(func(w int) string { return renderShown(msg.q.Header, msg.q.Show, w, msg.q.Plain) })
			m.rc.cover--
		}
		if m.perm != nil || m.ask != nil {
			m.waiting = append(m.waiting, msg)
			return m, show
		}
		m.ask = newAsk(msg.q, msg.reply)
		call := m.alertAsk(truncate(msg.q.Text, 120))
		if show != nil {
			if m.work != nil {
				return m, tea.Batch(show, call, m.closeWork())
			}
			return m, tea.Batch(show, call)
		}
		if m.work != nil {
			return m, tea.Batch(call, m.closeWork())
		}
		return m, call
	case forceStopMsg:
		if m.running && msg.id == m.turnID {
			flush := m.streamFlush()
			m.endRun()
			m.giveBack()
			return m, tea.Sequence(flush, m.say("Stopped. Tell Kyro what to do differently.", "warn"))
		}
		return m, nil
	case turnDoneMsg:
		if msg.id != m.turnID {
			return m, nil // a stopped turn finishing late
		}
		stopped := m.stopping // the turn's end may have said "Stopped." already
		sayStopped := m.stopping && !m.stopSaid
		// A compaction is not a piece of work of its own: its end calls
		// no one unless it failed, and one Kyro started while you were
		// away leaves the title as it was.
		compaction := m.compacting
		m.idleEnded = m.idleCompact
		cmds := []tea.Cmd{m.streamFlush()}
		m.endRun()
		m.o.NotesName = m.notesInUse() // the turn may have written one
		if c := m.skillsAfterTurn(); c != nil {
			cmds = append(cmds, c)
		}
		if srv := m.reconnectAfter; srv != "" {
			m.reconnectAfter = ""
			cmds = append(cmds, m.reconnect(srv))
		}
		// A compaction Kyro started while you were away that could not
		// reach its model (not loaded, or the server not there) is no
		// error of yours: nothing was sent, and it tries again after the
		// next wait, saying nothing (kd-014: a red line and an alert for
		// work nobody asked for).
		quiet := m.idleEnded && heldBack(msg.err)
		if quiet {
			msg.err = nil
		}
		if sayStopped {
			cmds = append(cmds, m.say("Stopped. Tell Kyro what to do differently.", "warn"))
		} else if msg.err != nil && !stopped {
			cmds = append(cmds, m.say(msg.err.Error(), "error"))
		}
		m.lastActive = time.Now()
		if stopped {
			// Stopped: what was waiting goes back to the input box, not on.
			if m.giveBack() {
				cmds = append(cmds, m.emit(static(sDim.Render("  Your messages Kyro had not read are back in the input box."))))
			}
		}
		m.deskToldRead() // what Kyro read joins Kyro Desktop's conversation
		held := m.deskToldHeld()
		unread := m.toldInBox(m.a.TakeInbox()) // written during the turn, after its last step
		m.rc.items.told = nil                  // read, or sent on now as the next message (shown already)
		next := m.takeQueued()
		// The same piece of work goes on; a message sent during a
		// compaction starts a new one.
		m.chained = !compaction && (unread != "" || next != "")
		switch {
		case unread != "" && next != "":
			cmds = append(cmds, m.startTurnShown(unread+"\n\n"+next, false))
		case unread != "":
			if m.desk != nil {
				m.deskToldTurn(unread, held) // the window's queue strip had it, not its conversation
			}
			cmds = append(cmds, m.startTurnShown(unread, true))
		case next != "":
			cmds = append(cmds, m.startTurn(next))
		default:
			if !compaction || msg.err != nil {
				cmds = append(cmds, m.alertDone(msg.err, stopped))
			}
			cmds = append(cmds, m.armIdle(), m.wakeSoon())
		}
		return m, tea.Sequence(cmds...)
	case firstMsg:
		return m, m.sendFirst(msg.text)
	case instrEditedMsg:
		m.picturesAgain() // the alternate screen was left for the editor
		return m, m.instrEdited(msg)
	case editorDoneMsg:
		m.picturesAgain()
		return m, m.editorDone(msg)
	case asideDoneMsg:
		return m, m.asideDone(msg)
	case rewindNoteMsg:
		return m, m.rewindNoteDone(msg)
	case wakeMsg:
		return m, m.wake()
	case idleCheckMsg:
		return m, m.idleCheck(msg)
	case weekMsg:
		// The status bar reads the week when it draws. The week is asked
		// for after every connection and change of model, so Ultracode's
		// wave starts here when the model has it on.
		return m, m.waveOn()
	case waveMsg:
		return m, m.onWave()
	case listMsg:
		return m, tea.Batch(m.waveOn(), m.readList())
	case listedMsg:
		m.statusAt = time.Time{}
		return m, tea.Batch(m.waveOn(), listTick())
	case hwMsg:
		return m, m.hwSampled(hwInfo(msg))
	case hostMsg:
		return m, m.hostDone(msg)
	case gitMsg:
		return m, m.gitAnswered(gitState(msg))
	case gitDueMsg:
		return m, m.gitDue(msg)
	case tea.MouseMsg:
		if m.work != nil && m.perm == nil && m.ask == nil {
			return m, m.mouseWork(msg)
		}
		if m.full {
			return m, m.fullMouse(msg)
		}
		return m, nil
	case selEdgeMsg:
		return m, m.edgeScroll()
	case heldKeyMsg:
		return m, m.releaseHeld(msg.id)
	case tea.KeyMsg:
		return m, m.keyIn(msg)
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	return m, cmd
}

// wakeMsg asks whether Kyro should carry on with background work that ended.
type wakeMsg struct{}

// giveBack puts what Kyro has not read back in the input box, before what
// is being typed there; it says whether there was anything.
func (m *model) giveBack() bool {
	back := m.takeBack()
	if back == "" {
		return false
	}
	if cur := strings.TrimSpace(m.ta.Value()); cur != "" {
		back += "\n\n" + cur
	}
	m.setInput([]rune(back), len([]rune(back)))
	return true
}

// unread reports messages sent while Kyro works that it has not read yet.
func (m *model) unread() bool {
	return len(m.queued) > 0 || m.a != nil && m.a.InboxLen() > 0
}

// takeBackToBox puts what Kyro has not read yet in the input box, before
// what is typed there, to change or drop; ok is false when there was
// nothing.
func (m *model) takeBackToBox() (tea.Cmd, bool) {
	back := m.takeBack()
	if back == "" {
		return nil, false
	}
	if cur := strings.TrimSpace(m.ta.Value()); cur != "" {
		back += "\n\n" + cur
	}
	m.setInput([]rune(back), len([]rune(back)))
	return m.emit(static(sDim.Render("  Taken back into the input box: what Kyro had not read yet. Change it and send it again, or clear it."))), true
}

// takeBack takes every message Kyro has not read yet (told for its next
// step, or kept for after the turn), joined, so it can be changed or kept.
func (m *model) takeBack() string {
	m.deskToldRead() // what Kyro read stays in Kyro Desktop's conversation
	var parts []string
	if m.a != nil {
		n := m.a.InboxLen() // the newest told messages are the ones not read
		if unread := strings.TrimSpace(m.toldInBox(m.a.TakeInbox())); unread != "" {
			parts = append(parts, unread)
		}
		// Not read, so not said: their items go from a page's conversation.
		m.rcDropUnread(&m.rc.items.told, n)
	}
	queued := m.rc.items.queued
	if q := m.takeQueued(); q != "" {
		parts = append(parts, q)
		m.rcDropUnread(&queued, len(queued))
	}
	return strings.Join(parts, "\n\n")
}

// takeQueued returns the messages typed while Kyro worked, joined.
func (m *model) takeQueued() string {
	m.rc.items.queued = nil // sent on or taken back: no longer waiting
	if len(m.queued) == 0 {
		return ""
	}
	next := strings.Join(m.queued, "\n\n")
	m.queued = nil
	return next
}

func (m *model) startTurn(text string) tea.Cmd { return m.startTurnShown(text, false) }

// startTurnShown starts a turn; shown says the message is on screen already
// (it was written during the last turn).
func (m *model) startTurnShown(text string, shown bool) tea.Cmd {
	ended := m.endIntro() // what the opening held is printed before the turn
	m.setSuggest("")
	m.startWork()
	in, atts, warns := buildInputWith(m.o.Root, text, m.pastes, m.recalled)
	if m.turnPrefix != "" { // a skill chosen with /skill:name
		body := in.Prompt
		if body == "" {
			body = in.Text
		}
		in.Prompt, m.turnPrefix = m.turnPrefix+body, ""
	}
	m.sentInput = in
	m.running = true
	m.agentTurn = true
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.turnID++
	m.stopping = false
	id := m.turnID
	a := m.a
	b := m.bridge
	m.markTurn()
	m.rcTurnBegin(len(m.a.Turns()) + 1) // the turn this message starts
	extra := attachSummary(atts)
	cmds := []tea.Cmd{ended}
	if !shown {
		m.rcUser(text, "", false, false)
		extra = m.remoteNote(extra)
		m.rc.cover++
		cmds = append(cmds, m.emit(func(w int) string { return renderUserWith(text, extra, w) }))
		m.rc.cover--
	}
	// A message told during the last turn was printed as text only: its
	// pictures show now, with the turn that sends them.
	cmds = append(cmds, m.emitPictures(in.Images))
	if m.keptNote != "" {
		cmds = append(cmds, m.say(m.keptNote, "info"))
		m.keptNote = ""
	}
	for _, w := range warns {
		cmds = append(cmds, m.say(w, "warn"))
	}
	cmds = append(cmds, tea.Batch(m.startTick(), func() tea.Msg {
		// "Done" goes through the same queue as the reply so it never overtakes it.
		b.done(turnDoneMsg{err: a.RunInput(ctx, in), id: id})
		return nil
	}))
	return tea.Sequence(cmds...)
}

func (m *model) startCommand(c *commands.Command, args string) tea.Cmd {
	ended := m.endIntro()
	m.startWork()
	m.running = true
	m.agentTurn = true
	// A command the user starts is them writing again, as a message is:
	// the reports of the work it starts wake Kyro once more.
	m.noWake = false
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.turnID++
	m.stopping = false
	id := m.turnID
	a := m.a
	b := m.bridge
	shown := "/" + c.Name
	if args != "" {
		shown += " " + args
	}
	if m.slashShown != "" {
		shown = m.slashShown // its pastes as tokens: the command gets them whole
	}
	m.markTurn()
	m.rcTurnBegin(len(m.a.Turns()) + 1)
	m.rcUser(shown, "", false, false)
	m.rc.cover++
	echo := m.emit(func(w int) string { return renderUser(shown, w) })
	m.rc.cover--
	return tea.Sequence(ended, echo, tea.Batch(m.startTick(), func() tea.Msg {
		b.done(turnDoneMsg{err: a.RunCommand(ctx, c, args), id: id})
		return nil
	}))
}

// stop cancels the running turn; it is let go after 3 seconds whatever happens.
func (m *model) stop() tea.Cmd {
	if m.noting != nil {
		return m.stopRewindNote()
	}
	if m.loading != nil {
		return m.stopLoad()
	}
	m.stopping = true
	m.noWake = true
	if m.cancel != nil {
		m.cancel()
	}
	// Questions that waited behind the one on screen are answered "no":
	// the work that asked them is stopping.
	for _, w := range m.waiting {
		switch q := w.(type) {
		case permMsg:
			select {
			case q.reply <- agent.PermissionAnswer{Allow: false, Reason: "the user stopped Kyro"}:
			default:
			}
		case askMsg:
			select {
			case q.reply <- "":
			default:
			}
		}
	}
	m.waiting = nil
	id := m.turnID
	// What was streamed so far is printed first, so "Stopping…" never sits
	// above words the model wrote before it.
	flush := m.streamFlush()
	return tea.Batch(flush, m.say("Stopping…", "warn"), tea.Tick(3*time.Second, func(time.Time) tea.Msg { return forceStopMsg{id: id} }))
}

func (m *model) endRun() {
	m.mirror().SetTurn(0) // what is said from now is between turns
	m.running = false
	m.agentTurn = false
	m.stopping = false
	m.stopSaid = false
	m.compacting = false
	m.idleCompact = false
	m.compact = nil
	m.cancel = nil
	m.activeTool = nil
	m.thinking = false
	m.live.Reset()
	m.stats.Working = false
	m.stats.Stage = ""
	// What a stopped turn left half-way does not carry into the next one.
	m.reason.text.Reset()
	m.reason.buf.Reset()
	m.argsTool = nil
	m.regSync(true) // kyro ps: idle, with the conversation's title
	if m.desk != nil {
		m.rcState(false) // Kyro Desktop's window learns at once that the session is idle
	}
}

// compactTitle heads the compaction notice; only one Kyro started on its
// own says so.
func compactTitle(asked bool) string {
	if asked {
		return "Conversation compacted"
	}
	return "Conversation compacted automatically"
}

// compactedBlock is what the screen shows after a compaction: what happened,
// the summary the model goes on from, laid out as a reply is, and the
// request being worked on.
func compactedBlock(title, figures, summary, request string) block {
	return func(w int) string {
		head := sFaint.Render("──") + " " + sAccent.Bold(true).Render("✻ "+title) + " "
		rule := head + sFaint.Render(strings.Repeat("─", max(w-cellWidth(head)-2, 3)))
		out := []string{"", rule, "  " + sDim.Render(wrap(figures, w-6))}
		if s := strings.TrimSpace(summary); s != "" {
			out = append(out, "", "  "+sBold.Render("Summary"), renderDoc(s, w))
		}
		if r := strings.TrimSpace(request); r != "" {
			first := strings.SplitN(r, "\n", 2)[0]
			out = append(out, "", "  "+sDim.Render("Working on: ")+truncate(first, w-16))
		}
		end := sFaint.Render("── ") + sDim.Render("Kyro goes on from this summary") + " "
		out = append(out, "", end+sFaint.Render(strings.Repeat("─", max(w-cellWidth(end)-2, 3))))
		return strings.Join(out, "\n") + "\n"
	}
}

// clearScreenTo clears the screen and its scrollback down to the start
// screen and the given blocks, in the middle of a turn too: what is running
// goes on below them.
func (m *model) clearScreenTo(blocks ...block) tea.Cmd {
	m.printed, m.dropped, m.turnAt = append([]block{m.header}, blocks...), 0, nil
	m.lastKind = kindOther
	m.reason.blocks = 0
	return m.reflow()
}

// ---- view ---------------------------------------------------------------------

func (m *model) View() string {
	if m.o.Headless || m.o.Desktop {
		return "" // nothing is drawn, and hundreds of events a second lay out no frame
	}
	s := m.view()
	work := m.workShown()
	if !work && !m.full {
		// The classic screen follows how the renderer lays the window out,
		// counting the frame's rows; the full window lays the window out
		// itself, and its frame is the window.
		m.track(viewRows(s))
	}
	small := m.full && (m.width < fullMinW || m.height < fullMinH)
	if (work || small) && m.width > 0 && m.height > 0 {
		// Every frame is exactly the window, a window smaller than the
		// full screen's layout too.
		s = fitFrame(s, m.width, m.height)
	}
	m.lastFrame = s // what /debug saves and where the mouse finds the links
	if (m.full || work) && m.paintDue() {
		s = tea.PaintAll + s
	}
	return s
}

// fitFrame is a frame as exactly h rows (its last ones when it is taller,
// blank rows under it when it is shorter), each cut at the window's edge as
// a terminal cuts a line, with no ellipsis: a layout wider than the window
// (the work view, the output viewer and the full screen keep a width of
// their own) has its rules, bands and blank rows run to the last column.
func fitFrame(s string, w, h int) string {
	ls := strings.Split(s, "\n")
	if len(ls) > h {
		ls = ls[len(ls)-h:]
	}
	for i, l := range ls {
		if cells(l) > w {
			ls[i] = cutTo(l, w, "")
		}
	}
	for len(ls) < h {
		ls = append(ls, "")
	}
	return strings.Join(ls, "\n")
}

// viewRows is how many rows a view takes on the screen.
func viewRows(s string) int {
	return lipgloss.Height(s) - strings.Count(s, tea.FillPoint)
}

func (m *model) view() string {
	if m.workShown() {
		return m.viewWork()
	}
	if m.full {
		return m.viewFull()
	}
	// The reply being written sits under the conversation, where it will be
	// printed; the blank rows go below it and the rest stays at the bottom.
	// The start banner's opening comes first, where it will be printed.
	if live := m.introLive(m.width); live != "" {
		return live + "\n" + m.liveArea(m.width) + tea.FillPoint + "\n" + m.bottomArea()
	}
	return m.liveArea(m.width) + tea.FillPoint + "\n" + m.bottomArea()
}

// fit cuts a styled line to width, keeping its colours.
func fit(s string, w int) string {
	if w < 10 || cellWidth(s) <= w {
		return s
	}
	return cutTo(s, w-1, "…")
}

func commas(n int) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	return string(out)
}

// shortConversation reports whether the conversation is shorter than the
// window, before or after a change of height. The blank space above the input
// then has to be laid out again, so the change needs a redraw; once the
// conversation fills the window the terminal keeps everything in place.
func (m *model) shortConversation() bool {
	return m.onScreen <= max(m.height, m.drawnHeight)
}

// track follows how the renderer lays the window out (tea.FillWindow):
// printed rows take the blank rows above the input area, and an input area
// taller than the room left scrolls the window.
func (m *model) track(view int) {
	m.viewTop = m.topAfter(view)
	m.viewSeen = m.onScreen
}

func (m *model) topAfter(view int) int {
	view = min(view, m.height)
	top := m.viewTop + m.onScreen - m.viewSeen
	if top+view > m.height {
		return max(m.height-view, 0)
	}
	return top
}

// hiddenGap reports whether an input area this tall would leave several
// blank rows above it while printed rows that would fit there are in the
// scrollback. A row or two, as when the working line goes at the end of a
// reply, is only space between the conversation and the input.
func (m *model) hiddenGap(view int) bool { return m.gapRows(view) > 3 }

// gapRows is how many blank rows an input area this tall would leave above
// it while printed rows that would fit there are in the scrollback (0 when
// nothing is hidden).
func (m *model) gapRows(view int) int {
	if m.height <= 0 {
		return 0
	}
	top := m.topAfter(view)
	if m.onScreen <= top {
		return 0
	}
	return max(m.height-top-min(view, m.height), 0)
}
