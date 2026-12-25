package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// snapAgent is a main agent with snapshots on, in a workflow at phase.
func snapAgent(t *testing.T, phase string) (*Agent, string) {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	snap := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	if !snap.Available() {
		t.Skip("snapshots need git: " + snap.Reason)
	}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New("http://127.0.0.1:1", ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: snap,
	}, &recUI{})
	if phase != "" {
		now := time.Now()
		a.State().Workflow = &tools.Workflow{Goal: "g", Phase: phase, Started: now, Results: map[string]string{},
			PhaseStart: map[string]time.Time{phase: now}, PhaseEnd: map[string]time.Time{}}
	}
	return a, root
}

func shellIn(t *testing.T, env *tools.Env, command string) {
	t.Helper()
	if r := (tools.RunShell{}).Run(context.Background(), env, map[string]any{"command": command}); r.IsError {
		t.Fatalf("%s: %s", command, r.Content)
	}
}

func verifyIn(t *testing.T, env *tools.Env) {
	t.Helper()
	if r := (tools.Verify{}).Run(context.Background(), env, map[string]any{"checks": []any{"sh -c 'exit 0'"}}); r.IsError {
		t.Fatalf("verify: %s", r.Content)
	}
}

// A builder changes the main agent's files: a shell command of its that
// changes them after its verify makes the work unverified, and its verify
// records the files it passed on.
func TestBuilderShellChangeAfterVerifyIsUnverified(t *testing.T) {
	a, root := snapAgent(t, "")
	b := a.child("builder", &recUI{})
	if b.env.Tree == nil {
		t.Fatal("a builder sees whether its commands change the files")
	}
	verifyIn(t, b.env)
	if a.state.Unverified() || a.state.VerifiedTree() == "" {
		t.Fatalf("the builder's verify passed on known files: unverified %v, tree %q", a.state.Unverified(), a.state.VerifiedTree())
	}
	shellIn(t, b.env, "echo two >> a.txt")
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "one\ntwo\n" {
		t.Fatalf("the command did not run: %q", got)
	}
	if !a.state.Unverified() {
		t.Fatal("a builder's shell change after its verify leaves the work unverified")
	}
	// A reviewer works on a record of its own and changes nothing of the
	// main agent's: a command of its that changed a file is told so.
	r := a.child("reviewer", &recUI{})
	before := a.state.SinceProof()
	res := (tools.RunShell{}).Run(context.Background(), r.env, map[string]any{"command": "echo three >> a.txt"})
	if r.state == a.state || !res.IsError || !slices.Equal(a.state.SinceProof(), before) {
		t.Fatalf("a reviewer's commands are not the main agent's changes: %+v", res)
	}
}

// A builder's edits list the language server's problems, as the main
// agent's do.
func TestBuilderEditListsProblems(t *testing.T) {
	a, root := snapAgent(t, "")
	a.env.Diagnose = func(ctx context.Context, path string) (string, int) {
		return "Problems in " + filepath.Base(path) + ":\n1:1 error: undefined: x", 1
	}
	b := a.child("builder", &recUI{})
	r := (tools.WriteFile{}).Run(context.Background(), b.env, map[string]any{"file_path": filepath.Join(root, "b.go"), "content": "package b\n\nvar y = x\n"})
	if r.IsError || !strings.Contains(r.Content, "undefined: x") || !strings.Contains(r.Display, "1 problem") {
		t.Fatalf("the builder's edit shows no problems: %q / %q", r.Content, r.Display)
	}
}

func builderItem(start time.Time) []tools.BackgroundItem {
	return []tools.BackgroundItem{{ID: 1, Kind: tools.KindAgent, Role: "builder", Started: start, Ended: time.Now(), State: "finished"}}
}

// After a builder whose verify passed after its last change, on the files
// as they still are, the main agent is told the step is verified; after any
// change since, or no verify of its own, it is told to run verify itself.
func TestBuilderWakeSaysWhetherTheStepIsVerified(t *testing.T) {
	for _, phase := range []string{"build", "fix"} {
		a, root := snapAgent(t, phase)
		start := time.Now()
		b := a.child("builder", &recUI{})
		verifyIn(t, b.env)
		got := a.wakePrompt(builderItem(start))
		if !strings.Contains(got, "The builder of the "+phase+" step has ended") || !strings.Contains(got, "advance without running verify again") {
			t.Fatalf("%s: a verified builder: %q", phase, got)
		}
		if strings.Contains(got, "run the verify tool yourself") {
			t.Fatalf("%s: told to verify again: %q", phase, got)
		}

		shellIn(t, b.env, "echo two >> a.txt")
		if got := a.wakePrompt(builderItem(start)); !strings.Contains(got, "run the verify tool yourself") || strings.Contains(got, "advance without running verify") {
			t.Fatalf("%s: a shell change after the verify: %q", phase, got)
		}

		// A change Kyro has no record of (the files differ from the ones
		// verify passed on) is caught by comparing them.
		verifyIn(t, b.env)
		os.WriteFile(filepath.Join(root, "a.txt"), []byte("changed outside\n"), 0o644)
		if a.state.Unverified() {
			t.Fatal("the change outside is not in the record")
		}
		if got := a.wakePrompt(builderItem(start)); !strings.Contains(got, "run the verify tool yourself") {
			t.Fatalf("%s: files changed since the verify: %q", phase, got)
		}
	}
}

// A verify that passed before the builder started proves nothing of its
// work.
func TestBuilderWakeNeedsAVerifyOfItsOwn(t *testing.T) {
	a, _ := snapAgent(t, "build")
	verifyIn(t, a.env)
	time.Sleep(10 * time.Millisecond)
	start := time.Now()
	if got := a.wakePrompt(builderItem(start)); !strings.Contains(got, "run the verify tool yourself") {
		t.Fatalf("no verify since the builder started: %q", got)
	}
}

// Without snapshots the files cannot be compared: the main agent runs
// verify itself.
func TestBuilderWakeWithoutSnapshots(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	b := a.child("builder", &recUI{})
	verifyIn(t, b.env)
	if got := a.wakePrompt(builderItem(now)); !strings.Contains(got, "run the verify tool yourself") {
		t.Fatalf("no snapshots: %q", got)
	}
}

// The reviewer's and the critic's reports change no files: their wakes
// carry no verify clause.
func TestReviewerAndCriticWakesHaveNoVerifyClause(t *testing.T) {
	for phase, role := range map[string]string{"review": "reviewer", "critique": "critic"} {
		a, _ := snapAgent(t, phase)
		got := a.wakePrompt([]tools.BackgroundItem{{ID: 1, Kind: tools.KindAgent, Role: role, Started: time.Now(), State: "finished"}})
		if strings.Contains(got, "verify") || !strings.Contains(got, "An agent of the workflow has ended") || !strings.Contains(got, "move the workflow on") {
			t.Fatalf("%s wake: %q", role, got)
		}
	}
	a, _ := snapAgent(t, "")
	if got := a.wakePrompt(builderItem(time.Now())); !strings.HasPrefix(got, "[Kyro] Background work you started has ended") {
		t.Fatalf("outside a workflow: %q", got)
	}
}

// The workflow still refuses to leave the build while the work is
// unverified, whatever the wake said.
func TestAdvanceToCritiqueRefusedWhileUnverified(t *testing.T) {
	a, _ := snapAgent(t, "build")
	a.state.MarkChanged(filepath.Join(a.cfg.Root, "a.txt"))
	r := (tools.WorkflowTool{}).Run(context.Background(), a.env, map[string]any{"action": "advance", "phase": "critique", "result": "built"})
	if !r.IsError || !strings.Contains(r.Content, "the build is not finished") {
		t.Fatalf("advance to critique while unverified: %q", r.Content)
	}
}

// A builder ending in the background wakes the main agent with its report
// first and the wake prompt after it, in one turn.
func TestBuilderEndWakesWithItsReportThenThePrompt(t *testing.T) {
	s := newCrewServer(
		call("agent", map[string]string{"role": "builder", "task": "build it", "background": "true"}),
		"The builder is on it.",
		"Verified; on to the review.",
	)
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, false)
	a.SetSubagents(1)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	if err := a.Run(context.Background(), "build it"); err != nil {
		t.Fatal(err)
	}
	close(s.release)
	var id int
	for _, it := range a.Background() {
		if it.Role == "builder" {
			id = it.ID
		}
	}
	waitEnded(t, a, id)
	before := len(s.requests)
	if err := a.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := s.request(before)
	all := ""
	for _, m := range msgs {
		all += fmt.Sprint(m.Content) + "\n"
	}
	report := strings.Index(all, "Review done: no findings.")
	wake := strings.Index(all, "[Kyro] The builder of the build step has ended")
	if report < 0 || wake < report || !strings.Contains(all, "run the verify tool yourself") {
		t.Fatalf("the wake turn: %q", all)
	}
	if a.BackgroundEnded() {
		t.Fatal("told once")
	}
	if strings.Count(all, "Review done: no findings.") != 1 {
		t.Fatalf("the report is told once: %q", all)
	}
}
