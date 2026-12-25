package bench

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// A run counts how the model proved its work: Kyro's asks for proof or for
// pictures, its page screenshots by width (a viewport change is none), and
// a last reply that says the work is not verified.
func TestRunCountsTheProof(t *testing.T) {
	var r TaskResult
	c := &collector{r: &r}
	for _, e := range []agent.Event{
		{Kind: agent.EvNotice, Text: agent.NoticeProofAsked},
		{Kind: agent.EvNotice, Text: agent.NoticeShotAsked},
		{Kind: agent.EvNotice, Text: agent.NoticeShotAsked, Sub: "builder"},
		{Kind: agent.EvToolEnd, Tool: "screenshot", Display: "1280×800"},
		{Kind: agent.EvToolEnd, Tool: "browser", Display: "390×844"},
		{Kind: agent.EvToolEnd, Tool: "browser", Display: "viewport 390×844, as a phone"},
		{Kind: agent.EvToolEnd, Tool: "screenshot", Display: "768×1024"},
		{Kind: agent.EvToolEnd, Tool: "screenshot", Display: "1280×800", IsError: true},
	} {
		c.Event(e)
	}
	if r.ProofAsks != 2 || r.ShotsWide != 1 || r.ShotsNarrow != 1 {
		t.Fatalf("asks %d, wide %d, narrow %d", r.ProofAsks, r.ShotsWide, r.ShotsNarrow)
	}
	r.NotVerified = true
	tot := Sum([]TaskResult{r, {ShotsWide: 2}})
	if tot.ProofAsks != 2 || tot.ShotsWide != 3 || tot.ShotsNarrow != 1 || tot.NotVerified != 1 {
		t.Fatalf("totals: %+v", tot)
	}
	rep := Report(&RunResult{Tasks: []TaskResult{r}, Totals: Sum([]TaskResult{r})}, nil)
	if !strings.Contains(rep, "Proof: Kyro asked 2 times to prove or picture a change; the model took 1 wide screenshot and 1 narrow one; 1 last reply said not verified.") {
		t.Fatalf("the report:\n%s", rep)
	}
}
