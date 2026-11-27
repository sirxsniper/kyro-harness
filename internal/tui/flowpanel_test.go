package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestWorkflowPanelShowsSixSteps(t *testing.T) {
	m := thinkingModel(t)
	m.Update(teaSize(120, 40))
	now := time.Now()
	wf := &tools.Workflow{Goal: "Add pin and unpin", Phase: "final_checks", Started: now.Add(-5 * time.Minute), Results: map[string]string{"plan": "Pin notes", "review": "2 findings", "critique": "no findings"},
		PhaseStart: map[string]time.Time{"plan": now.Add(-5 * time.Minute), "build": now.Add(-4 * time.Minute), "review": now.Add(-3 * time.Minute), "critique": now.Add(-2 * time.Minute), "final_checks": now.Add(-30 * time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-4 * time.Minute), "build": now.Add(-3 * time.Minute), "review": now.Add(-2 * time.Minute), "critique": now.Add(-30 * time.Second)}}
	m.running = true
	m.activeTool = &agent.Event{Tool: "verify", Summary: "go test ./..."}
	out := ansi.Strip(m.workflowPanel(wf))
	for _, want := range []string{"Add pin and unpin", "✓ Plan", "✓ Build", "✓ Review", "✓ Critique", "– Fix", "nothing to fix", "Final checks", "Checks go test ./...", span(time.Minute)} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	for _, old := range []string{"Verify ·", "Test", "Done", "of 8"} {
		if strings.Contains(out, old) {
			t.Errorf("the old phase %q shows:\n%s", old, out)
		}
	}
	if rows := strings.Count(out, "\n") + 1; rows != 9 {
		t.Errorf("a title, six steps and the frame: %d rows\n%s", rows, out)
	}
	m.Update(teaSize(120, 20))
	if short := ansi.Strip(m.workflowPanel(wf)); strings.Count(short, "\n")+1 != 4 || !strings.Contains(short, "Final checks") {
		t.Errorf("a short window gets the steps on one line:\n%s", short)
	}
}

func TestSubagentStepsStayOutOfTheConversation(t *testing.T) {
	m := thinkingModel(t)
	before := len(m.printed)
	m.onEvent(agent.Event{Kind: agent.EvNotice, Sub: "reviewer", Level: "info", Text: "Reviewer started with a clean context · agent 1"})
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Sub: "reviewer", Tool: "read_file", Summary: "a.go"})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Sub: "reviewer", Tool: "read_file", Summary: "a.go", Display: "83 lines"})
	if len(m.printed) != before || m.toolCount != 0 {
		t.Fatalf("a subagent's steps and news are not printed: %d blocks", len(m.printed)-before)
	}
	m.onEvent(agent.Event{Kind: agent.EvNotice, Sub: "reviewer", Level: "warn", Text: "The model server is not answering"})
	if len(m.printed) != before+1 {
		t.Fatal("a subagent's warning still shows")
	}
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "b.go", Display: "10 lines"})
	if len(m.printed) != before+2 || m.toolCount != 1 {
		t.Fatal("the main agent's own steps show")
	}
}
