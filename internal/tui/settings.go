package tui

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Every setting can be changed here; nobody has to open a settings file.

// funcMsg runs a change on the screen state from a background result.
type funcMsg func(m *model) tea.Cmd

// inputState is a one-line text question (server address, key, number…).
// Its text is kept as it is drawn (drawableLine): a memory, a session's
// title or what is pasted may hold escape sequences and control
// characters, and what is saved is what was shown.
type inputState struct {
	label, hint string
	text        string
	mask        bool
	onSubmit    func(string) tea.Cmd
}

func (m *model) keyInput(msg tea.KeyMsg) tea.Cmd {
	in := m.input
	switch msg.Type {
	case tea.KeyEnter:
		m.input = nil
		return in.onSubmit(strings.TrimSpace(in.text))
	case tea.KeyEsc, tea.KeyCtrlC:
		m.input = nil
		return m.say("Cancelled.", "info")
	case tea.KeyBackspace:
		if r := []rune(in.text); len(r) > 0 {
			in.text = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		in.text += drawableLine(string(msg.Runes))
	}
	return nil
}

func (m *model) viewInput() string {
	in := m.input
	shown := drawableLine(in.text)
	if in.mask {
		shown = strings.Repeat("•", len([]rune(shown)))
	}
	var b strings.Builder
	b.WriteString(sBold.Render(drawable(in.label)) + "\n")
	if in.hint != "" {
		b.WriteString(sDim.Render(drawable(in.hint)) + "\n")
	}
	b.WriteString("\n" + sAccent.Render("› ") + shown + "█\n\n" + sDim.Render("enter save · esc cancel"))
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

// cmdConfig opens the settings screen.
func (m *model) cmdConfig() tea.Cmd {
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
	exa := "free, no key"
	if k := config.GetKey(s.ExaKeyName, "EXA_API_KEY"); k != "" {
		exa = "key " + config.Mask(k)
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
	// else the model's own.
	effort := s.Effort
	if effort == "" {
		effort = "the model's default"
		if m.a != nil {
			if e := m.a.EffortActive(); e != "" {
				effort = e + " (not saved)"
			} else if d := m.a.DefaultEffort(); d != "" {
				effort += " (" + d + ")"
			}
		}
	}
	modelRows := []pickItem{
		{"Model", mainModel, "model"},
		{"Vision model", vision, "vision"},
		{"Subagent model", sub, "submodel"},
		{"Subagents at once", fmt.Sprintf("%d (beside the main agent)", s.Subagents()), "agents"},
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
	sections := []struct {
		name  string
		items []pickItem
	}{
		{"Model", modelRows},
		{"Behaviour", []pickItem{
			{"Default mode", modeLabel(s.Mode), "mode"},
			{"Thinking", map[string]string{"": "collapsed", "collapsed": "collapsed", "full": "full", "hidden": "hidden"}[s.ShowThinking], "thinking"},
			{"Alerts", map[string]string{"": "bell and notification", "on": "bell and notification", "bell": "bell only", "off": "off"}[s.Alerts], "alerts"},
			{"Compact when idle", idleCompactText(s), "idlecompact"},
			{"Format after edits", map[bool]string{true: "on: the project's formatter after each edit", false: "off"}[s.FormatAfterEdit], "format"},
			{"Review plans before approval", map[bool]string{true: "on: a fresh reviewer reads each plan first", false: "off"}[s.PlanReview], "planreview"},
			{"Open bench results in the browser", map[bool]string{true: "on: what a bench made, then its report", false: "off: the card gives the paths"}[s.OpenBenchResults()], "benchopen"},
			{"Wait for a silent server", fmt.Sprintf("%d min", s.IdleTimeoutSec/60), "idle"},
			{"Updates", map[string]string{"": "tell me", "notify": "tell me", "auto": "install automatically", "off": "off"}[s.Updates], "updates"},
		}},
		{"Screen", []pickItem{
			{"Screen layout", map[bool]string{true: "full window: header, conversation, input", false: "classic: the terminal's own scrollback"}[s.Screen != "classic"], "screen"},
			{"Theme", activeTheme, "theme"},
			{"Colours", colourWords[m.colourChoice()], "colours"},
			{"Status line", statusLine, "statusline"},
			{"Pictures in the conversation", picturesText(s, m.pics), "pictures"},
		}},
		{"Connections", []pickItem{
			{"Servers and keys", fmt.Sprintf("%d server%s", len(s.Providers), map[bool]string{true: "", false: "s"}[len(s.Providers) == 1]), "servers"},
			{"Web search key (Exa)", exa, "exa"},
			{"MCP servers", fmt.Sprintf("%d connected · view only", m.mcpCount()), "mcp"},
			{"Skills", fmt.Sprintf("%d · view only", m.skillCount()), "skills"},
			{"Hooks", fmt.Sprintf("%d · view only", m.hookCount()), "hooks"},
			{"Plugins", fmt.Sprintf("%d · turn on or off", len(m.pluginList())), "plugins"},
		}},
		{"Safety", []pickItem{
			{"Permission rules", fmt.Sprintf("%d yours · %d this project", rules, prn), "rules"},
			{"Trusted folders", fmt.Sprintf("%d", len(config.TrustedFolders())), "trusted"},
			{"Disaster block in Bypass mode", map[bool]string{true: "off (dangerous)", false: "on"}[s.AllowDisasters], "disasters"},
		}},
	}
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
		m.pick = &picker{title: "Default mode", items: []pickItem{
			{"Ask", "reads freely; asks before every edit and any command that can change something", "ask"}, {"Auto", "asks only before deleting, pushing, stopping, system changes", "auto"},
			{"Bypass", "this session only; commands and edits run unasked", "bypass"},
		}, onPick: func(it pickItem) tea.Cmd {
			// The same as /mode: used now, saved as the default, and
			// Bypass shows its warning.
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
		return m.cmdModel("")
	case "vision":
		m.fromSettings = true
		return m.cmdModel("vision")
	case "agents":
		var items []pickItem
		for n := 0; n <= 4; n++ {
			d := fmt.Sprintf("1 main + %d subagent%s at once", n, map[bool]string{true: "", false: "s"}[n == 1])
			if n == 0 {
				d = "off: the main agent does everything"
			}
			items = append(items, pickItem{fmt.Sprint(n), d, n})
		}
		items = append(items, pickItem{"8", "the most; each one is another request on the server", 8})
		m.pick = &picker{title: "Subagents at once", items: items, sel: min(s.Subagents(), 5), onPick: func(it pickItem) tea.Cmd {
			n := it.Value.(int)
			s.SetSubagents(n)
			m.a.SetSubagents(n)
			return tea.Batch(m.save(), m.say(fmt.Sprintf("Subagents at once: %d", n), "ok"), m.back())
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.Subagents() })
	case "submodel":
		o := m.o
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			choices := o.ListModels(ctx)
			return funcMsg(func(m *model) tea.Cmd {
				items := []pickItem{{"Same as main", "subagents use the main model", nil}}
				for _, c := range choices {
					items = append(items, pickItem{c.Info.ID, c.Provider + " · " + c.Info.Summary(), c})
				}
				m.pick = &picker{title: "Subagent model", items: items, onPick: func(it pickItem) tea.Cmd {
					if it.Value == nil {
						s.SubagentModel = config.ModelRef{}
					} else {
						c := it.Value.(ModelChoice)
						if c.Info.NotLoaded() {
							return m.say(notLoadedLine(c, choices), "warn")
						}
						s.SubagentModel = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
					}
					return tea.Batch(m.save(), m.say("Subagent model saved; it applies from the next start.", "ok"), m.back())
				}}
				m.pick.markCurrent(func(it pickItem) bool {
					if s.SubagentModel.Model == "" {
						return it.Value == nil
					}
					c, ok := it.Value.(ModelChoice)
					return ok && c.Provider == s.SubagentModel.Provider && c.Info.ID == s.SubagentModel.Model
				})
				return nil
			})
		}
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
	case "mcp", "skills", "hooks":
		return m.extView(key)
	case "plugins":
		return m.configPlugins()
	case "exa":
		m.input = &inputState{label: "Exa API key", hint: "Leave empty to use Exa's free access with no key. The key goes to " + config.KeyStore() + ".", mask: true,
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
			{"Tell me", "a line at start; run kyro update when you like", "notify"},
			{"Install automatically", "downloaded, checked and installed in the background", "auto"},
			{"Off", "never check", "off"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.Updates = it.Value.(string)
			return tea.Batch(m.save(), m.say("Updates: "+it.Label, "ok"), m.back())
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
	}
	return nil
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
		items = append(items, pickItem{p.Name, p.BaseURL + " · " + acct, p.Name})
	}
	items = append(items, pickItem{"Add a server", "Kyro, a cloud provider, an open-source server or any address", ""})
	m.pick = &picker{title: "Servers and keys", items: items, onPick: func(it pickItem) tea.Cmd {
		name := it.Value.(string)
		if name == "" {
			return m.addServer()
		}
		p, _ := s.Provider(name)
		m.pick = &picker{title: drawableLine(p.Name) + " · " + drawableLine(p.BaseURL), items: []pickItem{
			{"Test the connection", "", "test"}, {"Set or change the key", "", "key"}, {"Change the address", "", "addr"}, {"Remove this server", "", "remove"},
		}, onPick: func(act pickItem) tea.Cmd {
			switch act.Value.(string) {
			case "test":
				return m.cmdConnect()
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
					s.UpsertProvider(p)
					return tea.Batch(m.save(), m.say(said, "ok"))
				}}
			case "remove":
				if s.Model.Provider == p.Name {
					return m.say("This server holds the current model; pick another model first.", "warn")
				}
				s.RemoveProvider(p.Name)
				if p.KeyName != "" {
					config.DeleteKey(p.KeyName)
				}
				return tea.Batch(m.save(), m.say("Removed "+p.Name+".", "ok"))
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
		return m.say("No saved rules. Answering \"don't ask again\" in a permission box saves one for this project.", "info")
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

// modeLabel names a saved mode as the screen does: Ask, Auto or Bypass.
func modeLabel(saved string) string {
	switch strings.ToLower(saved) {
	case "auto":
		return "Auto"
	case "bypass", "full":
		return "Bypass"
	}
	return "Ask"
}
