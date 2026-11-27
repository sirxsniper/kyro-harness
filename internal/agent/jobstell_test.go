package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// waitFor polls cond until it holds or the time is up.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *twoFaced) subRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subSeen)
}

// startBuilder starts a builder in the background, its first request to the
// model held until gate is closed.
func startBuilder(t *testing.T, sub []string) (*Agent, *twoFaced, chan struct{}, tools.BackgroundItem) {
	gate := make(chan struct{})
	f := &twoFaced{sub: sub, subGate: gate}
	a, root := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644)
	it, err := a.startAgent("builder", "build it", "", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.bg.StopAll() })
	waitFor(t, "the builder's first request", func() bool { return f.subRequests() >= 1 })
	return a, f, gate, it
}

// The main agent passes a running builder a change from the user, and the
// builder reads it at its next step.
func TestJobsTellReachesARunningBuilder(t *testing.T) {
	a, f, gate, it := startBuilder(t, []string{call("read_file", map[string]string{"file_path": "a.txt"}), "Built it, with tabs."})
	r := tools.JobsTool{}.Run(context.Background(), a.env, map[string]any{"action": "tell", "id": float64(it.ID), "message": "use tabs, not spaces"})
	if r.IsError || r.Content != fmt.Sprintf("Passed to agent %d (builder); it reads it at its next step.", it.ID) {
		t.Fatalf("tell: %+v", r)
	}
	close(gate)
	got, ended, _ := a.bg.Wait(context.Background(), it.ID, 30*time.Second)
	if !ended || got.State != "finished" {
		t.Fatalf("the builder: %+v", got)
	}
	f.mu.Lock()
	second := f.subSeen[1]
	f.mu.Unlock()
	want := "[Kyro] The agent that started you passes on a change from the user: «use tabs, not spaces». Take it into account from now on, and say in your report what you did about it."
	if !strings.Contains(fmt.Sprint(second[len(second)-1].Content), want) {
		t.Fatalf("the builder's next step: %q", second[len(second)-1].Content)
	}
	if strings.Contains(got.Report, "ended before reading") {
		t.Fatalf("it read it: %q", got.Report)
	}
	if r := (tools.JobsTool{}).Run(context.Background(), a.env, map[string]any{"action": "tell", "id": float64(it.ID), "message": "x"}); !r.IsError || !strings.Contains(r.Content, fmt.Sprintf("agent %d is not running", it.ID)) {
		t.Fatalf("tell to a finished agent: %+v", r)
	}
	if r := (tools.JobsTool{}).Run(context.Background(), a.env, map[string]any{"action": "tell", "id": float64(9), "message": "x"}); !r.IsError || !strings.Contains(r.Content, "agent 9 is not running") {
		t.Fatalf("tell to an unknown agent: %+v", r)
	}
	if err := a.tellAgent(9, "x"); err == nil || err.Error() != "agent 9 is not running" {
		t.Fatalf("tellAgent: %v", err)
	}
}

// A message that arrives as the builder writes its last reply is not lost:
// its report says it ended before reading it.
func TestJobsTellUnreadIsReported(t *testing.T) {
	a, _, gate, it := startBuilder(t, []string{"Built it."})
	if r := (tools.JobsTool{}).Run(context.Background(), a.env, map[string]any{"action": "tell", "id": float64(it.ID), "message": "also add a test"}); r.IsError {
		t.Fatalf("tell: %+v", r)
	}
	close(gate)
	got, _, _ := a.bg.Wait(context.Background(), it.ID, 30*time.Second)
	if !strings.Contains(got.Report, "Built it.") || !strings.Contains(got.Report, "[Kyro] It ended before reading what was passed on to it: «also add a test».") {
		t.Fatalf("report: %q", got.Report)
	}
}

// Only the main agent passes messages to agents.
func TestJobsTellFromASubagentIsRefused(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	c := a.child("builder", &recUI{})
	r := tools.JobsTool{}.Run(context.Background(), c.env, map[string]any{"action": "tell", "id": float64(1), "message": "x"})
	if !r.IsError || !strings.Contains(r.Content, "only the main agent passes messages to agents") {
		t.Fatalf("from a subagent: %+v", r)
	}
	if c.env.TellAgent != nil || a.env.TellAgent == nil {
		t.Fatal("the main agent tells agents; a subagent cannot")
	}
}
