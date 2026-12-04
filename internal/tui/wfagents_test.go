package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// twoWorkflowRuns are the agents of a session that ran a workflow before
// the one that runs since second: its builder, critic and reviewer, an
// explorer of the turn in between, and the second workflow's builder and
// critic.
func twoWorkflowRuns(first, second, now time.Time) []agent.Run {
	return []agent.Run{
		{ID: 1, Role: "builder", Phase: "build", State: "finished", Started: first, Ended: first.Add(time.Minute)},
		{ID: 2, Role: "critic", Phase: "critique", State: "finished", Started: first.Add(2 * time.Minute), Ended: first.Add(3 * time.Minute)},
		{ID: 3, Role: "reviewer", Phase: "review", State: "finished", Started: first.Add(4 * time.Minute), Ended: first.Add(5 * time.Minute)},
		{ID: 4, Role: "explorer", State: "finished", Started: second.Add(-time.Minute), Ended: second.Add(-30 * time.Second)},
		{ID: 5, Role: "builder", Phase: "build", State: "finished", Started: second.Add(time.Second), Ended: now.Add(-time.Minute)},
		{ID: 6, Role: "critic", Phase: "critique", State: "running", Started: now.Add(-30 * time.Second)},
	}
}

// A new workflow starts with a clean agents list: the work view lists only
// the agents started since it began, the count in its panel agrees, and
// those of earlier workflows and turns are left to /jobs and the session
// log. Without a workflow every agent is listed, as before.
func TestNewWorkflowListsOnlyItsOwnAgents(t *testing.T) {
	m := memoryModel(t)
	now := time.Now()
	first, second := now.Add(-20*time.Minute), now.Add(-5*time.Minute)
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "critique", Started: second, PlanFile: ".kyro/plans/tags.md", Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": second, "critique": now.Add(-time.Minute)}, PhaseEnd: map[string]time.Time{"build": now.Add(-time.Minute)}}
	m.fr.runs = func() []agent.Run { return twoWorkflowRuns(first, second, now) }
	m.work = &workView{}
	agentIDs := func() []int {
		var ids []int
		for _, it := range m.workItems() {
			if it.kind == "agent" {
				ids = append(ids, it.run.ID)
			}
		}
		return ids
	}
	if got := fmt.Sprint(agentIDs()); got != "[6 5]" {
		t.Fatalf("the second workflow's agents only, the running one first: %s", got)
	}
	detail := ansi.Strip(strings.Join(m.workflowDetail(100), "\n"))
	if !strings.Contains(detail, "2 agents") {
		t.Fatalf("the count agrees with the list:\n%s", detail)
	}
	side := ansi.Strip(strings.Join(m.workSidebar(m.workItems(), 44, 40), "\n"))
	if strings.Count(side, "builder") != 1 || strings.Count(side, "critic") != 1 || strings.Contains(side, "reviewer") || strings.Contains(side, "explorer") {
		t.Fatalf("earlier agents leave the list:\n%s", side)
	}
	// Until the next message a finished workflow keeps its own list.
	m.a.State().Workflow.Phase = "done"
	m.a.State().Workflow.PhaseEnd["done"] = now
	m.sentAt = second.Add(-time.Minute)
	if got := fmt.Sprint(agentIDs()); got != "[6 5]" {
		t.Fatalf("a finished workflow still shown: %s", got)
	}
	// Without a workflow nothing changes.
	m.a.State().Workflow = nil
	if got := fmt.Sprint(agentIDs()); got != "[6 5 4 3 2 1]" {
		t.Fatalf("without a workflow every agent: %s", got)
	}
}

// The workflow's figures count from its own start: its time, its tokens
// (zero when it starts) and its steps' times, whatever an earlier workflow
// used.
func TestNewWorkflowFiguresCountFromItsStart(t *testing.T) {
	m := memoryModel(t)
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "build", Started: now.Add(-90 * time.Second), Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": now.Add(-90 * time.Second)}, PhaseEnd: map[string]time.Time{}}
	m.fr.runs = func() []agent.Run { return twoWorkflowRuns(now.Add(-time.Hour), now.Add(-90*time.Second), now) }
	m.fr.wfTokens = func() int64 { return 0 }
	m.work = &workView{}
	detail := ansi.Strip(strings.Join(m.workflowDetail(100), "\n"))
	if !strings.Contains(detail, "Workflow  "+span(wfElapsed(m.a.State().Workflow))) || !strings.Contains(detail, "0 tokens") || strings.Contains(detail, "1h") {
		t.Fatalf("the figures are this workflow's:\n%s", detail)
	}
}

// The sidebar lists a workflow's phases in their order: build, critique,
// review, fix, final checks.
func TestSidebarListsThePhasesInTheirOrder(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "review", Started: now.Add(-5 * time.Minute), Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": now.Add(-5 * time.Minute), "critique": now.Add(-3 * time.Minute), "review": now.Add(-time.Minute)},
		PhaseEnd:   map[string]time.Time{"build": now.Add(-3 * time.Minute), "critique": now.Add(-time.Minute)}}
	m.fr.runs = func() []agent.Run { return nil }
	side := sidebarText(m)
	at := -1
	for _, step := range []string{"✓ Build", "✓ Critique", "Review", "○ Fix", "○ Final checks"} {
		i := strings.Index(side, step)
		if i < 0 || i < at {
			t.Fatalf("%q out of order or missing:\n%s", step, side)
		}
		at = i
	}
	if strings.Contains(side, "round") {
		t.Fatalf("no fix rounds:\n%s", side)
	}
}

// /context lists what the model decided in the user's place in Bypass, the
// latest first, each with what was decided and why.
func TestContextListsTheDecisionsMadeInBypass(t *testing.T) {
	ask := "<tool_call>\n<function=ask_user>\n<parameter=question>\nPlain text or Markdown?\n</parameter>\n<parameter=decision>\nPlain text\n</parameter>\n<parameter=why>\nthe request names a notes file\n</parameter>\n</function>\n</tool_call>"
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := "Plain text: the request names a notes file."
		if n.Add(1) == 1 {
			reply = ask
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	}))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 40))
	if strings.Contains(ansi.Strip(m.contextView()), "Decided in Bypass") {
		t.Fatal("nothing decided yet")
	}
	if err := a.Run(context.Background(), "write the notes"); err != nil {
		t.Fatal(err)
	}
	v := ansi.Strip(m.contextView())
	if !strings.Contains(v, "Decided in Bypass") || !strings.Contains(v, "Plain text or Markdown? Plain text. Why: the request names a notes file.") {
		t.Fatalf("/context:\n%s", v)
	}
}

// A workflow whose final checks failed says so where it shows stopped: no
// fix after them, the owner decides.
func TestChecksFailedShowsInTheSidebar(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	now := time.Now()
	wf := &tools.Workflow{Goal: "Add tags", Phase: "done", Started: now.Add(-5 * time.Minute), Stopped: tools.FinalChecksFailed, StoppedIn: "final_checks",
		Results:    map[string]string{"final_checks": "`go test ./...` failed"},
		PhaseStart: map[string]time.Time{"build": now.Add(-5 * time.Minute), "critique": now.Add(-4 * time.Minute), "review": now.Add(-3 * time.Minute), "final_checks": now.Add(-time.Minute)},
		PhaseEnd:   map[string]time.Time{"build": now.Add(-4 * time.Minute), "critique": now.Add(-3 * time.Minute), "review": now.Add(-time.Minute), "final_checks": now, "done": now}}
	m.sentAt = wf.Started.Add(-time.Second)
	m.a.State().Workflow = wf
	m.fr.runs = func() []agent.Run { return nil }
	side := sidebarText(m)
	for _, want := range []string{"✓ Review", "– Fix", "■ Final checks", "■ Stopped in Final checks · checks failed"} {
		if !strings.Contains(side, want) {
			t.Errorf("%q missing:\n%s", want, side)
		}
	}
	m.work = &workView{}
	detail := ansi.Strip(strings.Join(m.workflowDetail(100), "\n"))
	if !strings.Contains(detail, "Stopped in Final checks · checks failed") || !strings.Contains(detail, "`go test ./...` failed") {
		t.Fatalf("the work view says what failed:\n%s", detail)
	}
}
