package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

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
// them back to this machine, and nothing says where they work.
func (m *model) cmdHost(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	cur := m.a.Host()
	switch {
	case args == "":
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

// hostDone says how a /host login ended.
func (m *model) hostDone(msg hostMsg) tea.Cmd {
	m.sideAt = time.Time{}
	if msg.err != nil {
		return m.say("Cannot work on "+msg.spec+": "+msg.err.Error(), "error")
	}
	return m.say("Host mode is on: the tools work on "+msg.host.Label()+" over ssh. Every write keeps a copy of the old file there under "+msg.host.BackupDir()+".", "ok")
}
