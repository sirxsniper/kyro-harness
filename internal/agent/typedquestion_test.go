package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A reply asks the user when its last line that is not empty ends with
// "?", once markdown emphasis, quotes and brackets are trimmed from its
// end. Nothing else is looked at: not a question earlier in the reply, and
// not one above a code block.
func TestAsksInReply(t *testing.T) {
	for _, s := range []string{
		"Shall I go on?", "**Shall I go on?**", "_Go on?_", "(Shall I go on?)", "[go on?]", "“Go on?”", "\"Go on?\"",
		"I can do it.\n\nWhich colour do you want?  \n\n", "> Shall I?", "Want it? ~~", "Which one? (A or B?)",
	} {
		if !asksInReply(s) {
			t.Errorf("%q asks", s)
		}
	}
	for _, s := range []string{
		"", "Done.", "Is it slow? Yes: it reads every file.", "What next?\n\nI will carry on.", "```\nwhy?\n```",
		"Which one?\n```go\nx := 1\n```", "Ready?\n**", "See `why?`", "Should I?\n- a\n- b",
	} {
		if asksInReply(s) {
			t.Errorf("%q does not ask", s)
		}
	}
}

// With someone to answer, a question typed in the reply comes first: the
// step's calls other than ask_user are not run, and each result says to
// put the question with ask_user or end the turn on it. Where no one can
// answer, and in Bypass, where the model decides, the calls run.
func TestQuestionInTheReplyRunsNoOtherCall(t *testing.T) {
	write := call("write_file", map[string]string{"file_path": "x.txt", "content": "x"})
	for _, c := range []struct {
		mode     permission.Mode
		headless bool
	}{{permission.Auto, false}, {permission.Full, true}, {permission.Full, false}} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{"I can write x.txt now. **Shall I?**\n" + write, "Done."}, &seen)
		ui := &decisionUI{}
		a, root := newTestAgent(t, srv.URL, c.mode, ui, c.headless)
		if err := a.Run(context.Background(), "make x"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		_, err := os.Stat(filepath.Join(root, "x.txt"))
		got := fmt.Sprint(last(seen[1]).Content)
		if c.mode == permission.Full {
			if err != nil || strings.Contains(got, typedQuestion) {
				t.Fatalf("headless %v: the call runs: %v, %q", c.headless, err, got)
			}
			continue
		}
		if err == nil || !strings.Contains(got, typedQuestion) {
			t.Fatalf("the call ran, or the model is told %q", got)
		}
	}
	if !strings.Contains(typedQuestion, "Put the question with ask_user, with its choices, or end your turn on it.") || strings.ContainsAny(typedQuestion, "—–") {
		t.Fatal(typedQuestion)
	}
}

// ask_user in the same step is put to the user; the step's other calls
// are not run.
func TestQuestionInTheReplyStillAsks(t *testing.T) {
	ask := call("ask_user", map[string]string{"question": "Which way?", "header": "Way", "options": `["A", "B"]`})
	write := call("write_file", map[string]string{"file_path": "x.txt", "content": "x"})
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"Two ways to go. Which one?\n" + ask + "\n" + write, "Done."}, &seen)
	defer srv.Close()
	ui := &decisionUI{answers: map[string]string{"Way": "A"}}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, false)
	if err := a.Run(context.Background(), "make x"); err != nil {
		t.Fatal(err)
	}
	if len(ui.questions) != 1 || ui.questions[0].Header != "Way" {
		t.Fatalf("asked %+v", ui.questions)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err == nil {
		t.Fatal("the write ran before the user answered")
	}
	msgs := seen[1]
	if got := fmt.Sprint(msgs[len(msgs)-2].Content); !strings.Contains(got, "The user answered: A") {
		t.Fatalf("ask_user: %q", got)
	}
	if got := fmt.Sprint(last(msgs).Content); !strings.Contains(got, typedQuestion) {
		t.Fatalf("write_file: %q", got)
	}
}

// A subagent's question in its reply is for the agent that started it, so
// its calls run.
func TestSubagentQuestionInTheReplyRuns(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "explorer", "task": "Find the parser"}),
		"Is it here?\n" + call("read_file", map[string]string{"file_path": "parse.go"}),
		"It is in parse.go.",
		"Found it.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &decisionUI{}, false)
	a.SetSubagents(1)
	os.WriteFile(filepath.Join(root, "parse.go"), []byte("package parse\n"), 0o644)
	if err := a.Run(context.Background(), "find the parser"); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 3 {
		t.Fatalf("%d requests", len(seen))
	}
	if got := fmt.Sprint(last(seen[2]).Content); strings.Contains(got, typedQuestion) || !strings.Contains(got, "package parse") {
		t.Fatalf("the subagent's read: %q", got)
	}
}

// Under an active goal, a turn whose reply ends on a question stops the
// goal loop until the user's next message: the goal stays active, no turn
// starts for it (not after background work ends either), and the user's
// answer carries it on. Where no one can answer, and in Bypass, where the
// model decides and nothing waits for the user, the goal goes on.
func TestGoalWaitsForTheAnswerToItsQuestion(t *testing.T) {
	for _, c := range []struct {
		mode     permission.Mode
		headless bool
	}{{permission.Auto, false}, {permission.Full, true}, {permission.Full, false}} {
		s := &weekServer{replies: []weekReply{{text: "Which colour should the button be?"}, {text: "I made it blue."}}}
		a, _ := newTestAgent(t, s.serve(t).URL, c.mode, &decisionUI{}, c.headless)
		setGoalOn(a, "false")
		a.SetGoalTurns(1)
		if err := a.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		if c.mode == permission.Full {
			if n := continued(s.requests); n != 1 || a.asked.Load() {
				t.Fatalf("headless %v: the goal goes on: continuations %d", c.headless, n)
			}
			continue
		}
		if n := continued(s.requests); n != 0 || !a.asked.Load() {
			t.Fatalf("a turn started before the answer: %d", n)
		}
		if g := a.State().GoalSnapshot(); g.Status != "active" {
			t.Fatalf("the goal waits, active: %+v", g)
		}
		// Background work that ended wakes Kyro; the goal still waits.
		before := len(s.requests)
		a.lastEnd = &turnEnd{Reason: "done", Tools: 1, Reply: "The explorer found it."}
		if err := a.goalLoop(context.Background(), nil, false); err != nil || len(s.requests) != before {
			t.Fatalf("after a wake: %v, %d requests", err, len(s.requests)-before)
		}
		if err := a.Run(context.Background(), "blue"); err != nil {
			t.Fatal(err)
		}
		if n := continued(s.requests); n != 1 || a.asked.Load() {
			t.Fatalf("after the answer: continuations %d", n)
		}
	}
	// A message read while Kyro works is the user's answer too.
	a := New(Config{Root: t.TempDir()}, &recUI{})
	a.asked.Store(true)
	a.Tell("blue")
	a.takeInbox()
	if a.asked.Load() {
		t.Fatal("a message read in the turn is the user's answer")
	}
}

// What comes after a turn that ended on a question to the user: nothing
// until they answer, unless the goal is met.
func TestGoalNextAfterAQuestion(t *testing.T) {
	active := &tools.Goal{Status: "active", Criteria: []tools.Criterion{{Check: "true"}}}
	asked := turnEnd{Reason: "done", Tools: 1, Reply: "Which?", Asked: true}
	if got := goalNext(active, &tools.Workflow{Phase: "build"}, asked, true, true, 20, false); got.next != "asked" {
		t.Fatalf("asked: %+v", got)
	}
	if got := goalNext(active, nil, asked, false, false, 20, true); got.next != "met" {
		t.Fatalf("met: %+v", got)
	}
}

// Kept for later in the plan box, the plan is not built in the same reply:
// the workflow start that follows is refused and says why. The user's next
// message can ask for the workflow.
func TestKeepForLaterEndsAtThePlan(t *testing.T) {
	approve := call("approve_plan", map[string]string{"plan_file": ".kyro/plans/x.md", "then": "keep"})
	start := call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/x.md"})
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{approve + "\n" + start, "Kept.", start, "Started."}, &seen)
	defer srv.Close()
	ui := &decisionUI{answers: map[string]string{"Plan": "Keep it for later"}}
	a, _ := newTestAgent(t, srv.URL, permission.Auto, ui, false)
	writeAgentPlan(t, a, "x.md")
	if err := a.Run(context.Background(), "make a plan for x, ready to build"); err != nil {
		t.Fatal(err)
	}
	if _, wf := a.State().Snapshot(); wf != nil {
		t.Fatalf("the user kept the plan, yet the workflow runs: %+v", wf)
	}
	if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, "The user chose to keep .kyro/plans/x.md for later") {
		t.Fatalf("the refusal: %q", got)
	}
	if err := a.Run(context.Background(), "build it with a workflow now"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
		t.Fatalf("after the user's next message: %+v", wf)
	}
}

// A request for only a plan ends at the approved plan, in the system
// prompt too.
func TestPromptSaysAPlanOnlyRequestEndsThere(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "sh", "", "", "", nil, "linux")
	if !strings.Contains(p, "is planned first with the /plan steps (workflow start gives them) and approve_plan, and a request for only a plan ends there; otherwise the workflow tool") {
		t.Fatal("the prompt does not say a request for only a plan ends at the plan")
	}
}
