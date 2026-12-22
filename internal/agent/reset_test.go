package agent

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestResetStartsFromNothing(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "secret-first-turn"}),
		"Wrote a.txt.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = []string{"false"}, []string{"false"} // a check that fails: the change stays unchecked
	first, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Log = first
	t.Cleanup(first.Close)
	if err := a.Run(context.Background(), "write a.txt with the first secret"); err != nil {
		t.Fatal(err)
	}
	if st := a.Stats(); st.CtxUsed == 0 || !st.Unverified {
		t.Fatalf("the first turn should show context and unchecked changes: %+v", st)
	}
	done := make(chan struct{})
	a.bg.StartAgent("reviewer", "check the plan", func(ctx context.Context, p tools.Progress) (string, error) {
		<-ctx.Done()
		close(done)
		return "", ctx.Err()
	})
	stopped := a.Reset()
	if len(stopped) != 1 || !strings.Contains(stopped[0].Label, "check the plan") {
		t.Fatalf("the running agent is stopped and named: %+v", stopped)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the agent kept running")
	}
	st := a.Stats()
	if st.CtxUsed != 0 || st.CachePct != 0 || st.Unverified || st.Phase != "" || st.Model == "" {
		t.Fatalf("stats after a reset: %+v", st)
	}
	if len(a.Messages()) != 0 || len(a.Turns()) != 0 || len(a.Runs()) != 0 {
		t.Fatal("the conversation is gone")
	}
	second, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(second)
	t.Cleanup(second.Close)
	seen = nil
	if err := a.Run(context.Background(), "hello again"); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		t.Fatal("no request")
	}
	sent := fmt.Sprint(seen[0])
	if strings.Contains(sent, "secret-first-turn") || strings.Contains(sent, "first secret") {
		t.Fatalf("the new conversation was sent the old one: %s", sent)
	}
	b1, _ := os.ReadFile(first.Path)
	b2, _ := os.ReadFile(second.Path)
	if strings.Contains(string(b1), "hello again") || !strings.Contains(string(b2), "hello again") || strings.Contains(string(b2), "first secret") {
		t.Fatal("each conversation goes to its own log")
	}
}

func TestSessionNamesNeverRepeat(t *testing.T) {
	dir := t.TempDir()
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		l, err := session.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		if seen[l.Path] {
			t.Fatalf("two conversations share %s", l.Path)
		}
		seen[l.Path] = true
		l.Close()
	}
}
