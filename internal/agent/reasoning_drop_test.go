package agent

import (
	"context"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// displacedRun runs two main-agent turns in a workflow at phase with
// another conversation calling the same server between them, and returns
// what the second turn's first request sent, and the agent.
func displacedRun(t *testing.T, phase string) ([]provider.Message, *Agent, *session.Log) {
	t.Helper()
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"First answer.", "A builder's reply.", "Second answer."}, &seen)
	t.Cleanup(srv.Close)
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: phase, Started: now, Results: map[string]string{},
		PhaseStart: map[string]time.Time{phase: now}, PhaseEnd: map[string]time.Time{}}
	if err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	c := a.cfg.Main.Client
	if _, err := c.Complete(context.Background(), provider.Request{Model: "m", Tools: a.toolDefs(),
		Messages: []provider.Message{{Role: "system", Content: "s"}, {Role: "user", Content: "build it"}}, Conv: "builder-1"}); err != nil {
		t.Fatal(err)
	}
	c.TurnDone("builder-1")
	n := len(seen)
	if err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if len(seen) <= n {
		t.Fatal("the second turn sent nothing")
	}
	return seen[n], a, log
}

func reasoningBeforeLastUser(msgs []provider.Message) int {
	last := -1
	for i := range msgs {
		if msgs[i].Role == "user" {
			last = i
		}
	}
	n := 0
	for i := 0; i < last; i++ {
		if msgs[i].Role == "assistant" && msgs[i].ReasoningContent != "" {
			n++
		}
	}
	return n
}

// Once another conversation has taken the server's one cache during a
// build, the main agent's old reasoning is not sent again; the session log
// still holds it.
func TestDisplacedMainLeavesOutOldReasoning(t *testing.T) {
	sent, a, log := displacedRun(t, "build")
	if n := reasoningBeforeLastUser(sent); n != 0 {
		t.Fatalf("%d old replies sent with their reasoning: %+v", n, sent)
	}
	if n := reasoningBeforeLastUser(append([]provider.Message{{Role: "system"}}, a.Messages()...)); n != 0 {
		t.Fatalf("the conversation in memory still holds %d", n)
	}
	log.Close()
	saved, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, m := range saved {
		if m.Role == "assistant" && m.Content == "First answer." && m.ReasoningContent == "thinking" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("the session log lost the reasoning: %+v", saved)
	}
}

// In the plan phase the reasoning stays, so the gate can still learn that a
// server keeps several caches.
func TestReasoningKeptWhilePlanning(t *testing.T) {
	sent, _, _ := displacedRun(t, "plan")
	if reasoningBeforeLastUser(sent) == 0 {
		t.Fatalf("the reasoning was left out in the plan phase: %+v", sent)
	}
}

// Outside a workflow nothing changes.
func TestReasoningKeptOutsideAWorkflow(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"First answer.", "A builder's reply.", "Second answer."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	c := a.cfg.Main.Client
	c.Complete(context.Background(), provider.Request{Model: "m", Tools: a.toolDefs(),
		Messages: []provider.Message{{Role: "system", Content: "s"}, {Role: "user", Content: "look"}}, Conv: "explorer-1"})
	c.TurnDone("explorer-1")
	n := len(seen)
	if err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if reasoningBeforeLastUser(seen[n]) == 0 {
		t.Fatal("the reasoning was left out outside a workflow")
	}
}
