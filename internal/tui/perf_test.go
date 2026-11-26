package tui

import (
	"fmt"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The cost of one streamed piece of reasoning on screen, as in a long chat
// with a workflow running: the event and the screen drawn after it.
func BenchmarkStreamedEventLongChat(b *testing.B) {
	m := thinkingModel(&testing.T{})
	m.Update(teaSize(140, 45))
	for i := 0; i < 3000; i++ {
		ev := agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("notes/f%d.py", i), Display: "120 lines"}
		m.emit(func(w int) string { return renderToolEnd(ev, w, false) })
	}
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Rebuild the landing page", Phase: "build", Started: now.Add(-10 * time.Minute), Results: map[string]string{"plan": "p"},
		PhaseStart: map[string]time.Time{"plan": now.Add(-10 * time.Minute), "build": now.Add(-5 * time.Minute)}, PhaseEnd: map[string]time.Time{"plan": now.Add(-5 * time.Minute)}}
	m.running = true
	m.lastReflow = now.Add(-time.Minute)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "thinking about the hero section and its motion "}))
		_ = m.View()
	}
}
