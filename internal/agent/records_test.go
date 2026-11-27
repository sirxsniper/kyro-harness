package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// logEvents reads a session log's events of kind.
func logEvents(t *testing.T, path, kind string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(string(b), "\n") {
		var r struct {
			Kind string         `json:"kind"`
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal([]byte(line), &r) == nil && r.Kind == kind {
			out = append(out, r.Data)
		}
	}
	return out
}

// The record says at what level each call thought, who was asked a
// permission question, what kind and how long the answer took, and why a
// subagent's command failed.
func TestRecordsCarryEffortQuestionsAndSubagentErrors(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "explorer", "task": "look around"}),
		call("run_shell_command", map[string]string{"command": "ls /kyro-no-such-folder"}), // the explorer
		call("run_shell_command", map[string]string{"command": "curl -s http://127.0.0.1:1/"}),
		"Found nothing.",
		"Nothing there.",
	}, &seen)
	defer srv.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := &recUI{}
	c := provider.New(srv.URL, "")
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144, EffortLevels: []string{"none", "low", "xhigh"}}},
		Mode: permission.Ask, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log, MaxSubagents: 1, Effort: "xhigh",
	}, ui)
	if err := a.Run(context.Background(), "look around"); err != nil {
		t.Fatal(err)
	}
	log.Close()

	usage := logEvents(t, log.Path, "usage")
	if len(usage) == 0 {
		t.Fatal("no usage records")
	}
	for _, u := range usage {
		if u["effort"] != "xhigh" {
			t.Fatalf("a usage record without the level sent: %v", u)
		}
	}

	asked := logEvents(t, log.Path, "permission")
	if len(asked) != 1 {
		t.Fatalf("one question was asked: %v (asked %d)", asked, len(ui.asked))
	}
	q := asked[0]
	if q["sub"] != "explorer" || q["category"] == "" || q["category"] == nil || q["allow"] != false {
		t.Fatalf("the question's record: %v", q)
	}
	if _, ok := q["wait_ms"].(float64); !ok {
		t.Fatalf("how long the answer took is missing: %v", q)
	}
	if _, ok := q["detail"]; !ok {
		t.Fatalf("what caused it is missing: %v", q)
	}

	failed := false
	for _, ev := range logEvents(t, log.Path, "tool") {
		if ev["sub"] == "explorer" && ev["error"] == true {
			r, _ := ev["result"].(string)
			if !strings.Contains(r, "kyro-no-such-folder") || len(r) > 400 {
				t.Fatalf("the failed command's record: %q", r)
			}
			failed = true
		}
		if ev["sub"] == nil && ev["result"] != nil {
			t.Fatalf("the main agent's results are in the conversation already: %v", ev)
		}
	}
	if !failed {
		t.Fatal("the explorer's failed command was not recorded")
	}
}

// A server that lists no levels is left to choose: the record says so.
func TestUsageRecordsTheServersDefault(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"Hello."}, &seen)
	defer srv.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.SetLog(log)
	a.SetEffort("xhigh")
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	log.Close()
	usage := logEvents(t, log.Path, "usage")
	if len(usage) == 0 || usage[0]["effort"] != "default" {
		t.Fatalf("usage: %v", usage)
	}
}

func TestFirstAndLastBytesCutBetweenCharacters(t *testing.T) {
	s := strings.Repeat("é", 300) // 600 bytes
	if got := firstBytes(s, 401); len(got) != 400 || !strings.HasPrefix(s, got) {
		t.Fatalf("first: %d bytes", len(got))
	}
	if got := lastBytes(s, 401); len(got) != 400 || !strings.HasSuffix(s, got) {
		t.Fatalf("last: %d bytes", len(got))
	}
	if firstBytes("short", 400) != "short" || lastBytes("short", 400) != "short" {
		t.Fatal("a short text is kept whole")
	}
}
