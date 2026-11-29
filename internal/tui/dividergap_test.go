package tui

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// A phase divider stands apart: one blank row above it and one below,
// whatever comes before and after.
func TestPhaseDividerHasRoomAroundIt(t *testing.T) {
	m := memoryModel(t)
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/cli.py", Display: "notes/cli.py · 96 lines"})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "start", Display: "build · .kyro/plans/units.md"})
	m.streamFeed("Building it now.\n")
	m.streamFlush()
	got := printedText(m)
	i := -1
	for k, l := range got {
		if strings.Contains(l, "● Build") {
			i = k
		}
	}
	if i < 2 || i+2 >= len(got) {
		t.Fatalf("divider not found:\n%s", strings.Join(got, "\n"))
	}
	if got[i-1] != "" || got[i+1] != "" || got[i-2] == "" || got[i+2] == "" {
		t.Fatalf("one blank row above and one below the divider:\n%s", strings.Join(got, "\n"))
	}
	if !strings.HasPrefix(got[i+2], "◆ Building it now.") {
		t.Fatalf("the reply follows the blank row:\n%s", strings.Join(got, "\n"))
	}

	// After a blank row there is no second one.
	m = memoryModel(t)
	m.emit(static(""))
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "advance", Display: "build → review"})
	got = printedText(m)
	n := len(got)
	if n < 4 || got[n-4] == "" || got[n-3] != "" || !strings.Contains(got[n-2], "● Review") || got[n-1] != "" {
		t.Fatalf("never two blank rows:\n%q", got)
	}
}

// Kyro's note that it carries on with ended work stands apart from the
// reply that follows.
func TestWakeNoteHasRoomBeforeTheReply(t *testing.T) {
	_, m := endedJobModel(t)
	if m.wake() == nil {
		t.Fatal("the ended job wakes Kyro")
	}
	m.streamFeed("The job finished; carrying on.\n")
	got := printedText(m)
	n := len(got)
	if n < 3 || !strings.Contains(got[n-3], "Kyro carries on") || got[n-2] != "" || !strings.HasPrefix(got[n-1], "◆ The job finished") {
		t.Fatalf("one blank row between the note and the reply:\n%q", got)
	}
}
