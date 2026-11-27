package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A conversation that goes on in a copy of a session another Kyro has open
// leaves the workflow with that Kyro: the copy does not run it, the screen
// says it is still open there, and the model is told not to carry it on.
func TestCopyOfSessionOpenElsewhereLeavesItsWorkflow(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	runTool(a, "workflow", map[string]any{"action": "start", "goal": "add tags"})
	orig := a.cfg.Log.Path
	a.cfg.Log.Event("closed", Closed{Phase: "plan", Agents: []ClosedAgent{{ID: 3, Role: "reviewer"}}})
	msgs, err := session.Load(orig)
	if err != nil {
		t.Fatal(err)
	}

	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"The other window has the workflow.", "Yes."}, &seen)
	defer srv.Close()
	b := agentAt(t, root, srv.URL, "", &recUI{})
	b.cfg.CopyOf = orig
	b.cfg.Log.Reset(msgs)
	b.LoadMessages(msgs)
	r := b.Resume()
	if r.Phase != "plan" || !r.Elsewhere || len(r.Stopped) != 0 {
		t.Fatalf("resumed: %+v", r)
	}
	if n := r.Notice(); n != "The workflow is still open in the other Kyro window, in Plan: it does not run in this copy" {
		t.Fatalf("screen: %q", n)
	}
	if _, wf := b.State().Snapshot(); wf != nil || b.Stats().Phase != "" {
		t.Fatalf("the copy took the workflow: %+v", wf)
	}
	if _, ok := session.LastEvent(b.cfg.Log.Path, "state"); ok {
		t.Fatal("the copy's log keeps no workflow")
	}

	if err := b.Run(context.Background(), "where are we?"); err != nil {
		t.Fatal(err)
	}
	first := lastText(seen[0])
	if !strings.Contains(first, "[Kyro] This conversation goes on in a copy of a session that is still open in another Kyro window, where its workflow is in its plan phase. The workflow does not run here: do not carry on with its phase or start its agents again, since the other window may be at work on the same files.") {
		t.Fatalf("the note: %q", first)
	}
	for _, word := range []string{"when Kyro closed", "starting its agent again", "stopped before reporting"} {
		if strings.Contains(first, word) {
			t.Fatalf("the copy is told the workflow stopped (%q): %q", word, first)
		}
	}
	if err := b.Run(context.Background(), "and then?"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(lastText(seen[len(seen)-1]), "another Kyro window") {
		t.Fatal("told once")
	}

	// A log set later is the session's own: reopened, it is read as it is.
	l, err := session.Append(orig)
	if err != nil {
		t.Fatal(err)
	}
	b.Reset()
	b.SetLog(l)
	b.LoadMessages(msgs)
	if r := b.Resume(); r.Elsewhere || r.Phase != "plan" {
		t.Fatalf("the session's own log: %+v", r)
	}
}

// A copy of a session whose workflow is done, or that never ran one, says
// nothing about a workflow.
func TestCopyOfSessionWithoutRunningWorkflow(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	now := time.Now()
	a.state.Workflow = &tools.Workflow{Goal: "g", Phase: "done", Results: map[string]string{"final_checks": "passed"},
		PhaseStart: map[string]time.Time{"done": now}, PhaseEnd: map[string]time.Time{"done": now}}
	a.logState()
	done := a.cfg.Log.Path
	plain := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{}).cfg.Log.Path

	for _, orig := range []string{done, plain} {
		b := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
		b.cfg.CopyOf = orig
		if r := b.Resume(); r.Phase != "" || r.Elsewhere || r.Notice() != "" || b.takeResumeNote() != "" {
			t.Fatalf("%s: %+v", orig, r)
		}
		if _, wf := b.State().Snapshot(); wf != nil {
			t.Fatalf("%s: the copy took a workflow", orig)
		}
	}
}
