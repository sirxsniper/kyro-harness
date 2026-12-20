package main

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The bench takes --effort as kyro does: the default sends no level, a
// level's plain name is sent as given (lower-cased), and an empty or
// malformed one is refused before anything runs.
func TestBenchEffortIsCheckedAndSentAsKyroSendsIt(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	def, err := effortFor(s, "")
	if err != nil || def != provider.DefaultEffort || agent.EffortFor(def) != "" {
		t.Fatalf("the default %q (%v) sends %q, want none", def, err, agent.EffortFor(def))
	}
	for flag, sent := range map[string]string{"off": "off", "High": "high", "max": "max", "think-hard_2": "think-hard_2", "default": ""} {
		got, err := effortFor(s, flag)
		if err != nil || agent.EffortFor(got) != sent {
			t.Fatalf("--effort %s sends %q (%v), want %q", flag, agent.EffortFor(got), err, sent)
		}
	}
	for _, bad := range []string{" ", "x high", "high!", "max;rm", "é"} {
		if _, err := effortFor(s, bad); err == nil || !strings.Contains(err.Error(), "/effort lists the model's own levels") || strings.ContainsAny(err.Error(), "—–") {
			t.Fatalf("--effort %q: %v", bad, err)
		}
	}
}
