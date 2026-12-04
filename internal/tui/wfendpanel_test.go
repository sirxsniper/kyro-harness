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
		PhaseStart: map[string]time.Time{"build": start, "critique": start.Add(6 * time.Minute), "review": start.Add(7 * time.Minute), "final_checks": start.Add(9 * time.Minute)},
		PhaseEnd:   map[string]time.Time{"build": start.Add(6 * time.Minute), "critique": start.Add(7 * time.Minute), "review": start.Add(9 * time.Minute), "final_checks": now, "done": now},
		Results:    map[string]string{}}
	if stopped {
		wf.Stopped, wf.StoppedIn = "the user asked", "critique"
		wf.PhaseEnd = map[string]time.Time{"build": start.Add(6 * time.Minute), "critique": now, "done": now}
		delete(wf.PhaseStart, "review")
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
	for _, want := range []string{"WORKFLOW", "✓ Build", "✓ Review", "✓ Critique", "– Fix", "✓ Final checks", "✓ Done · " + span(wfElapsed(wf))} {
		if !strings.Contains(side, want) {
			t.Errorf("%q missing:\n%s", want, side)
		}
	}
	if strings.Contains(side, "Plan") {
		t.Errorf("no Plan step:\n%s", side)
	}
	if !strings.Contains(side, "✓ Build") || !strings.Contains(strings.Split(side[strings.Index(side, "✓ Build"):], "\n")[0], span(6*time.Minute)) {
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
	for _, want := range []string{"✓ Build", "■ Critique", "○ Review", "■ Stopped in Critique"} {
		if !strings.Contains(side, want) {
			t.Errorf("%q missing:\n%s", want, side)
		}
	}
	if strings.Contains(side, "✓ Done") {
		t.Errorf("a stopped workflow is not done:\n%s", side)
	}
}

// While a reviewer reads the plan inside the approve_plan call, the
// working line says so and how to watch it.
func TestWorkingLineNamesThePlanReview(t *testing.T) {
	m := buildScene(t, 100, 30)
	wf := m.a.State().Workflow
	m.a.State().Workflow = nil
	m.mainTool = "approve_plan"
	reviewer := agent.Run{ID: 1, Role: "reviewer", BgID: 3, State: "running", Started: time.Now()}
	m.fr.runs = func() []agent.Run { return []agent.Run{reviewer} }
	if v := ansi.Strip(m.bottomArea()); !strings.Contains(v, "Reviewing the plan · reviewer (agent 3) · tab to watch") {
		t.Fatalf("the working line:\n%s", v)
	}
	// Outside the approve_plan call the line is the usual one.
	for _, tool := range []string{"", "workflow"} {
		m.mainTool = tool
		if v := ansi.Strip(m.bottomArea()); strings.Contains(v, "Reviewing the plan") {
			t.Fatalf("no approve_plan call (%q):\n%s", tool, v)
		}
	}
	// A reviewer of the build is not a plan review.
	m.mainTool = "approve_plan"
	m.a.State().Workflow = wf
	wf.Phase = "review"
	reviewer.Phase = "review"
	m.fr.runs = func() []agent.Run { return []agent.Run{reviewer} }
	if v := ansi.Strip(m.bottomArea()); strings.Contains(v, "Reviewing the plan") {
		t.Fatalf("a review-step reviewer:\n%s", v)
	}
}
