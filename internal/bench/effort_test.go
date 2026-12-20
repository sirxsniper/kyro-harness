package bench

import (
	"context"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A result records the level as sent: a level picked exactly as picked,
// whatever the model lists, and with none picked "default", with the
// model's own level where its server says which.
func TestRunRecordsTheLevelSent(t *testing.T) {
	m := agent.Model{Client: provider.New("http://127.0.0.1:1", ""), Info: provider.ModelInfo{ID: "m", EffortLevels: []string{"low", "high"}, DefaultEffort: "high"}}
	for want, sent := range map[string]string{"off": "off", "xhigh": "xhigh", "low": "low", "": "default (high)", provider.DefaultEffort: "default (high)"} {
		res, err := Run(context.Background(), nil, Options{Model: m, Effort: want, WorkDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if res.Effort != sent {
			t.Fatalf("asked %q: recorded %q, want %q", want, res.Effort, sent)
		}
	}
	m.Info.DefaultEffort = ""
	if res, _ := Run(context.Background(), nil, Options{Model: m, Effort: provider.DefaultEffort, WorkDir: t.TempDir()}); res.Effort != "default" {
		t.Fatalf("no default listed: recorded %q", res.Effort)
	}
}
