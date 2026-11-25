package agent

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Every built-in tool is known to the permission checker: none is judged
// as an outside tool, and the ones that only touch Kyro's own state or ask
// the user themselves never raise a permission question in Auto.
func TestBuiltinToolsAreKnown(t *testing.T) {
	c := &permission.Checker{Root: t.TempDir(), Home: t.TempDir(), Mode: permission.Auto}
	for _, tl := range tools.All() {
		v := c.Tool(tl.Name(), map[string]any{})
		if v.Reason == "uses an outside tool" {
			t.Errorf("%s is judged as an outside tool", tl.Name())
		}
	}
	for _, name := range []string{"approve_plan", "ask_user", "workflow", "todo_write", "verify", "agent"} {
		if v := c.Tool(name, map[string]any{"plan_file": ".kyro/plans/x.md"}); v.Decision != permission.Allow {
			t.Errorf("%s asks in Auto: %+v", name, v)
		}
	}
}
