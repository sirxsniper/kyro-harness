package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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

// setGoalOn gives a an active goal whose criterion is check.
func setGoalOn(a *Agent, check string) {
	a.state.StartGoal("the tests pass")
	a.state.AgreeGoal("", []tools.Criterion{{Check: check, Proves: "it holds"}})
	a.goalSaid = a.state.GoalSnapshot().Seq
}

// goalEvents are the goal's events, as "kind: line".
func goalEvents(ui *recUI) []string {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []string
	for _, e := range ui.events {
		if e.Kind == EvGoal {
			out = append(out, e.Summary+": "+e.Text)
		}
	}
	return out
}

// continued counts the requests that carried the goal on.
func continued(requests [][]provider.Message) int {
	n := 0
	for _, msgs := range requests {
		if strings.HasPrefix(lastText(msgs), "[Kyro] The goal is not met yet") {
			n++
		}
	}
	return n
}

func TestGoalNextOrder(t *testing.T) {
	active := &tools.Goal{Status: "active", Criteria: []tools.Criterion{{Check: "true"}}}
	at := func(f func(g *tools.Goal)) *tools.Goal { g := *active; f(&g); return &g }
	transient := &provider.APIError{Status: 503, Header: http.Header{}}
	resting := &provider.APIError{Status: 503, Body: `{"error":{"code":"resting","message":"resting"}}`, Header: http.Header{}}
	refused := &provider.APIError{Status: 422, Body: `{"error":"Input validation error: inputs tokens + max_new_tokens must be <= 4096","error_type":"validation"}`, Header: http.Header{}}
	done := &tools.Workflow{Phase: "done"}
	stopped := &tools.Workflow{Phase: "done", Stopped: "asked"}
	building := &tools.Workflow{Phase: "build"}
	for _, c := range []struct {
		name    string
		g       *tools.Goal
		wf      *tools.Workflow
		end     turnEnd
		auto    bool
		agents  bool
		limit   int
		passing bool
		next    string
		why     string
	}{
		{"no goal", nil, nil, turnEnd{Reason: "done"}, false, false, 20, false, "none", ""},
		{"paused", at(func(g *tools.Goal) { g.Status = "paused" }), nil, turnEnd{Reason: "done"}, false, false, 20, false, "none", ""},
		{"agreeing", at(func(g *tools.Goal) { g.Status = "agreeing" }), nil, turnEnd{Reason: "done"}, false, false, 20, false, "none", ""},
		{"stopped by the user", active, building, turnEnd{Reason: "user"}, true, true, 20, false, "pause", "you stopped it"},
		{"weekly limit", active, nil, turnEnd{Reason: "quota"}, false, false, 20, false, "pause", "the weekly limit is reached"},
		{"last turn", active, nil, turnEnd{Reason: "last_turn"}, false, false, 20, false, "pause", "the weekly limit is reached"},
		{"week closed", active, nil, turnEnd{Reason: "error", Err: errWeekClosed}, false, false, 20, false, "pause", "the weekly limit is reached"},
		{"resting", active, nil, turnEnd{Reason: "error", Err: resting}, false, false, 20, false, "pause", "the model is stopped on the server"},
		{"overflow", active, nil, turnEnd{Reason: "error", Err: errors.New("prompt is too long for the context")}, false, false, 20, false, "pause", "the conversation no longer fits the context, even after compacting"},
		{"transient", active, nil, turnEnd{Reason: "error", Err: transient}, false, false, 20, false, "retry", "retried"},
		{"transient again", at(func(g *tools.Goal) { g.Retries = 3 }), nil, turnEnd{Reason: "error", Err: transient}, false, false, 20, false, "pause", "the model server still failed after 3 tries over about 20 minutes (HTTP 503)"},
		{"transient, automatic turns off", active, nil, turnEnd{Reason: "error", Err: transient}, false, false, 0, false, "pause", "a request failed: HTTP 503"},
		{"transient, automatic turns used up", at(func(g *tools.Goal) { g.AutoTurns = 2 }), nil, turnEnd{Reason: "error", Err: transient}, true, false, 2, false, "pause", "a request failed: HTTP 503"},
		{"transient, one automatic turn left", at(func(g *tools.Goal) { g.AutoTurns = 1 }), nil, turnEnd{Reason: "error", Err: transient}, true, false, 2, false, "retry", "retried"},
		{"other error", active, nil, turnEnd{Reason: "error", Err: errors.New("bad request")}, false, false, 20, false, "pause", "a request failed: bad request"},
		{"refused by another server", active, nil, turnEnd{Reason: "error", Err: refused}, false, false, 20, false, "pause", "a request failed: HTTP 422: Input validation error: inputs tokens + max_new_tokens must be <= 4096"},
		{"workflow done", active, done, turnEnd{Reason: "done"}, true, true, 20, true, "met", ""},
		{"workflow done, a criterion not passing", active, done, turnEnd{Reason: "done", Tools: 1}, false, false, 20, false, "continue", "done"},
		{"workflow running, passing", active, building, turnEnd{Reason: "done", Tools: 1}, false, false, 20, true, "continue", "done"},
		{"workflow stopped", active, stopped, turnEnd{Reason: "done", Tools: 1}, false, false, 20, false, "continue", "done"},
		{"no workflow, passing", active, nil, turnEnd{Reason: "done"}, false, false, 20, true, "met", ""},
		{"no workflow, not passing", active, nil, turnEnd{Reason: "done", Tools: 1}, false, false, 20, false, "continue", "done"},
		{"agents at work", active, building, turnEnd{Reason: "done"}, true, true, 20, false, "wait", ""},
		{"quiet once", active, building, turnEnd{Reason: "done"}, true, false, 20, false, "continue", "done"},
		{"quiet twice", at(func(g *tools.Goal) { g.Quiet, g.QuietIdle = 1, true }), building, turnEnd{Reason: "done"}, true, false, 20, false, "pause", "two automatic turns in a row did no work (no tool call)"},
		{"the same reply twice", at(func(g *tools.Goal) { g.Quiet, g.QuietSame = 1, true; g.LastReply = "Next is the critique." }), building, turnEnd{Reason: "done", Tools: 3, Reply: "Next is the critique."}, true, false, 20, false, "pause", "two automatic turns in a row ended with the same reply"},
		{"the same reply twice, no tool call", at(func(g *tools.Goal) {
			g.Quiet, g.QuietIdle, g.QuietSame = 1, true, true
			g.LastReply = "Next is the critique."
		}), building, turnEnd{Reason: "done", Reply: "Next is the critique."}, true, false, 20, false, "pause", "two automatic turns in a row did no work (no tool call)"},
		{"the same reply, then no tool call", at(func(g *tools.Goal) { g.Quiet, g.QuietSame = 1, true; g.LastReply = "Next is the critique." }), building, turnEnd{Reason: "done", Reply: "The critique is next."}, true, false, 20, false, "pause", "two automatic turns in a row made no progress (no tool call, or the same reply)"},
		{"no tool call, then the same reply", at(func(g *tools.Goal) { g.Quiet, g.QuietIdle = 1, true; g.LastReply = "Next is the critique." }), building, turnEnd{Reason: "done", Tools: 4, Reply: "Next is the critique."}, true, false, 20, false, "pause", "two automatic turns in a row made no progress (no tool call, or the same reply)"},
		{"work after a quiet turn", at(func(g *tools.Goal) { g.Quiet = 1 }), building, turnEnd{Reason: "done", Tools: 2, Reply: "Built."}, true, false, 20, false, "continue", "done"},
		{"quiet user turn", at(func(g *tools.Goal) { g.Quiet = 1 }), building, turnEnd{Reason: "done"}, false, false, 20, false, "continue", "done"},
		{"off", active, building, turnEnd{Reason: "done", Tools: 1}, false, false, 0, false, "pause", "automatic turns are off (goal_turns is 0)"},
		{"cap", at(func(g *tools.Goal) { g.AutoTurns = 20 }), building, turnEnd{Reason: "done", Tools: 1}, true, false, 20, false, "pause", "it used its 20 automatic turns"},
		{"cap of one", at(func(g *tools.Goal) { g.AutoTurns = 1 }), building, turnEnd{Reason: "done", Tools: 1}, true, false, 1, false, "pause", "it used its one automatic turn"},
		{"steps", active, building, turnEnd{Reason: "steps", Tools: 200}, true, false, 20, false, "continue", "steps"},
		{"cuts", active, building, turnEnd{Reason: "cuts", Tools: 1}, false, false, 20, false, "continue", "cuts"},
		{"context full three times", active, building, turnEnd{Reason: "context", Tools: 1}, true, false, 20, false, "pause", "the conversation no longer fits the context, even after compacting"},
		{"checks", active, nil, turnEnd{Reason: "checks", Tools: 4}, false, false, 20, false, "continue", "checks"},
	} {
		got := goalNext(c.g, c.wf, c.end, c.auto, c.agents, c.limit, c.passing)
		if got.next != c.next || got.why != c.why {
			t.Errorf("%s: %s %q, want %s %q", c.name, got.next, got.why, c.next, c.why)
		}
	}
	// A first quiet turn notes how it went, for the turn after it.
	if got := goalNext(active, building, turnEnd{Reason: "done", Tools: 4, Reply: "Same."}, true, false, 20, false); got.quiet != 0 {
		t.Fatalf("work: %+v", got)
	}
	same := at(func(g *tools.Goal) { g.LastReply = "Same." })
	if got := goalNext(same, building, turnEnd{Reason: "done", Tools: 4, Reply: "Same."}, true, false, 20, false); got.quiet != 1 || got.idle || !got.same {
		t.Fatalf("the same reply: %+v", got)
	}
	if got := goalNext(same, building, turnEnd{Reason: "done"}, true, false, 20, false); got.quiet != 1 || !got.idle || got.same {
		t.Fatalf("no tool call: %+v", got)
	}
}

// A turn that ends before the goal is met is followed by one Kyro starts
// itself, telling the model where the criteria stand.
func TestGoalContinuesWhenTurnEndsUnmet(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "I read the code."}, {text: "I looked again."}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.SetGoalTurns(1)
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if n := continued(s.requests); n != 1 {
		t.Fatalf("continuations: %d", n)
	}
	var cont string
	for _, msgs := range s.requests {
		if l := lastText(msgs); strings.HasPrefix(l, "[Kyro] The goal is not met yet") {
			cont = l
		}
	}
	for _, want := range []string{
		"[Kyro] The goal is not met yet, so Kyro carries it on: automatic turn 1 of 1. Your last turn ended before the goal was met.\nGoal: the tests pass\nCriteria, as verify last ran them:\n- NOT RUN `false`: it holds (not run since the last change)\nNo workflow is running yet: plan the work and start it, as /goal step 4 says.\n",
		"Kyro ends the goal when the final checks pass after the last change; saying it is done does not end it.",
	} {
		if !strings.Contains(cont, want) {
			t.Fatalf("the continuation lacks %q:\n%s", want, cont)
		}
	}
	ev := goalEvents(ui)
	if len(ev) != 2 || ev[0] != "auto: Kyro carries on with the goal: 0 of 1 criteria pass · automatic turn 1 of 1" || ev[1] != "paused: Goal paused: it used its one automatic turn. /goal resume carries it on; /goal clear ends it." {
		t.Fatalf("events: %q", ev)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.AutoTurns != 1 || g.Turns != 2 {
		t.Fatalf("%+v", g)
	}
}

// The met card counts every turn Kyro started for the goal, though the
// count for the cap starts afresh at each /goal resume.
func TestGoalMetCountsAllAutomaticTurns(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: "I read the code."},
		{text: call("read_file", map[string]string{"file_path": "b.txt"})},
		{text: "Next I write a.txt."},
		{text: call("write_file", map[string]string{"file_path": "a.txt", "content": "a"})},
		{text: "Wrote a.txt."},
	}}
	ui := &recUI{}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644)
	setGoalOn(a, "test -f a.txt")
	a.state.UpdateGoal(func(g *tools.Goal) { g.BuildNow = true })
	a.SetGoalTurns(1)
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "it used its one automatic turn" {
		t.Fatalf("%+v", g)
	}
	if err := a.ResumeGoal(context.Background()); err != nil {
		t.Fatal(err)
	}
	g := a.State().GoalSnapshot()
	if g.Status != "met" || g.AutoTurns != 1 || g.AutoTotal != 2 || g.Turns != 3 {
		t.Fatalf("%+v", g)
	}
	ev := goalEvents(ui)
	if last := ev[len(ev)-1]; !strings.HasPrefix(last, "met: Goal met · ") || !strings.Contains(last, " · 3 turns, 2 automatic · ") {
		t.Fatalf("events: %q", ev)
	}
}

// Built without a workflow, the goal is met once its criteria pass after
// the last change: no turn follows.
func TestGoalStopsWhenMet(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: call("write_file", map[string]string{"file_path": "a.txt", "content": "a"})},
		{text: "Wrote a.txt."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "test -f a.txt")
	a.state.UpdateGoal(func(g *tools.Goal) { g.BuildNow = true })
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if n := continued(s.requests); n != 0 {
		t.Fatalf("continuations: %d", n)
	}
	g := a.State().GoalSnapshot()
	if g.Status != "met" || g.Passing() != 1 {
		t.Fatalf("%+v", g)
	}
	if ev := goalEvents(ui); len(ev) != 1 || !strings.HasPrefix(ev[0], "met: Goal met · ") || !strings.Contains(ev[0], " · 1 turn, 0 automatic · ") {
		t.Fatalf("events: %q", ev)
	}
}

// With no workflow, a goal whose criteria all pass after the last change
// is met, whether or not the user chose to build it now: Kyro starts no
// turn for work that is done.
func TestGoalMetWithoutWorkflow(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: call("write_file", map[string]string{"file_path": "a.txt", "content": "a"})},
		{text: call("verify", map[string]string{"checks": `["test -f a.txt"]`})},
		{text: "a.txt is there."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "test -f a.txt")
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if n := continued(s.requests); n != 0 {
		t.Fatalf("continuations: %d", n)
	}
	if g := a.State().GoalSnapshot(); g.Status != "met" || g.Passing() != 1 || g.BuildNow {
		t.Fatalf("%+v", g)
	}
}

// Two automatic turns in a row with no tool call pause the goal.
func TestGoalPausesAfterTwoQuietTurns(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "Thinking about it."}, {text: "Still thinking."}, {text: "Hmm."}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	g := a.State().GoalSnapshot()
	if g.Status != "paused" || g.Why != "two automatic turns in a row did no work (no tool call)" || g.AutoTurns != 2 || continued(s.requests) != 2 {
		t.Fatalf("%+v, %d continuations", g, continued(s.requests))
	}
}

// Two automatic turns in a row that reply as the turn before did pause it
// too, though they call tools.
func TestGoalPausesOnIdenticalReplies(t *testing.T) {
	read := weekReply{text: call("read_file", map[string]string{"file_path": "a.txt"})}
	same := weekReply{text: "Review found 3 issues. The critique is next."}
	s := &weekServer{replies: []weekReply{read, same, read, same, read, same, read, same}}
	ui := &recUI{}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644)
	setGoalOn(a, "false")
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.AutoTurns != 2 || g.Why != "two automatic turns in a row ended with the same reply" {
		t.Fatalf("%+v", g)
	}
}

// The goal pauses once it has used its automatic turns.
func TestGoalPausesAtTurnCap(t *testing.T) {
	var replies []weekReply
	for i := 0; i < 6; i++ {
		replies = append(replies, weekReply{text: call("read_file", map[string]string{"file_path": "a.txt"})}, weekReply{text: fmt.Sprintf("Step %d done.", i)})
	}
	s := &weekServer{replies: replies}
	ui := &recUI{}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644)
	setGoalOn(a, "false")
	a.SetGoalTurns(3)
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "it used its 3 automatic turns" || g.AutoTurns != 3 || continued(s.requests) != 3 {
		t.Fatalf("%+v, %d continuations", g, continued(s.requests))
	}
}

// Under a goal, the step limit of a turn does not end the goal: Kyro
// carries on instead of asking the user to say continue.
func TestGoalStepsLimitContinues(t *testing.T) {
	var replies []weekReply
	for i := 0; i < 8; i++ {
		replies = append(replies, weekReply{text: call("read_file", map[string]string{"file_path": "a.txt"})})
	}
	s := &weekServer{replies: replies}
	ui := &recUI{}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	a.cfg.MaxSteps = 3
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644)
	setGoalOn(a, "false")
	a.SetGoalTurns(1)
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	for _, n := range notices(ui, "") {
		if strings.Contains(n, "Say \"continue\"") {
			t.Fatalf("the step notice was said: %q", n)
		}
	}
	var cont string
	for _, msgs := range s.requests {
		if l := lastText(msgs); strings.HasPrefix(l, "[Kyro] The goal is not met yet") {
			cont = l
		}
	}
	if !strings.Contains(cont, "automatic turn 1 of 1. Your last turn used all its 3 steps.\n") {
		t.Fatalf("continuation: %s", cont)
	}
}

// Esc pauses the goal: no further request reaches the server.
func TestGoalEscPauses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	requests := 0
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		cancel()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	if err := a.Run(ctx, "go on"); err != nil {
		t.Fatal(err)
	}
	g := a.State().GoalSnapshot()
	if g.Status != "paused" || g.Why != "you stopped it" || requests != 1 {
		t.Fatalf("%+v, %d requests", g, requests)
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	for _, e := range ui.events {
		if e.Kind == EvGoal && (e.Level != "info" || e.Text != "Goal paused: you stopped it. /goal resume carries it on; /goal clear ends it.") {
			t.Fatalf("%+v", e)
		}
	}
}

// stopUI stops the run once, at the first event on says: Esc pressed just
// as a reply ends, or as Kyro waits to try again.
type stopUI struct {
	recUI
	on   func(e Event) bool
	stop func()
	once sync.Once
}

func (u *stopUI) Event(e Event) {
	u.recUI.Event(e)
	if u.on(e) {
		u.once.Do(u.stop)
	}
}

// A stop that comes once a turn has ended, while Kyro decides what comes
// next, starts no automatic turn: none is counted or said, and no
// continuation is left in the conversation the model is sent next.
func TestGoalStopAfterTurnEndsStartsNoTurn(t *testing.T) {
	for _, screen := range []bool{false, true} {
		s := &weekServer{replies: []weekReply{{text: "I read the code."}}}
		ctx, cancel := context.WithCancel(context.Background())
		ui := &stopUI{on: func(e Event) bool { return e.Kind == EvTurnEnd }, stop: cancel}
		a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
		a.cfg.Wakes = screen
		setGoalOn(a, "false")
		if err := a.Run(ctx, "go on"); err != nil {
			t.Fatal(err)
		}
		cancel()
		g := a.State().GoalSnapshot()
		if g.Status != "paused" || g.Why != "you stopped it" || g.AutoTurns != 0 || g.AutoTotal != 0 || g.Turns != 1 || s.count() != 1 {
			t.Fatalf("screen %v: %+v, %d requests", screen, g, s.count())
		}
		if ev := goalEvents(&ui.recUI); len(ev) != 1 || ev[0] != "paused: Goal paused: you stopped it. /goal resume carries it on; /goal clear ends it." {
			t.Fatalf("screen %v, events: %q", screen, ev)
		}
		for _, m := range a.Messages() {
			if c := fmt.Sprint(m.Content); strings.HasPrefix(c, "[Kyro] The goal is not met yet") || c == "[Kyro] The user stopped you here." {
				t.Fatalf("screen %v: %q is in the conversation", screen, c)
			}
		}
		// A goal paused just before its next turn starts, as /goal pause
		// does, takes no turn.
		if err := a.autoTurn(context.Background(), "done", true); err != nil || s.count() != 1 || a.State().GoalSnapshot().AutoTurns != 0 {
			t.Fatalf("screen %v: a paused goal took a turn: %v, %d requests", screen, err, s.count())
		}
	}
}

// /goal pause refused during a turn that has already changed the goal (met
// or blocked, not yet said) leaves that change to be said: the card or the
// notice still comes once the turn ends.
func TestGoalPauseRefusedKeepsWhatTheTurnChanged(t *testing.T) {
	for _, c := range []struct {
		name  string
		first weekReply
		mark  func(a *Agent)
		want  string
	}{
		{"blocked", weekReply{text: call("workflow", map[string]string{"action": "blocked", "reason": "the database is down", "result": "I tried to connect"})}, func(*Agent) {},
			"blocked: Goal blocked: the database is down. /goal resume tries again once that is fixed; /goal clear ends it."},
		{"met", weekReply{text: call("read_file", map[string]string{"file_path": "a.txt"})}, func(a *Agent) { a.state.EndGoal("met", "") },
			"met: Goal met · "},
	} {
		s := &weekServer{replies: []weekReply{c.first, {text: "That is where it stands."}}}
		var a *Agent
		refused := false
		ui := &stopUI{on: func(e Event) bool { return e.Kind == EvToolEnd }, stop: func() {
			c.mark(a)
			refused = !a.PauseGoal("you paused it")
		}}
		a, root := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
		os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644)
		setGoalOn(a, "false")
		if err := a.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		if !refused {
			t.Fatalf("%s: the pause was not refused", c.name)
		}
		if ev := goalEvents(&ui.recUI); len(ev) != 1 || !strings.HasPrefix(ev[0], c.want) {
			t.Fatalf("%s, events: %q", c.name, ev)
		}
		if g := a.State().GoalSnapshot(); g.Status != c.name || s.count() != 2 {
			t.Fatalf("%s: %+v, %d requests", c.name, g, s.count())
		}
	}
}

// A stop while Kyro waits to try the model server again ends the wait and
// pauses the goal, though the user wrote too: no new try is counted or
// started.
func TestGoalStopDuringRetryWait(t *testing.T) {
	quickRetries(t)
	oldWaits, oldJitter := goalRetryWaits, goalJitter
	t.Cleanup(func() { goalRetryWaits, goalJitter = oldWaits, oldJitter })
	goalRetryWaits = []time.Duration{time.Hour, time.Hour, time.Hour}
	goalJitter = func(time.Duration) time.Duration { return 0 }
	busy := weekReply{status: 503, body: `{"error":{"message":"busy"}}`}
	var replies []weekReply
	for i := 0; i < 40; i++ {
		replies = append(replies, busy)
	}
	s := &weekServer{replies: replies}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var a *Agent
	ui := &stopUI{on: func(e Event) bool { return e.Kind == EvGoal && e.Summary == "retry" }, stop: func() {
		a.Tell("look at the logs first")
		cancel()
	}}
	a, _ = newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	done := make(chan struct{})
	go func() {
		a.Run(ctx, "go on")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the wait did not end at the stop")
	}
	g := a.State().GoalSnapshot()
	if g.Status != "paused" || g.Why != "you stopped it" || g.Retries != 0 || g.AutoTurns != 0 || g.Turns != 1 {
		t.Fatalf("%+v", g)
	}
	for _, e := range goalEvents(&ui.recUI) {
		if strings.HasPrefix(e, "auto: ") {
			t.Fatalf("a new try was started: %q", e)
		}
	}
	// The same stop and message, at once, many times over: the stop wins.
	for i := 0; i < 50; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		a.Tell("one more thing")
		cancel()
		if a.goalSleep(ctx, time.Hour) {
			t.Fatal("goalSleep went on to a new try after a stop")
		}
		a.TakeInbox()
	}
}

// An agent of the goal still at work holds the next turn: on the screen
// its report wakes Kyro; without one, Kyro waits for it in the run, then
// carries on with its report.
func TestGoalWaitsForWorkflowAgents(t *testing.T) {
	for _, screen := range []bool{true, false} {
		s := &weekServer{}
		ui := &recUI{}
		a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
		a.cfg.Wakes = screen
		setGoalOn(a, "false")
		a.SetGoalTurns(0)
		release := make(chan struct{})
		a.bg.StartAgentWith(tools.AgentStart{Role: "builder", Task: "build"}, func(ctx context.Context, p tools.Progress) (string, error) {
			select {
			case <-release:
				return "Built it.", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		})
		done := make(chan error)
		go func() { done <- a.Run(context.Background(), "go on") }()
		if screen {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if continued(s.requests) != 0 || !a.State().GoalActive() {
				t.Fatalf("screen: the goal went on without the report")
			}
			close(release)
			continue
		}
		select {
		case <-done:
			t.Fatal("the run ended while the goal's agent worked")
		case <-time.After(200 * time.Millisecond):
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		woke := false
		for _, msgs := range s.requests {
			if strings.HasPrefix(lastText(msgs), "[Kyro] Background work you started has ended") {
				woke = true
			}
		}
		if !woke {
			t.Fatal("no turn for the report")
		}
		if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "automatic turns are off (goal_turns is 0)" {
			t.Fatalf("%+v", g)
		}
	}
}

// Without the screen, what the user writes while the goal waits for its
// agents is answered at once, as a message of theirs, and the wait goes on
// after it: the report still wakes Kyro.
func TestGoalWaitAnswersWhatTheUserWrites(t *testing.T) {
	s := &weekServer{}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.SetGoalTurns(0)
	release := make(chan struct{})
	a.bg.StartAgentWith(tools.AgentStart{Role: "builder", Task: "build"}, func(ctx context.Context, p tools.Progress) (string, error) {
		select {
		case <-release:
			return "Built it.", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	done := make(chan error)
	go func() { done <- a.Run(context.Background(), "go on") }()
	sent := func() [][]provider.Message {
		s.mu.Lock()
		defer s.mu.Unlock()
		return append([][]provider.Message(nil), s.requests...)
	}
	asked := func() bool {
		for _, msgs := range sent() {
			if strings.HasPrefix(lastText(msgs), "what is the builder doing?") {
				return true
			}
		}
		return false
	}
	for len(sent()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	a.Tell("what is the builder doing?")
	for deadline := time.Now().Add(3 * time.Second); !asked(); {
		if time.Now().After(deadline) {
			t.Fatalf("not answered while the builder works: %d requests", len(sent()))
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("the run ended while the goal's agent worked")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	reqs := sent()
	if !strings.HasPrefix(lastText(reqs[len(reqs)-1]), "[Kyro] Background work you started has ended") {
		t.Fatalf("no turn for the report after the answer: %q", lastText(reqs[len(reqs)-1]))
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != GoalTurnsOff {
		t.Fatalf("%+v", g)
	}
}

// A model server that keeps failing is tried again after waits, three
// times, then the goal pauses; each wait has up to a fifth more. Only the
// screen, where Esc stops Kyro, names the key.
func TestGoalRetriesTransient(t *testing.T) {
	quickRetries(t)
	oldWaits, oldJitter := goalRetryWaits, goalJitter
	t.Cleanup(func() { goalRetryWaits, goalJitter = oldWaits, oldJitter })
	goalRetryWaits = []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	for _, screen := range []bool{false, true} {
		var jittered []time.Duration
		goalJitter = func(d time.Duration) time.Duration { jittered = append(jittered, d); return 0 }
		busy := weekReply{status: 503, body: `{"error":{"message":"busy"}}`}
		var replies []weekReply
		for i := 0; i < 40; i++ {
			replies = append(replies, busy)
		}
		s := &weekServer{replies: replies}
		ui := &recUI{}
		a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
		a.cfg.Wakes = screen
		setGoalOn(a, "false")
		err := a.Run(context.Background(), "go on")
		if err == nil {
			t.Fatal("the last error is returned")
		}
		g := a.State().GoalSnapshot()
		if g.Status != "paused" || g.Why != "the model server still failed after 3 tries over about 20 minutes (HTTP 503: busy)" || g.Retries != 3 {
			t.Fatalf("%+v", g)
		}
		var retries []string
		for _, e := range goalEvents(ui) {
			if strings.HasPrefix(e, "retry: ") {
				retries = append(retries, e)
			}
		}
		first := "retry: Goal still active: HTTP 503: busy. Kyro tries again in 0 s (try 1 of 3)."
		if screen {
			first = "retry: Goal still active: HTTP 503: busy. Kyro tries again in 0 s (try 1 of 3); Esc pauses the goal."
		}
		if len(retries) != 3 || retries[0] != first || !strings.Contains(retries[2], "(try 3 of 3)") {
			t.Fatalf("screen %v, retries: %q", screen, retries)
		}
		if fmt.Sprint(jittered) != "[1ms 2ms 3ms]" {
			t.Fatalf("waits: %v", jittered)
		}
	}
	for _, d := range []time.Duration{time.Minute, 15 * time.Minute} {
		for i := 0; i < 50; i++ {
			if j := oldJitter(d); j < 0 || j > d/5 {
				t.Fatalf("jitter %v for %v", j, d)
			}
		}
	}
}

// A new try after a failed request is an automatic turn: with none left,
// or with automatic turns off, the goal pauses at once with the failure.
func TestGoalNoRetryPastTurnCap(t *testing.T) {
	quickRetries(t)
	oldWaits := goalRetryWaits
	t.Cleanup(func() { goalRetryWaits = oldWaits })
	goalRetryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	busy := weekReply{status: 503, body: `{"error":{"message":"busy"}}`}
	for _, c := range []struct {
		limit, requests, auto int
		first                 []weekReply
	}{
		{limit: 0, requests: 5},
		{limit: 1, requests: 6, auto: 1, first: []weekReply{{text: "Read it."}}},
	} {
		replies := append([]weekReply(nil), c.first...)
		for i := 0; i < 20; i++ {
			replies = append(replies, busy)
		}
		s := &weekServer{replies: replies}
		ui := &recUI{}
		a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
		setGoalOn(a, "false")
		a.SetGoalTurns(c.limit)
		a.Run(context.Background(), "go on")
		g := a.State().GoalSnapshot()
		if g.Status != "paused" || g.Why != "a request failed: HTTP 503: busy" || g.AutoTurns != c.auto || s.count() != c.requests {
			t.Fatalf("limit %d: %+v, %d requests", c.limit, g, s.count())
		}
		for _, e := range goalEvents(ui) {
			if strings.HasPrefix(e, "retry: ") || strings.Contains(e, fmt.Sprintf("automatic turn %d of %d", c.limit+1, c.limit)) {
				t.Fatalf("limit %d: %q", c.limit, goalEvents(ui))
			}
		}
	}
}

// Checks that failed three times in a turn, then passed before it ended,
// are not said to have failed when the goal carries on.
func TestGoalChecksPassedLaterInTheTurn(t *testing.T) {
	write := func(name string) weekReply {
		return weekReply{text: call("write_file", map[string]string{"file_path": name, "content": "x"})}
	}
	s := &weekServer{replies: []weekReply{
		write("a.txt"), {text: "Done."},
		write("b.txt"), {text: "Done."},
		write("c.txt"), {text: "Done."},
		write("d.txt"), {text: "Done. Next I will create ok.txt."},
		write("ok.txt"), {text: "Created ok.txt."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = []string{"test -f ok.txt"}, []string{"test -f ok.txt"}
	setGoalOn(a, "false")
	a.SetGoalTurns(1)
	if err := a.Run(context.Background(), "add the files"); err != nil {
		t.Fatal(err)
	}
	if a.state.ChecksFailed() || a.state.Unverified() {
		t.Fatal("the checks pass at the end of the turn")
	}
	var cont string
	for _, msgs := range s.requests {
		if l := lastText(msgs); strings.HasPrefix(l, "[Kyro] The goal is not met yet") {
			cont = l
		}
	}
	if !strings.HasPrefix(cont, "[Kyro] The goal is not met yet, so Kyro carries it on: automatic turn 1 of 1. Your last turn ended before the goal was met.\n") {
		t.Fatalf("continuation: %s", cont)
	}
}

// The weekly limit pauses the goal at once.
func TestGoalQuotaPauses(t *testing.T) {
	s := &weekServer{replies: []weekReply{{status: 429, body: quotaBody}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "the weekly limit is reached" || s.count() != 1 {
		t.Fatalf("%+v, %d requests", g, s.count())
	}
}

// A model its owner stopped pauses the goal at once.
func TestGoalRestingPauses(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{{status: 503, body: `{"error":{"code":"resting","message":"Kyro is resting right now."}}`, headers: map[string]string{"x-kyro-state": "resting"}}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.Run(context.Background(), "go on")
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "the model is stopped on the server" || s.count() != 1 {
		t.Fatalf("%+v, %d requests", g, s.count())
	}
}

// Until its criteria are agreed, the goal does not carry on by itself: the
// user is in the conversation.
func TestGoalNotBeforeAgreed(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "What should be true when this is done?"}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	a.state.StartGoal("tidy the notes")
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if continued(s.requests) != 0 || a.State().GoalSnapshot().Status != "agreeing" {
		t.Fatal("the goal went on before its criteria were agreed")
	}
}

// A message from the user counts the automatic turns afresh; a wake does
// not.
func TestUserMessageResetsAutoTurns(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "Read it."}, {text: "Read it again."}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.SetGoalTurns(1)
	a.state.UpdateGoal(func(g *tools.Goal) { g.AutoTurns, g.Quiet = 5, 1 })
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.AutoTurns != 1 || continued(s.requests) != 1 {
		t.Fatalf("%+v", g)
	}
	// A wake keeps the count: with the one turn used, it pauses at once.
	a.state.ResumeGoal()
	a.state.UpdateGoal(func(g *tools.Goal) { g.AutoTurns = 1 })
	a.bg.StartAgentWith(tools.AgentStart{Role: "explorer", Task: "look"}, func(ctx context.Context, p tools.Progress) (string, error) { return "Looked.", nil })
	for !a.bg.HasEndedOnItsOwn() {
		time.Sleep(5 * time.Millisecond)
	}
	before := continued(s.requests)
	if err := a.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.AutoTurns != 1 || continued(s.requests) != before {
		t.Fatalf("after a wake: %+v", g)
	}
}

// With automatic turns off (goal_turns 0), /goal resume gives the goal one
// turn of the user's own: it is not counted, and nothing says "of 0". With
// them on, the resumed turn is automatic turn 1.
func TestResumeWithTurnsOffIsTheUsersTurn(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "I read the code."}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.SetGoalTurns(0)
	a.PauseGoal("you paused it")
	if err := a.ResumeGoal(context.Background()); err != nil {
		t.Fatal(err)
	}
	ev := goalEvents(ui)
	if len(ev) != 2 || ev[0] != "auto: Kyro carries on with the goal: 0 of 1 criteria pass · you resumed it" ||
		ev[1] != "paused: Goal paused: automatic turns are off (goal_turns is 0). Each /goal resume gives it one turn; /goal clear ends it." {
		t.Fatalf("events: %q", ev)
	}
	for _, e := range ev {
		if strings.Contains(e, " of 0") {
			t.Fatalf("%q", e)
		}
	}
	if len(s.requests) != 1 || !strings.HasPrefix(lastText(s.requests[0]), "[Kyro] The goal is not met yet, so Kyro carries it on. The user resumed the goal.\nGoal: the tests pass\n") {
		t.Fatalf("%d requests, the last: %q", len(s.requests), lastText(s.requests[len(s.requests)-1]))
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" || g.Why != GoalTurnsOff || g.AutoTurns != 0 {
		t.Fatalf("%+v", g)
	}

	s = &weekServer{replies: []weekReply{{text: "I read the code."}}}
	ui = &recUI{}
	a, _ = newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	setGoalOn(a, "false")
	a.SetGoalTurns(1)
	a.PauseGoal("you paused it")
	if err := a.ResumeGoal(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ev := goalEvents(ui); len(ev) != 2 || ev[0] != "auto: Kyro carries on with the goal: 0 of 1 criteria pass · automatic turn 1 of 1" {
		t.Fatalf("on: %q", ev)
	}
	if g := a.State().GoalSnapshot(); g.AutoTurns != 1 || !strings.HasPrefix(lastText(s.requests[0]), "[Kyro] The goal is not met yet, so Kyro carries it on: automatic turn 1 of 1. The user resumed the goal.\n") {
		t.Fatalf("on: %+v", g)
	}
}

// A goal reopened from a state that was not verified whole (a project
// check that is not a criterion failed after its criterion passed) is not
// met by a turn that runs nothing.
func TestReopenedUnverifiedGoalNotMet(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	setGoalOn(a, "test -f a.txt")
	a.state.UpdateGoal(func(g *tools.Goal) { g.BuildNow = true })
	a.state.MarkChanged(filepath.Join(root, "a.txt"))
	time.Sleep(2 * time.Millisecond)
	a.state.RecordCriterion("test -f a.txt", true, time.Now())
	a.state.RecordChecks(false, "", "")
	a.state.MarkChecksFailed()
	a.logState()
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	s := &weekServer{replies: []weekReply{{text: "The goal stands as before."}}}
	b := agentAt(t, root, s.serve(t).URL, path, &recUI{})
	b.SetGoalTurns(0)
	reopen(t, b, path)
	if err := b.Run(context.Background(), "where does it stand?"); err != nil {
		t.Fatal(err)
	}
	if g := b.State().GoalSnapshot(); g.Status != "paused" || g.Why != GoalTurnsOff || g.Passing() != 0 || len(s.requests) != 1 {
		t.Fatalf("%+v, %d requests", g, len(s.requests))
	}
}

// A reopened session takes its active goal back, says so, and tells the
// model; no turn starts by itself.
func TestResumeRestoresActiveGoal(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	setGoalOn(a, "true")
	a.state.RecordCriterion("true", true, time.Now())
	a.state.UpdateGoal(func(g *tools.Goal) { g.AutoTurns = 4 })
	a.logState()
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	r := reopen(t, b, path)
	if r.Goal == nil || r.Goal.Status != "active" || r.Goal.AutoTurns != 0 {
		t.Fatalf("resumed: %+v", r.Goal)
	}
	if n := r.Notice(); n != "The goal is still set: the tests pass (1 of 1 criteria passed before Kyro closed). Your next message carries it on, or /goal resume." {
		t.Fatalf("notice: %q", n)
	}
	if note := b.takeResumeNote(); note != "[Kyro] This session was reopened with its goal still set: the tests pass. Kyro keeps it going at the end of each turn, as before." {
		t.Fatalf("model note: %q", note)
	}
	if !b.State().GoalActive() {
		t.Fatal("not active")
	}
}

// A copy of a session open in another window leaves its goal there: the
// screen says the goal is held there, and the model is told not to work
// towards it, whether or not a workflow runs. A goal that is over is not
// spoken of.
func TestResumeCopyLeavesGoal(t *testing.T) {
	root := t.TempDir()
	copyOf := func(orig string) (*Agent, Resumed) {
		msgs, _ := session.Load(orig)
		b := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
		b.cfg.CopyOf = orig
		b.LoadMessages(msgs)
		return b, b.Resume()
	}
	for _, status := range []string{"agreeing", "active", "paused", "blocked", "met"} {
		a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
		setGoalOn(a, "true")
		a.state.UpdateGoal(func(g *tools.Goal) { g.Status, g.BuildNow = status, true })
		a.logState()
		b, r := copyOf(a.cfg.Log.Path)
		if b.State().GoalSnapshot() != nil {
			t.Fatalf("%s: the copy took the goal", status)
		}
		if status == "met" {
			if r.Elsewhere || r.Notice() != "" || b.takeResumeNote() != "" {
				t.Fatalf("met: %+v %q", r, r.Notice())
			}
			continue
		}
		if !r.Elsewhere || r.HeldGoal != "the tests pass" || r.Phase != "" {
			t.Fatalf("%s: %+v", status, r)
		}
		if n := r.Notice(); n != "The goal is still set in the other Kyro window: the tests pass. Kyro does not carry it on in this copy." {
			t.Fatalf("%s: screen: %q", status, n)
		}
		if note := b.takeResumeNote(); note != "[Kyro] This conversation goes on in a copy of a session still open in another Kyro window, which holds its goal: the tests pass. Kyro does not carry the goal on here: do not work towards it unless the user asks." {
			t.Fatalf("%s: model note: %q", status, note)
		}
	}

	// The goal's workflow and the goal, both held there.
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	setGoalOn(a, "true")
	startFromPlan(t, a, "add tags")
	a.logState()
	b, r := copyOf(a.cfg.Log.Path)
	if !r.Elsewhere || r.Phase != "build" || r.HeldGoal != "the tests pass" || b.State().GoalSnapshot() != nil {
		t.Fatalf("both: %+v", r)
	}
	if n := r.Notice(); n != "The workflow is still open in the other Kyro window, in Build: it does not run in this copy. The goal stays there too: the tests pass." {
		t.Fatalf("both: screen: %q", n)
	}
	note := b.takeResumeNote()
	if !strings.HasPrefix(note, "[Kyro] This conversation goes on in a copy of a session that is still open in another Kyro window, where its workflow is in its build phase.") ||
		!strings.HasSuffix(note, " The other window also holds its goal: the tests pass. Kyro does not carry the goal on here either: do not work towards it unless the user asks.") {
		t.Fatalf("both: model note: %q", note)
	}
}

// A clean conversation has no goal.
func TestResetClearsGoal(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	setGoalOn(a, "true")
	a.Reset()
	if a.State().GoalSnapshot() != nil || a.State().GoalActive() {
		t.Fatal("the goal went on after a reset")
	}
}

// Every text of the goal is written without long dashes.
func TestGoalTextsHaveNoDashes(t *testing.T) {
	for _, f := range []string{"goal.go", "../tools/goal.go", "../tui/goal.go", "../commands/builtin/goal.md", "../../cmd/kyro/headless.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(string(b), "\u2014\u2013") {
			t.Errorf("%s has a long dash", f)
		}
	}
}

// /goal resume says what the user can do for a goal still being agreed,
// whether or not its criteria were shown yet, and a goal's words end its
// sentences once.
func TestGoalResumeRefusalTexts(t *testing.T) {
	g := &tools.Goal{Status: "agreeing", Text: "Make the tests pass."}
	if got := GoalResumeRefusal(g, nil, false); got != "The goal's criteria are not agreed yet: your next message carries on agreeing them, or /goal clear ends it." {
		t.Fatalf("agreeing: %q", got)
	}
	g.Status = "met"
	if got := GoalResumeRefusal(g, nil, false); got != "The goal is met already: Make the tests pass." {
		t.Fatalf("met: %q", got)
	}
	// Beside a workflow of other work, the goal waits.
	other := &tools.Workflow{Goal: "Add a --tag filter to notes list.", Phase: "final_checks", Started: time.Now()}
	g.Status, g.Why = "paused", "you paused it"
	if got := GoalResumeRefusal(g, other, false); got != "A workflow is running (Add a --tag filter to notes list, in Final checks): let it finish, or stop it, before you resume the goal." {
		t.Fatalf("other work: %q", got)
	}
	g.Flow = other.Started // the goal's own
	if got := GoalResumeRefusal(g, other, false); got != "" {
		t.Fatalf("its own workflow: %q", got)
	}
	g.Flow = time.Time{}
	g.Status, g.Why = "paused", "you paused it"
	r := Resumed{Goal: g}
	if got := r.Notice(); got != "The goal is paused: you paused it. Goal: Make the tests pass. /goal resume carries it on; /goal clear ends it." {
		t.Fatalf("notice: %q", got)
	}
	// A reason with brackets of its own follows a colon, as on the goal's
	// other lines, and automatic turns that are off say what resume gives.
	for why, want := range map[string]string{
		GoalTurnsOff: "The goal is paused: automatic turns are off (goal_turns is 0). Goal: Make the tests pass. Each /goal resume gives it one turn; /goal clear ends it.",
		"the model server still failed after 3 tries over about 20 minutes (HTTP 503)": "The goal is paused: the model server still failed after 3 tries over about 20 minutes (HTTP 503). Goal: Make the tests pass. /goal resume carries it on; /goal clear ends it.",
		"": "The goal is paused. Goal: Make the tests pass. /goal resume carries it on; /goal clear ends it.",
	} {
		if got := (Resumed{Goal: &tools.Goal{Status: "paused", Why: why, Text: g.Text}}).Notice(); got != want {
			t.Errorf("%q: %q", why, got)
		}
	}
	if got := (Resumed{Goal: &tools.Goal{Status: "blocked", Why: "the API key is missing.", Text: g.Text}}).Notice(); got != "The goal is blocked: the API key is missing. Goal: Make the tests pass. /goal resume carries it on; /goal clear ends it." {
		t.Fatalf("blocked: %q", got)
	}
	r.Goal.Status, r.Goal.Text = "active", "Make `go test ./...` pass."
	if got := r.Notice(); got != "The goal is still set: Make go test ./... pass (0 of 0 criteria passed before Kyro closed). Your next message carries it on, or /goal resume." {
		t.Fatalf("active: %q", got)
	}
	if got := r.modelNote(); got != "[Kyro] This session was reopened with its goal still set: Make `go test ./...` pass. Kyro keeps it going at the end of each turn, as before." {
		t.Fatalf("model note: %q", got)
	}
	if _, line, _ := goalLine(&tools.Goal{Status: "blocked", Why: "the API key is missing."}); line != "Goal blocked: the API key is missing. /goal resume tries again once that is fixed; /goal clear ends it." {
		t.Fatalf("blocked: %q", line)
	}

	// A goal or reason that ends with a question or exclamation mark ends
	// its sentence with it.
	for _, text := range []string{"Can notes list run under 50ms?", "Make the tests pass!"} {
		end := text[len(text)-1:]
		if got := GoalResumeRefusal(&tools.Goal{Status: "met", Text: text}, nil, false); got != "The goal is met already: "+text {
			t.Errorf("met: %q", got)
		}
		r := Resumed{Goal: &tools.Goal{Status: "paused", Why: "the API key is missing" + end, Text: text}}
		if got := r.Notice(); got != "The goal is paused: the API key is missing"+end+" Goal: "+text+" /goal resume carries it on; /goal clear ends it." {
			t.Errorf("paused: %q", got)
		}
		r.Goal.Status = "active"
		if got := r.modelNote(); got != "[Kyro] This session was reopened with its goal still set: "+text+" Kyro keeps it going at the end of each turn, as before." {
			t.Errorf("model note: %q", got)
		}
		if _, line, _ := goalLine(&tools.Goal{Status: "not_met", Why: "the checks failed" + end}); line != "Goal not met: the checks failed"+end+" /goal sets it again to start over." {
			t.Errorf("not met: %q", line)
		}
		held := Resumed{Phase: "build", Elsewhere: true, HeldGoal: text}
		if got := held.GoalNotice(); got != "The goal stays there too: "+text {
			t.Errorf("held: %q", got)
		}
		if got := held.modelNote(); !strings.Contains(got, " The other window also holds its goal: "+text+" Kyro does not carry") {
			t.Errorf("held model note: %q", got)
		}
	}

	// A goal that ends in a Go path pattern keeps its dots, and the
	// sentence ends with them.
	g = &tools.Goal{Status: "active", Text: "go test ./...", Criteria: []tools.Criterion{{Check: "go test ./..."}}}
	r = Resumed{Goal: g}
	if got := r.Notice(); got != "The goal is still set: go test ./... (0 of 1 criteria passed before Kyro closed). Your next message carries it on, or /goal resume." {
		t.Fatalf("active: %q", got)
	}
	if got := r.modelNote(); got != "[Kyro] This session was reopened with its goal still set: go test ./... Kyro keeps it going at the end of each turn, as before." {
		t.Fatalf("model note: %q", got)
	}
	g.Status, g.Why = "paused", "you paused it"
	if got := r.Notice(); got != "The goal is paused: you paused it. Goal: go test ./... /goal resume carries it on; /goal clear ends it." {
		t.Fatalf("paused: %q", got)
	}
	g.Status = "met"
	if got := GoalResumeRefusal(g, nil, false); got != "The goal is met already: go test ./..." {
		t.Fatalf("met: %q", got)
	}
	if _, line, _ := goalLine(&tools.Goal{Status: "not_met", Why: "go vet ./..."}); line != "Goal not met: go vet ./... /goal sets it again to start over." {
		t.Fatalf("not met: %q", line)
	}
}
