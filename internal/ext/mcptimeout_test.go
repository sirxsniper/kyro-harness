package ext

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// H8: a server's timeout_s is how long one call of its tools may take (1
// to 3600 s, else 10 minutes), and the review's M2: a call carries the
// model's call id in its _meta, so a server that asks the user about it
// can tie the question to the call.
func TestMCPCallTimeoutAndCallID(t *testing.T) {
	for _, k := range []struct {
		s    int
		want time.Duration
	}{{0, 10 * time.Minute}, {-5, 10 * time.Minute}, {1, time.Second}, {1500, 1500 * time.Second}, {3600, time.Hour}, {3601, 10 * time.Minute}} {
		if got := CallTimeout(config.MCPServer{TimeoutS: k.s}); got != k.want {
			t.Fatalf("timeout_s %d: %s", k.s, got)
		}
	}
	root, logs := t.TempDir(), t.TempDir()
	m := NewMCP(root, logs)
	defer m.Close()
	m.Start(map[string]config.MCPServer{"agent": {Command: serverBin, TimeoutS: 1}}, "user")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	byName := toolMap(m.Wait(ctx))
	start := time.Now()
	r := byName["agent__slow"].Run(ctx, &tools.Env{}, map[string]any{"ms": 5000})
	if took := time.Since(start); !r.IsError || !strings.Contains(r.Content, "did not answer slow within 1 seconds (its timeout_s)") || took > 4*time.Second {
		t.Fatalf("a call past its timeout_s after %s: %+v", took, r)
	}
	if r := byName["agent__echo"].Run(tools.WithCallID(ctx, "call_7f3"), &tools.Env{}, map[string]any{"text": "hi"}); r.IsError || r.Content != "hi" {
		t.Fatalf("echo: %+v", r)
	}
	byName["agent__echo"].Run(ctx, &tools.Env{}, map[string]any{"text": "no id"})
	var log string
	for _, s := range m.Status() {
		if s.Name == "agent" {
			log = s.Log
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(log)
		if strings.Contains(string(b), `mcpserver: echo _meta {"kyro/call_id":"call_7f3"}`) {
			if strings.Count(string(b), "echo _meta") != 1 {
				t.Fatalf("a call without an id sent a _meta:\n%s", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server got no call id:\n%s", b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
