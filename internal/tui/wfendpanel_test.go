package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func doneWorkflow(stopped bool) *tools.Workflow {
	now := time.Now()
	start := now.Add(-9*time.Minute - 52*time.Second)
	wf := &tools.Workflow{Goal: "Add tags to notes", Phase: "done", Started: start,
		PhaseStart: map[string]time.Time{"plan": start, "build": start.Add(3 * time.Minute), "review": start.Add(6 * time.Minute), "critique": start.Add(7 * time.Minute), "final_checks": start.Add(9 * time.Minute)},
		PhaseEnd:   map[string]time.Time{"plan": start.Add(3 * time.Minute), "build": start.Add(6 * time.Minute), "review": start.Add(7 * time.Minute), "critique": start.Add(9 * time.Minute), "final_checks": now, "done": now},
		Results:    map[string]string{}}
	if stopped {
		wf.Stopped, wf.StoppedIn = "the user asked", "review"
		wf.PhaseEnd = map[string]time.Time{"plan": start.Add(3 * time.Minute), "build": start.Add(6 * time.Minute), "review": now, "done": now}
		delete(wf.PhaseStart, "critique")
		delete(wf.PhaseStart, "final_checks")
	}
	return wf
}

func sidebarText(m *model) string {
	return ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 44), "\n"))
}

// A finished workflow keeps its panel, each step with its time and a last
// row with the total, until the next message.
func TestDoneWorkflowPanelStaysUntilTheNextMessage(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	wf := doneWorkflow(false)
	m.sentAt = wf.Started.Add(-time.Second)
	m.a.State().Workflow = wf
	side := sidebarText(m)
	for _, want := range []string{"WORKFLOW", "✓ Plan", "✓ Build", "✓ Review", "✓ Critique", "– Fix", "✓ Final checks", "✓ Done · " + span(wfElapsed(wf))} {
		if !strings.Contains(side, want) {
			t.Errorf("%q missing:\n%s", want, side)
		}
	}
	if !strings.Contains(side, "✓ Plan") || !strings.Contains(strings.Split(side[strings.Index(side, "✓ Plan"):], "\n")[0], span(3*time.Minute)) {
		t.Errorf("a finished step keeps its time:\n%s", side)
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "tab: the work") {
		t.Errorf("the hint after done: %q", bar)
	}
	// The next message: the panel goes.
	m.sentAt = time.Now()
	if side := sidebarText(m); strings.Contains(side, "WORKFLOW") {
		t.Errorf("the panel stays after the next message:\n%s", side)
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "tab: the work") {
		t.Errorf("the work view still holds the run: %q", bar)
	}
}

func TestStoppedWorkflowPanelSaysWhere(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	wf := doneWorkflow(true)
	m.sentAt = wf.Started.Add(-time.Second)
	m.a.State().Workflow = wf
	side := sidebarText(m)
	for _, want := range []string{"✓ Plan", "✓ Build", "■ Review", "○ Critique", "■ Stopped in Review"} {
		if !strings.Contains(side, want) {
			t.Errorf("%q missing:\n%s", want, side)
		}
	}
	if strings.Contains(side, "✓ Done") {
		t.Errorf("a stopped workflow is not done:\n%s", side)
	}
}

// While a reviewer reads the plan inside the workflow call, the working
// line says so and how to watch it.
func TestWorkingLineNamesThePlanReview(t *testing.T) {
	m := buildScene(t, 100, 30)
	wf := m.a.State().Workflow
	wf.Phase, wf.PhaseStart, wf.PhaseEnd = "plan", map[string]time.Time{"plan": wf.Started}, map[string]time.Time{}
	reviewer := agent.Run{ID: 1, Role: "reviewer", Phase: "plan", BgID: 3, State: "running", Started: time.Now()}
	m.fr.runs = func() []agent.Run { return []agent.Run{reviewer} }
	if v := ansi.Strip(m.bottomArea()); !strings.Contains(v, "Reviewing the plan · reviewer (agent 3) · tab to watch") {
		t.Fatalf("the working line:\n%s", v)
	}
	// Outside the workflow call the line is the usual one.
	m.mainTool = ""
	if v := ansi.Strip(m.bottomArea()); strings.Contains(v, "Reviewing the plan") {
		t.Fatalf("no workflow call:\n%s", v)
	}
	// /plan: approve_plan with no workflow running.
	m.mainTool = "approve_plan"
	m.a.State().Workflow = nil
	reviewer.Phase = ""
	if v := ansi.Strip(m.bottomArea()); !strings.Contains(v, "Reviewing the plan") {
		t.Fatalf("approve_plan for /plan:\n%s", v)
	}
	// A reviewer of the build is not a plan review.
	m.mainTool = "workflow"
	m.a.State().Workflow = wf
	wf.Phase = "review"
	reviewer.Phase = "review"
	if v := ansi.Strip(m.bottomArea()); strings.Contains(v, "Reviewing the plan") {
		t.Fatalf("a review-step reviewer:\n%s", v)
	}
}
