package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A long command shows the last two lines it printed under its line, and
// they go when it ends.
func TestRunningCommandShowsItsLastLines(t *testing.T) {
	m := memoryModel(t)
	m.running = true
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "go test ./..."})
	for _, l := range []string{"ok  \tpkg/a\t0.2s", "ok  \tpkg/b\t0.4s", "--- FAIL: TestC (0.00s)"} {
		m.onEvent(agent.Event{Kind: agent.EvToolProgress, Tool: "run_shell_command", Text: l})
	}
	m.onEvent(agent.Event{Kind: agent.EvToolProgress, Tool: "agent", Sub: "builder", Text: "a subagent's line"})
	live := ansi.Strip(m.liveArea(120))
	rows := strings.Split(strings.TrimRight(live, "\n"), "\n")
	if len(rows) != 3 || !strings.Contains(rows[0], "go test ./...") {
		t.Fatalf("the running line and two rows under it:\n%s", live)
	}
	if rows[1] != "  │ ok      pkg/b    0.4s" || rows[2] != "  │ --- FAIL: TestC (0.00s)" {
		t.Fatalf("the last two lines, tabs as spaces: %q", rows[1:])
	}
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1"})
	if strings.Contains(m.liveArea(120), "│") {
		t.Fatal("they go when the command ends")
	}
}

// While the workflow panel shows the running step, the lines show alone.
func TestProgressRowsShowAloneInAWorkflow(t *testing.T) {
	m := memoryModel(t)
	m.running = true
	m.a.State().Workflow = &tools.Workflow{Goal: "tags", Phase: "build", Started: time.Now()}
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "verify", Summary: "the project's checks"})
	m.onEvent(agent.Event{Kind: agent.EvToolProgress, Tool: "verify", Text: "check 1 of 3 · python3 -m unittest -q " + strings.Repeat("x", 200)})
	live := strings.TrimRight(m.liveArea(80), "\n")
	if rows := strings.Split(ansi.Strip(live), "\n"); len(rows) != 1 || !strings.HasPrefix(rows[0], "  │ check 1 of 3") {
		t.Fatalf("one progress row, no running line:\n%s", ansi.Strip(live))
	}
	if w := ansi.StringWidth(live); w >= 80 {
		t.Fatalf("the row is cut to the width: %d", w)
	}
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "read_file", Summary: "a.go"})
	if strings.Contains(m.liveArea(80), "check 1 of 3") {
		t.Fatal("a new tool starts without the last one's lines")
	}
}
