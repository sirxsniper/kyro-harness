package agent

import (
	"context"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A prompt the server serves from its cache is not counted again: a call
// costs what was read afresh and what was written.
func TestSessionTokensLeaveOutTheCache(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "Done.", headers: nil}}}
	s.cached = 900
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, &recUI{}, true)
	defer a.bg.StopAll()
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	// The fake server reports 1,000 prompt tokens (900 from its cache) and 20 written.
	if got := a.SessionTokens(); got != 120 {
		t.Fatalf("session tokens: %d, want 120", got)
	}
	if got := a.Tokens(); got != 120 {
		t.Fatalf("agent tokens: %d, want 120", got)
	}
}
