package agent

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The status bar and the turn's end carry where the checks stand.
func TestStatsAndTurnEndCarryFailedChecks(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	if st := a.stats(); st.ChecksFailed || st.Checks != "" {
		t.Fatalf("nothing changed yet: got %v %q", st.ChecksFailed, st.Checks)
	}
	if a.endEvent(false).ChecksFailed {
		t.Fatal("nothing failed yet")
	}
	a.state.MarkChanged("a.go")
	if st := a.stats(); st.ChecksFailed || st.Checks != "unchecked" {
		t.Fatalf("a change with no run: got %v %q", st.ChecksFailed, st.Checks)
	}
	a.state.MarkChecksFailed()
	if st := a.stats(); !st.ChecksFailed || st.Checks != "failing" {
		t.Fatalf("after a failed run: got %v %q", st.ChecksFailed, st.Checks)
	}
	if e := a.endEvent(false); e.Kind != EvTurnEnd || !e.ChecksFailed {
		t.Fatalf("the turn's end must say the checks failed: %+v", e)
	}
}
