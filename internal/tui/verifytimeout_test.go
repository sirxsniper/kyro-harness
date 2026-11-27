package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// A check stopped because it ran out of time is drawn as failed, with its
// output, not left out as if only the checks that passed had run.
func TestVerifyDrawsATimedOutCheckAsFailed(t *testing.T) {
	out := "PASS  true  (0.0s)\n" +
		"FAIL  go test ./...  (stopped after 10m: timeout)\n" +
		"--- FAIL: TestSlow (600.00s)\n\n" +
		"Verify failed. Fix the failures above, then run verify again."
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "1 of 2 checks passed",
		IsError: true, Output: out}
	for _, ev := range []agent.Event{e, slimTool(e)} {
		rows := strings.Split(ansi.Strip(renderToolEnd(ev, 120, false)), "\n")
		want := []string{
			"  │ ✗ go test ./... (stopped after 10m: timeout)",
			"  │     --- FAIL: TestSlow (600.00s)",
			"  │ ✓ 1 passed",
		}
		if len(rows) < 2 || strings.Join(rows[1:], "\n") != strings.Join(want, "\n") {
			t.Fatalf("printed:\n%s", strings.Join(rows, "\n"))
		}
	}
	if _, _, ok := slimVerify("FAIL  sleep 5  (stopped after 0.3s: timeout)\n\nVerify failed. Fix the failures above, then run verify again."); !ok {
		t.Fatal("a result whose only check timed out is not read as verify's")
	}
}
