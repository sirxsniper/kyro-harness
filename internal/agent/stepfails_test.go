package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// In a workflow step a builder makes, checks that fail after the change go
// back to the builder: the main agent is told to start it again with what
// failed, not to fix the cause itself. Working alone, it fixes it itself.
func TestFailingChecksInABuildersStepGoToTheBuilder(t *testing.T) {
	for _, agents := range []int{1, 0} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{"Done.", "Not verified: the checks fail.", "Never sent."}, &seen)
		a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
		a.cfg.Checks, a.env.Checks = []string{"false"}, []string{"false"}
		a.SetSubagents(agents)
		now := time.Now()
		a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
		a.State().MarkChange(filepath.Join(root, "calc.py"), tools.Delta{Added: 9, Made: true, Sized: true})
		if err := a.Run(context.Background(), "carry on"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		note := lastText(seen[1])
		toBuilder := strings.Contains(note, "In this step the builder makes the changes, not you: start the builder again (agent, role builder) with what failed.")
		fixIt := strings.Contains(note, "If your change caused this, fix the cause")
		if !strings.HasPrefix(note, "[Kyro] Kyro ran the project's checks after") || toBuilder != (agents > 0) || fixIt != (agents == 0) {
			t.Fatalf("%d agents: %s", agents, note)
		}
	}
}
