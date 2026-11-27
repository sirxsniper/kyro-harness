package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The bar follows the work: reading, thinking, writing; it never reaches
// 100% before the compacted conversation arrives, and it never goes back.
func TestCompactBarFollowsTheWork(t *testing.T) {
	m := memoryModel(t)
	m.stats.CachePct, m.stats.PrefillTPS = 90, 2000
	steps := []agent.CompactProgress{
		{Phase: "reading", Tokens: 84200, Expected: 3000},
		{Phase: "thinking", Tokens: 84200, Written: 180, Expected: 3000},
		{Phase: "writing", Tokens: 84200, Written: 900, Summary: 700, Expected: 3000},
		{Phase: "writing", Tokens: 84200, Written: 3400, Summary: 3200, Expected: 3000},
	}
	last := -1.0
	for i, p := range steps {
		m.onCompactProgress(&p)
		var out string
		for f := 0; f < 40; f++ { // drawn ten times a second: let the fill catch up
			m.frame++
			out = m.compactBar(100)
		}
		plain := ansi.Strip(out)
		t.Logf("step %d:\n%s", i, plain)
		if m.compact.shown < last || m.compact.shown > 0.95 {
			t.Fatalf("step %d: fill %.2f after %.2f", i, m.compact.shown, last)
		}
		last = m.compact.shown
		if len(strings.Split(plain, "\n")) != 3 {
			t.Fatalf("three lines: %q", plain)
		}
		for _, l := range strings.Split(plain, "\n") {
			if ansi.StringWidth(l) > 100 {
				t.Fatalf("wider than the screen: %q", l)
			}
		}
	}
	if !strings.Contains(ansi.Strip(m.compactBar(100)), "Writing the summary · 3.2k tokens") {
		t.Fatal("the summary's size so far is shown")
	}
	m.compact.started = time.Now().Add(-90 * time.Second)
	if narrow := ansi.Strip(m.compactBar(50)); ansi.StringWidth(strings.Split(narrow, "\n")[2]) > 50 {
		t.Fatalf("narrow: %q", narrow)
	}
}

// After a compaction the screen starts again from the summary, and what
// the model still reads word for word (the last request and its reply)
// stays under it.
func TestCompactionKeepsTheLastReplyOnScreen(t *testing.T) {
	m := fullModel(t, 140, 40)
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\nGoal: tags."},
		{Role: "user", Content: "finish the tags workflow"},
		{Role: "assistant", Content: "Tags are done: 119 tests pass."},
	})
	m.Update(evMsg(agent.Event{Kind: agent.EvCompacted, Text: "At 159k of 1.0M context: summarised.", Output: "Goal: tags.\nDone: everything."}))
	v := ansi.Strip(m.View())
	for _, want := range []string{"Done: everything.", "finish the tags workflow", "Tags are done: 119 tests pass."} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q after compaction:\n%s", want, v)
		}
	}
}
