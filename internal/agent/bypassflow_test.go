package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// notesPlan is a small plan whose check holds once notes.txt is written.
const notesPlan = "# Notes\n## Goal\nA notes file.\n## Checks\n- `test -f notes.txt`: the notes file is there\n"

// In Bypass a workflow goes from the plan to done with no question at all:
// the model's question is left to it, it approves its own plan, and each
// decision shows as a line, what was decided and why, goes to the session
// log and into /context's list.
func TestBypassWorkflowFromPlanToDoneAsksNothing(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("ask_user", map[string]string{"question": "Should the notes be plain text or Markdown?", "header": "Format", "options": `[{"label": "Plain text", "recommended": true}, {"label": "Markdown"}]`}),
		call("ask_user", map[string]string{"question": "Should the notes be plain text or Markdown?", "header": "Format", "options": `[{"label": "Plain text", "recommended": true}, {"label": "Markdown"}]`, "decision": "Plain text", "why": "nothing in the request needs formatting"}),
		call("write_file", map[string]string{"file_path": ".kyro/plans/notes.md", "content": notesPlan}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/notes.md", "then": "workflow", "why": "it is small and its check proves it"}),
		call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/notes.md"}),
		call("write_file", map[string]string{"file_path": "notes.txt", "content": "first note"}),
		call("verify", map[string]string{}),
		call("workflow", map[string]string{"action": "advance", "result": "notes.txt written; its check passes"}),
		call("workflow", map[string]string{"action": "advance", "result": "No proposals: the file is there as the plan says."}),
		call("workflow", map[string]string{"action": "advance", "result": "Nothing holds.", "confirmed": "[]"}),
		call("verify", map[string]string{}),
		call("workflow", map[string]string{"action": "advance", "phase": "done"}),
		"Done: notes.txt is written, plain text.",
	}, &seen)
	defer srv.Close()
	ui := &decisionUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	if err := a.Run(context.Background(), "write a notes file, with a workflow"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	log.Close()
	if len(ui.questions) != 0 || len(ui.asked) != 0 {
		t.Fatalf("asked %+v, permissions %+v", ui.questions, ui.asked)
	}
	if _, err := os.Stat(filepath.Join(root, "notes.txt")); err != nil {
		t.Fatal("the work was not done")
	}
	_, wf := a.State().Snapshot()
	if wf == nil || wf.Phase != "done" || wf.Stopped != "" {
		t.Fatalf("the workflow reaches done: %+v", wf)
	}
	if _, ran := wf.PhaseStart["fix"]; ran {
		t.Fatal("nothing confirmed, so no fix")
	}
	notes := noticesWith(ui, "Decided in Bypass: ")
	if len(notes) != 2 || notes[0] != "Decided in Bypass: Should the notes be plain text or Markdown? Plain text. Why: nothing in the request needs formatting." ||
		notes[1] != "Decided in Bypass: approved .kyro/plans/notes.md, workflow next. Why: it is small and its check proves it." {
		t.Fatalf("each decision shows as a line: %q", notes)
	}
	ds := a.RecentDecisions(20)
	if len(ds) != 2 || !strings.HasPrefix(ds[0].What, "approved .kyro/plans/notes.md") || ds[1].What != "Should the notes be plain text or Markdown? Plain text" {
		t.Fatalf("listed for /context, the latest first: %+v", ds)
	}
	if b, _ := os.ReadFile(log.Path); strings.Count(string(b), `"bypass_decision"`) != 2 {
		t.Fatalf("both in the session log: %s", b)
	}
	if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, tools.DecideYourself) {
		t.Fatalf("ask_user in Bypass: %q", got)
	}
	if got := fmt.Sprint(last(seen[2]).Content); !strings.Contains(got, "Bypass: you decided it in the user's place: Plain text.") {
		t.Fatalf("ask_user in Bypass, decided: %q", got)
	}
	if got := fmt.Sprint(last(seen[4]).Content); !strings.Contains(got, "Kyro approved .kyro/plans/notes.md in the user's place") || strings.Contains(got, "The user approved") {
		t.Fatalf("approve_plan in Bypass: %q", got)
	}
	plan := filepath.Join(root, ".kyro", "plans", "notes.md")
	if a.env.Approvals.Approved(plan) || !a.env.Approvals.ApprovedInBypass(plan) {
		t.Fatal("kept as approved by Kyro, not by the user")
	}
}

// A user who asks, in their own message, to be asked is asked, Bypass or
// not: the model is told to honour it, and ask_user and the plan box put
// the decisions to them.
func TestAskMeInTheMessageStillAsks(t *testing.T) {
	for _, msg := range []string{
		"ask me before you pick the database",
		"plan the notes and show me the plan first",
		"just a plan, do not build",
		"tell me if you have questions",
	} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("ask_user", map[string]string{"question": "Which database should the notes use?", "header": "Database", "options": `["SQLite", "Postgres"]`}),
			call("approve_plan", map[string]string{"plan_file": ".kyro/plans/x.md", "then": "keep"}),
			"Done.",
		}, &seen)
		ui := &decisionUI{answers: map[string]string{"Database": "SQLite", "Plan": "Keep it for later"}}
		a, _ := newTestAgent(t, srv.URL, permission.Full, ui, false)
		writeAgentPlan(t, a, "x.md")
		if err := a.Run(context.Background(), msg); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if len(ui.questions) != 2 || ui.questions[0].Header != "Database" || ui.questions[1].Header != "Plan" {
			t.Fatalf("%q: asked %+v", msg, ui.questions)
		}
		if got := fmt.Sprint(seen[0][len(seen[0])-1].Content); !strings.Contains(got, askMeNote) {
			t.Fatalf("%q: the model is told to honour it: %q", msg, got)
		}
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, "The user answered: SQLite") {
			t.Fatalf("%q: %q", msg, got)
		}
		if ds := a.RecentDecisions(20); len(ds) != 0 {
			t.Fatalf("%q: decided in their place: %+v", msg, ds)
		}
	}
	// Words that do not ask to be asked leave the decisions to the model.
	for _, msg := range []string{"don't ask me anything, just build it", "build the notes app", "do not build the docs, only the code"} {
		if tools.AsksToBeAsked(msg) {
			t.Errorf("%q does not ask to be asked", msg)
		}
	}
}

// The user's own "ask me" holds through the turns Kyro starts itself: in a
// turn for work that ended, a change of the checks is still put to them,
// and the model is told again to honour it, until they write again.
func TestAskMeHoldsInKyrosOwnTurns(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		"I will ask before I change them.",
		call("workflow", map[string]string{"action": "checks", "checks": `["test 1 = 1"]`, "reason": "the check has a typo"}),
		"Asked.",
		"Going on.",
		call("workflow", map[string]string{"action": "checks", "checks": `["test 2 = 2"]`, "reason": "another typo"}),
		"Changed.",
	}, &seen)
	defer srv.Close()
	ui := &decisionUI{answers: map[string]string{"Checks": "Change them"}}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	plan := filepath.Join(root, tools.PlansDir, "x.md")
	os.MkdirAll(filepath.Dir(plan), 0o755)
	if err := os.WriteFile(plan, []byte("# X\n## Checks\n- `true`: it runs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.env.Approvals.Record(plan)
	if r := (tools.WorkflowTool{}).Run(context.Background(), a.env, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	wake := func() {
		t.Helper()
		job := a.bg.StartAgentWith(tools.AgentStart{Role: "explorer", Task: "look"}, func(ctx context.Context, p tools.Progress) (string, error) { return "found it", nil })
		a.bg.Wait(context.Background(), job.ID, 5*time.Second)
		if err := a.Continue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Run(context.Background(), "ask me before you change the checks"); err != nil {
		t.Fatal(err)
	}
	first := len(seen)
	wake()
	if len(ui.questions) != 1 || ui.questions[0].Header != "Checks" {
		t.Fatalf("asked %+v", ui.questions)
	}
	if ds := a.RecentDecisions(20); len(ds) != 0 {
		t.Fatalf("decided in their place: %+v", ds)
	}
	if got := fmt.Sprint(last(seen[first]).Content); !strings.Contains(got, askMeNote) {
		t.Fatalf("the model is told again: %q", got)
	}
	// Their next message lets it go.
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	wake()
	a.bg.StopAll()
	if len(ui.questions) != 1 || len(a.RecentDecisions(20)) != 1 {
		t.Fatalf("asked %+v, decided %+v", ui.questions, a.RecentDecisions(20))
	}
}

// A plan Kyro approved in Bypass counts in Bypass only: in Ask the user is
// asked again, and a workflow does not start from it until they approve.
func TestBypassApprovalIsAskedAgainInAsk(t *testing.T) {
	var seen [][]provider.Message
	approve := call("approve_plan", map[string]string{"plan_file": ".kyro/plans/x.md", "then": "workflow"})
	start := call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/x.md"})
	srv := fakeQwen(t, []string{approve, "Approved.", start, "Refused.", approve, start, "Started."}, &seen)
	defer srv.Close()
	ui := &decisionUI{answers: map[string]string{"Plan": "Build it with a workflow"}}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	writeAgentPlan(t, a, "x.md")
	plan := filepath.Join(root, ".kyro", "plans", "x.md")
	if err := a.Run(context.Background(), "plan x"); err != nil {
		t.Fatal(err)
	}
	if len(ui.questions) != 0 || !a.env.Approvals.ApprovedInBypass(plan) || a.env.Approvals.Approved(plan) {
		t.Fatalf("approved by Kyro in Bypass: asked %+v", ui.questions)
	}
	a.SetMode(permission.Ask)
	if err := a.Run(context.Background(), "build x"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(last(seen[3]).Content); !strings.Contains(got, "is not approved as it is now") {
		t.Fatalf("Ask does not take Kyro's approval: %q", got)
	}
	if _, wf := a.State().Snapshot(); wf != nil {
		t.Fatalf("no workflow from a plan the user has not approved: %+v", wf)
	}
	if err := a.Run(context.Background(), "approve it then"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	if len(ui.questions) != 1 || ui.questions[0].Header != "Plan" || !a.env.Approvals.Approved(plan) {
		t.Fatalf("asked again in Ask: %+v", ui.questions)
	}
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
		t.Fatalf("the workflow starts once the user approved: %+v", wf)
	}
}

// Kyro's own settings files are still asked about in Bypass: the owner's
// protection holds whoever decides.
func TestKyroSettingsStillAskInBypass(t *testing.T) {
	ui := &recUI{}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, false)
	got, _ := callTool(t, a, ui, "write_file", map[string]any{"file_path": ".kyro/settings.json", "content": "{}\n"})
	if len(ui.asked) != 1 || ui.asked[0].Tool != "write_file" {
		t.Fatalf("asked %+v, the model is told %q", ui.asked, got)
	}
	if _, err := os.Stat(filepath.Join(root, ".kyro", "settings.json")); err == nil {
		t.Fatal("written without the user's yes")
	}
	if ds := a.RecentDecisions(20); len(ds) != 0 {
		t.Fatalf("not the model's to decide: %+v", ds)
	}
}

// A second workflow in one session counts its tokens from its own start:
// zero when it starts, whatever the first one used.
func TestSecondWorkflowTokensStartAtZero(t *testing.T) {
	var seen [][]provider.Message
	start := func(name string) string {
		return call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/" + name})
	}
	srv := fakeQwen(t, []string{start("one.md"), "Started.", call("workflow", map[string]string{"action": "stop", "reason": "the user asked"}), start("two.md"), "Started."}, &seen)
	defer srv.Close()
	ui := &tokensAtStart{decisionUI: &decisionUI{}}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	ui.a = a
	for _, name := range []string{"one.md", "two.md"} {
		p := filepath.Join(a.cfg.Root, tools.PlansDir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("# "+name+"\n## Checks\n- `true`: it runs\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.env.Approvals.Record(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Run(context.Background(), "build one"); err != nil {
		t.Fatal(err)
	}
	if a.WorkflowTokens() == 0 {
		t.Fatal("the first workflow used tokens")
	}
	if err := a.Run(context.Background(), "stop it and build two"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	_, wf := a.State().Snapshot()
	if wf == nil || wf.PlanFile != ".kyro/plans/two.md" || wf.Phase != "build" {
		t.Fatalf("the second workflow runs: %+v", wf)
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.atStart) != 2 || ui.atStart[0] != 0 || ui.atStart[1] != 0 {
		t.Fatalf("each workflow starts at zero tokens: %v", ui.atStart)
	}
	if a.WorkflowTokens() >= a.SessionTokens() {
		t.Fatalf("the second counts only its own: %d of %d", a.WorkflowTokens(), a.SessionTokens())
	}
}

// tokensAtStart notes the workflow's tokens as each workflow start ends.
type tokensAtStart struct {
	*decisionUI
	a       *Agent
	mu      sync.Mutex
	atStart []int64
}

func (u *tokensAtStart) Event(e Event) {
	if e.Kind == EvToolEnd && e.Tool == "workflow" && strings.HasPrefix(e.Display, "build · ") {
		u.mu.Lock()
		u.atStart = append(u.atStart, u.a.WorkflowTokens())
		u.mu.Unlock()
	}
	u.decisionUI.Event(e)
}
