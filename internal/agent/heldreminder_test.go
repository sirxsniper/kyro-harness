package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The reminder of a task list left unchanged is not given for an item held
// for proof: Kyro has said what it needs, and another tick is refused.
func TestNoStaleListReminderForAHeldItem(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	for _, held := range []bool{true, false} {
		a.state.Todos = []tools.Todo{{Content: "write api.php", Status: "in_progress", Held: held, Started: time.Now()}}
		a.guide.mu.Lock()
		a.guide.sinceTodo = staleTodoCalls
		a.guide.turnFired = nil
		a.guide.mu.Unlock()
		got := strings.Contains(a.guideAfterStep(false), "has not changed in the last")
		if got == held {
			t.Fatalf("held %v: reminder %v", held, got)
		}
	}
}
