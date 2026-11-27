package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// cellsBefore is how many cells of s come before sub; -1 when it is not there.
func cellsBefore(s, sub string) int {
	i := strings.Index(s, sub)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(s[:i])
}

// A running tool's summary, and that of one being written, starts in the
// column of the finished rows above it, so it does not move when it ends.
func TestRunningToolRowLinesUpWithTheFinishedRows(t *testing.T) {
	m := memoryModel(t)
	m.running = true
	done := ansi.Strip(renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: "explorer · Find where tags are parsed"}, 120, false))
	col := cellsBefore(done, "explorer")
	if col < 0 {
		t.Fatalf("finished row: %q", done)
	}
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "agent", Summary: "explorer · Find every caller of parse_tags"})
	live := ansi.Strip(m.liveArea(120))
	if got := cellsBefore(live, "explorer"); got != col {
		t.Fatalf("running row at %d, finished at %d:\n%s\n%s", got, col, done, live)
	}
	m.activeTool = nil
	m.argsTool = &agent.Event{Tool: "agent", Summary: "explorer · Find every caller of parse_tags", Size: 120}
	live = ansi.Strip(m.liveArea(120))
	if got := cellsBefore(live, "explorer"); got != col {
		t.Fatalf("row being written at %d, finished at %d:\n%s\n%s", got, col, done, live)
	}
}
