package agent

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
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
	if r.mayUse("write_file") || r.mayUse("edit") || !r.mayUse("read_file") {
		t.Fatal("a reviewer reads, never edits")
	}
	if b.mayUse("workflow") || b.mayUse("agent") || b.mayUse("todo_write") {
		t.Fatal("a builder neither moves the workflow nor starts agents")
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
