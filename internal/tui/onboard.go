package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// Everything after `kyro` happens inside the Kyro screen: trusting the
// folder, connecting a model server, choosing the model.

// LocalServer is a model server found on this machine.
type LocalServer struct {
	Name, URL string
	ID        string // its preset (provider.Presets)
	Models    int
}

// TrustResult is what loads once a folder is trusted.
type TrustResult struct {
	Commands    map[string]*commands.Command
	NotesName   string
	MemoryCount int
}

func (m *model) trustPicker() *picker {
	title := "Do you trust the files in this folder?\n" + sDim.Render(drawableLine(m.o.Root)) + "\n\n" +
		"Kyro will read files and run commands here, and edit them when you allow it.\n" +
		"Files in this folder (KYRO.md, AGENTS.md, CLAUDE.md, .kyro/settings.json, .kyro/commands) can change what Kyro does."
	if r := config.RiskyRoot(m.o.Root); r != "" {
		title += "\n\n" + sWarn.Render("! "+r+" Better to start Kyro inside a project folder.")
	}
	return &picker{title: title, required: true, items: []pickItem{
		{"Yes, trust this folder", "", true}, {"No, exit", "", false},
	}, onPick: func(it pickItem) tea.Cmd {
		if !it.Value.(bool) {
			return tea.Quit
		}
		var cmds []tea.Cmd
		if m.o.OnTrust != nil {
			res, err := m.o.OnTrust()
			if err != nil {
				return m.say("Could not trust the folder: "+err.Error(), "error")
			}
			m.o.Commands = res.Commands
			m.o.NotesName = res.NotesName
			m.o.MemoryCount = res.MemoryCount
		}
		m.o.Untrusted = false
		cmds = append(cmds, m.say("Folder trusted.", "ok"), m.extWatch(), m.statusStart())
		if !m.a.HasModel() && m.o.NeedsModel {
			m.pick = m.connectPicker()
		} else if m.o.OpenResume {
			m.cmdResume()
		}
		return tea.Batch(cmds...)
	}}
}

// connectPicker offers the ways to connect a model server: what is already
// running on this computer, then Kyro, a cloud provider, an open-source
// server (here or on another machine) or any server by its address.
func (m *model) connectPicker() *picker {
	var items []pickItem
	for _, l := range m.o.Locals {
		items = append(items, pickItem{l.Name + " on this computer", fmt.Sprintf("%s · %d models", l.URL, l.Models), "found\x00" + l.URL + "\x00" + l.ID})
	}
	items = append(items,
		pickItem{"Kyro", "your Kyro console: sign in with your Kyro account, or an API key", "kyro"},
		pickItem{"A cloud provider", "OpenAI, Anthropic, Google Gemini, xAI, DeepSeek, Mistral, Qwen, OpenRouter, Groq and more", "cloud"},
		pickItem{"An open-source server", "llama.cpp, Ollama, LM Studio, vLLM, SGLang, LocalAI, Jan and more, on this computer or another", "local"},
		pickItem{provider.CustomPreset.Name, provider.CustomPreset.Detail, "custom"},
	)
	title := "Connect a model server"
	if len(m.o.Settings.Providers) == 0 {
		title = "Welcome to " + product.Name() + ". Connect a model server to start."
	}
	return &picker{title: title, items: items, labelMax: 26, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.(string)
		switch {
		case strings.HasPrefix(v, "found\x00"):
			parts := strings.Split(v, "\x00")
			p, _ := provider.PresetByID(parts[2])
			return m.testServer(parts[1], "", p, "")
		case v == "cloud", v == "local":
			m.pick = m.presetPicker(v)
			return nil
		}
		p, _ := provider.PresetByID(v)
		return m.askAddress(p)
	}}
}

// presetPicker lists the cloud providers or the open-source servers.
func (m *model) presetPicker(group string) *picker {
	var items []pickItem
	for _, p := range provider.InGroup(group) {
		detail := p.Detail
		if p.KeyEnv != "" && group == provider.GroupCloud && os.Getenv(p.KeyEnv) != "" {
			detail += " · $" + p.KeyEnv + " is set"
		}
		items = append(items, pickItem{p.Name, detail, p.ID})
	}
	title := "Which cloud provider?"
	if group == provider.GroupLocal {
		title = "Which server? It can run on this computer or another one."
	}
	return &picker{title: title, items: items, labelMax: 26, onPick: func(it pickItem) tea.Cmd {
		p, _ := provider.PresetByID(it.Value.(string))
		if p.BaseURL != "" {
			return m.askKeyFor(p, p.BaseURL)
		}
		return m.askAddress(p)
	}}
}

// askAddress asks where the server is. An IP or a name alone will do: the
// usual port and /v1 are added (provider.NormaliseAddress).
func (m *model) askAddress(p provider.Preset) tea.Cmd {
	in := &inputState{label: "Address of the " + p.Name + " server"}
	switch {
	case p.ID == "kyro":
		// Kyro's own console, filled in and offered: enter keeps it, what
		// is typed or pasted takes its place, and the arrows, Home and End
		// keep it to change.
		in.label = "Address of your Kyro console"
		in.text, in.offered = provider.KyroAddress, true
		in.hint = "Kyro's console is filled in. Press Enter to keep it, or type or paste your own console's address in its place."
	case p.Port > 0:
		in.text, in.offered = fmt.Sprintf("localhost:%d", p.Port), true
		in.hint = fmt.Sprintf("This computer: localhost:%d. Another one: its IP or name, for example 192.168.1.20 (port %d and /v1 are added).", p.Port, p.Port)
	default:
		in.label = "Server address"
		in.hint = "An IP and port (192.168.1.20:8080) or a URL (https://gateway.example.com/v1)."
	}
	in.onSubmit = func(addr string) tea.Cmd {
		if strings.Count(addr, "://") > 1 {
			// Two addresses run together, as a paste after the one filled
			// in makes: the field stays open, and no key is asked for or
			// sent.
			m.input = in
			return m.say("That is more than one address run together. Keep only one and press Enter.", "warn")
		}
		base := provider.NormaliseAddress(addr, p.Port)
		if base == "" {
			return nil
		}
		if provider.PresetFor(p, base).ID == kyroPreset {
			return m.kyroWays(p, base) // sign in with the account, or a key
		}
		return m.askKeyFor(p, base)
	}
	m.input = in
	return nil
}

// askKeyFor asks for the server's API key, unless its usual environment
// variable holds one: then that is used, and the key stays out of Kyro. An
// address on api.anthropic.com is Anthropic's however it was given, with
// Anthropic's key rules. A key from the environment never goes in plain
// text to a host off the local network (provider.EnvKeyAllowed).
func (m *model) askKeyFor(p provider.Preset, base string) tea.Cmd {
	base = provider.SecureAddress(base)
	p = provider.PresetFor(p, base)
	if p.KeyEnv != "" && p.Group != provider.GroupLocal && provider.EnvKeyAllowed(base) {
		if k := os.Getenv(p.KeyEnv); k != "" {
			return tea.Batch(m.say("Using the key in $"+p.KeyEnv+".", "info"), m.testServer(base, k, p, p.KeyEnv))
		}
	}
	required := p.NeedsKey()
	hint := "Leave empty if the server needs none. Stored in " + config.KeyStore() + ", never in a settings file."
	if required {
		hint = "Stored in " + config.KeyStore() + ", never in a settings file."
	}
	// The variable is named only where Kyro would read it; one that is set
	// but not used for this address says why.
	switch {
	case p.KeyEnv == "" || p.Group == provider.GroupLocal:
		if provider.EnvKeyAllowed(base) {
			hint += " Or type $NAME to read it from that environment variable."
		}
	case provider.EnvKeyAllowed(base):
		if required {
			hint += " Or set $" + p.KeyEnv + " and Kyro reads it from there."
		}
	case os.Getenv(p.KeyEnv) != "":
		hint += " $" + p.KeyEnv + " is not sent in plain text to a host off the local network; type the key to use it here."
	}
	in := &inputState{label: "API key for " + p.Name, hint: hint, mask: true}
	in.onSubmit = func(key string) tea.Cmd {
		// $NAME: the key in that environment variable, read at each start
		// and never stored, where a key from the environment may go.
		if name, ok := keyVariable(key); ok {
			again := *in
			again.text, again.back = "", 0
			switch {
			case os.Getenv(name) == "":
				m.input = &again
				return m.say("$"+name+" is not set for "+product.Name()+". Type the key, or set the variable and start "+product.Name()+" again.", "warn")
			case !provider.EnvKeyAllowed(base):
				m.input = &again
				return m.say("$"+name+" is not sent in plain text to a host off the local network; type the key to use it here.", "warn")
			}
			return tea.Batch(m.say("Using the key in $"+name+".", "info"), m.testServer(base, os.Getenv(name), p, name))
		}
		if required && key == "" {
			return m.say(p.Name+" needs an API key.", "warn")
		}
		return m.testServer(base, key, p, "")
	}
	m.input = in
	return nil
}

// keyVariable is the environment variable a key field's $NAME or ${NAME}
// names (an API key never starts with $).
func keyVariable(s string) (string, bool) {
	name, ok := strings.CutPrefix(strings.TrimSpace(s), "$")
	if !ok {
		return "", false
	}
	if inner, ok := strings.CutPrefix(name, "{"); ok {
		if name, ok = strings.CutSuffix(inner, "}"); !ok {
			return "", false
		}
	}
	for i, r := range name {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return "", false
		}
	}
	return name, name != ""
}

// testServer lists the server's models; on success it asks for a name and
// saves the server. When nothing answers at the address and it has no /v1,
// the address with /v1 is tried too.
func (m *model) testServer(base, key string, p provider.Preset, keyEnv string) tea.Cmd {
	test := m.o.TestServer
	p = provider.PresetFor(p, base) // an address on api.anthropic.com is saved as Anthropic
	name := p.ID
	if name == "" || name == provider.CustomPreset.ID {
		name = hostName(base)
	}
	kind := provider.KindFor(p.ID, base) // Anthropic's preset or address: its own Messages API
	return tea.Batch(m.say("Connecting to "+base+"…", "info"), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		models, err := test(ctx, kind, base, key)
		var ae *provider.APIError
		if err != nil && kind != provider.KindAnthropic && errors.As(err, &ae) && (ae.Status == 404 || ae.Status == 405) && !strings.HasSuffix(base, "/v1") {
			if ms, err2 := test(ctx, kind, base+"/v1", key); err2 == nil {
				models, err, base = ms, nil, base+"/v1"
			}
		}
		return funcMsg(func(m *model) tea.Cmd {
			if err != nil {
				return tea.Batch(m.say("Could not connect to "+base+": "+err.Error(), "error"), func() tea.Msg {
					return funcMsg(func(m *model) tea.Cmd { m.pick = m.connectPicker(); return nil })
				})
			}
			if len(models) == 0 {
				return m.say("Connected, but the server lists no models.", "warn")
			}
			m.input = &inputState{label: fmt.Sprintf("Connected, %d model%s. Name this server", len(models), map[bool]string{true: "", false: "s"}[len(models) == 1]), text: drawableLine(name), onSubmit: func(n string) tea.Cmd {
				n = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(n), " ", "-"))
				if n == "" {
					n = name
				}
				return m.saveServer(base, key, n, models, p.ID, kind, keyEnv)
			}}
			return nil
		})
	})
}

func (m *model) saveServer(base, key, name string, models []provider.ModelInfo, preset, kind, keyEnv string) tea.Cmd {
	s := m.o.Settings
	first := len(s.Providers) == 0 // the first start: the mode is asked too
	p := config.Provider{Name: name, Kind: kind, BaseURL: base, Preset: preset}
	keyMsg := ""
	if keyEnv != "" {
		p.KeyEnv = keyEnv
		keyMsg = " The key is read from $" + keyEnv + "."
	} else if key != "" {
		if err := config.SetKey(name, key); err != nil {
			return m.say("Could not store the key: "+err.Error(), "error")
		}
		p.KeyName = name
		keyMsg = " The key is kept in " + config.KeyStore() + "."
	}
	if p.KeyName != "" || p.KeyEnv != "" || preset != kyroPreset { // a key, or another server, replaces the sign-in the name had
		tell, err := signin.Drop(name)
		if tell != nil {
			keyMsg += " It replaces the Kyro sign-in " + name + " had."
			go tellConsole(tell)()
		}
		if err != nil {
			keyMsg += " " + err.Error()
		}
	}
	s.UpsertProvider(p)
	if err := s.Save(); err != nil {
		return m.say("Could not save: "+err.Error(), "error")
	}
	use := func(mi provider.ModelInfo) tea.Cmd {
		mm, err := m.o.UseModel(ModelChoice{Provider: name, Info: mi})
		if err != nil {
			return m.say("Could not use "+mi.ID+": "+err.Error(), "error")
		}
		m.a.SetModel(mm)
		m.stats = m.a.Stats()
		next := " Type what you want done."
		switch {
		case m.desk != nil:
			next = "" // Kyro Desktop's window says what comes next itself
		case first:
			next = " One more choice."
		}
		cmds := []tea.Cmd{m.say(fmt.Sprintf("Connected to %s · %s · %s.%s", name, mi.Shown(), mi.Summary(), next)+keyMsg, "ok"), m.weekRefresh(true), m.rcModelsRefresh()}
		if first {
			cmds = append(cmds, m.firstModePicker())
		}
		return tea.Batch(cmds...)
	}
	// The model the server runs now is taken at once when the session has
	// none and none saved can be used (a saved one is kept, though its
	// server did not answer at start), or when it is the server's only one;
	// never one the first message would load: that one is picked, and asked
	// about.
	if mi, ok := provider.RunningModel(models); ok && ((!m.a.HasModel() && !config.UsableModel(s)) || len(models) == 1) {
		return use(mi)
	}
	var items []pickItem
	for _, mi := range models {
		items = append(items, pickItem{mi.Shown(), mi.Summary(), mi})
	}
	title := "Which model?"
	if !m.a.HasModel() {
		title = startTitle
	}
	m.pick = &picker{title: title, items: items, onPick: func(it pickItem) tea.Cmd {
		mi := it.Value.(provider.ModelInfo)
		if mi.NotLoaded() {
			if m.o.LoadModel != nil {
				var choices []ModelChoice
				for _, o := range models {
					choices = append(choices, ModelChoice{Provider: name, Info: o, Console: preset == kyroPreset})
				}
				return m.confirmLoad(ModelChoice{Provider: name, Info: mi, Console: preset == kyroPreset}, choices)
			}
			return m.say(provider.NotLoadedLine(mi.ID, provider.LoadedModels(models)), "warn")
		}
		return use(mi)
	}}
	m.pick.markCurrent(func(it pickItem) bool {
		return s.Model.Provider == name && it.Value.(provider.ModelInfo).ID == s.Model.Model
	})
	return nil
}
