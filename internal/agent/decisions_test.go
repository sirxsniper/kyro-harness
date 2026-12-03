package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// decisionUI answers each question by its header and records it, with
// whether the turn had already ended when it came.
type decisionUI struct {
	recUI
	mu        sync.Mutex
	answers   map[string]string
	questions []tools.Question
	ended     bool
	late      bool
}

func (u *decisionUI) Event(e Event) {
	u.mu.Lock()
	if e.Kind == EvTurnEnd {
		u.ended = true
	}
	u.mu.Unlock()
	u.recUI.Event(e)
}

func (u *decisionUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.late = u.late || u.ended
	u.questions = append(u.questions, q)
	return u.answers[q.Header], nil
}

// decision is one of the user's decisions: the call that brings it up, what
// sets the stage for it, the header of its question and the answer given,
// what the model is told once the user answers, and what it is told where
// no one can answer.
type decision struct {
	name, header, answer string
	call                 string
	setup                func(t *testing.T, a *Agent)
	answered, headless   string
}

func writeAgentPlan(t *testing.T, a *Agent, name string) string {
	t.Helper()
	p := filepath.Join(a.cfg.Root, tools.PlansDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# X\n## Goal\nA change.\n## Checks\n- `test 1 = 2`: it holds\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// startAgentWorkflow starts a workflow at build from an approved plan.
func startAgentWorkflow(t *testing.T, a *Agent) {
	t.Helper()
	p := writeAgentPlan(t, a, "x.md")
	if err := a.env.Approvals.Record(p); err != nil {
		t.Fatal(err)
	}
	if r := (tools.WorkflowTool{}).Run(context.Background(), a.env, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
}

var decisions = []decision{
	{
		name: "ask_user", header: "Database", answer: "Postgres",
		call:     call("ask_user", map[string]string{"question": "Which database should the notes use?", "header": "Database", "options": `["SQLite", "Postgres"]`}),
		answered: "The user answered: Postgres",
		headless: "no one can answer in headless mode",
	},
	{
		name: "plan approval", header: "Plan", answer: "Keep it for later",
		call:     call("approve_plan", map[string]string{"plan_file": ".kyro/plans/x.md", "then": "keep"}),
		setup:    func(t *testing.T, a *Agent) { writeAgentPlan(t, a, "x.md") },
		answered: "They chose: keep it for later.",
		headless: "Next: keep it for later.",
	},
	{
		name: "goal criteria", header: "Goal", answer: "Yes, these are right",
		call:     call("workflow", map[string]string{"action": "agree", "goal": "The tests pass", "criteria": `[{"check": "true", "proves": "it runs"}]`}),
		setup:    func(t *testing.T, a *Agent) { a.state.StartGoal("the tests pass") },
		answered: "The user agreed the criteria",
		headless: "No one was asked (no one can answer here)",
	},
	{
		name: "checks change", header: "Checks", answer: "Change them",
		call:     call("workflow", map[string]string{"action": "checks", "checks": `["test 1 = 1"]`, "reason": "the check has a typo"}),
		setup:    startAgentWorkflow,
		answered: "The user approved the new checks",
		headless: "cannot be asked here",
	},
	{
		name: "stopping a workflow", header: "Workflow", answer: "Keep going",
		call:     call("workflow", map[string]string{"action": "stop", "reason": "the build is slow"}),
		setup:    startAgentWorkflow,
		answered: "The user kept the workflow going",
		headless: "a workflow stops only when the user asks for it",
	},
}

// Bypass skips permission questions only: with someone to answer, each of
// the user's decisions is asked in the turn, the moment it comes up, and
// the answer goes back to the model in the same turn. Nothing is left to
// show after the turn. It holds for a session started in Bypass and for
// one switched to it.
func TestBypassStillAsksTheUsersDecisions(t *testing.T) {
	for _, d := range decisions {
		for _, how := range []string{"started in Bypass", "switched to Bypass"} {
			var seen [][]provider.Message
			srv := fakeQwen(t, []string{d.call, "Done."}, &seen)
			ui := &decisionUI{answers: map[string]string{d.header: d.answer}}
			mode := permission.Full
			if how == "switched to Bypass" {
				mode = permission.Ask
			}
			a, _ := newTestAgent(t, srv.URL, mode, ui, false)
			a.SetMode(permission.Full)
			if d.setup != nil {
				d.setup(t, a)
			}
			if err := a.Run(context.Background(), "go on"); err != nil {
				t.Fatal(err)
			}
			a.bg.StopAll()
			srv.Close()
			if len(ui.questions) != 1 || ui.questions[0].Header != d.header || ui.late {
				t.Fatalf("%s, %s: asked %+v, after the turn %v", d.name, how, ui.questions, ui.late)
			}
			if len(seen) < 2 {
				t.Fatalf("%s, %s: %d requests", d.name, how, len(seen))
			}
			if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, d.answered) {
				t.Fatalf("%s, %s: the model is told %q", d.name, how, got)
			}
		}
	}
}

// Where no one can answer (headless, here in Bypass), nothing is asked and
// each decision keeps its no-one-to-ask path.
func TestHeadlessKeepsItsDecisions(t *testing.T) {
	for _, d := range decisions {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{d.call, "Done."}, &seen)
		ui := &decisionUI{answers: map[string]string{d.header: d.answer}}
		a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
		if a.env.Ask != nil {
			t.Fatal("no one can answer headless")
		}
		if d.setup != nil {
			d.setup(t, a)
		}
		if err := a.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		a.bg.StopAll()
		srv.Close()
		if len(ui.questions) != 0 {
			t.Fatalf("%s: asked %+v", d.name, ui.questions)
		}
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, d.headless) {
			t.Fatalf("%s: the model is told %q", d.name, got)
		}
	}
}

// Who to commit as is the user's to type, in every mode: offered a name and
// email, the model is told to ask with no options; where no one can answer,
// to leave the commit undone.
func TestCommitIdentityIsTheUsers(t *testing.T) {
	ask := call("ask_user", map[string]string{"question": "Git has no user.name or user.email set. What name and email should the commit use?", "header": "Commit author", "options": `["Sam Taylor <sam@example.com>", "Admin <admin@example.com>"]`})
	for _, headless := range []bool{false, true} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{ask, "Done."}, &seen)
		ui := &decisionUI{}
		a, _ := newTestAgent(t, srv.URL, permission.Full, ui, headless)
		if err := a.Run(context.Background(), "commit it"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		want := "Ask what to commit as with no options"
		if headless {
			want = "Leave the commit undone"
		}
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, want) || len(ui.questions) != 0 {
			t.Fatalf("headless %v: %q, asked %+v", headless, got, ui.questions)
		}
	}
}
