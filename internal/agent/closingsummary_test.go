package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// When background work wakes the model, the summary it is asked for at the
// end is a few lines, never an exhaustive account.
func TestWakeAsksForAFewLinesAtTheEnd(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	now := time.Now()
	ended := []tools.BackgroundItem{{ID: 1, Kind: tools.KindAgent, Role: "reviewer", Started: now, Ended: now, State: "finished"}}
	prompts := []string{a.wakePrompt(ended)}
	for _, phase := range []string{"review", "build"} {
		a.State().Workflow = &tools.Workflow{Goal: "g", Phase: phase, Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{phase: now}, PhaseEnd: map[string]time.Time{}}
		prompts = append(prompts, a.wakePrompt(ended), a.wakePrompt(builderItem(now)))
	}
	for _, p := range prompts {
		if !strings.Contains(p, "tell the user in a few lines what was done") || strings.Contains(p, "exactly what was done") {
			t.Fatalf("%q", p)
		}
	}
}
