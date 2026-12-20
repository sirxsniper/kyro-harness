package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// Removing a server (/settings → Servers and keys → Remove this server)
// works for any server, the one holding the model in use and the last one
// included: the session then goes back to connecting one, as at a first
// start. Its sign-in ends, on the console too, and its key goes, under
// every name it may have been stored by; keys.json is then swept of keys
// no server uses any more, the leftovers of servers removed before.

// askRemoveServer removes p, asking first when it holds a model in use.
func (m *model) askRemoveServer(p config.Provider) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	s := m.o.Settings
	held := ""
	switch {
	case m.mainOn(p.Name):
		name := s.Model.Model
		if m.a.HasModel() && m.a.Model().Provider == p.Name {
			name = m.a.Model().Info.Shown()
		}
		held = drawableLine(name) + ", the model in use, is on it: the session goes back to connecting a server."
	case s.SubagentModel.Provider == p.Name:
		held = drawableLine(s.SubagentModel.Model) + ", the subagent model, is on it: subagents go back to the main model."
	case s.VisionModel.Provider == p.Name:
		held = drawableLine(s.VisionModel.Model) + ", the vision model, is on it: pictures go to the main model."
	}
	if held == "" {
		return m.removeServer(p)
	}
	name := drawableLine(p.Name)
	m.pick = &picker{title: "Remove " + name + "? " + held, wrap: true, items: []pickItem{
		{"Remove " + name, "its sign-in ends, on the console too, and its key is deleted", true},
		{"Keep it", "", false},
	}, onPick: func(it pickItem) tea.Cmd {
		if it.Value != true {
			return nil
		}
		return m.removeServer(p)
	}}
	return nil
}

// mainOn reports whether the model in use, or the one saved, is on the
// server named name.
func (m *model) mainOn(name string) bool {
	return m.o.Settings.Model.Provider == name || m.a.HasModel() && m.a.Model().Provider == name
}

// removeServer removes p: remote control on its sign-in stops, its sign-in
// ends, its keys go, it leaves the settings with the models that were on
// it, and the agent lets those go. With the model in use gone the session
// goes back to connecting a server.
func (m *model) removeServer(p config.Provider) tea.Cmd {
	s := m.o.Settings
	var cmds []tea.Cmd
	if link := m.rcSignedOut(p.Name); link != nil {
		cmds = append(cmds, func() tea.Msg { link.Stop("off"); return nil })
	}
	var notes []string
	tell, err := signin.Drop(p.Name)
	if tell != nil {
		cmds = append(cmds, tellConsole(tell)) // its sign-in ends, on the console too
	}
	if err != nil {
		notes = append(notes, err.Error())
	}
	mainGone := m.mainOn(p.Name)
	s.RemoveProvider(p.Name)

	// The keys no server uses now: this one's, under its key name and its
	// own (a key set before a sign-in is kept under it), then every one in
	// keys.json left by servers removed before.
	used := map[string]bool{"exa": true}
	if s.ExaKeyName != "" {
		used[s.ExaKeyName] = true
	}
	for _, q := range s.Providers {
		used[q.Name] = true
		if q.KeyName != "" {
			used[q.KeyName] = true
		}
	}
	var gone, swept, stuck []string
	var stuckErr error
	drop := func(name string, sweep bool) {
		if name == "" || used[name] || slices.Contains(gone, name) || slices.Contains(swept, name) {
			return
		}
		had := config.KeyStored(name)
		if err := config.DeleteKey(name); err != nil || config.KeyStored(name) {
			stuck = append(stuck, name)
			if stuckErr == nil {
				stuckErr = err
			}
			return
		}
		switch {
		case sweep && had:
			swept = append(swept, name)
		case !sweep:
			gone = append(gone, name)
		}
	}
	drop(p.KeyName, false)
	drop(p.Name, false)
	for _, name := range config.FileKeyNames() {
		drop(name, true)
	}

	// The models that were on it.
	if s.Model.Provider == p.Name {
		s.Model = config.ModelRef{}
	}
	subOn := s.SubagentModel.Provider == p.Name
	if subOn {
		s.SubagentModel = config.ModelRef{}
	}
	if s.VisionModel.Provider == p.Name {
		s.VisionModel = config.ModelRef{}
		m.a.SetVisionModel(nil)
	}
	cmds = append(cmds, m.save())
	if mainGone && m.a.HasModel() && m.a.Model().Provider == p.Name {
		m.a.ClearModel()
	}
	if subOn || strings.HasPrefix(m.a.SubagentRef(), p.Name+"/") {
		m.a.SetSubagent("", nil, nil)
	}
	m.stats = m.a.Stats()
	m.dirty()

	name := drawableLine(p.Name)
	said, level := "Removed "+name+": its sign-in ended and its key was deleted.", "ok"
	if mainGone {
		said += " Connect a server to go on."
		m.pick = m.connectPicker()
	}
	if len(swept) > 0 {
		said += " Also deleted keys no server uses: " + strings.Join(swept, ", ") + "."
	}
	if len(stuck) > 0 {
		why := "it is still there"
		if stuckErr != nil {
			why = stuckErr.Error()
		}
		said, level = "Removed "+name+", but its key could not be deleted from "+config.KeyStore()+": "+why+".", "warn"
		if mainGone {
			said += " Connect a server to go on."
		}
	}
	if len(notes) > 0 {
		said += " " + strings.Join(notes, " ")
	}
	return tea.Batch(append(cmds, m.say(said, level))...)
}
