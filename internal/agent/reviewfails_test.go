package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A reviewer works on a record of its own, so a check of the workflow it
// finds failing reaches the main agent's workflow through ReviewFails, and
// so its confirmed list, in the project or in a fresh copy of it.
func TestReviewerFailingCheckReachesTheMainWorkflow(t *testing.T) {
	for _, where := range []string{"", "copy"} {
		a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Ask, &recUI{}, false)
		var rec tools.StateRecord
		if err := json.Unmarshal([]byte(`{"workflow":{"goal":"x","phase":"review","order":2,"checks":["test 1 = 2"],"started":"2026-12-04T10:00:00Z","phase_start":{"review":"2026-12-04T10:05:00Z"}}}`), &rec); err != nil {
			t.Fatal(err)
		}
		a.state.Restore(rec)
		reviewer := a.child("reviewer", &recUI{})
		if reviewer.state == a.state {
			t.Fatal("a reviewer works on a record of its own")
		}
		args := map[string]any{"checks": []any{"test 1 = 2"}}
		if where != "" {
			args["where"] = where
		}
		if r := (tools.TryChecks{}).Run(context.Background(), reviewer.env, args); !strings.Contains(r.Content, "0 of 1 check exited 0") {
			t.Fatalf("%q: %s", where, r.Content)
		}
		_, wf := a.state.Snapshot()
		if len(wf.ReviewFails) != 1 || !strings.Contains(wf.ReviewFails[0], "The check `test 1 = 2` fails on the project as it is (exit 1)") {
			t.Fatalf("%q: the main workflow holds it: %q", where, wf.ReviewFails)
		}
	}
}
