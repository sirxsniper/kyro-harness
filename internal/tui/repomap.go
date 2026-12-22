package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// repoMapTime is how long /repomap may read for.
const repoMapTime = 30 * time.Second

// cmdRepoMap shows the map of the project's code the repo_map tool gives the
// model, around a path, a word or a symbol where one is named. It is only
// shown: the model does not see it. A page gets it as text.
func (m *model) cmdRepoMap(focus string) tea.Cmd {
	page := m.rc.cmd.res != nil
	a := m.a
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(context.Background(), repoMapTime)
		defer stop()
		res := a.RepoMap(ctx, focus)
		return funcMsg(func(m *model) tea.Cmd {
			if res.IsError {
				return m.say(res.Content, "warn")
			}
			if page {
				m.mirror().Add("o", "command_output", "", remote.Fields{"text": remote.Text(res.Content, "repomap.txt")})
				m.rc.cover++ // the page has the map itself
				defer func() { m.rc.cover-- }()
				return m.emit(func(w int) string {
					return renderNotice(agent.Event{Text: "The console asked for the map of the code; it is shown there.", Level: "info"}, w)
				})
			}
			return m.emit(func(w int) string { return renderRepoMap(res.Content, w) })
		})
	}
}

// renderRepoMap draws the map: the files bright, what they define under
// them, and the lines about the map itself dim.
func renderRepoMap(text string, w int) string {
	var out []string
	for i, l := range strings.Split(drawable(text), "\n") {
		paint := sAccent
		switch {
		case strings.HasPrefix(l, "  "):
			paint = sWhite
		case i == 0 || strings.HasPrefix(l, "["):
			paint = sDim
		}
		for _, row := range wrapHang(l, max(w-2, 20), 2) {
			out = append(out, "  "+paint.Render(row))
		}
	}
	return strings.Join(out, "\n") + "\n"
}
