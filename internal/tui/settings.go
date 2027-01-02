package tui

import (
	"cmp"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// Every setting can be changed here; nobody has to open a settings file.

// funcMsg runs a change on the screen state from a background result.
type funcMsg func(m *model) tea.Cmd

// inputState is a one-line text question (server address, key, number…).
// Its text is kept as it is drawn (drawableLine): a memory, a session's
// title or what is pasted may hold escape sequences and control
// characters, and what is saved is what was shown. The cursor is kept as
// the number of characters after it, so a field opens with the cursor at
// the end of the text it starts with. A text that is offered (an address
// filled in) shows as selected: what is typed or pasted first takes its
// place, and any other key keeps it to edit.
type inputState struct {
	label, hint string
	text        string
	back        int // characters after the cursor
	mask        bool
	offered     bool
	onSubmit    func(string) tea.Cmd
	onCancel    func() tea.Cmd // Esc: what was waiting on the answer ends (nil for nothing)
}

// cursor is the cursor's place in the text, in characters.
func (in *inputState) cursor() int {
	n := utf8.RuneCountInString(in.text)
	return n - min(max(in.back, 0), n)
}

// moveTo puts the cursor at character i of the text.
func (in *inputState) moveTo(i int) {
	n := utf8.RuneCountInString(in.text)
	in.back = n - min(max(i, 0), n)
}

// insert puts s in at the cursor, as it is drawn on one line, and leaves
// the cursor after it.
func (in *inputState) insert(s string) {
	rs, cur := []rune(in.text), in.cursor()
	in.text = string(rs[:cur]) + drawableLine(s) + string(rs[cur:])
	in.back = len(rs) - cur
}

// cut takes out the text between characters i and j, and leaves the
// cursor where it was cut.
func (in *inputState) cut(i, j int) {
	rs := []rune(in.text)
	i, j = min(max(i, 0), len(rs)), min(max(j, 0), len(rs))
	if i > j {
		i, j = j, i
	}
	in.text = string(rs[:i]) + string(rs[j:])
	in.back = len(rs) - j
}

// wordBefore and wordAfter are where a word move takes the cursor: the
// start of the word before it, or the end of the word after it. A key's
// word breaks are not shown: its moves go to the start or the end.
func (in *inputState) wordBefore() int {
	if in.mask {
		return 0
	}
	return wordLeft([]rune(in.text), in.cursor())
}

func (in *inputState) wordAfter() int {
	if in.mask {
		return utf8.RuneCountInString(in.text)
	}
	return wordRight([]rune(in.text), in.cursor())
}

// edit applies an editing key to the field and reports whether it was
// one: the arrows, Home and End (ctrl+a, ctrl+e), a word at a time
// (ctrl or alt with an arrow, alt+b, alt+f), Backspace and Delete, and
// ctrl+u, ctrl+k, ctrl+w, alt+backspace and alt+d, which cut.
func (in *inputState) edit(k string) bool {
	cur := in.cursor()
	switch k {
	case "left", "ctrl+b":
		in.moveTo(cur - 1)
	case "right", "ctrl+f":
		in.moveTo(cur + 1)
	case "home", "ctrl+a":
		in.moveTo(0)
	case "end", "ctrl+e":
		in.back = 0
	case "ctrl+left", "alt+left", "alt+b":
		in.moveTo(in.wordBefore())
	case "ctrl+right", "alt+right", "alt+f":
		in.moveTo(in.wordAfter())
	case "backspace", "ctrl+h":
		in.cut(cur-1, cur)
	case "delete", "ctrl+d":
		in.cut(cur, cur+1)
	case "ctrl+u":
		in.cut(0, cur)
	case "ctrl+k":
		in.cut(cur, utf8.RuneCountInString(in.text))
	case "ctrl+w", "alt+backspace":
		in.cut(in.wordBefore(), cur)
	case "alt+d", "alt+delete":
		in.cut(cur, in.wordAfter())
	default:
		return false
	}
	return true
}

// editWordRune reports whether r belongs to a word as text fields on
// Windows and macOS read words when the cursor moves: letters, digits and
// _. Anything else parts them, so an address or a path is many words.
func editWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordLeft is the start of the word before rune offset cur.
func wordLeft(rs []rune, cur int) int {
	i := min(max(cur, 0), len(rs))
	for i > 0 && !editWordRune(rs[i-1]) {
		i--
	}
	for i > 0 && editWordRune(rs[i-1]) {
		i--
	}
	return i
}

// wordRight is the end of the word after rune offset cur.
func wordRight(rs []rune, cur int) int {
	i := min(max(cur, 0), len(rs))
	for i < len(rs) && !editWordRune(rs[i]) {
		i++
	}
	for i < len(rs) && editWordRune(rs[i]) {
		i++
	}
	return i
}

// key applies a key to the field: text goes in at the cursor, however it
// came (a paste, letters typed, a space), and an editing key moves the
// cursor or cuts (edit). Text typed or pasted over an offered text takes
// its place.
func (in *inputState) key(msg tea.KeyMsg) {
	offered := in.offered
	in.offered = false
	put := func(s string) {
		if offered {
			in.text, in.back = "", 0
		}
		in.insert(s)
	}
	switch {
	case msg.Paste, msg.Type == tea.KeyRunes && !msg.Alt:
		// Text, however it came: letters that came together, such as
		// "end", are never a key.
		put(string(msg.Runes))
	case in.edit(msg.String()):
	case msg.Type == tea.KeySpace:
		put(" ")
	case msg.Type == tea.KeyRunes:
		put(string(msg.Runes))
	}
}

func (m *model) keyInput(msg tea.KeyMsg) tea.Cmd {
	in := m.input
	switch msg.Type {
	case tea.KeyEnter:
		m.rcAnsweredField(in, strings.TrimSpace(in.text), false)
		m.input, in.offered = nil, false
		return in.onSubmit(strings.TrimSpace(in.text))
	case tea.KeyEsc, tea.KeyCtrlC:
		m.rcAnsweredField(in, "", true)
		m.input = nil
		if in.onCancel != nil {
			return tea.Batch(m.say("Cancelled.", "info"), in.onCancel())
		}
		return m.say("Cancelled.", "info")
	}
	in.key(msg)
	return nil
}

// fieldCursor draws the character under a field's cursor.
var fieldCursor = lipgloss.NewStyle().Reverse(true)

// line is the field's row as it is drawn: its text, or dots for a key,
// with the cursor where it is (the character it is on in reverse, or a
// block after the text), or all of it in reverse while it is offered.
// When room is more than 0 and the row is wider, the part around the
// cursor shows, with … where it is cut.
func (in *inputState) line(room int) string {
	rs := []rune(drawableLine(in.text))
	cur := len(rs) - min(max(in.back, 0), len(rs))
	if in.mask {
		rs = []rune(strings.Repeat("•", len(rs)))
	}
	if in.offered {
		s := string(rs)
		if room > 0 && cells(s) > room {
			s = "…" + lastCells(s, room-1)
		}
		return fieldCursor.Render(s)
	}
	before, at, after := string(rs[:cur]), "█", ""
	if cur < len(rs) {
		at, after = string(rs[cur]), string(rs[cur+1:])
	}
	if aw := cells(at); room > 0 && cells(before)+aw+cells(after) > room {
		// The text before the cursor as far as it fits, else its end.
		if cells(before)+aw < room {
			after = cutTo(after, room-cells(before)-aw, "…")
		} else {
			tail := ""
			if after != "" {
				tail = "…"
			}
			before, after = "…"+lastCells(before, max(room-aw-1-cells(tail), 0)), tail
		}
	}
	if cur < len(rs) {
		at = fieldCursor.Render(at)
	}
	return before + at + after
}

func (m *model) viewInput() string {
	in := m.input
	var b strings.Builder
	b.WriteString(sBold.Render(drawable(in.label)) + "\n")
	if in.hint != "" {
		b.WriteString(sDim.Render(drawable(in.hint)) + "\n")
	}
	b.WriteString("\n" + sAccent.Render("› ") + in.line(0))
	if !strings.Contains(in.hint, "enter ") { // one hint for the keys, never two
		b.WriteString("\n\n" + sDim.Render("enter save · esc cancel"))
	}
	return boxLook{border: cAccent, width: max(m.width-4, 36), padX: 2, padY: 1, margin: 1, from: 1}.draw(b.String())
}

func (m *model) save() tea.Cmd {
	if err := m.o.Settings.Save(); err != nil {
		return m.say("Could not save: "+err.Error(), "error")
	}
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// settingsSection is one group of the settings screen's rows.
type settingsSection struct {
	name  string
	items []pickItem
}

// settingsSections are the settings screen's rows by group, the key of
// each row's own picker as its value: the terminal's screen and Kyro
// Desktop's Settings window show the same rows (desktop_state.go).
func (m *model) settingsSections() []settingsSection {
	s := m.o.Settings
	sub := "same as main"
	if s.SubagentModel.Model != "" {
		sub = s.SubagentModel.String()
	}
	vision := "automatic (a model on your servers that reads images)"
	if s.VisionModel.Model != "" {
		vision = s.VisionModel.String()
	}
	ctxLimit := "all the server reports"
	if s.ContextLimit > 0 {
		ctxLimit = fmt.Sprintf("at most %dk tokens", s.ContextLimit/1000)
	}
	exa := "not needed: only the fallback"
	if k := config.GetKey(s.ExaKeyName, "EXA_API_KEY"); k != "" {
		exa = "key " + config.Mask(k)
	}
	searxng := "none: not needed with a Kyro console"
	if env := strings.TrimSpace(os.Getenv("KYRO_SEARXNG_URL")); env != "" {
		searxng = cutTo(env, 50, "…") + " (KYRO_SEARXNG_URL)"
	} else if u := strings.TrimSpace(s.SearxngURL); u != "" {
		searxng = cutTo(u, 50, "…")
	}
	statusLine := "off"
	if c := strings.TrimSpace(s.StatusCommand); c != "" {
		statusLine = cutTo(c, 40, "…")
	}
	// An empty field says what applies: the model in use, or the effort
	// this session sends, else the one the server picks.
	mainModel := s.Model.String()
	if mainModel == "" {
		mainModel = "none chosen"
		if m.a != nil && m.a.HasModel() {
			mm := m.a.Model()
			mainModel = mm.Info.ID + " (not saved)"
			if mm.Provider != "" {
				mainModel = mm.Provider + "/" + mainModel
			}
		}
	}
	// The level this session sends (--effort, /effort) when none is saved,
	// else "default" with the model's own, where its server says which.
	effort := s.Effort
	if effort == "" || effort == provider.DefaultEffort {
		effort = provider.DefaultEffort
		if m.a != nil {
			if e := m.a.EffortActive(); e != "" {
				effort = e + " (not saved)"
			} else {
				effort = m.a.EffortShown()
			}
		}
	}
	modelRows := []pickItem{
		{"Model", mainModel, "model"},
		{"Vision model", vision, "vision"},
		{"Subagent model", sub, "submodel"},
		{"Subagents at once", m.agentsRow(), "agents"},
		{"Reasoning effort", effort, "effort"},
	}
	// The switches the model's server offers it now, kept for that server.
	if _, on, ok := m.a.Toggle("ultracode"); ok {
		modelRows = append(modelRows, pickItem{"Ultracode", map[bool]string{true: "on: extra passes, slower and smarter", false: "off"}[on], "ultracode"})
	}
	if _, on, ok := m.a.Toggle("filters"); ok {
		modelRows = append(modelRows, pickItem{"Filter", map[bool]string{true: "on", false: "off: the replies are uncensored"}[on], "filters"})
	}
	modelRows = append(modelRows, pickItem{"Context window", ctxLimit, "ctxlimit"})
	rules := len(s.Permissions.Allow) + len(s.Permissions.Ask) + len(s.Permissions.Deny)
	pr := config.ProjectRules(m.o.Root)
	prn := len(pr.Allow) + len(pr.Ask) + len(pr.Deny)
	return []settingsSection{
		{"Model", modelRows},
		{"Behaviour", []pickItem{
			{"Default mode", modeLabel(s.Mode), "mode"},
			{"Thinking", map[string]string{"": "collapsed", "collapsed": "collapsed", "full": "full", "hidden": "hidden"}[s.ShowThinking], "thinking"},
			{"Alerts", map[string]string{"": "bell and notification", "on": "bell and notification", "bell": "bell only", "off": "off"}[s.Alerts], "alerts"},
			{"Compact when idle", idleCompactText(s), "idlecompact"},
			{"Format after edits", map[bool]string{true: "on: the project's formatter after each edit", false: "off"}[s.FormatAfterEdit], "format"},
			{"Review plans before approval", map[bool]string{true: "on: a fresh reviewer reads each plan first", false: "off"}[s.PlanReview], "planreview"},
			{"Locked checklist for big tasks", map[bool]string{true: "on: listed with the plan, each item proven", false: "off"}[s.Checklist != "off"], "checklist"},
			{"Open bench results in the browser", map[bool]string{true: "on: what a bench made, then its report", false: "off: the card gives the paths"}[s.OpenBenchResults()], "benchopen"},
			{"Wait for a silent server", fmt.Sprintf("%d min", s.IdleTimeoutSec/60), "idle"},
			{"Updates", map[string]string{"": "tell me", "notify": "tell me", "auto": "install automatically", "off": "off"}[s.Updates] + heldText(), "updates"},
		}},
		{"Screen", []pickItem{
			{"Screen layout", map[bool]string{true: "full window: header, conversation, input", false: "classic: the terminal's own scrollback"}[s.Screen != "classic"], "screen"},
			{"Theme", activeTheme, "theme"},
			{"Colours", colourWords[m.colourChoice()], "colours"},
			{"Status line", statusLine, "statusline"},
			{"Pictures in the conversation", picturesText(s, m.pics), "pictures"},
			{"Motion", motionWords[s.Motion == "reduced"], "motion"},
		}},
		{"Connections", []pickItem{
			{"Servers and keys", fmt.Sprintf("%d server%s", len(s.Providers), map[bool]string{true: "", false: "s"}[len(s.Providers) == 1]), "servers"},
			{"Web search key (Exa)", exa, "exa"},
			{"SearXNG address (optional)", searxng, "searxng"},
			{"MCP servers", fmt.Sprintf("%d connected · turn on or off, reconnect, sign in", m.mcpCount()), "mcp"},
			{"Skills", m.skillsRowLine(), "skills"},
			{"Other apps' skill folders", fmt.Sprintf("%d · add or remove, or use another app's", len(s.OtherSkills)), "otherskills"},
			{"Hooks", fmt.Sprintf("%d · view only", m.hookCount()), "hooks"},
			{"Plugins", fmt.Sprintf("%d · turn on or off, their programs too", len(m.pluginList())), "plugins"},
		}},
		{"Memory", []pickItem{
			{"Memory", m.memorySwitchLine(false), "memory"},
			{"Automatic saving", m.memorySwitchLine(true), "memoryauto"},
			{"Notes", m.memoryCountsLine() + " · search, add, change or delete", "memorynotes"},
		}},
		{"Safety", []pickItem{
			{"Permission rules", fmt.Sprintf("%d yours · %d this project", rules, prn), "rules"},
			{"Trusted folders", fmt.Sprintf("%d", len(config.TrustedFolders())), "trusted"},
			{"Disaster block in Bypass mode", map[bool]string{true: "off (dangerous)", false: "on"}[s.AllowDisasters], "disasters"},
			{"Sandbox", sandboxText(s), "sandbox"},
		}},
	}
}

// cmdConfig opens the settings screen.
func (m *model) cmdConfig() tea.Cmd {
	sections := m.settingsSections()
	var items []pickItem
	groups := map[int]string{}
	for _, sec := range sections {
		groups[len(items)] = sec.name
		items = append(items, sec.items...)
	}
	m.pick = &picker{title: "Settings", items: items, groups: groups, onPick: func(it pickItem) tea.Cmd {
		m.bx.settingsKey = it.Value.(string) // back() opens Settings on this row again
		return m.configItem(it.Value.(string))
	}}
	for i, it := range items {
		if it.Value == m.bx.settingsKey {
			m.pick.sel = i
		}
	}
	return nil
}

// motionWords says what each Motion choice does.
var motionWords = map[bool]string{false: "full: the logo and Bypass move", true: "reduced: everything stays still"}

// colourWords names each Colours choice.
var colourWords = map[string]string{"auto": "auto: as the terminal reports it", "truecolor": "true colour", "256": "256 colours"}

// colourChoice and backgroundChoice are the saved Colours and Background
// choices: "auto" until one is made.
func (m *model) colourChoice() string {
	if m.o.Settings == nil || m.o.Settings.Colours == "" {
		return "auto"
	}
	return m.o.Settings.Colours
}

func (m *model) backgroundChoice() string {
	if m.o.Settings == nil || m.o.Settings.Background == "" {
		return "auto"
	}
	return m.o.Settings.Background
}

// savedChoice is a choice as the settings file keeps it: auto, the
// default, as nothing.
func savedChoice(v string) string {
	if v == "auto" {
		return ""
	}
	return v
}

func (m *model) back() tea.Cmd { return m.cmdConfig() }

func (m *model) configItem(key string) tea.Cmd {
	s := m.o.Settings
	switch key {
	case "mode":
		// Bypass is never a default: it is for one session, chosen with
		// Shift+Tab or /mode bypass.
		m.pick = &picker{title: "Default mode", items: []pickItem{
			{"Ask", "reads freely; asks before every edit and any command that can change something", "ask"}, {"Auto", "asks only before deleting, pushing, stopping, system changes", "auto"},
		}, note: "Bypass is for one session at a time: Shift+Tab or /mode bypass.", onPick: func(it pickItem) tea.Cmd {
			// The same as /mode: used now and saved as the default.
			s.Mode = it.Value.(string)
			cmds := []tea.Cmd{m.cmdMode(s.Mode), m.back()}
			if m.o.SaveMode == nil {
				cmds = append(cmds, m.save())
			}
			return tea.Batch(cmds...)
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Label == modeLabel(s.Mode) })
	case "model":
		m.fromSettings = true
		return m.modelPicker("", true)
	case "vision":
		m.fromSettings = true
		return m.modelPicker("vision", true)
	case "agents":
		return m.agentsPicker()
	case "submodel":
		m.fromSettings = true
		return m.subModelPicker()
	case "effort":
		return m.effortPicker(true)
	case "ultracode", "filters":
		c, on, ok := m.a.Toggle(key)
		if !ok {
			return tea.Batch(m.say(switchNames[key]+" is not available for "+m.modelName()+".", "info"), m.back())
		}
		title := switchNames[key] + " for " + m.modelName()
		if d := strings.TrimSpace(drawableLine(c.Description)); d != "" {
			title += " · " + d
		}
		words := map[string][2]string{"ultracode": {"extra passes, slower and smarter", "the usual passes"}, "filters": {"the model's filter applies", "the replies are uncensored"}}[key]
		m.pick = &picker{title: title, items: []pickItem{
			{"On", words[0], true}, {"Off", words[1], false},
		}, onPick: func(it pickItem) tea.Cmd {
			v := it.Value.(bool)
			if v == on {
				return m.back()
			}
			return tea.Batch(m.setSwitch(key, v), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == on })
	case "thinking":
		m.pick = &picker{title: "How to show the model's thinking", items: []pickItem{
			{"Collapsed", "one line; ctrl+t shows it, live and in full, and hides it again", "collapsed"},
			{"Full", "all of it, dimmed, above the answer", "full"},
			{"Hidden", "only the answer", "hidden"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.ShowThinking = it.Value.(string)
			return tea.Batch(m.save(), m.say("Thinking: "+s.ShowThinking, "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool {
			return it.Value == s.ShowThinking || s.ShowThinking == "" && it.Value == "collapsed"
		})
	case "pictures":
		m.picturesSetting()
	case "motion":
		m.pick = &picker{title: "Motion on the screen", items: []pickItem{
			{"Full", "the logo's opening, its light and Bypass's border move", ""},
			{"Reduced", "everything stays still; NO_COLOR and dumb terminals always are", "reduced"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.Motion = it.Value.(string)
			setMotion(s.Motion)
			m.dirty()
			m.fv.headAt = time.Time{}
			return tea.Batch(m.save(), m.say("Motion: "+motionWords[s.Motion == "reduced"], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool {
			return it.Value == map[bool]string{true: "reduced", false: ""}[s.Motion == "reduced"]
		})
	case "alerts":
		m.pick = &picker{title: "When Kyro needs you or long work ends", items: []pickItem{
			{"Bell and notification", "the terminal bell and a desktop notification, when you are not looking", "on"},
			{"Bell only", "the terminal bell", "bell"},
			{"Off", "nothing", "off"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.Alerts = it.Value.(string)
			return tea.Batch(m.save(), m.say("Alerts: "+map[string]string{"on": "bell and notification", "bell": "bell only", "off": "off"}[s.Alerts], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.Alerts || s.Alerts == "" && it.Value == "on" })
	case "screen":
		m.pick = &picker{title: "Screen layout", items: []pickItem{
			{"Full window", "Kyro fills the window: the header stays at the top, the conversation scrolls in the middle (wheel, PgUp, PgDn), the input stays at the bottom", "full"},
			{"Classic", "the conversation goes into the terminal's own scrollback; select and scroll it as any other output", "classic"},
		}, onPick: func(it pickItem) tea.Cmd {
			v := it.Value.(string)
			if v == "full" {
				s.Screen = ""
			} else {
				s.Screen = v
			}
			return tea.Batch(m.save(), m.setLayout(v == "full"), m.say("Screen layout: "+map[bool]string{true: "full window", false: "classic"}[v == "full"], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool {
			return it.Value == map[bool]string{true: "classic", false: "full"}[s.Screen == "classic"]
		})
	case "theme":
		return m.themePicker()
	case "colours":
		m.pick = &picker{title: "Colours Kyro draws with", items: []pickItem{
			{"Auto", "as the terminal reports it", "auto"},
			{"True colour", "every colour exactly; most terminals show it", "truecolor"},
			{"256 colours", "the nearest of 256, for terminals that show no more (Terminal.app, many SSH sessions)", "256"},
		}, onPick: func(it pickItem) tea.Cmd {
			v := it.Value.(string)
			s.Colours = savedChoice(v)
			setColourMode(v)
			m.restyle()
			return tea.Batch(m.save(), m.say("Colours: "+colourWords[v], "ok"), m.reflow(), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == m.colourChoice() })
	case "statusline":
		m.input = &inputState{label: "Status line command",
			hint: "A shell command run in this folder every 10 s; the first line it prints shows on the right of the status line. Leave empty to turn it off.",
			text: drawableLine(s.StatusCommand),
			onSubmit: func(v string) tea.Cmd {
				s.StatusCommand = v
				msg := "Status line: " + v
				if v == "" {
					msg = "Status line command cleared."
				}
				return tea.Batch(m.save(), m.say(msg, "ok"), m.statusStart(), m.back())
			}}
	case "ctxlimit":
		reported := 0
		if m.a.HasModel() {
			reported = m.a.Model().Info.Context
		}
		all := "all the server reports"
		if reported > 0 {
			all = fmt.Sprintf("all %dk the server reports", reported/1000)
		}
		items := []pickItem{{"All of it", all, 0}}
		for _, n := range []int{32000, 64000, 128000, 256000} { // round figures, as the status bar shows them
			if reported == 0 || n < reported {
				items = append(items, pickItem{fmt.Sprintf("%dk", n/1000), "compacts sooner; shorter prompts are faster on local hardware", n})
			}
		}
		m.pick = &picker{title: "Context window Kyro uses", items: items, onPick: func(it pickItem) tea.Cmd {
			s.ContextLimit = it.Value.(int)
			m.a.SetContextLimit(s.ContextLimit)
			msg := "Context window: all the server reports."
			if s.ContextLimit > 0 {
				msg = fmt.Sprintf("Context window: at most %dk tokens.", s.ContextLimit/1000)
			}
			return tea.Batch(m.save(), m.say(msg, "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.ContextLimit })
	case "idle":
		var items []pickItem
		for _, n := range []int{2, 3, 5, 10, 20, 30} {
			items = append(items, pickItem{fmt.Sprintf("%d min", n), map[bool]string{true: "default", false: ""}[n == 3], n})
		}
		m.pick = &picker{title: "How long to wait when the server sends nothing (long reasoning keeps the line busy)", items: items, onPick: func(it pickItem) tea.Cmd {
			s.IdleTimeoutSec = it.Value.(int) * 60
			m.a.Model().Client.IdleTimeout = time.Duration(s.IdleTimeoutSec) * time.Second
			return tea.Batch(m.save(), m.say(fmt.Sprintf("Waiting up to %d min for a silent server.", s.IdleTimeoutSec/60), "ok"), m.back())
		}}
		waitMin := s.IdleTimeoutSec / 60
		if s.IdleTimeoutSec == 0 {
			waitMin = 3 // not set: the default
		}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == waitMin })
	case "idlecompact":
		return m.configIdleCompact()
	case "format":
		m.pick = &picker{title: "Format each file Kyro writes with the project's formatter", items: []pickItem{
			{"On", "gofmt, ruff or black, prettier or biome, rustfmt, clang-format, shfmt and more, when installed", true},
			{"Off", "files stay exactly as the model wrote them", false},
		}, onPick: func(it pickItem) tea.Cmd {
			s.FormatAfterEdit = it.Value.(bool)
			m.a.SetFormat(s.FormatAfterEdit, s.Formatters)
			return tea.Batch(m.save(), m.say("Format after edits: "+map[bool]string{true: "on", false: "off"}[s.FormatAfterEdit], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.FormatAfterEdit })
	case "planreview":
		m.pick = &picker{title: "Review each plan before you are asked to approve it", items: []pickItem{
			{"On", "a fresh reviewer reads the plan against the code first; takes a few minutes", true},
			{"Off", "you read the plan yourself; say \"review it\" for a second opinion", false},
		}, onPick: func(it pickItem) tea.Cmd {
			s.PlanReview = it.Value.(bool)
			m.a.SetPlanReview(s.PlanReview)
			return tea.Batch(m.save(), m.say("Review plans before approval: "+map[bool]string{true: "on", false: "off"}[s.PlanReview], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.PlanReview })
	case "checklist":
		m.pick = &picker{title: "Locked checklist for big tasks", items: []pickItem{
			{"On", "a big build, setup or fix gets a list with its plan of everything it needs; Kyro calls it done only when each item is proven", true},
			{"Off", "no new lists; one already locked stays until it is done or /checklist off drops it", false},
		}, onPick: func(it pickItem) tea.Cmd {
			on := it.Value.(bool)
			s.Checklist = map[bool]string{true: "", false: "off"}[on]
			m.a.SetChecklist(on)
			return tea.Batch(m.save(), m.say("Locked checklist for big tasks: "+map[bool]string{true: "on", false: "off"}[on], "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == (s.Checklist != "off") })
	case "benchopen":
		m.pick = &picker{title: "Open bench results in the browser", items: []pickItem{
			{"On", "once a bench is judged: what it made (a page, a server Kyro starts, or the folder), then its report in a second tab", true},
			{"Off", "nothing opens; the result card gives the paths", false},
		}, onPick: func(it pickItem) tea.Cmd {
			on := it.Value.(bool)
			s.BenchOpen = &on
			return tea.Batch(m.save(), m.say("Open bench results in the browser: "+onOff(on), "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.OpenBenchResults() })
	case "servers":
		return m.configServers()
	case "mcp":
		return m.mcpPick()
	case "skills":
		return m.skillsPicker(0)
	case "otherskills":
		return m.skillsFolders()
	case "memory", "memoryauto":
		return tea.Sequence(m.memorySwitch(key == "memoryauto"), m.back())
	case "memorynotes":
		return m.cmdMemory()
	case "hooks":
		return m.extView(key)
	case "plugins":
		return m.configPlugins()
	case "exa":
		m.input = &inputState{label: "Exa API key (optional)", hint: "Web search goes through your Kyro console's free search (or the SearXNG address) first; Exa is only the fallback. Leave empty to use Exa's free access. The key goes to " + config.KeyStore() + ".", mask: true,
			onSubmit: func(v string) tea.Cmd {
				if v == "" {
					if s.ExaKeyName != "" {
						config.DeleteKey(s.ExaKeyName)
					}
					s.ExaKeyName = ""
					return tea.Batch(m.save(), m.say("Using Exa's free access (applies from the next start).", "ok"))
				}
				if err := config.SetKey("exa", v); err != nil {
					return m.say("Could not store the key: "+err.Error(), "error")
				}
				s.ExaKeyName = "exa"
				return tea.Batch(m.save(), m.say("Exa key saved (applies from the next start).", "ok"))
			}}
	case "searxng":
		wins := ""
		if env := strings.TrimSpace(os.Getenv("KYRO_SEARXNG_URL")); env != "" {
			wins = " KYRO_SEARXNG_URL (" + cutTo(env, 50, "…") + ") is set and wins over it."
		}
		m.input = &inputState{label: "SearXNG address (optional)", text: strings.TrimSpace(s.SearxngURL), offered: strings.TrimSpace(s.SearxngURL) != "",
			hint: "A SearXNG with its JSON format on, e.g. http://192.168.1.20:8888: searched when the Kyro console does not answer, before Exa. Leave empty for none." + wins,
			onSubmit: func(v string) tea.Cmd {
				if v == "" {
					s.SearxngURL = ""
					return tea.Batch(m.save(), m.say("No SearXNG address: searches go to the Kyro console, then Exa."+wins, "ok"))
				}
				u, err := searxngAddress(v)
				if err != nil {
					return m.say(err.Error(), "error")
				}
				s.SearxngURL = u
				return tea.Batch(m.save(), m.say("SearXNG address saved: "+u+" (searches use it within a minute)."+wins, "ok"))
			}}
	case "rules":
		return m.configRules()
	case "trusted":
		var items []pickItem
		for _, f := range config.TrustedFolders() {
			items = append(items, pickItem{f, "enter to stop trusting it", f})
		}
		if len(items) == 0 {
			return m.say("No trusted folders.", "info")
		}
		m.pick = &picker{title: "Trusted folders", items: items, onPick: func(it pickItem) tea.Cmd {
			config.Untrust(it.Value.(string))
			return tea.Batch(m.say("No longer trusted: "+it.Value.(string)+". Kyro asks again next time it starts there.", "ok"), m.back())
		}}
	case "updates":
		m.pick = &picker{title: "When a new version of Kyro is out", items: []pickItem{
			{"Tell me", "a chip and a line when a new version is out; checked at start and every 2 hours", "notify"},
			{"Install automatically", "downloaded, checked and installed in the background; restart Kyro to use it", "auto"},
			{"Off", "never check", "off"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.Updates = it.Value.(string)
			if s.Updates == "off" {
				m.upd.st = UpdateState{}
				return tea.Batch(m.save(), m.say("Updates: "+it.Label, "ok"), m.back())
			}
			if held := heldText(); held != "" {
				return tea.Batch(m.save(), m.say("Updates: "+it.Label+held+".", "ok"), m.back())
			}
			// Checked at once: what the last look found, or GitHub when
			// that is over an hour old.
			return tea.Batch(m.save(), m.say("Updates: "+it.Label, "ok"), m.back(), m.updateCheck(true))
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.Updates || s.Updates == "" && it.Value == "notify" })
	case "disasters":
		m.pick = &picker{title: "Block disasters (rm -rf /, wiping a disk) even in Bypass mode?", items: []pickItem{
			{"On", "recommended", false}, {"Off", "Bypass can do anything, even destroy the system", true},
		}, onPick: func(it pickItem) tea.Cmd {
			s.AllowDisasters = it.Value.(bool)
			return tea.Batch(m.save(), m.say("Disaster block: "+map[bool]string{true: "off", false: "on"}[s.AllowDisasters]+" (applies from the next start).", map[bool]string{true: "warn", false: "ok"}[s.AllowDisasters]), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.AllowDisasters })
	case "sandbox":
		_, can := sandbox.Status(s.SandboxOn())
		m.pick = &picker{title: "Have the system hold the commands Kyro runs to the project?", items: []pickItem{
			{"Off", "the permission checks alone judge commands", "off"},
			{"On", "commands write only to the project, temp folders and build caches", "on"},
			{"Extra folders", cmp.Or(strings.Join(s.SandboxWrite, ", "), "none: more folders commands may write to"), "folders"},
		}, note: can, wrap: true, onPick: func(it pickItem) tea.Cmd {
			if it.Value == "folders" {
				m.input = m.sandboxFolders()
				return nil
			}
			s.Sandbox = it.Value.(string)
			kind := "ok"
			if s.SandboxOn() && !sandbox.Check().Works {
				kind = "warn"
			}
			_, line := sandbox.Status(s.SandboxOn())
			return tea.Batch(m.save(), m.say(strings.TrimSuffix(capitalise(line), ".")+" (applies from the next start).", kind), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == map[bool]string{true: "on", false: "off"}[s.SandboxOn()] })
	}
	return nil
}

// searxngAddress is a SearXNG's address as the settings keep it: an http
// or https URL with a host and no query, without a trailing slash.
func searxngAddress(v string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("Not a SearXNG address: give an http or https address, e.g. http://192.168.1.20:8888.")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("Give the SearXNG's address alone, with no query, #part or user name: %s.", cutTo(u.Scheme+"://"+u.Host+u.Path, 60, "…"))
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/"), nil
}

// sandboxText is the Sandbox row's value.
func sandboxText(s *config.Settings) string {
	switch {
	case !s.SandboxOn():
		return "off"
	case !sandbox.Check().Works:
		return "on, but nothing is enforced on this computer"
	case len(s.SandboxWrite) > 0:
		return "on · " + plural(len(s.SandboxWrite), "extra folder")
	}
	return "on"
}

// sandboxFolders asks for the folders sandboxed commands may write to
// beside the usual ones.
func (m *model) sandboxFolders() *inputState {
	s := m.o.Settings
	return &inputState{label: "Extra folders for the sandbox",
		hint: "Whole paths (~ is your home folder), with commas between them. Kyro's own files and ssh keys stay shut. Leave empty for none.",
		text: drawableLine(strings.Join(s.SandboxWrite, ", ")),
		onSubmit: func(v string) tea.Cmd {
			s.SandboxWrite = nil
			for _, f := range strings.Split(v, ",") {
				if f = strings.TrimSpace(f); f != "" {
					s.SandboxWrite = append(s.SandboxWrite, f)
				}
			}
			msg := "Extra folders for the sandbox: " + cmp.Or(strings.Join(s.SandboxWrite, ", "), "none")
			return tea.Batch(m.save(), m.say(msg+" (applies from the next start).", "ok"), m.back())
		}}
}

// themePicker lists the built-in themes and the user's own; the chosen one
// applies at once, the screen redraws, and it is saved.
func (m *model) themePicker() tea.Cmd {
	s := m.o.Settings
	themes := listThemes()
	items := make([]pickItem, 0, len(themes)+1)
	for _, t := range themes {
		items = append(items, pickItem{t.Name, t.Description, t.Name})
	}
	items = append(items, pickItem{"Background", m.backgroundChoice() + ": " + backgroundWords[m.backgroundChoice()], backgroundRow{}})
	dir := themesDir()
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(dir, home+string(os.PathSeparator)) {
		dir = "~" + dir[len(home):]
	}
	m.pick = &picker{title: "Theme (your own: " + drawableLine(dir) + "/<name>.json)", items: items, groups: map[int]string{0: "Themes", len(themes): "Terminal"}, onPick: func(it pickItem) tea.Cmd {
		if _, ok := it.Value.(backgroundRow); ok {
			return m.backgroundPicker()
		}
		name := it.Value.(string)
		if err := setTheme(name); err != nil {
			return m.say(err.Error(), "error")
		}
		m.restyle()
		s.Theme = name
		return tea.Batch(m.save(), m.say("Theme: "+name, "ok"), m.reflow(), m.back())
	}}
	m.pick.markCurrent(func(it pickItem) bool { return it.Value == activeTheme })
	return nil
}

// backgroundRow is the theme picker's row for the terminal's background.
type backgroundRow struct{}

// backgroundWords says what each Background choice does.
var backgroundWords = map[string]string{
	"auto":  "as the terminal reports it; dark when it does not answer (always on Windows)",
	"dark":  "light text on a dark background",
	"light": "dark text on a light background",
}

// backgroundPicker sets whether the terminal's background is dark or light,
// for terminals that do not say (Windows, slow SSH, some tmux builds).
func (m *model) backgroundPicker() tea.Cmd {
	m.pick = &picker{title: "The terminal's background", items: []pickItem{
		{"Auto", backgroundWords["auto"], "auto"},
		{"Dark", backgroundWords["dark"], "dark"},
		{"Light", backgroundWords["light"], "light"},
	}, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.(string)
		m.o.Settings.Background = savedChoice(v)
		setBackground(v)
		m.restyle()
		return tea.Batch(m.save(), m.say("Background: "+v, "ok"), m.reflow(), m.back())
	}}
	m.pick.markCurrent(func(it pickItem) bool { return it.Value == m.backgroundChoice() })
	return nil
}

// restyle gives the parts that keep their own copy of a style the current
// theme's.
func (m *model) restyle() {
	m.ta.FocusedStyle.Placeholder = sDim
	m.ta.BlurredStyle.Placeholder = sDim
	m.bx.place = "" // the empty message's view kept between frames (taView) was drawn with the old style
}

func (m *model) configServers() tea.Cmd {
	s := m.o.Settings
	items := []pickItem{}
	for _, p := range s.Providers {
		acct := "no key"
		if k, held := p.Key(); k != "" {
			acct = "key " + config.Mask(k)
		} else if held != "" {
			acct = "no key: $" + held + " is not sent in plain text here"
		}
		if st := signin.Status(p.Name); st != "" && p.Preset == kyroPreset && p.KeyName == "" && p.KeyEnv == "" {
			acct = st
		}
		items = append(items, pickItem{p.Name, p.BaseURL + " · " + acct, p.Name})
	}
	items = append(items, pickItem{"Add a server", "Kyro, a cloud provider, an open-source server or any address", ""})
	m.pick = &picker{title: "Servers and keys", items: items, onPick: func(it pickItem) tea.Cmd {
		name := it.Value.(string)
		if name == "" {
			return m.addServer()
		}
		p, _ := s.Provider(name)
		acts := []pickItem{
			{"Test the connection", "", "test"}, {"Set or change the key", "", "key"}, {"Change the address", "", "addr"}, {"Remove this server", "", "remove"},
		}
		if p.Preset == kyroPreset {
			acts = kyroActions(p) // sign in with the account, or a key
		}
		m.pick = &picker{title: drawableLine(p.Name) + " · " + drawableLine(p.BaseURL), items: acts, labelMax: 46, onPick: func(act pickItem) tea.Cmd {
			switch act.Value.(string) {
			case "test":
				return m.cmdConnect()
			case "signin", "usekey", "signout":
				return m.kyroAction(act.Value.(string), p)
			case "key":
				m.input = &inputState{label: "Key for " + p.Name, hint: "Leave empty for none. Stored in " + config.KeyStore() + ".", mask: true, onSubmit: func(v string) tea.Cmd {
					if v == "" {
						config.DeleteKey(p.Name)
						p.KeyName = ""
					} else if err := config.SetKey(p.Name, v); err != nil {
						return m.say("Could not store the key: "+err.Error(), "error")
					} else {
						p.KeyName = p.Name
					}
					s.UpsertProvider(p)
					return tea.Batch(m.save(), m.say("Key saved for "+p.Name+" (applies from the next start).", "ok"))
				}}
			case "addr":
				m.input = &inputState{label: "Address for " + p.Name, hint: "An IP and port (192.168.1.20:8080) or a URL; /v1 is added when there is no path.", text: drawableLine(p.BaseURL), onSubmit: func(v string) tea.Cmd {
					pre, _ := provider.PresetByID(p.Preset)
					base := provider.NormaliseAddress(v, pre.Port)
					if base == "" {
						return nil
					}
					was := p.BaseURL
					p.BaseURL = provider.SecureAddress(base)
					// The kind is worked out again from the new address: a
					// server moved off api.anthropic.com is no longer reached
					// through Anthropic's API, nor one moved onto it through
					// the OpenAI-compatible one.
					p.Preset, p.Kind = provider.ServerAt(p.Preset, p.BaseURL)
					// What belonged to the old address goes with it: the old
					// preset's key variable once the server is another kind,
					// and the stored key once it is on another host. Neither
					// is sent where it was never meant to go.
					said := p.Name + " now points at " + p.BaseURL + " (applies from the next start)."
					dropped := false
					if p.Preset != pre.ID && p.KeyEnv != "" && p.KeyEnv == pre.KeyEnv {
						p.KeyEnv, dropped = "", true
					}
					if p.KeyName != "" && !sameHost(was, p.BaseURL) {
						config.DeleteKey(p.KeyName)
						p.KeyName, dropped = "", true
					}
					if dropped {
						said += " The key it had is not sent to the new address; set one under \"Set or change the key\"."
					}
					var tell tea.Cmd
					if !signin.SameConsole(was, p.BaseURL) {
						t, err := signin.Drop(p.Name)
						if t != nil {
							said += " The Kyro sign-in it had is not sent to the new address; sign in again."
							tell = tellConsole(t)
						}
						if err != nil {
							said += " " + err.Error()
						}
					}
					s.UpsertProvider(p)
					return tea.Batch(m.save(), m.say(said, "ok"), tell)
				}}
			case "remove":
				return m.askRemoveServer(p)
			}
			return nil
		}}
		return nil
	}}
	return nil
}

func (m *model) addServer() tea.Cmd {
	m.pick = m.connectPicker()
	return nil
}

// sameHost reports whether two addresses are on the same host, whatever
// their scheme, port or path.
func sameHost(a, b string) bool {
	ua, err1 := url.Parse(strings.TrimSpace(a))
	ub, err2 := url.Parse(strings.TrimSpace(b))
	return err1 == nil && err2 == nil && ua.Hostname() != "" && strings.EqualFold(ua.Hostname(), ub.Hostname())
}

func hostName(base string) string {
	h := strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")
	h = strings.Split(h, "/")[0]
	h = strings.Split(h, ":")[0]
	if net.ParseIP(h) != nil || h == "localhost" {
		return "server"
	}
	if parts := strings.Split(h, "."); len(parts) > 0 && parts[0] != "" {
		if parts[0] == "api" && len(parts) > 1 {
			return parts[1]
		}
		return parts[0]
	}
	return "server"
}

func (m *model) configRules() tea.Cmd {
	s := m.o.Settings
	var items []pickItem
	add := func(kind, scope string, list []string) {
		for _, r := range list {
			items = append(items, pickItem{permission.Describe(r), kind + " · " + scope + " · enter to remove", [3]string{kind, scope, r}})
		}
	}
	add("allow", "yours", s.Permissions.Allow)
	add("ask", "yours", s.Permissions.Ask)
	add("deny", "yours", s.Permissions.Deny)
	pr := config.ProjectRules(m.o.Root)
	add("allow", "this project", pr.Allow)
	add("ask", "this project", pr.Ask)
	add("deny", "this project", pr.Deny)
	if len(items) == 0 {
		where := "in a permission box"
		if m.desk != nil {
			where = "on a permission card" // Kyro Desktop's word for it
		}
		return m.say("No saved rules. Answering \"don't ask again\" "+where+" saves one for this project.", "info")
	}
	m.pick = &picker{title: "Permission rules", items: items, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.([3]string)
		if v[1] == "yours" {
			drop := func(l []string) []string {
				var out []string
				for _, x := range l {
					if x != v[2] {
						out = append(out, x)
					}
				}
				return out
			}
			s.Permissions.Allow, s.Permissions.Ask, s.Permissions.Deny = drop(s.Permissions.Allow), drop(s.Permissions.Ask), drop(s.Permissions.Deny)
			m.a.DropRule(v[2])
			return tea.Batch(m.save(), m.say("Removed the rule for "+permission.Describe(v[2])+".", "ok"))
		}
		if err := config.RemoveProjectRule(m.o.Root, v[2]); err != nil {
			return m.say("Could not remove it: "+err.Error(), "error")
		}
		m.a.DropRule(v[2])
		return m.say("Removed the project rule for "+permission.Describe(v[2])+".", "ok")
	}}
	return nil
}

// afterSettingsPick goes back to /settings when the pick was opened from it.
func (m *model) afterSettingsPick(c tea.Cmd) tea.Cmd {
	if !m.fromSettings {
		return c
	}
	m.fromSettings = false
	return tea.Batch(c, m.back())
}

// pickRefused ends a pick that came to nothing, with c saying why: the
// screen stays in the conversation, and a pick opened from /settings no
// longer goes back there, so a later one does not.
func (m *model) pickRefused(c tea.Cmd) tea.Cmd {
	m.fromSettings = false
	return c
}

// modeLabel names a saved mode as the screen does: Ask or Auto. Bypass is
// never a default, so a mode of bypass on file reads as Ask, as a new start
// loads it.
func modeLabel(saved string) string {
	if strings.EqualFold(strings.TrimSpace(saved), "auto") {
		return "Auto"
	}
	return "Ask"
}
