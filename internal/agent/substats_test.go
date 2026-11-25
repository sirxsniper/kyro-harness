package agent

import "testing"

func TestSubagentStatsAreTagged(t *testing.T) {
	ui := &recUI{}
	s := &subUI{parent: ui, role: "reviewer"}
	s.Event(Event{Kind: EvStats, Stats: Stats{CtxUsed: 21000}})
	if len(ui.events) != 1 || ui.events[0].Kind != EvStats || ui.events[0].Sub != "reviewer" {
		t.Fatalf("a subagent's figures reach the screen marked as its own: %+v", ui.events)
	}
}
