package tui

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// callFields is the mirror's tool_call item for a call id.
func callFields(m *model, id string) remote.Fields {
	for _, it := range m.mirror().Items() {
		if it.Kind == "tool_call" && it.Fields["name"] != nil && m.rc.items.calls[id] == it.ID {
			return it.Fields
		}
	}
	return nil
}

// A failed call's reason says why once (the owner, 21 Dec 2026: the
// console's red Reason box held a refused todo_write's error twice, once
// cut short with "…", once in full): the result line Kyro makes from the
// start of the output is left out, as the output says it in full; a result
// line of its own still comes first; the whole output stays in result.
func TestFailReasonSaysItOnce(t *testing.T) {
	long := "A workflow is running (Ship the upload, in its build phase): its phases are the plan, so there is no separate task list; do not call todo_write again while it runs."
	cut := long[:80] + "…"
	for _, c := range []struct{ name, display, output, want string }{
		{"a cut of the output", cut, long, long},
		{"the whole output", "file not found", "file not found", "file not found"},
		{"its own line", "exit 1 · 3.2s", "FAIL auth.test.ts\nexpected 2, got 3\nmore", "exit 1 · 3.2s\nFAIL auth.test.ts"},
		{"no output", "declined", "", "declined"},
		{"no line", "", "boom\nwhy\nmore", "boom\nwhy"},
		{"spaces differ", "a  b…", "a b c", "a b c"},
	} {
		if got := failReason(c.display, c.output); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	m, _ := rcModel(t, nil)
	m.rcToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "todo_write", CallID: "c1", Display: cut, Output: long, IsError: true}, "")
	f := callFields(m, "c1")
	if f == nil || f["status"] != "error" || f["reason"] != long || f["display"] != cut {
		t.Fatalf("the refused call: %v", f)
	}
	if r, ok := f["result"].(string); ok && r != long {
		t.Fatalf("the whole output: %v", f["result"])
	}
}
