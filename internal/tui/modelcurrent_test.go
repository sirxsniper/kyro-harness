package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /model opens on the model in use and marks it, with nothing added to its
// name.
func TestModelPickerOpensOnTheModelInUse(t *testing.T) {
	m := memoryModel(t)
	cur := m.a.Model()
	m.o.ListModels = func(context.Context) []ModelChoice {
		return []ModelChoice{
			{Provider: cur.Provider, Info: provider.ModelInfo{ID: "alpha"}},
			{Provider: cur.Provider, Info: provider.ModelInfo{ID: "beta"}},
			{Provider: cur.Provider, Info: cur.Info},
			{Provider: cur.Provider, Info: provider.ModelInfo{ID: "zeta"}},
		}
	}
	p, ok := m.cmdModel("")().(pickerMsg)
	if !ok {
		t.Fatal("no picker")
	}
	if p.cur != 3 || p.sel != 2 || p.items[2].Label != cur.Info.ID {
		t.Fatalf("cur %d sel %d label %q", p.cur, p.sel, p.items[2].Label)
	}
	for _, it := range p.items {
		if strings.Contains(it.Label, "current") {
			t.Errorf("the label carries the mark: %q", it.Label)
		}
	}
	// The vision model's list marks nothing as the main model.
	if v := m.cmdModel("vision")().(pickerMsg); v.cur != 0 {
		t.Errorf("vision picker cur %d", v.cur)
	}
}
