package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

var sideTitles = []string{"WORKFLOW", "TASKS", "RUNNING", "SESSION", "CHANGED", "GIT", "TIP"}

// However short the window, the sidebar never ends on a section's title:
// a section goes in only with its first row.
func TestSidebarNeverEndsOnATitle(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	m.git = gitState{branch: "main", dirty: 2, read: true}
	m.a.State().Todos = []tools.Todo{{Content: "Store tags", Status: "completed"}, {Content: "Add the commands", Status: "in_progress", Started: time.Now()}, {Content: "List by tag", Status: "pending"}}
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}})
	for rows := 2; rows <= 40; rows++ {
		side := m.viewSidebar(m.sideW(), rows)
		if len(side) != rows {
			t.Fatalf("%d rows asked, %d drawn", rows, len(side))
		}
		last := ""
		for _, l := range side {
			if s := strings.TrimSpace(ansi.Strip(l)); s != "" {
				last = s
			}
		}
		for _, title := range sideTitles {
			if strings.HasPrefix(last, title) {
				t.Errorf("%d rows: the sidebar ends on %q", rows, last)
			}
		}
	}
}
