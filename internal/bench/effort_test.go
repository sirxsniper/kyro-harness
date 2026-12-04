package bench

import (
	"context"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A result records the level actually sent, not the one asked for: with
// none asked, the most the model lists.
func TestRunRecordsTheLevelSent(t *testing.T) {
	m := agent.Model{Client: provider.New("http://127.0.0.1:1", ""), Info: provider.ModelInfo{ID: "m", EffortLevels: []string{"none", "low", "medium", "high", "xhigh", "max"}}}
	for want, sent := range map[string]string{"off": "none", "xhigh": "xhigh", "": "max"} {
		res, err := Run(context.Background(), nil, Options{Model: m, Effort: want, WorkDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if res.Effort != sent {
			t.Fatalf("asked %q: recorded %q, want %q", want, res.Effort, sent)
		}
	}
	m.Info.EffortLevels = []string{"low", "high"}
	if res, _ := Run(context.Background(), nil, Options{Model: m, Effort: "xhigh", WorkDir: t.TempDir()}); res.Effort != "high" {
		t.Fatalf("xhigh on a server offering low and high: recorded %q", res.Effort)
	}
}
