package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// Removing a server (/settings → Servers and keys → Remove this server)
// works for any server, the one holding the model in use and the last one
// included: the session then goes back to connecting one, as at a first
// start. Its sign-in ends, on the console too, and its key goes, under
// every name it may have been stored by; keys.json and Windows' key store
// are then swept of keys no server uses any more, the leftovers of servers
// removed before. The
// models the session runs on it go with it, the vision and subagent models
// it picked by itself as well as the ones saved.

// askRemoveServer removes p, asking first when it holds a model in use.
// Nothing is removed while a turn runs, nor while the session is still
// connecting its model, which could land on the server being removed.
func (m *model) askRemoveServer(p config.Provider) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if m.connecting {
		return m.say("Wait for Kyro to finish connecting first.", "warn")
	}
	s := m.o.Settings
	held := ""
	sub, subOn := m.subOn(p.Name)
	vision, visionOn := m.visionOn(p.Name)
	switch {
	case m.mainOn(p.Name):
		name := s.Model.Model
		if m.a.HasModel() && m.a.Model().Provider == p.Name {
			name = m.a.Model().Info.Shown()
		}
		held = drawableLine(name) + ", the model in use, is on it: the session goes back to connecting a server."
	case subOn:
		held = drawableLine(sub) + ", the subagent model, is on it: subagents go back to the main model."
	case visionOn:
		held = drawableLine(vision) + ", the vision model, is on it: pictures go to the main model."
	}
	if held == "" {
		return m.removeServer(p)
	}
	name := drawableLine(p.Name)
	m.pick = &picker{title: "Remove " + name + "? " + held, wrap: true, items: []pickItem{
		{"Remove " + name, removeWhat(p, s), true},
		{"Keep it", "", false},
	}, onPick: func(it pickItem) tea.Cmd {
		if it.Value != true {
			return nil
		}
		return m.removeServer(p)
	}}
	return nil
}

// removeWhat says what removing p ends besides its place in the settings:
// its sign-in, its key, both or neither ("").
func removeWhat(p config.Provider, s *config.Settings) string {
	used := keysInUse(s, p.Name)
	key := false
	for _, k := range []string{p.KeyName, p.Name} {
		key = key || !used[k] && config.KeyStored(k)
	}
	switch in := signin.SignedIn(p.Name); {
	case in && key:
		return "its sign-in ends, on the console too, and its key is deleted"
	case in:
		return "its sign-in ends, on the console too"
	case key:
		return "its key is deleted"
	}
	return ""
}

// keysInUse are the key names the servers other than the one named without
// use, and Exa's.
func keysInUse(s *config.Settings, without string) map[string]bool {
	used := map[string]bool{"exa": true}
	if s.ExaKeyName != "" {
		used[s.ExaKeyName] = true
	}
	for _, q := range s.Providers {
		if q.Name == without {
			continue
		}
		used[q.Name] = true
		if q.KeyName != "" {
			used[q.KeyName] = true
		}
	}
	return used
}

// mainOn reports whether the model in use, or the one saved, is on the
// server named name.
func (m *model) mainOn(name string) bool {
	return m.o.Settings.Model.Provider == name || m.a.HasModel() && m.a.Model().Provider == name
}

// subOn reports whether the subagent model is on the server named name, as
// saved, as connected (one given with --sub-model too) or as chosen, and
// names it.
func (m *model) subOn(name string) (string, bool) {
	if s := m.o.Settings; s.SubagentModel.Provider == name {
		return s.SubagentModel.Model, true
	}
	if sm := m.a.SubagentModel(); sm != nil && sm.Provider == name {
		return sm.Info.Shown(), true
	}
	if model, ok := strings.CutPrefix(m.a.SubagentRef(), name+"/"); ok {
		return model, true
	}
	return "", false
}

// visionOn reports whether the vision model is on the server named name,
// as saved or as the session picked it by itself (a main model that cannot
// see takes the first that can), and names it.
func (m *model) visionOn(name string) (string, bool) {
	if s := m.o.Settings; s.VisionModel.Provider == name {
		return s.VisionModel.Model, true
	}
	if v := m.a.VisionModel(); v != nil && v.Provider == name {
		return v.Info.Shown(), true
	}
	return "", false
}

// removeServer removes p: remote control on its sign-in stops, its sign-in
// ends, its keys go, it leaves the settings with the models that were on
// it, and the agent lets those go. With the model in use gone the session
// goes back to connecting a server; a model still in use finds its vision
// and subagent models again among the servers left. The line says what
// was done, and no more.
func (m *model) removeServer(p config.Provider) tea.Cmd {
	s := m.o.Settings
	var cmds []tea.Cmd
	link := m.rcSignedOut(p.Name)
	if link != nil {
		cmds = append(cmds, func() tea.Msg { link.Stop("off"); return nil })
	}
	var notes []string
	signedIn := signin.SignedIn(p.Name)
	tell, err := signin.Drop(p.Name)
	if tell != nil {
		cmds = append(cmds, tellConsole(tell)) // its sign-in ends, on the console too
	}
	if err != nil {
		notes = append(notes, err.Error())
	}
	mainGone := m.mainOn(p.Name)
	_, subGone := m.subOn(p.Name)
	_, visionGone := m.visionOn(p.Name)
	s.RemoveProvider(p.Name)

	// The keys no server uses now: this one's, under its key name and its
	// own (a key set before a sign-in is kept under it), then every one in
	// keys.json, or in Windows' store, left by servers removed before.
	used := keysInUse(s, "")
	var gone, swept, stuck []string
	var stuckErr error
	drop := func(name string, sweep bool) {
		if mcpauth.IsKey(name) {
			return // part of a sign-in to an MCP server, which stays
		}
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
		case had && sweep:
			swept = append(swept, name)
		case had:
			gone = append(gone, name)
		}
	}
	drop(p.KeyName, false)
	drop(p.Name, false)
	for _, name := range config.StoredKeyNames() {
		drop(name, true)
	}

	// The models that were on it.
	if s.Model.Provider == p.Name {
		s.Model = config.ModelRef{}
	}
	if s.SubagentModel.Provider == p.Name {
		s.SubagentModel = config.ModelRef{}
	}
	if s.VisionModel.Provider == p.Name {
		s.VisionModel = config.ModelRef{}
	}
	cmds = append(cmds, m.save())
	if mainGone && m.a.HasModel() && m.a.Model().Provider == p.Name {
		m.a.ClearModel()
	}
	if subGone {
		m.a.SetSubagent("", nil, nil)
		if choose := m.o.ConnectSubagent; choose != nil {
			choose(nil) // the run's choice too, which the next connection follows
		}
	}
	if visionGone {
		m.a.SetVisionModel(nil)
	}
	if h := m.o.Helpers; h != nil && m.a.HasModel() && (subGone || visionGone) {
		mm := m.a.Model()
		cmds = append(cmds, func() tea.Msg { h(mm); return nil }) // may take seconds; nothing waits for it
	}
	m.stats = m.a.Stats()
	m.dirty()

	name := drawableLine(p.Name)
	var did []string
	if signedIn && err == nil {
		did = append(did, "its sign-in ended")
	}
	switch len(gone) {
	case 0:
	case 1:
		did = append(did, "its key was deleted")
	default:
		did = append(did, "its keys were deleted")
	}
	said, level := "Removed "+name+".", "ok"
	if len(did) > 0 {
		said = "Removed " + name + ": " + strings.Join(did, " and ") + "."
	}
	if mainGone {
		said += " Connect a server to go on."
		m.pick = m.connectPicker()
	}
	if len(swept) > 0 {
		said += " Also deleted keys no server uses: " + strings.Join(swept, ", ") + "."
	}
	if len(stuck) > 0 {
		why := " from " + config.KeyStore() + ": it is still there"
		if stuckErr != nil {
			why = ": " + stuckErr.Error() // which names the place
		}
		said, level = "Removed "+name+", but its key could not be deleted"+why+".", "warn"
		if mainGone {
			said += " Connect a server to go on."
		}
	}
	if len(notes) > 0 {
		said += " " + strings.Join(notes, " ")
	}
	done := tea.Batch(append(cmds, m.say(said, level))...)
	if link != nil && m.o.Headless {
		// A session without a screen has no way in left: it ends once the
		// bye and the sign-in's end are out.
		return tea.Sequence(done, m.hlCutOff(p.Name, "Removed", link))
	}
	return done
}
