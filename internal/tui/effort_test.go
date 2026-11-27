package tui

import (
	"slices"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Before a model connects, /effort takes every common level, from none to
// max, so a level set early is not refused only because nothing is
// connected yet.
func TestEffortLevelsBeforeAModelConnects(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	if got, want := m.effortNames(), []string{"none", "low", "medium", "high", "xhigh", "max"}; !slices.Equal(got, want) {
		t.Fatalf("levels %v, want %v", got, want)
	}
	m.slash("/effort max")
	if got := a.Effort(); got != "max" {
		t.Fatalf("/effort max sets max: %q", got)
	}
	m.slash("/effort off")
	if got := a.Effort(); got != "none" {
		t.Fatalf("/effort off sets none: %q", got)
	}
}
