package agent

import (
	"context"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The session's tokens hold what its subagents used as well as the main
// agent's own, so they are never less than a workflow's.
func TestSessionTokensCountSubagents(t *testing.T) {
	f := &twoFaced{}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	own := a.Tokens()
	if own == 0 || a.SessionTokens() != own {
		t.Fatalf("main only: own %d, session %d", own, a.SessionTokens())
	}
	if _, err := a.spawn(context.Background(), "explorer", "look around"); err != nil {
		t.Fatal(err)
	}
	if a.Tokens() != own || a.SessionTokens() != own+1050 {
		t.Fatalf("with a subagent: own %d, session %d", a.Tokens(), a.SessionTokens())
	}
}
