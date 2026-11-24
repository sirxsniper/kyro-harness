package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Everything after `kyro` happens inside the Kyro screen: trusting the
// folder, connecting a model server, choosing the model.

// LocalServer is a model server found on this machine.
type LocalServer struct {
	Name, URL string
	Models    int
}

// TrustResult is what loads once a folder is trusted.
type TrustResult struct {
	Commands    map[string]*commands.Command
	NotesName   string
	MemoryCount int
}

func (m *model) trustPicker() *picker {
	title := "Do you trust the files in this folder?\n" + sDim.Render(m.o.Root) + "\n\n" +
		"Kyro will read files and run commands here, and edit them when you allow it.\n" +
		"Files in this folder (KYRO.md, .kyro/settings.json, .kyro/commands) can change what Kyro does."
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

// connectPicker offers the ways to connect a model server.
func (m *model) connectPicker() *picker {
	var items []pickItem
	for _, l := range m.o.Locals {
		items = append(items, pickItem{l.Name + " on this computer", fmt.Sprintf("%s · %d models", l.URL, l.Models), [3]string{"local", l.URL, strings.ToLower(strings.NewReplacer(" ", "", ".", "").Replace(l.Name))}})
	}
	items = append(items,
		pickItem{"A server address", "dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio, a gateway", [3]string{"address", "", ""}},
		pickItem{"Anthropic API", "needs an API key", [3]string{"key", "https://api.anthropic.com/v1", "anthropic"}},
		pickItem{"OpenAI API", "needs an API key", [3]string{"key", "https://api.openai.com/v1", "openai"}},
	)
	title := "Connect a model server"
	if len(m.o.Settings.Providers) == 0 {
		title = "Welcome to Kyro. Connect a model server to start."
	}
	return &picker{title: title, items: items, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.([3]string)
		switch v[0] {
		case "local":
			return m.testServer(v[1], "", v[2])
		case "key":
			return m.askKey(v[1], v[2], true)
		}
		m.input = &inputState{label: "Server address", hint: "e.g. http://10.0.0.20:8888/v1 or https://my-gateway.example/v1", onSubmit: func(addr string) tea.Cmd {
			if addr == "" {
				return nil
			}
			base := normaliseBase(addr)
			return m.askKey(base, hostName(base), false)
		}}
		return nil
	}}
}

func (m *model) askKey(base, name string, required bool) tea.Cmd {
	hint := "Leave empty if the server needs none. Stored in the system key store, never in a file."
	if required {
		hint = "Stored in the system key store, never in a file."
	}
	m.input = &inputState{label: "API key for " + base, hint: hint, mask: true, onSubmit: func(key string) tea.Cmd {
		if required && key == "" {
			return m.say("This server needs a key.", "warn")
		}
		return m.testServer(base, key, name)
	}}
	return nil
}

func (m *model) testServer(base, key, name string) tea.Cmd {
	test := m.o.TestServer
	return tea.Batch(m.say("Connecting to "+base+"…", "info"), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		models, err := test(ctx, base, key)
		return funcMsg(func(m *model) tea.Cmd {
			if err != nil {
				return tea.Batch(m.say("Could not connect to "+base+": "+err.Error(), "error"), func() tea.Msg {
					return funcMsg(func(m *model) tea.Cmd { m.pick = m.connectPicker(); return nil })
				})
			}
			if len(models) == 0 {
				return m.say("Connected, but the server lists no models.", "warn")
			}
			m.input = &inputState{label: fmt.Sprintf("Connected, %d model%s. Name this server", len(models), map[bool]string{true: "", false: "s"}[len(models) == 1]), text: name, onSubmit: func(n string) tea.Cmd {
				n = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(n), " ", "-"))
				if n == "" {
					n = name
				}
				return m.saveServer(base, key, n, models)
			}}
			return nil
		})
	})
}

func (m *model) saveServer(base, key, name string, models []provider.ModelInfo) tea.Cmd {
	s := m.o.Settings
	p := config.Provider{Name: name, Kind: "openai", BaseURL: base}
	keyMsg := ""
	if key != "" {
		if err := config.SetKey(name, key); err != nil {
			return m.say("Could not store the key: "+err.Error(), "error")
		}
		p.KeyName = name
		keyMsg = " The key is kept in " + config.KeyStore() + "."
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
		return tea.Batch(m.say(fmt.Sprintf("Connected to %s · %s · %s. Type what you want done.", name, mi.ID, mi.Summary())+keyMsg, "ok"), m.weekRefresh(true))
	}
	if len(models) == 1 {
		return use(models[0])
	}
	var items []pickItem
	for _, mi := range models {
		items = append(items, pickItem{mi.ID, mi.Summary(), mi})
	}
	m.pick = &picker{title: "Which model?", items: items, onPick: func(it pickItem) tea.Cmd { return use(it.Value.(provider.ModelInfo)) }}
	return nil
}
