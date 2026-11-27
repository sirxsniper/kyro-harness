package main

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The bench takes --effort as kyro does: off thinks not at all, the
// default is the setting, and a typo is refused before anything runs.
func TestBenchEffortIsCheckedAndSentAsKyroSendsIt(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	console := provider.ModelInfo{EffortLevels: []string{"none", "low", "medium", "high", "xhigh", "max"}}
	off, err := effortFor(s, "off")
	if err != nil {
		t.Fatal(err)
	}
	if got := agent.EffortFor(off, console); got != "none" {
		t.Fatalf("--effort off sends %q, want none", got)
	}
	def, err := effortFor(s, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := agent.EffortFor(def, console); got != "xhigh" {
		t.Fatalf("the default sends %q, want xhigh", got)
	}
	if _, err := effortFor(s, "xhgih"); err == nil {
		t.Fatal("a typo must be refused")
	}
}
