package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// hostMsg is the end of a /host login: the host the tools now work on, or
// why the login failed.
type hostMsg struct {
	host *tools.Host
	spec string
	err  error
}

// cmdHost is /host: user@host[:/path] has the tools work there, off brings
// them back to this machine, and nothing offers the machines memory knows
// Kyro worked on (or says where they work).
func (m *model) cmdHost(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	cur := m.a.Host()
	switch {
	case args == "":
		if c := m.hostPicker(); c != nil || m.pick != nil {
			return c
		}
		if cur == nil {
			return m.say("The tools work on this machine. /host user@host[:/path] has them work on another one over ssh.", "info")
		}
		return m.say("The tools work on "+cur.Label()+" over ssh. /host off brings them back to this machine.", "info")
	case m.running:
		return m.say("Wait for Kyro to finish first.", "warn")
	case strings.EqualFold(args, "off"):
		if cur == nil {
			return m.say("Host mode is already off.", "info")
		}
		m.a.SetHost(nil)
		m.sideAt = time.Time{}
		return m.say("Host mode is off: the tools work on this machine again.", "ok")
	}
	a := m.a
	return tea.Batch(m.say("Connecting to "+args+"…", "info"), func() tea.Msg {
		h, err := a.ConnectHost(context.Background(), args)
		return hostMsg{host: h, spec: args, err: err}
	})
}

// hostPicker offers the machines memory recorded, newest first, to work
// on with enter; nil (and no list) when memory knows none or is off.
func (m *model) hostPicker() tea.Cmd {
	st := m.o.Memory
	if st == nil || !m.memoryOn() {
		return nil
	}
	hosts := st.Hosts()
	if len(hosts) == 0 {
		return nil
	}
	cur := m.a.Host()
	var items []pickItem
	if cur != nil {
		// The first row, selected, keeps things as they are: enter twice
		// never turns host mode off by surprise.
		items = append(items, pickItem{Label: "Stay on " + cur.Label(), Detail: "the tools work there now, over ssh", Value: "stay"},
			pickItem{Label: "Back to this machine", Detail: "host mode off", Value: "off"})
	}
	for _, h := range hosts {
		items = append(items, pickItem{Label: hostTarget(h), Detail: h.Label() + " · " + memHostLine(h), Value: hostTarget(h)})
	}
	items = append(items, pickItem{Label: "Another machine…", Detail: "type user@host[:/path]", Value: ""})
	title := "Host mode · the machines Kyro worked on · enter has the tools work there over ssh"
	m.pick = &picker{title: title, items: items, labelMax: 30, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.(string)
		if v == "stay" {
			return m.say("The tools work on "+cur.Label()+" over ssh. /host off brings them back to this machine.", "info")
		}
		if v == "" {
			m.input = &inputState{label: "Work on another machine", hint: "user@host[:/path] · a name from ~/.ssh/config works · enter connects · esc cancels", onSubmit: func(s string) tea.Cmd {
				if s = strings.TrimSpace(s); s == "" {
					return nil
				}
				return m.cmdHost(s)
			}}
			return nil
		}
		return m.cmdHost(v)
	}}
	return nil
}

// hostTarget is what /host takes for a machine memory recorded: the name
// it was reached by in ~/.ssh/config, else user@address; for a container,
// the machine it runs on.
func hostTarget(h memstore.Host) string {
	addr := h.Address
	if h.CT != "" && h.Via != "" {
		addr = h.Via
	}
	for _, a := range h.Aliases {
		if a != "" && !strings.ContainsAny(a, " \t") && !strings.EqualFold(a, addr) && !strings.Contains(a, ".") && h.CT == "" {
			return a // an ssh alias carries its user, port and key
		}
	}
	if strings.Contains(addr, ":") && !strings.HasPrefix(addr, "[") {
		addr = "[" + addr + "]"
	}
	if len(h.Users) > 0 {
		return h.Users[0] + "@" + addr
	}
	return addr
}

// hostDone says how a /host login ended.
func (m *model) hostDone(msg hostMsg) tea.Cmd {
	m.sideAt = time.Time{}
	if msg.err != nil {
		return m.say("Cannot work on "+msg.spec+": "+msg.err.Error(), "error")
	}
	return m.say("Host mode is on: the tools work on "+msg.host.Label()+" over ssh. Every write keeps a copy of the old file there under "+msg.host.BackupDir()+".", "ok")
}
