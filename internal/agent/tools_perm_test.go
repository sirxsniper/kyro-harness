package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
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

// A workflow start with no plan file runs nothing and answers with the steps
// to plan first, so its checks raise no permission question in Ask and the
// model gets the steps, not a decline.
func TestWorkflowStartWithoutPlanAsksNothing(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("workflow", map[string]string{"action": "start", "goal": "tags", "checks": `["go test ./..."]`}),
		"I will plan it first.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{answers: []PermissionAnswer{{Allow: false}}}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	if err := a.Run(context.Background(), "use a workflow: add tags"); err != nil {
		t.Fatal(err)
	}
	if len(ui.asked) != 0 {
		t.Fatalf("asked about a start that runs nothing: %+v", ui.asked)
	}
	if len(seen) < 2 {
		t.Fatalf("want the result sent back, got %d model calls", len(seen))
	}
	got := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(got, "plan the work first") || strings.Contains(got, "declined") {
		t.Fatalf("want the steps to plan first, got: %s", got)
	}
	if _, wf := a.State().Snapshot(); wf != nil {
		t.Fatalf("a workflow started without a plan: %+v", wf)
	}
}

// The session's browser is shared with its helpers, the permission check
// knows its page, and a link leads only where the model may go unasked.
func TestBrowserOfASession(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Ask, &recUI{}, false)
	if a.env.Browser == nil || a.checker.Page == nil {
		t.Fatal("the session has no browser, or the permission check does not know its page")
	}
	if child := a.child("explorer", a.ui); child.env.Browser != a.env.Browser {
		t.Error("a helper has a browser of its own")
	}
	file := filepath.Join(root, "index.html")
	for _, c := range []struct {
		mode    permission.Mode
		address string
		want    permission.Decision
	}{
		{permission.Ask, "https://example.com/", permission.AskUser},
		{permission.Auto, "https://example.com/", permission.Allow},
		{permission.Ask, file, permission.Allow},
		{permission.Auto, filepath.Join(root, ".env"), permission.AskUser},
		{permission.Full, "chrome://settings", permission.Deny},
	} {
		a.SetMode(c.mode)
		if got := a.pageAllowed(c.address); got != c.want {
			t.Errorf("%s in %v: %v, want %v", c.address, c.mode, got, c.want)
		}
	}
}
