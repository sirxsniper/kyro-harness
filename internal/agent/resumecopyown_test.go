package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A copy reopened while the session it copied is open in another Kyro
// keeps what it kept itself: its task list comes back, and the workflow
// of the session it copied stays in the other window. A workflow the copy
// runs itself goes on in the copy.
func TestCopyReopenedKeepsItsOwnState(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	runTool(a, "workflow", map[string]any{"action": "start", "goal": "add tags"})
	orig := a.cfg.Log.Path
	msgs, err := session.Load(orig)
	if err != nil {
		t.Fatal(err)
	}

	b := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	b.cfg.Log.Reset(msgs)
	b.cfg.Log.Event("state", tools.StateRecord{Todos: []tools.Todo{{Content: "tidy the notes", Status: "in_progress"}}})
	b.cfg.CopyOf = orig
	b.LoadMessages(msgs)
	if r := b.Resume(); r.Phase != "plan" || !r.Elsewhere {
		t.Fatalf("resumed: %+v", r)
	}
	todos, wf := b.State().Snapshot()
	if wf != nil {
		t.Fatalf("the copy took the workflow: %+v", wf)
	}
	if len(todos) != 1 || todos[0].Content != "tidy the notes" || todos[0].Status != "in_progress" {
		t.Fatalf("the copy's task list: %+v", todos)
	}
	if n := b.takeResumeNote(); !strings.Contains(n, "still open in another Kyro window, where its workflow is in its plan phase") {
		t.Fatalf("the note: %q", n)
	}

	c := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	c.cfg.Log.Reset(msgs)
	c.cfg.Log.Event("state", tools.StateRecord{Workflow: &tools.WorkflowRecord{Goal: "the colours", Phase: "build", Started: time.Now()}})
	c.cfg.CopyOf = orig
	c.LoadMessages(msgs)
	if r := c.Resume(); r.Phase != "build" || r.Elsewhere {
		t.Fatalf("the copy's own workflow: %+v", r)
	}
	if _, wf := c.State().Snapshot(); wf == nil || wf.Goal != "the colours" || wf.Phase != "build" {
		t.Fatalf("the copy's own workflow: %+v", wf)
	}
}
