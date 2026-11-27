package tui

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Every setting can be changed here; nobody has to open a settings file.

// funcMsg runs a change on the screen state from a background result.
type funcMsg func(m *model) tea.Cmd

// inputState is a one-line text question (server address, key, number…).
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
		in.text += string(msg.Runes)
	}
	return nil
}

func (m *model) viewInput() string {
	in := m.input
	shown := in.text
	if in.mask {
		shown = strings.Repeat("•", len([]rune(in.text)))
	}
	var b strings.Builder
	b.WriteString(sBold.Render(in.label) + "\n")
	if in.hint != "" {
		b.WriteString(sDim.Render(in.hint) + "\n")
	}
	b.WriteString("\n" + sAccent.Render("› ") + shown + "█\n\n" + sDim.Render("enter save · esc cancel"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 2).Width(max(m.width-4, 40)).Render(b.String())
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
		statusLine = ansi.Truncate(c, 40, "…")
	}
	rules := len(s.Permissions.Allow) + len(s.Permissions.Ask) + len(s.Permissions.Deny)
	pr := config.ProjectRules(m.o.Root)
	prn := len(pr.Allow) + len(pr.Ask) + len(pr.Deny)
	items := []pickItem{
		{"Default mode", modeLabel(s.Mode), "mode"},
		{"Model", s.Model.String(), "model"},
		{"Vision model", vision, "vision"},
		{"Subagents at once", fmt.Sprintf("%d (beside the main agent)", s.Subagents()), "agents"},
		{"Subagent model", sub, "submodel"},
		{"Reasoning effort", s.Effort, "effort"},
		{"Thinking", map[string]string{"": "collapsed", "collapsed": "collapsed", "full": "full", "hidden": "hidden"}[s.ShowThinking], "thinking"},
		{"Alerts", map[string]string{"": "bell and notification", "on": "bell and notification", "bell": "bell only", "off": "off"}[s.Alerts], "alerts"},
		{"Screen layout", map[bool]string{true: "full window: header, conversation, input", false: "classic: the terminal's own scrollback"}[s.Screen != "classic"], "screen"},
		{"Theme", activeTheme, "theme"},
		{"Status line", statusLine, "statusline"},
		{"Context window", ctxLimit, "ctxlimit"},
		{"Compact when idle", idleCompactText(s), "idlecompact"},
		{"Format after edits", map[bool]string{true: "on: the project's formatter after each edit", false: "off"}[s.FormatAfterEdit], "format"},
		{"Wait for a silent server", fmt.Sprintf("%d min", s.IdleTimeoutSec/60), "idle"},
		{"Servers and keys", fmt.Sprintf("%d server%s", len(s.Providers), map[bool]string{true: "", false: "s"}[len(s.Providers) == 1]), "servers"},
		{"Web search key (Exa)", exa, "exa"},
		{"Permission rules", fmt.Sprintf("%d yours · %d this project", rules, prn), "rules"},
		{"Trusted folders", fmt.Sprintf("%d", len(config.TrustedFolders())), "trusted"},
		{"Updates", map[string]string{"": "tell me", "notify": "tell me", "auto": "install automatically", "off": "off"}[s.Updates], "updates"},
		{"MCP servers", fmt.Sprintf("%d connected · view only", m.mcpCount()), "mcp"},
		{"Skills", fmt.Sprintf("%d · view only", m.skillCount()), "skills"},
		{"Hooks", fmt.Sprintf("%d · view only", m.hookCount()), "hooks"},
		{"Plugins", fmt.Sprintf("%d · turn on or off", len(m.pluginList())), "plugins"},
		{"Disaster block in Bypass mode", map[bool]string{true: "off (dangerous)", false: "on"}[s.AllowDisasters], "disasters"},
	}
	m.pick = &picker{title: "Settings", items: items, onPick: func(it pickItem) tea.Cmd { return m.configItem(it.Value.(string)) }}
	return nil
}

func (m *model) back() tea.Cmd { return m.cmdConfig() }

func (m *model) configItem(key string) tea.Cmd {
	s := m.o.Settings
	switch key {
	case "mode":
		m.pick = &picker{title: "Default mode", sel: map[string]int{"auto": 1, "bypass": 2, "full": 2}[strings.ToLower(s.Mode)], items: []pickItem{
			{"Ask", "reads freely; asks before every edit and any command that can change something", "ask"}, {"Auto", "asks only before deleting, pushing, stopping, system changes", "auto"},
			{"Bypass", "this session only, never the default: never asks you anything; disasters stay blocked", "bypass"},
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
						s.SubagentModel = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
					}
					return tea.Batch(m.save(), m.say("Subagent model saved; it applies from the next start.", "ok"), m.back())
				}}
				return nil
			})
		}
	case "effort":
		return m.effortPicker(true)
	case "thinking":
		m.pick = &picker{title: "How to show the model's thinking", items: []pickItem{
			{"Collapsed", "one line; ctrl+t shows it, live and in full, and hides it again", "collapsed"},
			{"Full", "all of it, dimmed, above the answer", "full"},
			{"Hidden", "only the answer", "hidden"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.ShowThinking = it.Value.(string)
			return tea.Batch(m.save(), m.say("Thinking: "+s.ShowThinking, "ok"), m.back())
		}}
	case "alerts":
		sel := map[string]int{"": 0, "on": 0, "bell": 1, "off": 2}[s.Alerts]
		m.pick = &picker{title: "When Kyro needs you or long work ends", sel: sel, items: []pickItem{
			{"Bell and notification", "the terminal bell and a desktop notification, when you are not looking", "on"},
			{"Bell only", "the terminal bell", "bell"},
			{"Off", "nothing", "off"},
		}, onPick: func(it pickItem) tea.Cmd {
			s.Alerts = it.Value.(string)
			return tea.Batch(m.save(), m.say("Alerts: "+map[string]string{"on": "bell and notification", "bell": "bell only", "off": "off"}[s.Alerts], "ok"), m.back())
		}}
	case "screen":
		sel := map[bool]int{true: 1, false: 0}[s.Screen == "classic"]
		m.pick = &picker{title: "Screen layout", sel: sel, items: []pickItem{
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
	case "theme":
		return m.themePicker()
	case "statusline":
		m.input = &inputState{label: "Status line command",
			hint: "A shell command run in this folder every 10 s; the first line it prints shows on the right of the status line. Leave empty to turn it off.",
			text: s.StatusCommand,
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
	case "idlecompact":
		return m.configIdleCompact()
	case "format":
		sel := 1
		if s.FormatAfterEdit {
			sel = 0
		}
		m.pick = &picker{title: "Format each file Kyro writes with the project's formatter", sel: sel, items: []pickItem{
			{"On", "gofmt, ruff or black, prettier or biome, rustfmt, clang-format, shfmt and more, when installed", true},
			{"Off", "files stay exactly as the model wrote them", false},
		}, onPick: func(it pickItem) tea.Cmd {
			s.FormatAfterEdit = it.Value.(bool)
			m.a.SetFormat(s.FormatAfterEdit, s.Formatters)
			return tea.Batch(m.save(), m.say("Format after edits: "+map[bool]string{true: "on", false: "off"}[s.FormatAfterEdit], "ok"), m.back())
		}}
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
	case "disasters":
		m.pick = &picker{title: "Block disasters (rm -rf /, wiping a disk) even in Bypass mode?", items: []pickItem{
			{"On", "recommended", false}, {"Off", "Bypass can do anything, even destroy the system", true},
		}, onPick: func(it pickItem) tea.Cmd {
			s.AllowDisasters = it.Value.(bool)
			return tea.Batch(m.save(), m.say("Disaster block: "+map[bool]string{true: "off", false: "on"}[s.AllowDisasters]+" (applies from the next start).", map[bool]string{true: "warn", false: "ok"}[s.AllowDisasters]), m.back())
		}}
	}
	return nil
}

// themePicker lists the built-in themes and the user's own; the chosen one
// applies at once, the screen redraws, and it is saved.
func (m *model) themePicker() tea.Cmd {
	s := m.o.Settings
	themes := listThemes()
	items := make([]pickItem, 0, len(themes))
	sel := 0
	for i, t := range themes {
		items = append(items, pickItem{t.Name, t.Description, t.Name})
		if t.Name == activeTheme {
			sel = i
		}
	}
	dir := themesDir()
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(dir, home+string(os.PathSeparator)) {
		dir = "~" + dir[len(home):]
	}
	m.pick = &picker{title: "Theme (your own: " + dir + "/<name>.json)", items: items, sel: sel, onPick: func(it pickItem) tea.Cmd {
		name := it.Value.(string)
		if err := setTheme(name); err != nil {
			return m.say(err.Error(), "error")
		}
		m.restyle()
		s.Theme = name
		return tea.Batch(m.save(), m.say("Theme: "+name, "ok"), m.reflow(), m.back())
	}}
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
		if k := config.GetKey(p.KeyName, p.KeyEnv); k != "" {
			acct = "key " + config.Mask(k)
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
		m.pick = &picker{title: p.Name + " · " + p.BaseURL, items: []pickItem{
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
				m.input = &inputState{label: "Address for " + p.Name, hint: "An IP and port (192.168.1.20:8080) or a URL; /v1 is added when there is no path.", text: p.BaseURL, onSubmit: func(v string) tea.Cmd {
					if v == "" {
						return nil
					}
					pre, _ := provider.PresetByID(p.Preset)
					p.BaseURL = provider.NormaliseAddress(v, pre.Port)
					s.UpsertProvider(p)
					return tea.Batch(m.save(), m.say(p.Name+" now points at "+p.BaseURL+" (applies from the next start).", "ok"))
				}}
			case "remove":
				if s.Model.Provider == p.Name {
					return m.say("This server holds the current model; pick another model first.", "warn")
				}
				var keep []config.Provider
				for _, x := range s.Providers {
					if x.Name != p.Name {
						keep = append(keep, x)
					}
				}
				s.Providers = keep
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
