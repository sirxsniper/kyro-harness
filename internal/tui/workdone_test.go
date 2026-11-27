package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// An agent that made no tool call has no "what it has done" heading over
// nothing: its task, then its report. One still at work keeps the heading
// over what it is doing.
func TestAgentWithNoToolCallsHasNoEmptyHeading(t *testing.T) {
	m := memoryModel(t)
	r := agent.Run{ID: 41, Role: "explorer", Task: "Find where notes are saved.", State: "finished", Started: time.Now().Add(-9 * time.Second), Ended: time.Now(), Tokens: 900,
		Report: "Notes are saved in notes/store.py."}
	for _, w := range []int{120, 80, 50} {
		out := ansi.Strip(strings.Join(m.agentDetail(r, w), "\n"))
		if strings.Contains(out, "WHAT IT HAS DONE") || !strings.Contains(out, "ITS TASK") || !strings.Contains(out, "ITS REPORT") {
			t.Fatalf("width %d: finished with no tool calls:\n%s", w, out)
		}
		if !strings.Contains(out, "Find where notes are saved.\n\nITS REPORT") {
			t.Fatalf("width %d: the report follows the task:\n%s", w, out)
		}
	}
	run := agent.Run{ID: 42, Role: "explorer", Task: "Find where notes are saved.", State: "running", Started: time.Now().Add(-3 * time.Second)}
	if out := ansi.Strip(strings.Join(m.agentDetail(run, 120), "\n")); !strings.Contains(out, "WHAT IT HAS DONE") || !strings.Contains(out, "thinking…") {
		t.Fatalf("running with no step yet:\n%s", out)
	}
	run.Activity = "Search notes · reading"
	if out := ansi.Strip(strings.Join(m.agentDetail(run, 120), "\n")); !strings.Contains(out, "WHAT IT HAS DONE") || !strings.Contains(out, "Search notes · reading") {
		t.Fatalf("running with an activity:\n%s", out)
	}
}
