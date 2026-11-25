package tui

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

func TestSubagentFiguresNeverMoveTheContext(t *testing.T) {
	m := thinkingModel(t)
	m.onEvent(agent.Event{Kind: agent.EvStats, Stats: agent.Stats{CtxUsed: 74000, CtxMax: 524288, CachePct: 94, CompactAt: 500000}})
	m.onEvent(agent.Event{Kind: agent.EvStats, Sub: "reviewer", Stats: agent.Stats{CtxUsed: 21000, CtxMax: 524288, CachePct: 40, LiveTPS: 131.4}})
	if m.stats.CtxUsed != 74000 || m.stats.CachePct != 94 || m.stats.CompactAt != 500000 {
		t.Fatalf("the conversation's context must stay: %+v", m.stats)
	}
	if m.stats.LiveTPS != 131.4 {
		t.Fatal("how fast the subagent writes still shows")
	}
	m.onEvent(agent.Event{Kind: agent.EvStats, Stats: agent.Stats{CtxUsed: 75000, CtxMax: 524288}})
	if m.stats.CtxUsed != 75000 {
		t.Fatal("the main agent's own figures still apply")
	}
}
