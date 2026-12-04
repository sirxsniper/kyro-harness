package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A workflow builds an approved plan: the panel shows its five steps in
// their order (build, critique, review, fix, final checks), and no Plan
// step.
func TestWorkflowPanelShowsFiveSteps(t *testing.T) {
	m := thinkingModel(t)
	m.Update(teaSize(120, 40))
	now := time.Now()
	wf := &tools.Workflow{Goal: "Add pin and unpin", Phase: "final_checks", Started: now.Add(-4 * time.Minute), Results: map[string]string{"build": "Pinned notes", "critique": "2 proposals", "review": "nothing confirmed"},
		PlanFile:   ".kyro/plans/pin.md",
		PhaseStart: map[string]time.Time{"build": now.Add(-4 * time.Minute), "critique": now.Add(-3 * time.Minute), "review": now.Add(-2 * time.Minute), "final_checks": now.Add(-30 * time.Second)},
		PhaseEnd:   map[string]time.Time{"build": now.Add(-3 * time.Minute), "critique": now.Add(-2 * time.Minute), "review": now.Add(-30 * time.Second)}}
	m.running = true
	m.activeTool = &agent.Event{Tool: "verify", Summary: "go test ./..."}
	out := ansi.Strip(m.workflowPanel(wf))
	for _, want := range []string{"Add pin and unpin", "✓ Build", "Pinned notes", "✓ Review", "✓ Critique", "– Fix", "nothing to fix", "Final checks", "Checks go test ./...", span(time.Minute)} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	for _, old := range []string{"Plan", "Verify ·", "Test", "Done", "of 8"} {
		if strings.Contains(out, old) {
			t.Errorf("the old phase %q shows:\n%s", old, out)
		}
	}
	if rows := strings.Count(out, "\n") + 1; rows != 8 {
		t.Errorf("a title, five steps and the frame: %d rows\n%s", rows, out)
	}
	if strings.Index(out, "Critique") > strings.Index(out, "Review") {
		t.Errorf("the critique comes before the review:\n%s", out)
	}
	if chips := ansi.Strip(phaseChips(wf, 200)); chips != "✓ Build ─ ✓ Critique ─ ✓ Review ─ – Fix ─  ● Final checks " {
		t.Errorf("the steps on one line: %q", chips)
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

// /help lists the workflow's phases with /build, and /plan as the plan
// mode: no Plan step.
func TestHelpListsTheWorkflowPhases(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	help := strings.Join(strings.Fields(ansi.Strip(m.helpBlock()(160))), " ")
	for _, want := range []string{
		"/build Build a plan from .kyro/plans/ with a workflow: build, critique, review, fix, final checks",
		"/plan Find out what the work needs, ask you what only you decide, and write a plan to approve",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("%q missing:\n%s", want, help)
		}
	}
}
