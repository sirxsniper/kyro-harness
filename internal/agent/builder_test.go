package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestBuilderEditsOnTheMainRecord(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	b := a.child("builder", &recUI{})
	r := a.child("reviewer", &recUI{})
	if b.state != a.state || r.state == a.state {
		t.Fatal("a builder works on the main agent's record; a reviewer on its own")
	}
	for _, name := range []string{"write_file", "edit", "verify"} {
		if !b.mayUse(name) {
			t.Errorf("a builder uses %s", name)
		}
	}
	// A reviewer writes and fixes throwaway scripts; the tools keep its
	// writes out of the project.
	if !r.mayUse("write_file") || !r.mayUse("edit") || !r.mayUse("read_file") || r.mayUse("workflow") {
		t.Fatal("a reviewer reads, and writes only its own scratch files")
	}
	if b.mayUse("workflow") || b.mayUse("agent") {
		t.Fatal("a builder neither moves the workflow nor starts agents")
	}
	if !b.mayUse("todo_write") {
		t.Fatal("a builder keeps a task list of its own")
	}
	if !a.mayUse("workflow") {
		t.Fatal("the main agent uses every tool")
	}
}

func TestAgentWaitingForTheModelShows(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	r := a.newRun("critic", "break it", true)
	a.runEvent(r, Event{Kind: EvToolStart, Tool: "run_shell_command", Summary: "python3 -m unittest"})
	a.runEvent(r, Event{Kind: EvToolEnd, Tool: "run_shell_command"})
	a.runEvent(r, Event{Kind: EvStats, Stats: Stats{Stage: "waiting"}})
	if got := a.Runs()[0].Activity; got != "waiting for the model" {
		t.Fatalf("a request to the model shows as such, not as the last step: %q", got)
	}
	a.runEvent(r, Event{Kind: EvStats, Stats: Stats{LiveTPS: 40}})
	if got := a.Runs()[0].Activity; got != "" {
		t.Fatalf("cleared at the first token: %q", got)
	}
}

// Two builder calls in one reply: the first starts, the second is refused,
// as one builder at a time works on a step. They are run one after the
// other, so the check sees the first.
func TestOneBuilderAtATimeInOneReply(t *testing.T) {
	two := call("agent", map[string]string{"role": "builder", "task": "build part one"}) + "\n" +
		call("agent", map[string]string{"role": "builder", "task": "build part two"})
	for try := 0; try < 5; try++ {
		s := newCrewServer(two, "Started.")
		a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, false)
		a.SetSubagents(2)
		a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: time.Now(), PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
		if err := a.Run(context.Background(), "build it"); err != nil {
			t.Fatal(err)
		}
		builders := 0
		for _, it := range a.Background() {
			if it.Kind == tools.KindAgent && it.Role == "builder" {
				builders++
			}
		}
		refused := false
		for _, m := range a.Messages() {
			if m.Role == "tool" && strings.Contains(fmt.Sprint(m.Content), "(builder) is still working on this step") {
				refused = true
			}
		}
		a.StopAllBackground()
		close(s.release)
		if builders != 1 || !refused {
			t.Fatalf("try %d: %d builders started, second refused %v", try, builders, refused)
		}
	}
}
