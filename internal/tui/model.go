package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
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
	Agent       *agent.Agent
	Root        string
	Settings    *config.Settings
	Commands    map[string]*commands.Command
	Version     string
	NotesName   string
	MemoryCount int
	MCPCount    int
	SkillCount  int
	ListModels  func(ctx context.Context) []ModelChoice
	UseModel    func(c ModelChoice) (agent.Model, error)
	SetVision   func(c ModelChoice) error
	Connections func(ctx context.Context) []ConnRow
	SessionsDir string
	Resume      func(path string) (string, error)
	SaveMode    func(m permission.Mode)
	SaveAgents  func(n int)
	TestServer  func(ctx context.Context, baseURL, key string) ([]provider.ModelInfo, error)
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
type turnDoneMsg struct{ err error }
type tickMsg time.Time
type printMsg string
type pickerMsg *picker

type permState struct {
	req    agent.PermissionRequest
	reply  chan agent.PermissionAnswer
	sel    int
	typing bool
	text   string
}

type askState struct {
	q      tools.Question
	reply  chan string
	sel    int
	typing bool
	text   string
}

type pickItem struct {
	Label, Detail string
	Value         any
}

type picker struct {
	title  string
	items  []pickItem
	sel    int
	onPick func(it pickItem) tea.Cmd
}

type model struct {
	o          Options
	a          *agent.Agent
	width      int
	ta         textarea.Model
	running    bool
	cancel     context.CancelFunc
	started    time.Time
	frame      int
	live       strings.Builder
	thinking   bool
	activeTool *agent.Event
	stats      agent.Stats
	perm       *permState
	ask        *askState
	pick       *picker
	menuSel    int
	history    []string
	histIdx    int
	lastTool   *agent.Event
	quitArmed  time.Time
	queued     []string
	toolCount  int
	turnStart  time.Time
	waiting    []tea.Msg // questions from parallel subagents, shown one at a time
	input      *inputState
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
		m.perm = &permState{req: q.req, reply: q.reply}
	case askMsg:
		m.ask = &askState{q: q.q, reply: q.reply}
	}
}

func newModel(o Options) *model {
	ta := textarea.New()
	ta.Placeholder = "Ask Kyro to do something · / for commands"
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
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	ta.Focus()
	return &model{o: o, a: o.Agent, ta: ta, width: 100, stats: o.Agent.Stats(), histIdx: -1}
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd { return textarea.Blink }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.ta.SetWidth(max(msg.Width-6, 20))
		return m, nil
	case tickMsg:
		m.frame++
		if m.running {
			return m, tick()
		}
		return m, nil
	case printMsg:
		return m, tea.Println(string(msg))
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
		m.perm = &permState{req: msg.req, reply: msg.reply}
		return m, nil
	case askMsg:
		if m.perm != nil || m.ask != nil {
			m.waiting = append(m.waiting, msg)
			return m, nil
		}
		m.ask = &askState{q: msg.q, reply: msg.reply}
		return m, nil
	case turnDoneMsg:
		m.running = false
		m.cancel = nil
		var cmds []tea.Cmd
		if msg.err != nil {
			cmds = append(cmds, tea.Println(renderNotice(agent.Event{Text: msg.err.Error(), Level: "error"}, m.width)))
		}
		if len(m.queued) > 0 {
			next := strings.Join(m.queued, "\n\n")
			m.queued = nil
			cmds = append(cmds, m.startTurn(next))
		}
		return m, tea.Batch(cmds...)
	case tea.KeyMsg:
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
		return m.keyMain(msg)
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	return m, cmd
}

func (m *model) onEvent(e agent.Event) tea.Cmd {
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" {
			return nil
		}
		m.thinking = false
		m.live.WriteString(e.Text)
	case agent.EvReasoning:
		if e.Sub == "" && m.live.Len() == 0 {
			m.thinking = true
		}
	case agent.EvReplyDone:
		if e.Sub != "" {
			return nil
		}
		text := m.live.String()
		m.live.Reset()
		m.thinking = false
		if strings.TrimSpace(text) != "" {
			return tea.Println(renderReply(text, m.width))
		}
	case agent.EvToolStart:
		ev := e
		m.activeTool = &ev
	case agent.EvToolEnd:
		m.activeTool = nil
		ev := e
		m.lastTool = &ev
		m.toolCount++
		return tea.Println(renderToolEnd(e, m.width, false))
	case agent.EvStats:
		m.stats = e.Stats
	case agent.EvNotice:
		return tea.Println(renderNotice(e, m.width))
	case agent.EvCompacted:
		box := lipgloss.NewStyle().Border(lipgloss.ThickBorder(), false, false, false, true).BorderForeground(cWarn).PaddingLeft(1)
		return tea.Println(box.Render(sWarn.Bold(true).Render("Context compacted automatically") + "\n" + sDim.Render(wrap(e.Text, m.width-6))))
	case agent.EvTurnEnd:
		m.stats = m.a.Stats()
		took := time.Since(m.turnStart).Round(time.Second)
		var foot string
		switch {
		case e.Unverified:
			foot = sWarn.Render("! Not verified") + sDim.Render(" · files changed since the last passing check · /verify")
		case len(e.Evidence) > 0:
			foot = sOK.Render(glyphOK+" Verified") + sDim.Render(" · "+truncate(strings.Join(e.Evidence, " · "), m.width-20))
		}
		meta := sDim.Render(fmt.Sprintf("%d tool calls · %s", m.toolCount, took))
		if foot != "" {
			return tea.Println("  " + foot + "\n  " + meta + "\n")
		}
		return tea.Println("  " + meta + "\n")
	}
	return nil
}

func (m *model) startTurn(text string) tea.Cmd {
	m.running = true
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	a := m.a
	return tea.Sequence(tea.Println(renderUser(text, m.width)), tea.Batch(tick(), func() tea.Msg {
		return turnDoneMsg{err: a.Run(ctx, text)}
	}))
}

func (m *model) startCommand(c *commands.Command, args string) tea.Cmd {
	m.running = true
	m.started = time.Now()
	m.turnStart = time.Now()
	m.toolCount = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	a := m.a
	shown := "/" + c.Name
	if args != "" {
		shown += " " + args
	}
	return tea.Sequence(tea.Println(renderUser(shown, m.width)), tea.Batch(tick(), func() tea.Msg {
		return turnDoneMsg{err: a.RunCommand(ctx, c, args)}
	}))
}

func (m *model) keyMain(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		if m.running && m.cancel != nil {
			m.cancel()
			return m, tea.Println(renderNotice(agent.Event{Text: "Stopping…", Level: "warn"}, m.width))
		}
		if m.ta.Value() != "" {
			m.ta.Reset()
			return m, nil
		}
		if time.Since(m.quitArmed) < 2*time.Second {
			return m, tea.Quit
		}
		m.quitArmed = time.Now()
		return m, tea.Println(sDim.Render("  Press Ctrl+C again to quit."))
	case "ctrl+d":
		if m.ta.Value() == "" {
			return m, tea.Quit
		}
	case "esc":
		if m.running && m.cancel != nil {
			m.cancel()
			return m, tea.Println(renderNotice(agent.Event{Text: "Stopped. Tell Kyro what to do differently.", Level: "warn"}, m.width))
		}
		if strings.HasPrefix(m.ta.Value(), "/") {
			m.ta.Reset()
		}
		return m, nil
	case "shift+tab":
		next := permission.Auto
		if m.a.Mode() != permission.Ask {
			next = permission.Ask
		}
		m.a.SetMode(next)
		if m.o.SaveMode != nil {
			m.o.SaveMode(next)
		}
		return m, nil
	case "ctrl+o":
		if m.lastTool != nil {
			return m, tea.Println(renderToolEnd(*m.lastTool, m.width, true))
		}
		return m, nil
	case "tab":
		if items := m.menuItems(); len(items) > 0 {
			m.ta.SetValue("/" + items[clampSel(m.menuSel, len(items))].Name + " ")
			m.ta.CursorEnd()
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
			return m, nil
		}
	case "enter":
		text := strings.TrimSpace(m.ta.Value())
		if items := m.menuItems(); len(items) > 0 && !strings.Contains(text, " ") {
			text = "/" + items[clampSel(m.menuSel, len(items))].Name
		}
		if text == "" {
			return m, nil
		}
		m.ta.Reset()
		m.ta.SetHeight(1)
		m.menuSel = 0
		m.histIdx = -1
		if len(m.history) == 0 || m.history[len(m.history)-1] != text {
			m.history = append(m.history, text)
		}
		if strings.HasPrefix(text, "/") {
			return m, m.slash(text)
		}
		if m.running {
			m.queued = append(m.queued, text)
			return m, tea.Println(sDim.Render("  Queued for when this step finishes: " + truncate(text, m.width-40)))
		}
		return m, m.startTurn(text)
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.ta.SetHeight(min(max(m.ta.LineCount(), 1), 10))
	if !strings.HasPrefix(m.ta.Value(), "/") {
		m.menuSel = 0
	}
	return m, cmd
}

func clampSel(i, n int) int {
	if n == 0 {
		return 0
	}
	return (i%n + n) % n
}

// menuItems lists commands matching what is typed after "/".
type menuItem struct{ Name, Desc, Group string }

var sessionCommands = []menuItem{
	{"config", "All settings, changed right here", "SESSION"},
	{"model", "Switch model or set the vision model", "SESSION"}, {"mode", "Ask, Auto or Full", "SESSION"},
	{"effort", "Reasoning effort: low, medium, xhigh", "SESSION"}, {"agents", "How many subagents may run at once", "SESSION"},
	{"connect", "Servers, tools, keys", "SESSION"},
	{"context", "What fills the context", "SESSION"}, {"compact", "Summarise older turns now", "SESSION"},
	{"undo", "Restore the last turn's files", "SESSION"}, {"resume", "Open an earlier session", "SESSION"},
	{"new", "Start a clean session", "SESSION"}, {"export", "Save as Markdown", "SESSION"},
	{"memory", "Memory notes", "PROJECT"}, {"jobs", "Background jobs", "PROJECT"},
	{"accept", "Accept unverified work for now", "PROJECT"}, {"help", "Keys and commands", "PROJECT"},
	{"exit", "Quit Kyro", "PROJECT"},
}

func (m *model) menuItems() []menuItem {
	v := m.ta.Value()
	if !strings.HasPrefix(v, "/") || strings.Contains(v, " ") || strings.Contains(v, "\n") {
		return nil
	}
	q := strings.TrimPrefix(v, "/")
	var out []menuItem
	for _, c := range commands.Sorted(m.o.Commands) {
		if strings.HasPrefix(c.Name, q) {
			out = append(out, menuItem{c.Name, c.Description, "WORK"})
		}
	}
	for _, s := range sessionCommands {
		if strings.HasPrefix(s.Name, q) {
			out = append(out, s)
		}
	}
	return out
}

// ---- permission box -----------------------------------------------------------

var permOptions = []string{"Yes, run it", "Yes, and don't ask again for this in this project", "No, and tell Kyro what to do instead"}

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
	switch msg.String() {
	case "up", "k":
		p.sel = clampSel(p.sel-1, 3)
	case "down", "j":
		p.sel = clampSel(p.sel+1, 3)
	case "1":
		m.answerPerm(agent.PermissionAnswer{Allow: true})
	case "2":
		m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
	case "3":
		p.sel, p.typing = 2, true
	case "esc":
		m.answerPerm(agent.PermissionAnswer{Allow: false})
	case "ctrl+c":
		m.answerPerm(agent.PermissionAnswer{Allow: false})
		if m.cancel != nil {
			m.cancel()
		}
	case "enter":
		switch p.sel {
		case 0:
			m.answerPerm(agent.PermissionAnswer{Allow: true})
		case 1:
			m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
		case 2:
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
	b.WriteString(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(0, 1).Render(wrap(what, w-10)) + "\n\n")
	b.WriteString(sDim.Render("Why it asks   ") + r.Verdict.Reason + "\n")
	if r.Verdict.Category == permission.CatDelete || r.Verdict.Category == permission.CatDiscard {
		b.WriteString(sDim.Render("Undo          ") + "project files can be restored with /undo; files git ignores cannot\n")
	}
	if r.Verdict.Category == permission.CatLeave {
		b.WriteString(sDim.Render("Undo          ") + "what is sent off this machine cannot be undone from here\n")
	}
	b.WriteString("\n")
	for i, o := range permOptions {
		line := fmt.Sprintf("%d  %s", i+1, o)
		if i == p.sel {
			b.WriteString(sSel.Render(sWarn.Render(glyphSel)+" "+sBold.Render(line)) + "\n")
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
	n := len(a.q.Options) + 1
	if a.typing {
		switch msg.Type {
		case tea.KeyEnter:
			m.answerAsk(a.text)
		case tea.KeyEsc:
			a.typing = false
		case tea.KeyBackspace:
			if len(a.text) > 0 {
				r := []rune(a.text)
				a.text = string(r[:len(r)-1])
			}
		case tea.KeyRunes, tea.KeySpace:
			a.text += string(msg.Runes)
		}
		return nil
	}
	switch s := msg.String(); s {
	case "up", "k":
		a.sel = clampSel(a.sel-1, n)
	case "down", "j":
		a.sel = clampSel(a.sel+1, n)
	case "esc":
		m.answerAsk("(the user did not answer; use a sensible default and say which)")
	case "enter":
		if a.sel < len(a.q.Options) {
			m.answerAsk(a.q.Options[a.sel])
		} else {
			a.typing = true
		}
	default:
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			i := int(s[0] - '1')
			if i < len(a.q.Options) {
				m.answerAsk(a.q.Options[i])
			} else if i == len(a.q.Options) {
				a.sel, a.typing = i, true
			}
		}
	}
	return nil
}

func (m *model) answerAsk(s string) {
	if m.ask == nil {
		return
	}
	m.ask.reply <- s
	m.ask = nil
	m.nextQuestion()
}

func (m *model) viewAsk() string {
	a := m.ask
	w := max(m.width-4, 40)
	var b strings.Builder
	b.WriteString(sAccent.Bold(true).Render("Kyro asks") + "\n\n" + wrap(a.q.Text, w-8) + "\n\n")
	opts := append(append([]string(nil), a.q.Options...), "Type an answer…")
	for i, o := range opts {
		line := fmt.Sprintf("%d  %s", i+1, o)
		if i == a.sel {
			b.WriteString(sSel.Render(sAccent.Render(glyphSel)+" "+sBold.Render(line)) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	if a.typing {
		b.WriteString("\n" + sAccent.Render("› ") + a.text + "█\n" + sDim.Render("enter send · esc back"))
	} else {
		b.WriteString("\n" + sDim.Render("↑↓ choose · enter confirm · esc skip"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 2).Width(w).Render(b.String())
}

// ---- picker -------------------------------------------------------------------

func (m *model) keyPicker(msg tea.KeyMsg) tea.Cmd {
	p := m.pick
	switch msg.String() {
	case "up", "k":
		p.sel = clampSel(p.sel-1, len(p.items))
	case "down", "j":
		p.sel = clampSel(p.sel+1, len(p.items))
	case "esc", "ctrl+c", "q":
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
	labelW := 0
	for _, it := range p.items {
		labelW = max(labelW, lipgloss.Width(it.Label))
	}
	labelW = min(labelW, 34)
	for i, it := range p.items {
		line := it.Label
		if it.Detail != "" {
			pad := max(labelW-lipgloss.Width(it.Label), 0)
			line += strings.Repeat(" ", pad+3) + sDim.Render(truncate(it.Detail, w-labelW-14))
		}
		if i == p.sel {
			b.WriteString(sSel.Render(sAccent.Render(glyphSel)+" "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString("\n" + sDim.Render("↑↓ choose · enter select · esc close"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(1, 2).Width(w).Render(b.String())
}

// ---- view ---------------------------------------------------------------------

func (m *model) View() string {
	var b strings.Builder
	spin := sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])
	if m.running {
		if m.live.Len() > 0 {
			r := renderReply(m.live.String(), m.width)
			lines := strings.Split(r, "\n")
			if len(lines) > 12 {
				lines = lines[len(lines)-12:]
			}
			b.WriteString(strings.Join(lines, "\n") + "\n")
		}
		if t := m.activeTool; t != nil {
			who := ""
			if t.Sub != "" {
				who = sDim.Render(t.Sub+" ") + ""
			}
			b.WriteString("  " + spin + " " + who + sBold.Render(label(t.Tool)) + "  " + truncate(t.Summary, m.width-24) + "\n")
		}
	}
	if panel := m.flowPanel(); panel != "" {
		b.WriteString(panel + "\n")
	}
	if m.running && m.perm == nil && m.ask == nil {
		state := "Working"
		if m.thinking {
			state = "Thinking"
		} else if m.live.Len() > 0 {
			state = "Writing"
		}
		b.WriteString(spin + " " + state + sDim.Render(fmt.Sprintf(" · %s · esc to stop", time.Since(m.started).Round(time.Second))) + "\n")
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
		if items := m.menuItems(); len(items) > 0 {
			b.WriteString(m.viewMenu(items) + "\n")
		}
	}
	b.WriteString(m.statusBar())
	return b.String()
}

func (m *model) viewMenu(items []menuItem) string {
	sel := clampSel(m.menuSel, len(items))
	start := 0
	if sel >= 12 {
		start = sel - 11
	}
	var b strings.Builder
	for i := start; i < len(items) && i < start+12; i++ {
		it := items[i]
		line := fmt.Sprintf("/%-9s %s", it.Name, sDim.Render(it.Desc))
		if i == sel {
			b.WriteString(sSel.Render(" " + sAccent.Bold(true).Render(fmt.Sprintf("/%-9s", it.Name)) + " " + it.Desc + " "))
		} else {
			b.WriteString(" " + line)
		}
		b.WriteString("\n")
	}
	if c, ok := m.o.Commands[items[sel].Name]; ok {
		desc := strings.Split(c.Body, "\n")
		first := ""
		for _, l := range desc {
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
				first = t
				break
			}
		}
		b.WriteString(sDim.Render(" " + truncate(first, m.width-4)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// flowPanel shows the task list or the workflow phases.
func (m *model) flowPanel() string {
	todos, wf := m.a.State().Snapshot()
	if wf != nil && wf.Phase != "done" {
		var parts []string
		passed := true
		for _, ph := range tools.Phases {
			name := strings.ToUpper(ph[:1]) + ph[1:]
			switch {
			case ph == wf.Phase:
				parts = append(parts, sAccent.Bold(true).Render("● "+name))
				passed = false
			case passed:
				parts = append(parts, sOK.Render(glyphOK+" "+name))
			default:
				parts = append(parts, sDim.Render("○ "+name))
			}
		}
		round := ""
		if wf.Round > 0 {
			round = sDim.Render(fmt.Sprintf("  round %d of 3", wf.Round+1))
		}
		return "  " + sAccent.Bold(true).Render("WORKFLOW") + "  " + truncate(wf.Goal, m.width/2) + round + "\n  " + strings.Join(parts, sDim.Render(" ─ "))
	}
	open := false
	for _, t := range todos {
		if t.Status != "completed" {
			open = true
		}
	}
	if !open || len(todos) == 0 {
		return ""
	}
	done := 0
	var lines []string
	for _, t := range todos {
		mark := "[ ] "
		switch t.Status {
		case "completed":
			mark = "[x] "
			done++
		case "in_progress":
			mark = "[>] "
		}
		lines = append(lines, "  "+taskLine(mark+t.Content))
	}
	return "  " + sBold.Render("Tasks") + sDim.Render(fmt.Sprintf("  %d of %d done", done, len(todos))) + "\n" + strings.Join(lines, "\n")
}

func (m *model) statusBar() string {
	s := m.stats
	var pill string
	switch m.a.Mode() {
	case permission.Full:
		pill = pillFull.Render("FULL")
	case permission.Auto:
		pill = pillAuto.Render("AUTO")
	default:
		pill = pillAsk.Render("ASK")
	}
	dot := sDim.Render(" · ")
	left := []string{pill, s.Model}
	switch {
	case m.running && s.LiveTPS > 0:
		left = append(left, sDim.Render("writing ")+sAccent.Bold(true).Render(fmt.Sprintf("%.1f tok/s", s.LiveTPS)))
	case m.perm != nil || m.ask != nil:
		left = append(left, sWarn.Render("waiting for your answer"))
	case s.LastTPS > 0:
		left = append(left, sDim.Render(fmt.Sprintf("last reply %.1f tok/s", s.LastTPS)))
	default:
		left = append(left, sDim.Render("ready"))
	}
	if s.PrefillTPS > 0 {
		left = append(left, sDim.Render(fmt.Sprintf("prefill %s tok/s", commas(int(s.PrefillTPS)))))
	}
	if s.CtxMax > 0 {
		left = append(left, sDim.Render(fmt.Sprintf("context %s / %s", kfmt(s.CtxUsed), kfmt(s.CtxMax))))
	}
	if s.CachePct > 0 {
		left = append(left, sDim.Render(fmt.Sprintf("cache %d%%", s.CachePct)))
	}
	line1 := " " + left[0] + " " + strings.Join(left[1:], dot)
	right := sDim.Render("shift+tab mode · / commands")
	if gap := m.width - lipgloss.Width(line1) - lipgloss.Width(right) - 1; gap > 1 {
		line1 += strings.Repeat(" ", gap) + right
	}
	var l2 []string
	if s.Phase != "" {
		l2 = append(l2, sAccent.Render("workflow: "+s.Phase))
	}
	if s.Unverified {
		l2 = append(l2, sWarn.Render("unverified"))
	}
	l2 = append(l2, sDim.Render(fmt.Sprintf("MCP %d", m.o.MCPCount)), sDim.Render(fmt.Sprintf("skills %d", m.o.SkillCount)), sDim.Render(fmt.Sprintf("memory %d", m.o.MemoryCount)))
	if m.o.NotesName != "" {
		l2 = append(l2, sDim.Render(m.o.NotesName))
	}
	if e := m.a.Effort(); e != "" {
		l2 = append(l2, sDim.Render("reasoning "+e))
	}
	l2 = append(l2, sDim.Render(fmt.Sprintf("subagents %d", m.a.Subagents())))
	if br := gitBranch(m.o.Root); br != "" {
		l2 = append(l2, sDim.Render(br))
	}
	line2 := "  " + strings.Join(l2, dot)
	if m.a.Mode() == permission.Full {
		bar := lipgloss.NewStyle().Background(cFullBG).Width(max(m.width, 20))
		return bar.Render(line1) + "\n" + bar.Render(line2)
	}
	return line1 + "\n" + line2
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
