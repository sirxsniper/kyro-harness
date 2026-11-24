package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
)

// weekMsg redraws the status bar once the server said how the week stands.
type weekMsg struct{}

// weekRefresh asks the server for the weekly allowance (GET /usage) in the
// background: at start and when the model or server changes. A server
// without the endpoint shows nothing; a failure leaves the bar as it was.
func (m *model) weekRefresh(force bool) tea.Cmd {
	a := m.a
	if !a.HasModel() {
		return nil
	}
	return func() tea.Msg {
		a.RefreshWeek(context.Background(), force)
		return weekMsg{}
	}
}
