package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ModelChoice is one model offered by /model.
type ModelChoice struct {
	Provider string
	Info     provider.ModelInfo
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
	// FirstMessage is written after kyro on the command line: sent once
	// the screen is up.
	FirstMessage string
	MCPCount     int             // built-in servers; connected ones are added from Ext
	SkillCount   int             // used when there is no Ext
	Ext          *ext.Extensions // the user's MCP servers, skills and hooks
	ListModels   func(ctx context.Context) []ModelChoice
	UseModel     func(c ModelChoice) (agent.Model, error)
	SetVision    func(c ModelChoice) error
	Connections  func(ctx context.Context) []ConnRow
	SessionsDir  string
	Resume       func(path string) (string, error)
	NewSession   func() error             // start writing to a new session log
	Reload       func() (Reloaded, error) // load skills, plugins, commands, servers and notes again
	SaveMode     func(m permission.Mode)
	SaveAgents   func(n int)
	TestServer   func(ctx context.Context, baseURL, key string) ([]provider.ModelInfo, error)

	// Start-up inside the screen
	Untrusted    bool                        // ask to trust the folder first
	OnTrust      func() (TrustResult, error) // loads the folder's files once trusted
	NeedsModel   bool                        // no server set up yet: open the connect step
	StartNotice  string                      // e.g. why the saved server could not be reached
	Locals       []LocalServer               // servers found on this computer
	Reconnect    func() (agent.Model, error) // try the saved model again
	Connect      func() (agent.Model, error) // connect the saved model in the background at start
	ConnectName  string                      // the server being connected, for the header
	Helpers      func(agent.Model)           // connect the vision and subagent models, after the main one
	Resumed      bool                        // the last session was reopened
	OpenResume   bool                        // open the session picker at start (--resume)
	UpdateNotice func() string               // background check for a newer version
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

type permState struct {
	req    agent.PermissionRequest
	reply  chan agent.PermissionAnswer
	sel    int
	typing bool
	text   string
	shown  time.Time // keys sooner than boxSettle after this were typed before it showed
}

// boxSettle is how long a question or permission box ignores keys after it
// appears: they were typed before anyone could read it (a message being
// written), so they go on into that message instead of answering the box.
var boxSettle = 600 * time.Millisecond

type askState struct {
	q      tools.Question
	shown  time.Time
	reply  chan string
	offer  bool // choices shown after a turn: the pick is sent as the user's message
	sel    int
	typing bool
	text   string // kept for tests; the field holds the typed answer
	field  textinput.Model
}

// newAsk opens a question: on the recommended option, or straight in the
// text field when there are no options.
func newAsk(q tools.Question, reply chan string) *askState {
	a := &askState{q: q, reply: reply, field: textinput.New(), shown: time.Now()}
	a.field.Placeholder = "Type your answer"
	a.field.Prompt = ""
	a.field.CharLimit = 4000
	if q.Recommended >= 0 && q.Recommended < len(q.Options) {
		a.sel = q.Recommended
	}
	if len(q.Options) == 0 {
		a.typing = true
		a.field.Focus()
	}
	return a
}

type pickItem struct {
	Label, Detail string
	Value         any
}

type picker struct {
	title    string
	items    []pickItem
	sel      int
	onPick   func(it pickItem) tea.Cmd
	required bool // esc quits instead of closing (folder trust)
	labelMax int  // widest label column (default 34)
	// filter: typing narrows the list to items match accepts (search).
	filter bool
	match  func(it pickItem, q string) bool
	query  string
	all    []pickItem
	keys   []pickKey // more keys, shown in the hint (ctrl+r rename)
}

// pickKey is a key a picker answers besides enter, for the chosen item.
type pickKey struct {
	key, label string
	do         func(it pickItem) tea.Cmd
}

// refilter narrows a filtering picker's list to what matches its query.
func (p *picker) refilter() {
	if p.all == nil {
		p.all = p.items
	}
	if p.query == "" {
		p.items = p.all
	} else {
		var out []pickItem
		for _, it := range p.all {
			if p.match != nil && p.match(it, p.query) || p.match == nil && strings.Contains(strings.ToLower(it.Label), strings.ToLower(p.query)) {
				out = append(out, it)
			}
		}
		p.items = out
	}
	p.sel = clampSel(p.sel, len(p.items))
}

type model struct {
	keptNote      string                      // what was kept out of the message being sent, said after it
	compact       *compactState               // a compaction under way, for its progress bar
	full          bool                        // the window is Kyro's: header, conversation, input (see fullscreen.go)
	fv            fullView                    // the full window's conversation view
	hw            hwInfo                      // the machine, as last sampled
	sessName      string                      // the name /name gave this session
	sessStart     time.Time                   // when this conversation began, for the sidebar
	sessChanges   map[string]*snapshot.Change // the files this session changed, by path
	sessOrder     []string                    // their paths, in the order they first changed
	git           gitState                    // the project's branch and what is not committed
	sideRows      []string                    // the sidebar as last drawn, when, and at what size
	sideAt        time.Time
	sideKey       int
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
	stream        streamState
	reason        reasonState
	toolStart     time.Time
	sized         bool
	resizeSeq     int
	mention       mentionState    // the @ file list
	turnAt        map[int]int     // agent turn → where its user line starts in printed (counting dropped blocks)
	dropped       int             // blocks dropped from the front of printed
	drawnWidth    int             // the width everything on screen was drawn at
	drawnHeight   int             // the height the last full redraw filled
	guidesGiven   map[string]int  // guidance notes given this session, by guide
	lastActive    time.Time       // the last key, message or turn, for compacting when idle
	idleGen       int             // the idle wait that is current
	idleCompact   bool            // the compaction running is the idle one
	onScreen      int             // rows printed since the screen was last cleared
	viewTop       int             // rows of the window above the input area, as the renderer lays them out
	viewSeen      int             // onScreen when viewTop was last worked out
	lastReflow    time.Time       // the last full redraw
	escAt         time.Time       // the last Esc while idle, for Esc Esc → /rewind
	statusGen     int             // the status command loop that is current
	statusText    string          // the status command's last line
	lastKind      spaceKind       // the model's words or its work, last printed: a turn between them gets a blank line
	offer         *tools.Question // choices the turn left, shown once it is over
	argsTool      *agent.Event    // a tool call the model is still writing, with its size so far
	suggest       string          // the user's likely next message, shown in the empty input box
	lastBlank     bool            // the last line printed was a blank one
	panelAt       time.Time       // when the pinned panel was last drawn
	panelText     string
	panelW        int
	statusAt      time.Time // and the status bar
	statusTextBar string
	statusW       int
}

// placeholder is what the empty input box says when there is no suggestion.
const placeholder = "Ask Kyro to do something · / commands · @ files · ! shell"

// setSuggest offers the user's likely next message in the empty input box
// ("" takes it away): greyed, with the key that writes it in.
func (m *model) setSuggest(s string) {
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
	if m.statusW != m.width || time.Since(m.statusAt) > 100*time.Millisecond {
		m.statusTextBar, m.statusAt, m.statusW = m.statusBar(), time.Now(), m.width
	}
	return m.statusTextBar
}

// dirty has the panel and the status bar drawn afresh at the next frame.
func (m *model) dirty() { m.panelAt, m.statusAt = time.Time{}, time.Time{} }

// charsSoFar is how much of a tool call is written: "14.2k characters so far".
func charsSoFar(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d characters so far", n)
	}
	return fmt.Sprintf("%.1fk characters so far", float64(n)/1000)
}

// slimTool is a tool's event as its printed line needs it: the first lines of
// its diff and output and how many more there were, not a whole file read or
// written, kept for the session in every line on screen.
func slimTool(e agent.Event) agent.Event {
	const keepLines = 20
	if lines := strings.Split(e.Diff, "\n"); len(lines) > keepLines {
		e.Diff, e.DiffMore = strings.Join(lines[:keepLines], "\n"), len(lines)-keepLines
	}
	switch {
	case e.Tool == "run_shell_command" || e.Tool == "verify" || e.Tool == "todo_write" || e.IsError:
		if lines := strings.Split(e.Output, "\n"); len(lines) > 2*keepLines {
			head, tail := lines[:keepLines], lines[len(lines)-keepLines:]
			e.Output = strings.Join(append(append(append([]string(nil), head...), ""), tail...), "\n")
			e.OutMore = len(lines) - 2*keepLines
		}
	default:
		e.Output = "" // its line shows the summary only
	}
	return e
}

// spaceKind is what was last printed, for the space between the model's
// words and its work.
type spaceKind int

const (
	kindOther spaceKind = iota
	kindText
	kindWork
)

// spaceFor gives a blank line where the conversation turns from the model's
// words to its tool calls or back, and records what comes next: the words
// read as paragraphs and the work as one group of lines.
func (m *model) spaceFor(k spaceKind) tea.Cmd {
	prev := m.lastKind
	m.lastKind = k
	if prev != kindOther && prev != k && !m.lastBlank { // never two blank lines in a row
		return m.emit(static(""))
	}
	return nil
}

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
	ta.MaxHeight = 10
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
	if t := strings.TrimSpace(m.o.FirstMessage); t != "" {
		return tea.Batch(textarea.Blink, func() tea.Msg { return firstMsg{text: t} })
	}
	return textarea.Blink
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

// emit prints an item and keeps it for redrawing.
func (m *model) emit(b block) tea.Cmd {
	m.printed = append(m.printed, b)
	if n := len(m.printed) - 4000; n > 0 {
		m.printed = m.printed[n:]
		m.dropped += n
	}
	p := b(m.width)
	if p == hiddenBlock {
		return nil // nothing to show now (a short thought); a redraw may show it
	}
	m.lastBlank = p == ""
	if m.full {
		return nil // drawn in the middle part from m.printed
	}
	m.onScreen += lipgloss.Height(p)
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
		m.onScreen += lipgloss.Height(p)
		parts = append(parts, p)
	}
	all := strings.Join(parts, "\n")
	clear := func() tea.Msg {
		// Lines handed to the renderer before this redraw are written on its
		// next frame (60 a second); new ones wait (reflowing). Let those
		// frames pass first, so none lands after the clear, where it would
		// show twice, or above everything.
		time.Sleep(50 * time.Millisecond)
		os.Stdout.WriteString("\x1b[H\x1b[2J\x1b[3J")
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
	home, _ := os.UserHomeDir()
	shown := m.o.Root
	if home != "" && strings.HasPrefix(shown, home) {
		shown = "~" + strings.TrimPrefix(shown, home)
	}
	modeName := map[permission.Mode]string{permission.Ask: "Ask", permission.Auto: "Auto", permission.Full: "Bypass"}[m.a.Mode()]
	modelLine := sWarn.Render("no model connected")
	if m.connecting {
		modelLine = sDim.Render("connecting to " + m.o.ConnectName + "…")
	}
	if m.a.HasModel() {
		mm := m.a.Model()
		modelLine = mm.Info.ID
		if mm.Provider != "" && !strings.EqualFold(mm.Provider, mm.Info.ID) {
			modelLine += sDim.Render(" · " + mm.Provider)
		}
		if w := m.a.Window(); mm.Info.Context > 0 && w < mm.Info.Context {
			modelLine += sDim.Render(fmt.Sprintf(" · %dk of %dk context", w/1000, mm.Info.Context/1000))
		} else if mm.Info.Context > 0 {
			modelLine += sDim.Render(fmt.Sprintf(" · %dk context", mm.Info.Context/1000))
		}
	}
	info := []string{sBold.Render("Kyro Harness") + "  " + sDim.Render(m.o.Version), modelLine, shown + sDim.Render(" · "+modeName)}
	tips := sDim.Render("/ commands · @ files · ! shell · shift+tab mode · esc stop · esc esc rewind")
	if m.o.Resumed {
		tips = sDim.Render("Reopened the last session · ") + tips
	}
	return "\n" + Banner(info, w) + "\n\n  " + tips + "\n"
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		m.lastInput = time.Now()
	}
	_, cmd := m.update(msg)
	since := time.Since(m.lastReflow)
	// While Kyro works, only a large gap is filled (a subagent's rows or a
	// panel that went away), never in the middle of streamed text and at
	// most every two seconds, so the screen never flickers.
	working := m.running && (m.live.Len() > 0 || since < 2*time.Second)
	// Not on the model's own events: hundreds a second while it writes, and
	// each would draw the whole screen once more; the timer (ten a second)
	// and keys look for a gap just as well.
	_, event := msg.(evMsg)
	if !m.full && m.sized && m.work == nil && since > 300*time.Millisecond && !working && !event {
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
	case connectedMsg:
		return m, m.connected(msg)
	case tea.WindowSizeMsg:
		widthChanged := msg.Width != m.width
		if m.height > 0 {
			// the terminal keeps its bottom row where it is
			m.viewTop = max(m.viewTop+msg.Height-m.height, 0)
		}
		m.width, m.height = msg.Width, msg.Height
		if m.work != nil {
			m.ta.SetWidth(max(msg.Width-6, 20))
			return m, nil // the conversation is redrawn when the work view closes
		}
		m.ta.SetWidth(max(msg.Width-6, 20))
		if !m.sized {
			m.sized = true
			m.drawnWidth = msg.Width
			// The screen fills the window: the logo on the top row, the
			// input on the bottom row.
			cmds := []tea.Cmd{tea.FillWindow, m.emit(m.header)}
			if m.full {
				cmds = append(m.fullStart(), m.emit(m.header))
			}
			if m.o.Resumed {
				if h := historyBlock(m.a.Messages()); h != nil {
					cmds = append(cmds, m.emit(h))
				}
			}
			if m.a.Mode() == permission.Full {
				cmds = append(cmds, m.emit(func(w int) string { return fullBanner(w) }))
			}
			if m.o.StartNotice != "" {
				cmds = append(cmds, m.say(m.o.StartNotice, "warn"))
			}
			if check := m.o.UpdateNotice; check != nil {
				cmds = append(cmds, func() tea.Msg {
					if n := check(); n != "" {
						return funcMsg(func(m *model) tea.Cmd { return m.say(n, "info") })
					}
					return nil
				})
			}
			m.drawnHeight = m.height
			m.lastActive = time.Now()
			batch := []tea.Cmd{tea.Sequence(cmds...), m.extWatch(), m.statusStart(), m.armIdle(), m.weekRefresh(true)}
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
		if !widthChanged && !m.shortConversation() {
			return m, nil // only the height changed and the screen is full: nothing to redraw
		}
		m.resizeSeq++
		seq := m.resizeSeq
		return m, tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return resizeDoneMsg{seq: seq} })
	case resizeDoneMsg:
		if msg.seq != m.resizeSeq || (m.width == m.drawnWidth && m.height == m.drawnHeight) {
			return m, nil
		}
		return m, m.reflow()
	case shellDoneMsg:
		return m, m.shellDone(msg)
	case statusOutMsg, statusTickMsg:
		return m, m.onStatus(msg)
	case tickMsg:
		m.frame++
		if m.running || m.work != nil || m.bgRunning() {
			return m, tick()
		}
		m.ticking = false
		return m, nil
	case printMsg:
		return m, m.emit(static(string(msg)))
	case pickerMsg:
		m.pick = msg
		return m, nil
	case funcMsg:
		return m, msg(m)
	case evMsg:
		return m, m.onEvent(agent.Event(msg))
	case permMsg:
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
		m.focusKnown, m.focused = true, true
		return m, nil
	case tea.BlurMsg:
		m.focusKnown, m.focused = true, false
		return m, nil
	case askMsg:
		var show tea.Cmd
		if msg.q.Show != "" {
			show = m.emit(func(w int) string { return renderShown(msg.q.Header, msg.q.Show, w) })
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
		cmds := []tea.Cmd{m.streamFlush(), m.alertDone(time.Since(m.turnStart), m.stopping)}
		m.endRun()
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
		unread := m.a.TakeInbox() // written during the turn, after its last step
		switch next := m.takeQueued(); {
		case unread != "" && next != "":
			cmds = append(cmds, m.startTurnShown(unread+"\n\n"+next, false))
		case unread != "":
			cmds = append(cmds, m.startTurnShown(unread, true))
		case next != "":
			cmds = append(cmds, m.startTurn(next))
		default:
			cmds = append(cmds, m.armIdle(), m.wakeSoon(), m.openOffer())
		}
		m.offer = nil // a message already on its way is the answer
		return m, tea.Sequence(cmds...)
	case firstMsg:
		return m, m.sendFirst(msg.text)
	case instrEditedMsg:
		return m, m.instrEdited(msg)
	case editorDoneMsg:
		return m, m.editorDone(msg)
	case asideDoneMsg:
		return m, m.asideDone(msg)
	case wakeMsg:
		return m, m.wake()
	case idleCheckMsg:
		return m, m.idleCheck(msg)
	case weekMsg:
		return m, nil // the status bar reads the week when it draws
	case hwMsg:
		m.hw = hwInfo(msg)
		return m, hwTick(2 * time.Second)
	case gitMsg:
		m.git = gitState(msg)
		if m.git.known {
			m.setChanges(m.git.changes)
		}
		return m, gitTick(m.o.Root, m.a, 5*time.Second)
	case tea.MouseMsg:
		if m.work != nil && m.perm == nil && m.ask == nil {
			return m, m.mouseWork(msg)
		}
		if m.full {
			m.fullMouse(msg)
		}
		return m, nil
	case tea.KeyMsg:
		m.lastActive = time.Now()
		m.statusAt = time.Time{} // key hints follow what is typed at once
		if m.work != nil && m.perm == nil && m.ask == nil {
			return m, m.keyWork(msg)
		}
		if m.perm != nil && time.Since(m.perm.shown) < boxSettle || m.ask != nil && time.Since(m.ask.shown) < boxSettle {
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace || msg.Type == tea.KeyBackspace {
				m.ta, _ = m.ta.Update(msg) // into the message being written, kept for after
			}
			return m, nil
		}
		if m.perm != nil {
			return m, m.keyPermission(msg)
		}
		if m.ask != nil {
			return m, m.keyAsk(msg)
		}
		if m.input != nil {
			return m, m.keyInput(msg)
		}
		if m.pick != nil {
			return m, m.keyPicker(msg)
		}
		if m.full && m.fullKey(msg.String()) {
			return m, nil
		}
		return m.keyMain(msg)
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	return m, cmd
}

func (m *model) onEvent(e agent.Event) tea.Cmd {
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" || m.stopping {
			return nil // after Esc: what was on its way is not drawn
		}
		done := m.reasonDone()
		m.thinking = false
		m.live.WriteString(e.Text)
		return tea.Sequence(done, m.streamFeed(e.Text))
	case agent.EvReasoning:
		if e.Sub != "" || m.stopping {
			return nil
		}
		if m.live.Len() == 0 {
			m.thinking = true
		}
		return m.reasonFeed(e.Text)
	case agent.EvReplyDone:
		if e.Sub != "" {
			return nil
		}
		m.argsTool = nil
		done := m.reasonDone()
		m.live.Reset()
		m.thinking = false
		return tea.Sequence(done, m.streamFlush())
	case agent.EvToolArgs:
		if e.Sub != "" {
			return nil
		}
		ev := e
		first := m.argsTool == nil
		m.argsTool = &ev
		if first { // its reasoning, if any, is over: the model is writing the call
			done := m.reasonDone()
			m.thinking = false
			return done
		}
		return nil
	case agent.EvToolStart:
		m.argsTool = nil
		ev := e
		m.activeTool = &ev
		m.toolStart = time.Now()
		if e.Sub == "" {
			return m.reasonDone()
		}
	case agent.EvToolEnd:
		m.activeTool = nil
		if e.Sub == "" {
			m.argsTool = nil
			gap := m.spaceFor(kindWork)
			full := e
			m.lastTool = &full // ctrl+o shows it whole
			if !e.Auto {
				m.toolCount++ // the model's calls; Kyro's own checks are not counted
			}
			ev := slimTool(e) // the printed line keeps only what it draws
			m.dirty()
			return tea.Sequence(gap, m.emit(func(w int) string { return renderToolEnd(ev, w, false) }))
		}
		// A subagent's steps stay with it: the workflow panel shows what it
		// is on, the work view (Tab) every step. The conversation gets its
		// report, as the agent tool's result.
		return nil
	case agent.EvStats:
		if e.Sub != "" {
			// A subagent's figures are its own context's, which never fills
			// the conversation's: only how fast it writes is shown.
			m.stats.LiveTPS = e.Stats.LiveTPS
			return nil
		}
		m.stats = e.Stats
	case agent.EvNotice:
		if e.Sub != "" && (e.Level == "info" || e.Level == "ok" || e.Level == "") {
			return nil // a subagent's own news ("started with a clean context") is in the work view
		}
		return m.emit(func(w int) string { return renderNotice(e, w) })
	case agent.EvGuide:
		m.guidesGiven[e.Summary]++
		return m.emit(func(w int) string { return renderGuide(e, w) })
	case agent.EvBackground:
		// Ends are worth a line; the running list shows the rest. An agent
		// the main agent was waiting for ends as its tool result instead.
		if e.Text != "" && e.Background != nil && !e.Background.Running && !e.Background.Inline {
			return tea.Batch(m.emit(func(w int) string { return renderNotice(e, w) }), m.wakeSoon())
		}
		return m.startTick()
	case agent.EvCompactProgress:
		m.onCompactProgress(e.Compact)
		return m.startTick()
	case agent.EvCompacted:
		m.compact = nil
		title := compactTitle(m.compacting)
		if m.idleCompact {
			title = "Conversation compacted while nothing was happening"
		}
		// The screen starts again from the summary: everything before it is
		// in it, and the scrollback no longer holds what the model no longer
		// sees.
		blocks := []block{compactedBlock(title, e.Text, e.Output, e.Summary)}
		if kb := keptBlock(m.a.Messages()); kb != nil {
			// What the model still reads word for word stays on screen too:
			// after a finished turn, its last reply.
			blocks = append(blocks, func(int) string { return "" }, kb)
		}
		return m.clearScreenTo(blocks...)
	case agent.EvTurnEnd:
		m.argsTool = nil
		m.setSuggest(e.Suggest)
		m.stats = m.a.Stats()
		if e.Offer != nil {
			m.offer = e.Offer
		}
		// What was streamed comes first, then why it stopped, then the
		// turn's closing lines.
		var first []tea.Cmd
		if f := m.streamFlush(); f != nil {
			first = append(first, f)
		}
		if m.stopping && !m.stopSaid {
			m.stopSaid = true
			first = append(first, m.say("Stopped. Tell Kyro what to do differently.", "warn"))
		}
		took := time.Since(m.turnStart).Round(time.Second)
		var foot string
		switch {
		case e.Unverified && m.agentAtWork():
			// an agent is still on the work: it is checked when its report comes
		case e.Unverified && e.NoChecks:
			foot = sDim.Render("Not checked · Kyro has no checks it can run here")
		case e.Unverified:
			foot = sWarn.Render("! Checks failing") + sDim.Render(" · the project's checks did not pass after the last change")
		case len(e.Evidence) > 0:
			foot = sOK.Render(glyphOK+" Checked") + sDim.Render(" · "+truncate(strings.Join(e.Evidence, " · "), m.width-20))
		}
		if !m.git.known {
			m.addChanges(e.Changed)
		}
		meta := sDim.Render(turnMeta(m.toolCount, took))
		var lines []string
		if ch := changedLine(e.Changed, m.width-4); ch != "" {
			lines = append(lines, ch)
		}
		if foot != "" {
			lines = append(lines, foot)
		}
		if w := m.stillWorking(); w != "" {
			lines = append(lines, w)
		}
		lines = append(lines, meta)
		gap := m.spaceFor(kindOther) // the closing lines stand apart from the reply
		return tea.Batch(append(first, gap, m.emit(static("  "+strings.Join(lines, "\n  ")+"\n")))...)
	}
	return nil
}

// changedLine lists the files a turn changed with their line counts:
// "Changed 3 files · notes/cli.py +12 −3 · test_notes.py +20 · README.md +1".
func changedLine(cs []snapshot.Change, width int) string {
	if len(cs) == 0 {
		return ""
	}
	head := sWhite.Render("Changed") + sDim.Render(" "+countWord(len(cs), "file", "files"))
	used := lipgloss.Width(head)
	out := head
	for i, c := range cs {
		item := sLight.Render(c.Path)
		switch {
		case c.Binary:
			item += sDim.Render(" binary")
		default:
			if c.Added > 0 {
				item += " " + sOK.Render(fmt.Sprintf("+%d", c.Added))
			}
			if c.Removed > 0 {
				item += " " + sBad.Render(fmt.Sprintf("−%d", c.Removed))
			}
		}
		sep := sFaint.Render(" · ")
		rest := ""
		if left := len(cs) - i - 1; left > 0 {
			rest = sDim.Render(fmt.Sprintf(" · and %d more", left))
		}
		if used+lipgloss.Width(sep+item)+lipgloss.Width(rest) > width && i > 0 {
			return out + sDim.Render(fmt.Sprintf(" · and %d more", len(cs)-i))
		}
		out += sep + item
		used += lipgloss.Width(sep + item)
	}
	return out
}

func countWord(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// stillWorking says which background work the main agent started is still
// running as the turn ends: Kyro carries on when it ends.
func (m *model) stillWorking() string {
	var names []string
	for _, it := range m.a.Background() {
		if it.Running && it.Owner == "" {
			if it.Kind == "agent" {
				names = append(names, fmt.Sprintf("agent %d (%s)", it.ID, it.Role))
			} else {
				names = append(names, it.Name())
			}
		}
	}
	if len(names) == 0 {
		return ""
	}
	return sAccent.Render("◈ Still working: ") + sLight.Render(strings.Join(names, ", ")) + sDim.Render(" · Kyro carries on when it ends · tab to watch")
}

// wakeMsg asks whether Kyro should carry on with background work that ended.
type wakeMsg struct{}

// wakeSoon checks shortly whether background work the main agent started has
// ended while no turn runs; several ends at once wake Kyro once.
func (m *model) wakeSoon() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return wakeMsg{} })
}

// wake starts a turn of Kyro's own so the main agent reads how its
// background work ended and carries on with the task it was part of: not
// while a turn, a question or a menu is open, not after the user stopped
// Kyro (until they write again), and only for work it was not told about.
func (m *model) wake() tea.Cmd {
	if m.running || m.noWake || m.connecting || m.ask != nil || m.perm != nil || m.work != nil || !m.a.HasModel() || !m.a.BackgroundEnded() {
		return nil
	}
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
	a, b := m.a, m.bridge
	m.markTurn()
	return tea.Sequence(m.emit(static(sDim.Render("  Kyro carries on with what that work was part of."))), tea.Batch(m.startTick(), func() tea.Msg {
		b.done(turnDoneMsg{err: a.Continue(ctx), id: id})
		return nil
	}))
}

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

// takeBack takes every message Kyro has not read yet (told for its next
// step, or kept for after the turn), joined, so it can be changed or kept.
func (m *model) takeBack() string {
	var parts []string
	if m.a != nil {
		if unread := strings.TrimSpace(m.a.TakeInbox()); unread != "" {
			parts = append(parts, unread)
		}
	}
	if q := m.takeQueued(); q != "" {
		parts = append(parts, q)
	}
	return strings.Join(parts, "\n\n")
}

// takeQueued returns the messages typed while Kyro worked, joined.
func (m *model) takeQueued() string {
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
	m.setSuggest("")
	in, atts, warns := buildInput(m.o.Root, text)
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
	extra := attachSummary(atts)
	var cmds []tea.Cmd
	if !shown {
		cmds = append(cmds, m.emit(func(w int) string { return renderUserWith(text, extra, w) }))
	}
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
	shown := "/" + c.Name
	if args != "" {
		shown += " " + args
	}
	m.markTurn()
	return tea.Sequence(m.emit(func(w int) string { return renderUser(shown, w) }), tea.Batch(m.startTick(), func() tea.Msg {
		b.done(turnDoneMsg{err: a.RunCommand(ctx, c, args), id: id})
		return nil
	}))
}

func (m *model) keyMain(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if handled, cmd := m.keyMention(msg); handled {
		return m, cmd
	}
	if msg.Paste {
		// A file dropped on the terminal arrives as its path: attach it.
		if imgs := pastedImages(m.o.Root, string(msg.Runes)); len(imgs) > 0 {
			return m, m.insertMentions(imgs)
		}
	}
	// Text that arrives in one burst (a paste without bracketed paste, or
	// fast typing over a slow link) comes as one run of letters. Its words
	// are text, never keys: "end", "up" or "enter" must not act as keys.
	if msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) > 1 {
		m.ta.InsertString(string(msg.Runes))
		m.fitInput()
		return m, m.refreshMention()
	}
	switch m.keys.resolve(msg.String()) {
	case "action:copy_reply":
		return m, m.cmdCopy()
	case "ctrl+r":
		if !m.running || m.ta.Value() == "" {
			return m, m.cmdHistorySearch()
		}
	case "ctrl+c":
		if m.running {
			if m.stopping {
				return m, tea.Quit
			}
			return m, m.stop()
		}
		if m.ta.Value() != "" {
			m.clearInput()
			return m, nil
		}
		if time.Since(m.quitArmed) < 2*time.Second {
			return m, tea.Quit
		}
		m.quitArmed = time.Now()
		return m, m.emit(static(sDim.Render("  Press Ctrl+C again to quit.")))
	case "ctrl+d":
		if m.ta.Value() == "" {
			return m, tea.Quit
		}
	case "esc":
		if m.running {
			if m.stopping {
				return m, nil
			}
			return m, m.stop()
		}
		if strings.HasPrefix(m.ta.Value(), "/") {
			m.clearInput()
			m.escAt = time.Time{}
			return m, nil
		}
		if time.Since(m.escAt) < escRewindGap {
			m.escAt = time.Time{}
			return m, m.cmdRewind()
		}
		m.escAt = time.Now()
		return m, nil
	case "ctrl+v":
		if strings.TrimSpace(m.ta.Value()) == "" {
			return m, m.pasteImage()
		}
	case "shift+tab": // Ask → Auto → Bypass → Ask
		next := map[permission.Mode]permission.Mode{permission.Ask: permission.Auto, permission.Auto: permission.Full, permission.Full: permission.Ask}[m.a.Mode()]
		return m, m.setMode(next)
	case "ctrl+t":
		return m, m.reasonToggle()
	case "ctrl+g":
		return m, m.openEditor()
	case "ctrl+l":
		return m, m.reflow()
	case "ctrl+o":
		if m.lastTool != nil {
			lt := *m.lastTool
			return m, m.emit(func(w int) string { return renderToolEnd(lt, w, true) })
		}
		return m, nil
	case "tab":
		if m.completeCommand() {
			return m, nil
		}
		if v := strings.TrimSpace(m.ta.Value()); v != "" && m.running && !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "!") {
			// Enter tells Kyro at its next step; Tab keeps it for after this turn.
			m.queued = append(m.queued, v)
			m.clearInput()
			return m, m.emit(func(w int) string {
				return renderUserWith(v, "· after this turn", w)
			})
		}
		if m.ta.Value() == "" && m.suggest != "" && len(m.workItems()) == 0 {
			m.takeSuggest()
			return m, nil
		}
		if m.ta.Value() == "" && len(m.workItems()) > 0 {
			return m, m.openWork()
		}
	case "alt+up":
		if back := m.takeBack(); back != "" {
			cur := strings.TrimSpace(m.ta.Value())
			if cur != "" {
				back += "\n\n" + cur
			}
			m.setInput([]rune(back), len([]rune(back)))
			return m, m.emit(static(sDim.Render("  Taken back into the input box: what Kyro had not read yet.")))
		}
	case "right":
		if m.ta.Value() == "" && m.suggest != "" {
			m.takeSuggest()
			return m, nil
		}
	case "up":
		if items := m.menuItems(); len(items) > 0 {
			m.menuSel = clampSel(m.menuSel-1, len(items))
			return m, nil
		}
		if m.ta.LineCount() <= 1 && len(m.history) > 0 {
			if m.histIdx < 0 {
				m.histIdx = len(m.history)
			}
			m.histIdx = max(m.histIdx-1, 0)
			m.ta.SetValue(m.history[m.histIdx])
			m.ta.CursorEnd()
			m.fitInput()
			m.mention.on = false
			return m, nil
		}
	case "down":
		if items := m.menuItems(); len(items) > 0 {
			m.menuSel = clampSel(m.menuSel+1, len(items))
			return m, nil
		}
		if m.ta.LineCount() <= 1 && m.histIdx >= 0 {
			m.histIdx++
			if m.histIdx >= len(m.history) {
				m.histIdx = -1
				m.ta.Reset()
			} else {
				m.ta.SetValue(m.history[m.histIdx])
				m.ta.CursorEnd()
			}
			m.fitInput()
			m.mention.on = false
			return m, nil
		}
	case "enter":
		if v := m.ta.Value(); strings.HasSuffix(v, "\\") && !strings.HasSuffix(v, "\\\\") {
			// A backslash before Enter is a new line, in every terminal.
			r := []rune(strings.TrimSuffix(v, "\\") + "\n")
			m.setInput(r, len(r))
			return m, nil
		}
		text := strings.TrimSpace(m.ta.Value())
		if items := m.menuItems(); len(items) > 0 && !strings.Contains(text, " ") {
			text = "/" + items[clampSel(m.menuSel, len(items))].Name
		}
		if text == "" {
			return m, nil
		}
		// A password or key typed in goes no further than this: the model,
		// the session file and the history see only its name.
		text, kept := m.a.KeepSecrets(text)
		if len(kept) == 0 {
			return m.sendText(text)
		}
		m.keptNote = keptNotice(kept)
		mm, cmd := m.sendText(text)
		if note := m.keptNote; note != "" { // not shown with the message
			m.keptNote = ""
			cmd = tea.Sequence(cmd, m.say(note, "info"))
		}
		return mm, cmd
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.fitInput()
	if !strings.HasPrefix(m.ta.Value(), "/") {
		m.menuSel = 0
	}
	return m, tea.Batch(cmd, m.refreshMention())
}

// keptNotice says what was kept out of a message.
func keptNotice(kept []tools.Kept) string {
	var names []string
	kinds := map[string]bool{}
	for _, k := range kept {
		if !slices.Contains(names, "$"+k.Name) {
			names = append(names, "$"+k.Name)
			kinds[k.Kind] = true
		}
	}
	what := "password"
	if !kinds["password"] || len(kinds) > 1 {
		what = "secret"
	}
	if len(names) > 1 {
		what += "s"
	}
	n := "1 "
	if len(names) > 1 {
		n = fmt.Sprint(len(names), " ")
	}
	return n + what + " kept out of the chat as " + strings.Join(names, ", ") + ": the commands that need it get it, the model never sees it, and Kyro forgets it when you close this session."
}

// sendText sends what the user typed: a command, a shell command, or a
// message for Kyro.
func (m *model) sendText(text string) (tea.Model, tea.Cmd) {
	m.scrollEnd() // what is sent, and what comes of it, is read at the end
	m.clearInput()
	m.menuSel = 0
	m.histIdx = -1
	if len(m.history) == 0 || m.history[len(m.history)-1] != text {
		m.history = append(m.history, text)
		if len(m.history) > historyKeep {
			m.history = m.history[len(m.history)-historyKeep:]
		}
		saveHistory(m.histPath, text, m.history)
	}
	if strings.HasPrefix(text, "/") {
		// A work command needs the model: while it connects, the
		// command waits for it, as a message does.
		name, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
		if _, work := m.o.Commands[name]; work && m.connecting {
			m.afterConnect = text
			return m, m.emit(static(sDim.Render("  Connecting to the model server; /" + name + " starts as soon as it answers.")))
		}
		return m, m.slash(text)
	}
	if strings.HasPrefix(text, "!") {
		// !! runs it for you alone: Kyro is not told.
		private := strings.HasPrefix(text, "!!")
		command := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "!"), "!"))
		switch {
		case command == "":
			return m, m.say("Type a command after !, for example !git status (!! keeps its output from Kyro)", "info")
		case m.running:
			m.setInput([]rune(text), len([]rune(text)))
			return m, m.say("Kyro is working; your command is kept in the input box. Send it when this step finishes, or press Esc first.", "warn")
		}
		return m, m.startShellAs(command, private)
	}
	m.noWake = false
	if m.running && m.agentTurn {
		// Kyro reads it at its next step, and stops waiting for a
		// subagent or a job to answer it.
		m.a.Tell(text)
		return m, m.emit(func(w int) string {
			return renderUserWith(text, "· Kyro reads it at its next step", w)
		})
	}
	if m.running {
		m.queued = append(m.queued, text)
		return m, m.emit(static(sDim.Render("  Queued for when this step finishes: " + truncate(text, m.width-40))))
	}
	if m.connecting {
		m.afterConnect = text
		return m, m.emit(static(sDim.Render("  Connecting to the model server; your message goes as soon as it answers.")))
	}
	if !m.a.HasModel() {
		if m.o.Reconnect != nil && len(m.o.Settings.Providers) > 0 {
			if mm, err := m.o.Reconnect(); err == nil {
				m.a.SetModel(mm)
				m.stats = m.a.Stats()
				return m, tea.Batch(m.say("Connected to "+mm.Provider+" · "+mm.Info.ID+".", "ok"), m.startTurn(text), m.weekRefresh(true))
			} else {
				m.ta.SetValue(text)
				still := strings.Replace(strings.TrimSuffix(err.Error(), "."), " does not answer", " still does not answer", 1)
				return m, m.say(still+". Your message is kept in the input box; change the server in /settings → Servers and keys.", "error")
			}
		}
		m.ta.SetValue(text)
		m.pick = m.connectPicker()
		return m, m.say("No model connected yet. Pick a server first; your message is kept.", "warn")
	}
	return m, m.startTurn(text)
}

// clearInput empties the input box.
func (m *model) clearInput() {
	m.ta.Reset()
	m.ta.SetHeight(1)
	m.mention.on = false
}

// stop cancels the running turn; it is let go after 3 seconds whatever happens.
func (m *model) stop() tea.Cmd {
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
}

// completeCommand fills in a command after "/": one match completes it, several
// complete their common start, and each further Tab moves to the next match.
func (m *model) completeCommand() bool {
	// Tab fills in the command the menu has selected: the top one, or the
	// one chosen with the arrows.
	items := m.menuItems()
	if len(items) == 0 {
		return false
	}
	it := items[clampSel(m.menuSel, len(items))]
	m.ta.SetValue("/" + it.Name + " ")
	m.ta.CursorEnd()
	return true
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
		rule := head + sFaint.Render(strings.Repeat("─", max(w-lipgloss.Width(head)-2, 3)))
		out := []string{"", rule, "  " + sDim.Render(wrap(figures, w-6))}
		if s := strings.TrimSpace(summary); s != "" {
			out = append(out, "", "  "+sBold.Render("Summary"), renderDoc(s, w))
		}
		if r := strings.TrimSpace(request); r != "" {
			first := strings.SplitN(r, "\n", 2)[0]
			out = append(out, "", "  "+sDim.Render("Working on: ")+truncate(first, w-16))
		}
		end := sFaint.Render("── ") + sDim.Render("Kyro goes on from this summary") + " "
		out = append(out, "", end+sFaint.Render(strings.Repeat("─", max(w-lipgloss.Width(end)-2, 3))))
		return strings.Join(out, "\n") + "\n"
	}
}

// clearScreenTo clears the screen and its scrollback down to the start
// screen and the given blocks, in the middle of a turn too: what is running
// goes on below them.
func (m *model) clearScreenTo(blocks ...block) tea.Cmd {
	m.printed, m.dropped, m.turnAt = append([]block{m.header}, blocks...), 0, nil
	if m.a.Mode() == permission.Full {
		m.printed = append(m.printed[:1], append([]block{func(w int) string { return fullBanner(w) }}, blocks...)...)
	}
	m.lastKind = kindOther
	m.reason.blocks = 0
	return m.reflow()
}

// turnMeta is the line under a finished turn: its tool calls and time.
func turnMeta(tools int, took time.Duration) string {
	return plural1(tools, "tool call", "tool calls") + " · " + took.String()
}

func clampSel(i, n int) int {
	if n == 0 {
		return 0
	}
	return (i%n + n) % n
}

// menuAliases are names from other tools for commands here.
var menuAliases = [][2]string{
	{"clear", "new"}, {"quit", "exit"}, {"config", "settings"}, {"permissions", "settings"}, {"sessions", "resume"},
	{"status", "context"}, {"cost", "context"}, {"keys", "hotkeys"}, {"history", "resume"},
}

// menuItems lists commands matching what is typed after "/".
type menuItem struct{ Name, Desc, Group string }

var sessionCommands = []menuItem{
	{"settings", "All settings, changed right here", "SESSION"},
	{"model", "Switch model or set the vision model", "SESSION"}, {"mode", "Ask, Auto or Bypass", "SESSION"},
	{"effort", "Reasoning level, from the model's own list", "SESSION"}, {"agents", "How many subagents may run at once", "SESSION"},
	{"connect", "Servers, tools, keys", "SESSION"},
	{"context", "What fills the context", "SESSION"}, {"compact", "Summarise older turns now", "SESSION"},
	{"reload", "Load skills, plugins, commands, MCP servers and notes again", "SESSION"},
	{"undo", "Restore the last turn's files", "SESSION"}, {"redo", "Take back the last undo", "SESSION"}, {"rewind", "Go back to before an earlier message", "SESSION"},
	{"fork", "A new session from an earlier message; this one is kept", "SESSION"},
	{"name", "Name this session, for /resume", "SESSION"},
	{"copy", "Copy the last reply to the clipboard", "SESSION"},
	{"btw", "A side question about the conversation; not kept in it", "SESSION"},
	{"hotkeys", "Every key, and how to change it", "SETTINGS"},
	{"search", "Find words in this conversation", "SESSION"},
	{"resume", "Open an earlier session", "SESSION"},
	{"new", "Start a clean session", "SESSION"}, {"export", "Save as Markdown", "SESSION"},
	{"memory", "What Kyro remembers: add, change, delete", "PROJECT"},
	{"instructions", "Your instructions and the project's (KYRO.md): add, edit, show", "PROJECT"}, {"jobs", "Background jobs and agents", "PROJECT"},
	{"mcp", "MCP servers and their tools", "PROJECT"}, {"skills", "Skills", "PROJECT"}, {"hooks", "Hooks", "PROJECT"},
	{"plugins", "Plugins and what each adds", "PROJECT"},
	{"help", "Keys and commands", "PROJECT"},
	{"exit", "Quit Kyro (or /quit)", "PROJECT"},
}

func (m *model) menuItems() []menuItem {
	v := m.ta.Value()
	if !strings.HasPrefix(v, "/") || strings.Contains(v, " ") || strings.Contains(v, "\n") {
		return nil
	}
	q := strings.TrimPrefix(v, "/")
	if q != m.menuFor {
		m.menuFor, m.menuSel = q, 0 // the text changed: start from the top
	}
	var out []menuItem
	for _, c := range commands.Sorted(m.o.Commands) {
		if strings.HasPrefix(c.Name, q) && !hidesScreenCommand(c) {
			out = append(out, menuItem{c.Name, c.Description, "WORK"})
		}
	}
	for _, s := range sessionCommands {
		if strings.HasPrefix(s.Name, q) {
			out = append(out, s)
		}
	}
	if len(q) >= 2 && strings.HasPrefix("skill:", q) || strings.HasPrefix(q, "skill:") {
		if m.o.Ext != nil {
			for _, sk := range m.o.Ext.Skills.List() {
				if name := "skill:" + sk.Name; strings.HasPrefix(name, q) {
					out = append(out, menuItem{name, sk.Description, "SKILL"})
				}
			}
		}
	}
	// The commands people reach for most come first among the matches:
	// /e shows /exit on top, /q /quit, /s /settings. Tab and Enter take the
	// one on top.
	first := map[string]int{"exit": 1, "quit": 1, "settings": 2, "help": 3, "model": 4}
	sort.SliceStable(out, func(i, j int) bool {
		if q == "" {
			return false // the whole menu keeps its own order
		}
		pi, pj := first[out[i].Name], first[out[j].Name]
		if pi == 0 {
			pi = 99
		}
		if pj == 0 {
			pj = 99
		}
		return pi < pj
	})
	// The name typed in full comes first, so Enter runs it: /mode is not
	// /model.
	for i, it := range out {
		if it.Name == q && i > 0 {
			out = append([]menuItem{it}, append(out[:i:i], out[i+1:]...)...)
			break
		}
	}
	// After those, commands whose name or description holds what was typed, and
	// the names people know from other tools.
	if len(q) >= 2 {
		have := map[string]bool{}
		for _, it := range out {
			have[it.Name] = true
		}
		lq := strings.ToLower(q)
		for _, alias := range menuAliases {
			if strings.HasPrefix(alias[0], lq) && !have[alias[1]] {
				for _, s := range sessionCommands {
					if s.Name == alias[1] {
						out = append(out, s)
						have[s.Name] = true
					}
				}
			}
		}
		for _, s := range sessionCommands {
			if !have[s.Name] && (strings.Contains(s.Name, lq) || strings.Contains(strings.ToLower(s.Desc), lq)) {
				out = append(out, s)
				have[s.Name] = true
			}
		}
	}
	return out
}

// ---- permission box -----------------------------------------------------------

// permOptions are the answers to a permission prompt; the second says what
// "don't ask again" will cover.
func permOptions(r agent.PermissionRequest) []string {
	what := r.Remember
	if what == "" {
		what = "this"
	}
	yes := "Yes, run it"
	switch r.Tool {
	case "write_file", "edit":
		yes = "Yes, change it"
	case "run_shell_command":
	default:
		yes = "Yes"
	}
	if r.Verdict.Category == permission.CatKyro || r.Verdict.Category == permission.CatSecretUse { // asked every time: no "don't ask again"
		return []string{yes, "No, and tell Kyro what to do instead"}
	}
	return []string{yes, "Yes, and don't ask again for " + what + " in this project", "No, and tell Kyro what to do instead"}
}

func (m *model) keyPermission(msg tea.KeyMsg) tea.Cmd {
	p := m.perm
	if p.typing {
		switch msg.Type {
		case tea.KeyEnter:
			m.answerPerm(agent.PermissionAnswer{Allow: false, Reason: p.text})
		case tea.KeyEsc:
			p.typing = false
		case tea.KeyBackspace:
			if len(p.text) > 0 {
				r := []rune(p.text)
				p.text = string(r[:len(r)-1])
			}
		case tea.KeyRunes, tea.KeySpace:
			p.text += string(msg.Runes)
		}
		return nil
	}
	n := len(permOptions(p.req)) // 2 for Kyro's own files: no "don't ask again"
	switch msg.String() {
	case "up", "k":
		p.sel = clampSel(p.sel-1, n)
	case "down", "j":
		p.sel = clampSel(p.sel+1, n)
	case "1":
		m.answerPerm(agent.PermissionAnswer{Allow: true})
	case "2":
		if n == 2 {
			p.sel, p.typing = 1, true
			return nil
		}
		m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
	case "3":
		if n == 3 {
			p.sel, p.typing = 2, true
		}
	case "esc":
		m.answerPerm(agent.PermissionAnswer{Allow: false})
	case "ctrl+c": // a stop, as Esc on the turn: questions behind it go too
		m.answerPerm(agent.PermissionAnswer{Allow: false})
		if m.running && !m.stopping {
			return m.stop()
		}
	case "enter":
		switch {
		case p.sel == 0:
			m.answerPerm(agent.PermissionAnswer{Allow: true})
		case p.sel == 1 && n == 3:
			m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
		default:
			p.typing = true
		}
	}
	return nil
}

func (m *model) answerPerm(a agent.PermissionAnswer) {
	if m.perm == nil {
		return
	}
	m.perm.reply <- a
	m.perm = nil
	m.nextQuestion()
}

func (m *model) viewPermission() string {
	p := m.perm
	r := p.req
	title := "Kyro wants to use " + label(r.Tool)
	switch r.Tool {
	case "run_shell_command":
		title = "Kyro wants to run this command"
	case "write_file", "edit":
		title = "Kyro wants to change this file"
	case "web_search", "web_fetch", "screenshot":
		title = "Kyro wants to go on the web"
	}
	if r.Sub != "" {
		title += " (for the " + r.Sub + ")"
	}
	w := max(m.width-4, 40)
	var b strings.Builder
	b.WriteString(sWarn.Bold(true).Render(title) + "\n\n")
	what := r.Summary
	if r.Tool == "run_shell_command" {
		if c, ok := r.Args["command"].(string); ok {
			what = c
		}
	}
	if dir, ok := r.Args["directory"].(string); ok && strings.TrimSpace(dir) != "" && r.Tool == "run_shell_command" {
		what = "in " + strings.TrimSpace(dir) + ":\n" + what // where it runs matters as much as what
	}
	shown := strings.Split(wrap(untab(what), w-10), "\n")
	if len(shown) > 16 { // a long script: its start and end, so the choices stay on screen
		n := len(shown)
		shown = append(append(shown[:10:10], sFaint.Render(fmt.Sprintf("… %d more lines …", n-14))), shown[n-4:]...)
	}
	b.WriteString(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(0, 1).Render(strings.Join(shown, "\n")) + "\n")
	if ch := changePreview(r.Tool, r.Args, w-8); ch != "" {
		b.WriteString(ch + "\n")
	}
	b.WriteString("\n" + sDim.Render("Why it asks   ") + r.Verdict.Reason + "\n")
	if r.Verdict.Category == permission.CatDelete || r.Verdict.Category == permission.CatDiscard {
		b.WriteString(sDim.Render("Undo          ") + "project files can be restored with /undo; files git ignores cannot\n")
	}
	if r.Verdict.Category == permission.CatLeave {
		b.WriteString(sDim.Render("Undo          ") + "what is sent off this machine cannot be undone from here\n")
	}
	b.WriteString("\n")
	for i, o := range permOptions(r) {
		line := fmt.Sprintf("%d  %s", i+1, o)
		if i == p.sel {
			b.WriteString(withBG(sWarn.Render(glyphSel)+" "+sBold.Render(line), cSelBG, w-4) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	if p.typing {
		b.WriteString("\n" + sAccent.Render("› ") + p.text + "█\n" + sDim.Render("enter send · esc back"))
	} else {
		b.WriteString("\n" + sDim.Render("↑↓ choose · enter confirm · esc decline"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cWarn).Padding(1, 2).Width(w).Render(b.String())
}

// ---- ask box ------------------------------------------------------------------

func (m *model) keyAsk(msg tea.KeyMsg) tea.Cmd {
	a := m.ask
	n := len(a.q.Options) + 1 // the last choice is "Something else"
	if a.typing {
		switch msg.Type {
		case tea.KeyEnter:
			if t := strings.TrimSpace(a.field.Value()); t != "" {
				return m.answerAsk(t)
			}
			return nil
		case tea.KeyEsc:
			if len(a.q.Options) == 0 || a.offer {
				return m.answerAsk(noAnswer)
			}
			a.typing = false
			a.field.Blur()
			return nil
		}
		var cmd tea.Cmd
		a.field, cmd = a.field.Update(msg)
		a.text = a.field.Value()
		return cmd
	}
	digitPick := len(msg.Runes) == 1 && msg.Runes[0] >= '1' && msg.Runes[0] <= '9' && int(msg.Runes[0]-'1') < len(a.q.Options)
	if a.offer && msg.Type == tea.KeyRunes && !msg.Alt && !(digitPick && m.ta.Value() == "") {
		// Choices offered after a turn are a suggestion, not a question:
		// typing writes a message of your own (a digit first, the arrows
		// and Enter still pick).
		m.ask = nil
		m.ta.InsertString(string(msg.Runes))
		m.fitInput()
		return nil
	}
	switch s := msg.String(); s {
	case "up", "k":
		a.sel = clampSel(a.sel-1, n)
	case "down", "j":
		a.sel = clampSel(a.sel+1, n)
	case "esc":
		return m.answerAsk(noAnswer)
	case "enter":
		if a.sel < len(a.q.Options) {
			return m.answerAsk(a.q.Options[a.sel])
		} else {
			a.typing = true
			return a.field.Focus()
		}
	default:
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			i := int(s[0] - '1')
			if i < len(a.q.Options) {
				return m.answerAsk(a.q.Options[i])
			} else if i == len(a.q.Options) {
				a.sel, a.typing = i, true
				return a.field.Focus()
			}
		}
	}
	return nil
}

// noAnswer is what a question closed with Esc answers.
const noAnswer = "(the user did not answer; use a sensible default and say which)"

// answerAsk answers the open question. Choices shown after a turn are no
// question anyone waits on: a pick is sent as the user's message, Esc only
// closes them.
func (m *model) answerAsk(s string) tea.Cmd {
	if m.ask == nil {
		return nil
	}
	if m.ask.offer {
		m.ask = nil
		if s == noAnswer {
			return nil
		}
		return m.startTurn(s)
	}
	m.ask.reply <- s
	m.ask = nil
	m.nextQuestion()
	return nil
}

// openOffer shows the choices the last turn left, when nothing else is open.
func (m *model) openOffer() tea.Cmd {
	q := m.offer
	m.offer = nil
	if q == nil || m.ask != nil || m.perm != nil || m.running {
		return nil
	}
	m.ask = newAsk(*q, nil)
	m.ask.offer = true
	return m.alertAsk(truncate(q.Text, 120))
}

// viewAsk is the question box: a label, the question, the choices with
// what each means (the recommended one marked and selected first), and
// "Something else" to type an answer of your own.
func (m *model) viewAsk() string {
	a := m.ask
	w := max(m.width-4, 40)
	inner := w - 8
	var b strings.Builder
	head := "KYRO ASKS"
	if a.q.Header != "" {
		head += " · " + strings.ToUpper(a.q.Header)
	}
	b.WriteString(sAccent.Bold(true).Render(head) + "\n\n")
	b.WriteString(styledWrap(a.q.Text, sBold, inner, 0) + "\n\n")
	other, otherDetail := "Something else", "type your own answer"
	if a.q.Other != "" {
		other, otherDetail = a.q.Other, a.q.OtherDetail
	}
	details := append([]string(nil), a.q.Details...)
	for len(details) < len(a.q.Options) {
		details = append(details, "")
	}
	labels := append(append([]string(nil), a.q.Options...), other)
	details = append(details[:len(a.q.Options)], otherDetail)
	if len(a.q.Options) == 0 {
		labels = nil // a question to answer in words: only the field
	}
	for i, o := range labels {
		mark := ""
		if i == a.q.Recommended {
			mark = "  " + sOK.Render("recommended")
		}
		line := fmt.Sprintf("%d  %s", i+1, plainCode(o))
		if i == a.sel && !(a.typing && i < len(a.q.Options)) {
			b.WriteString(withBG(sAccent.Render(glyphSel)+" "+sBold.Render(line)+mark, cSelBG, inner) + "\n")
		} else {
			b.WriteString("  " + line + mark + "\n")
		}
		if d := details[i]; d != "" {
			b.WriteString(styledWrap("     "+d, sDim, inner, 0) + "\n")
		}
	}
	if a.typing {
		a.field.Width = max(inner-4, 10)
		b.WriteString("\n" + sAccent.Render("› ") + a.field.View() + "\n")
		hint := "enter send · esc back to the choices"
		switch {
		case a.offer:
			hint = "enter sends it as your message · esc closes"
		case len(a.q.Options) == 0:
			hint = "enter send · esc skip"
		}
		b.WriteString(sDim.Render(hint))
	} else if a.offer {
		b.WriteString("\n" + sDim.Render(fmt.Sprintf("↑↓ choose · 1-%d pick · enter sends it as your message · esc closes", len(labels))))
	} else {
		b.WriteString("\n" + sDim.Render(fmt.Sprintf("↑↓ choose · 1-%d pick · enter confirm · esc skip", len(labels))))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 2).Width(w).Render(b.String())
}

// renderShown is a document printed before a question, such as a plan.
func renderShown(title, text string, w int) string {
	if title == "" {
		title = "Plan"
	}
	box := lipgloss.NewStyle().Border(lipgloss.ThickBorder(), false, false, false, true).BorderForeground(cAccent).PaddingLeft(1)
	return box.Render(sAccent.Bold(true).Render(strings.ToUpper(title)) + "\n" + renderReply(text, max(w-4, 30)))
}

// ---- picker -------------------------------------------------------------------

func (m *model) keyPicker(msg tea.KeyMsg) tea.Cmd {
	p := m.pick
	for _, k := range p.keys {
		if msg.String() == k.key {
			if len(p.items) == 0 {
				return nil
			}
			it := p.items[p.sel]
			m.pick = nil
			return k.do(it)
		}
	}
	if p.filter {
		switch {
		case msg.Type == tea.KeyRunes && !msg.Alt:
			p.query += string(msg.Runes)
			p.refilter()
			return nil
		case msg.Type == tea.KeySpace:
			p.query += " "
			p.refilter()
			return nil
		case msg.Type == tea.KeyBackspace:
			if r := []rune(p.query); len(r) > 0 {
				p.query = string(r[:len(r)-1])
				p.refilter()
			}
			return nil
		}
		switch msg.String() {
		case "k", "j", "q":
			return nil // letters are the search here
		}
	}
	switch msg.String() {
	case "up", "k":
		p.sel = clampSel(p.sel-1, len(p.items))
	case "down", "j":
		p.sel = clampSel(p.sel+1, len(p.items))
	case "esc", "ctrl+c", "q":
		if p.required {
			return tea.Quit
		}
		m.pick = nil
	case "enter":
		m.pick = nil
		if len(p.items) > 0 && p.onPick != nil {
			return p.onPick(p.items[p.sel])
		}
	}
	return nil
}

func (m *model) viewPicker() string {
	p := m.pick
	w := max(m.width-4, 40)
	var b strings.Builder
	b.WriteString(sBold.Render(p.title) + "\n\n")
	if p.filter {
		q := p.query
		if q == "" {
			b.WriteString(sFaint.Render("  type to search") + "\n\n")
		} else {
			b.WriteString("  " + sAccent.Render("search: ") + q + sFaint.Render(fmt.Sprintf("  · %d found", len(p.items))) + "\n\n")
		}
	}
	labelW := 0
	for _, it := range p.items {
		labelW = max(labelW, lipgloss.Width(it.Label))
	}
	labelMax := 34
	if p.labelMax > 0 {
		labelMax = p.labelMax
	}
	labelW = min(labelW, labelMax)
	// A list taller than the screen would push its top into the scrollback,
	// where it cannot be cleared: show a window around the choice instead.
	from, to := 0, len(p.items)
	if room := m.height - 14; m.height > 0 && len(p.items) > max(room, 5) {
		room = max(room, 5)
		from = min(max(p.sel-room/2, 0), len(p.items)-room)
		to = from + room
	}
	if from > 0 {
		b.WriteString(sFaint.Render(fmt.Sprintf("  ↑ %d more", from)) + "\n")
	}
	for i := from; i < to; i++ {
		it := p.items[i]
		line := it.Label
		if it.Detail != "" {
			pad := max(labelW-lipgloss.Width(it.Label), 0)
			line += strings.Repeat(" ", pad+3) + sDim.Render(truncate(it.Detail, w-labelW-14))
		}
		if i == p.sel {
			b.WriteString(withBG(sAccent.Render(glyphSel)+" "+line, cSelBG, w-4) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	if to < len(p.items) {
		b.WriteString(sFaint.Render(fmt.Sprintf("  ↓ %d more", len(p.items)-to)) + "\n")
	}
	hint := "↑↓ choose · enter select"
	for _, k := range p.keys {
		hint += " · " + k.key + " " + k.label
	}
	b.WriteString("\n" + sDim.Render(hint+" · esc close"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(1, 2).Width(w).Render(b.String())
}

// ---- view ---------------------------------------------------------------------

func (m *model) View() string {
	s := m.view()
	if m.work == nil || m.perm != nil || m.ask != nil {
		m.track(viewRows(s))
	}
	return s
}

// viewRows is how many rows a view takes on the screen.
func viewRows(s string) int {
	return lipgloss.Height(s) - strings.Count(s, tea.FillPoint)
}

func (m *model) view() string {
	if m.work != nil && m.perm == nil && m.ask == nil {
		return m.viewWork()
	}
	if m.full {
		return m.viewFull()
	}
	// The reply being written sits under the conversation, where it will be
	// printed; the blank rows go below it and the rest stays at the bottom.
	return m.liveArea() + tea.FillPoint + "\n" + m.bottomArea()
}

// liveArea is what is being written now, under the conversation: the
// thinking and the reply as they stream, the tool call being written or run.
// Each line ends with a newline.
func (m *model) liveArea() string {
	var b strings.Builder
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if m.running {
		if live := m.reasonLive(); live != "" && m.live.Len() == 0 {
			b.WriteString(live + "\n")
		}
		if live := m.streamLive(); live != "" {
			b.WriteString(live + "\n")
		}
		if t := m.argsTool; t != nil && m.activeTool == nil && m.live.Len() == 0 {
			// Nothing of a tool call shows until it is whole: say what is
			// being written and how much, so fast writing never reads as
			// nothing happening.
			_, col := toolLook(t.Tool)
			b.WriteString("  " + spin + " " + lipgloss.NewStyle().Foreground(col).Bold(true).Render(label(t.Tool)) + "  " + truncate(t.Summary, m.width-40) + sDim.Render(" · "+charsSoFar(t.Size)) + "\n")
		}
		if _, wf := m.a.State().Snapshot(); wf != nil && wf.Phase != "done" {
			// the workflow panel shows the running step
		} else if t := m.activeTool; t != nil {
			who := ""
			if t.Sub != "" {
				who = sDim.Render(t.Sub+" ") + ""
			}
			_, col := toolLook(t.Tool)
			b.WriteString("  " + spin + " " + who + lipgloss.NewStyle().Foreground(col).Bold(true).Render(label(t.Tool)) + "  " + truncate(t.Summary, m.width-24) + sDim.Render(fmt.Sprintf("  %ds", int(time.Since(m.toolStart).Seconds()))) + "\n")
		}
	}
	return b.String()
}

// bottomArea is what stays at the bottom: the pinned panel, what Kyro is
// doing, the input or the question in its place, and the status bar.
func (m *model) bottomArea() string {
	var b strings.Builder
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if panel := m.cachedPanel(); panel != "" && m.sideW() == 0 { // in the sidebar when there is one
		b.WriteString(panel + "\n")
	}
	if m.compact != nil && m.perm == nil && m.ask == nil {
		b.WriteString(m.compactBar(m.width) + "\n")
	} else if m.running && m.perm == nil && m.ask == nil {
		state, hint := "Working", ""
		switch {
		case m.compacting:
			state = "Compacting the conversation"
		case m.stats.Waiting != "":
			state = m.stats.Waiting
		case m.stats.Stage == "snapshot":
			state = "Saving a snapshot"
		case m.stats.Stage == "waiting":
			state = "Waiting for " + m.stats.Model
		case m.argsTool != nil && m.activeTool == nil:
			state = "Writing"
		case m.thinking:
			state = "Thinking"
			if m.thinkingMode() == "collapsed" && !m.reason.open {
				hint = " · ctrl+t to show"
			}
		case m.live.Len() > 0:
			state = "Writing"
		case m.activeTool != nil:
			state = "Running " + label(m.activeTool.Tool)
		}
		b.WriteString(spin + " " + state + sDim.Render(fmt.Sprintf(" · turn %s%s · esc to stop", time.Since(m.started).Round(time.Second), hint)) + "\n")
	}
	switch {
	case m.perm != nil:
		b.WriteString(m.viewPermission() + "\n")
	case m.ask != nil:
		b.WriteString(m.viewAsk() + "\n")
	case m.input != nil:
		b.WriteString(m.viewInput() + "\n")
	case m.pick != nil:
		b.WriteString(m.viewPicker() + "\n")
	default:
		border := cLine
		switch {
		case m.a.Mode() == permission.Full:
			border = cBad
		case strings.HasPrefix(m.ta.Value(), "/"):
			border = cAccent
		}
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(max(m.width-2, 22))
		b.WriteString(box.Render(sAccent.Bold(true).Render("› ")+m.ta.View()) + "\n")
		if m.mentionShown() {
			b.WriteString(m.viewMention() + "\n")
		} else if items := m.menuItems(); len(items) > 0 {
			b.WriteString(m.viewMenu(items) + "\n")
		}
	}
	b.WriteString(m.cachedStatus())
	return b.String()
}

func (m *model) viewMenu(items []menuItem) string {
	sel := clampSel(m.menuSel, len(items))
	start := 0
	if sel >= 12 {
		start = sel - 11
	}
	var b strings.Builder
	if start > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf(" ↑ %d more", start)) + "\n")
	}
	for i := start; i < len(items) && i < start+12; i++ {
		it := items[i]
		line := fmt.Sprintf("/%-9s %s", it.Name, sDim.Render(it.Desc))
		if i == sel {
			b.WriteString(withBG(" "+sAccent.Bold(true).Render(fmt.Sprintf("/%-9s", it.Name))+" "+it.Desc+" ", cSelBG, 0))
		} else {
			b.WriteString(" " + line)
		}
		b.WriteString("\n")
	}
	if rest := len(items) - (start + 12); rest > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf(" ↓ %d more", rest)) + "\n")
	}
	if c, ok := m.o.Commands[items[sel].Name]; ok {
		hint := "enter runs it"
		switch {
		case c.Usage != "":
			hint = "/" + c.Name + " " + c.Usage
		case strings.Contains(c.Body, "$ARGUMENTS") || strings.Contains(c.Body, "$TARGET"):
			hint = "/" + c.Name + " [what for] · empty: the conversation so far"
		}
		if c.Agent != "" {
			hint += " · a " + c.Agent + " with a fresh context"
		}
		b.WriteString(sDim.Render(" " + truncate(hint, m.width-4)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// fit cuts a styled line to width, keeping its colours.
func fit(s string, w int) string {
	if w < 10 || lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w-1, "…")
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
