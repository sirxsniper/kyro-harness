package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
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
		name: "who to commit as", header: "Commit author", answer: "Dan <dan@example.com>",
		call:     call("ask_user", map[string]string{"question": "Git has no user.name or user.email set. What name and email should the commit use?", "header": "Commit author"}),
		answered: "The user answered: Dan <dan@example.com>",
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

// reTimeStamp is the time an approval names, which differs from run to run.
var reTimeStamp = regexp.MustCompile(`\(\d{1,2} [A-Z][a-z]{2} \d\d:\d\d\)`)

// Every decision Kyro puts to the user is asked exactly as in Auto in Ask
// and in Bypass, whether the session started in Bypass or switched to it:
// one question with the same header, in the turn, and the model is told
// the user's answer in the same words. Nothing is decided in the user's
// place, shown as a decision or kept in the session log as one.
func TestEveryModeAsksTheUsersDecisions(t *testing.T) {
	for _, d := range decisions {
		told := map[string]string{}
		for _, how := range []string{"Ask", "Auto", "started in Bypass", "switched to Bypass"} {
			var seen [][]provider.Message
			srv := fakeQwen(t, []string{d.call, "Done."}, &seen)
			ui := &decisionUI{answers: map[string]string{d.header: d.answer}}
			mode := map[string]permission.Mode{"Ask": permission.Ask, "Auto": permission.Auto, "started in Bypass": permission.Full, "switched to Bypass": permission.Auto}[how]
			a, _ := newTestAgent(t, srv.URL, mode, ui, false)
			log, err := session.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a.SetLog(log)
			if how == "switched to Bypass" {
				a.SetMode(permission.Full)
			}
			if d.setup != nil {
				d.setup(t, a)
			}
			if err := a.Run(context.Background(), "go on"); err != nil {
				t.Fatal(err)
			}
			a.bg.StopAll()
			srv.Close()
			log.Close()
			if len(ui.questions) != 1 || ui.questions[0].Header != d.header || ui.late {
				t.Fatalf("%s, %s: asked %+v, after the turn %v", d.name, how, ui.questions, ui.late)
			}
			got := fmt.Sprint(last(seen[1]).Content)
			if !strings.Contains(got, d.answered) {
				t.Fatalf("%s, %s: the model is told %q", d.name, how, got)
			}
			told[how] = reTimeStamp.ReplaceAllString(got, "(the time)")
			if n := noticesWith(ui, "Decided"); len(n) != 0 {
				t.Fatalf("%s, %s: a decision line: %q", d.name, how, n)
			}
			if b, _ := os.ReadFile(log.Path); strings.Contains(string(b), "bypass_decision") || strings.Contains(string(b), "in the user's place") {
				t.Fatalf("%s, %s: the session log keeps a decision: %s", d.name, how, b)
			}
		}
		for _, how := range []string{"Ask", "started in Bypass", "switched to Bypass"} {
			if told[how] != told["Auto"] {
				t.Errorf("%s: %s tells the model %q, Auto %q", d.name, how, told[how], told["Auto"])
			}
		}
	}
}

// noticesWith are the lines Kyro showed that hold want.
func noticesWith(ui *decisionUI, want string) []string {
	ui.recUI.mu.Lock()
	defer ui.recUI.mu.Unlock()
	var out []string
	for _, e := range ui.recUI.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, want) {
			out = append(out, e.Text)
		}
	}
	return out
}

// Where no one can answer (headless), nothing is asked and each decision
// keeps its no-one-to-ask path, the same in Auto and in Bypass.
func TestHeadlessKeepsItsDecisions(t *testing.T) {
	for _, d := range decisions {
		for _, mode := range []permission.Mode{permission.Auto, permission.Full} {
			var seen [][]provider.Message
			srv := fakeQwen(t, []string{d.call, "Done."}, &seen)
			ui := &decisionUI{answers: map[string]string{d.header: d.answer}}
			a, _ := newTestAgent(t, srv.URL, mode, ui, true)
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
				t.Fatalf("%s, %v: asked %+v", d.name, mode, ui.questions)
			}
			if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, d.headless) {
				t.Fatalf("%s, %v: the model is told %q", d.name, mode, got)
			}
		}
	}
}

// Who to commit as is the user's to type, in every mode: offered a name and
// email, the model is told to ask with no options, in Bypass as in Ask and
// Auto; asked with none, the user types it; where no one can answer, the
// commit is left undone.
func TestCommitIdentityIsTheUsers(t *testing.T) {
	offered := call("ask_user", map[string]string{"question": "Git has no user.name or user.email set. What name and email should the commit use?", "header": "Commit author", "options": `["Sam Taylor <sam@example.com>", "Admin <admin@example.com>"]`})
	typed := call("ask_user", map[string]string{"question": "Git has no user.name or user.email set. What name and email should the commit use?", "header": "Commit author"})
	for _, c := range []struct {
		name     string
		mode     permission.Mode
		headless bool
		ask      string
		want     string
		asked    int
	}{
		{"Ask", permission.Ask, false, offered, "Ask what to commit as with no options", 0},
		{"Auto", permission.Auto, false, offered, "Ask what to commit as with no options", 0},
		{"Bypass", permission.Full, false, offered, "Ask what to commit as with no options", 0},
		{"headless", permission.Full, true, offered, "Leave the commit undone", 0},
		{"Auto, typed", permission.Auto, false, typed, "The user answered: Sam <sam@example.org>", 1},
		{"Bypass, typed", permission.Full, false, typed, "The user answered: Sam <sam@example.org>", 1},
	} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{c.ask, "Done."}, &seen)
		ui := &decisionUI{answers: map[string]string{"Commit author": "Sam <sam@example.org>"}}
		a, _ := newTestAgent(t, srv.URL, c.mode, ui, c.headless)
		if err := a.Run(context.Background(), "commit it"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, c.want) || len(ui.questions) != c.asked {
			t.Fatalf("%s: %q, asked %+v", c.name, got, ui.questions)
		}
	}
}
