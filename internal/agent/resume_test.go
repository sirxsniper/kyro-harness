package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// agentAt is newTestAgent in a given folder, writing to the session log at
// path (a new log when path is "").
func agentAt(t *testing.T, root, srvURL, path string, ui UI) *Agent {
	t.Helper()
	c := provider.New(srvURL, "")
	c.SendReasoning = true
	var l *session.Log
	var err error
	if path == "" {
		l, err = session.New(t.TempDir())
	} else {
		l, err = session.Append(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "qwen3.8-flash-next", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: l,
	}, ui)
}

// runTool runs one tool call as the model would make it.
func runTool(a *Agent, name string, args map[string]any) provider.Message {
	b, _ := json.Marshal(args)
	var out provider.Message
	a.execTool(context.Background(), provider.ToolCall{ID: "c1", Function: provider.FuncCall{Name: name, Arguments: string(b)}}, &out)
	return out
}

// startFromPlan writes a plan file in a's project, records the user's
// approval of it and starts a workflow from it, at build.
func startFromPlan(t *testing.T, a *Agent, goal string) {
	t.Helper()
	plan := filepath.Join(a.cfg.Root, ".kyro", "plans", "tags.md")
	os.MkdirAll(filepath.Dir(plan), 0o755)
	os.WriteFile(plan, []byte("# Tags\n"), 0o644)
	if err := a.env.Approvals.Record(plan); err != nil {
		t.Fatal(err)
	}
	r := runTool(a, "workflow", map[string]any{"action": "start", "goal": goal, "plan_file": ".kyro/plans/tags.md"})
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
		t.Fatalf("start: %v", r.Content)
	}
}

// reopen loads a session the way kyro -c does.
func reopen(t *testing.T, a *Agent, path string) Resumed {
	t.Helper()
	msgs, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	a.LoadMessages(msgs)
	return a.ResumeFrom(path)
}

// A workflow survives Kyro closing: reopened, its phase, checks and locked
// check scripts are as they were, and its gates need a fresh verify.
func TestWorkflowSurvivesAReopen(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755)
	os.MkdirAll(filepath.Join(root, ".kyro", "plans"), 0o755)
	os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("exit 0\n"), 0o644)
	plan := filepath.Join(root, ".kyro", "plans", "tags.md")
	os.WriteFile(plan, []byte("# Tags\n\n## Checks\n- `sh .kyro/checks/tags.sh`: the tags work\n"), 0o644)

	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	a.env.Approvals.Record(plan)
	if r := runTool(a, "workflow", map[string]any{"action": "start", "plan_file": ".kyro/plans/tags.md", "checks": []string{"sh .kyro/checks/tags.sh"}}); strings.Contains(fmt.Sprint(r.Content), "rror") {
		t.Fatalf("start: %v", r.Content)
	}
	_, before := a.State().Snapshot()
	if before == nil || before.Phase != "build" || len(before.CheckFiles) != 1 {
		t.Fatalf("the workflow: %+v", before)
	}
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	r := reopen(t, b, path)
	if r.Phase != "build" || r.Notice() != "The workflow was in Build when Kyro closed" {
		t.Fatalf("resumed: %+v %q", r, r.Notice())
	}
	_, after := b.State().Snapshot()
	if after == nil || after.Phase != "build" || strings.Join(after.Checks, "|") != strings.Join(before.Checks, "|") ||
		after.CheckFiles[".kyro/checks/tags.sh"] != before.CheckFiles[".kyro/checks/tags.sh"] || after.PlanFile != before.PlanFile ||
		after.CheckLabels["sh .kyro/checks/tags.sh"] != "the tags work" {
		t.Fatalf("restored: %+v, was %+v", after, before)
	}
	if b.Stats().Phase != "build" {
		t.Fatal("the panel shows the workflow again")
	}

	// The gate needs a verify run after the reopen.
	res := fmt.Sprint(runTool(b, "workflow", map[string]any{"action": "advance", "phase": "critique", "result": "built"}).Content)
	if !strings.Contains(res, "the verify tool has not passed since the last change") {
		t.Fatalf("advance before a verify: %s", res)
	}
	if res := fmt.Sprint(runTool(b, "verify", map[string]any{}).Content); !strings.Contains(res, "PASS") {
		t.Fatalf("verify: %s", res)
	}
	res = fmt.Sprint(runTool(b, "workflow", map[string]any{"action": "advance", "phase": "critique", "result": "built"}).Content)
	if _, wf := b.State().Snapshot(); wf.Phase != "critique" {
		t.Fatalf("advance after the verify: %s", res)
	}
	// A changed check script is still caught: the lock came back too.
	os.WriteFile(filepath.Join(root, ".kyro", "checks", "tags.sh"), []byte("exit 0 # weaker\n"), 0o644)
	if res := fmt.Sprint(runTool(b, "verify", map[string]any{}).Content); !strings.Contains(res, "changed since the checks were agreed") {
		t.Fatalf("a changed check script: %s", res)
	}
}

// A task list survives a reopen too, without a workflow note.
func TestTodosSurviveAReopen(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	runTool(a, "todo_write", map[string]any{"todos": []map[string]any{{"content": "write the tag tests", "status": "in_progress"}, {"content": "update the docs"}}})
	path := a.cfg.Log.Path
	a.cfg.Log.Close()
	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	if r := reopen(t, b, path); r.Phase != "" || b.takeResumeNote() != "" {
		t.Fatalf("no workflow: %+v", r)
	}
	todos, _ := b.State().Snapshot()
	if len(todos) != 2 || todos[0].Status != "in_progress" || todos[1].Content != "update the docs" {
		t.Fatalf("todos: %+v", todos)
	}
}

// The model is told once, at the next turn, where the workflow stood and
// which agents stopped before reporting; the screen gets the same in a line.
func TestReopenedWorkflowSaysWhatStopped(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	startFromPlan(t, a, "add tags")
	path := a.cfg.Log.Path
	a.cfg.Log.Event("closed", Closed{Phase: "build", Agents: []ClosedAgent{{ID: 3, Role: "builder"}}})
	a.cfg.Log.Close()

	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"The build is still under way.", "Yes."}, &seen)
	defer srv.Close()
	b := agentAt(t, root, srv.URL, path, &recUI{})
	r := reopen(t, b, path)
	if r.Notice() != "The workflow was in Build when Kyro closed; agent 3 (builder) had not reported" {
		t.Fatalf("screen: %q", r.Notice())
	}
	if err := b.Run(context.Background(), "carry on with the workflow"); err != nil {
		t.Fatal(err)
	}
	first := lastText(seen[0])
	if !strings.Contains(first, "[Kyro] This session was reopened during a workflow, in its build phase. Agents it had running stopped when Kyro closed: look at the files (git status), then carry on with the phase, starting its agent again if it had one. Agent 3 (builder) stopped before reporting.") {
		t.Fatalf("the note: %q", first)
	}
	if err := b.Run(context.Background(), "and then?"); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	for _, m := range last {
		if m.Role == "user" && strings.HasPrefix(fmt.Sprint(m.Content), "and then?") && strings.Contains(fmt.Sprint(m.Content), "reopened") {
			t.Fatal("told once")
		}
	}
	b.cfg.Log.Close()

	// Reopened again without a close since: the old close is not told.
	c := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	if r := reopen(t, c, path); r.Phase != "build" || len(r.Stopped) != 0 {
		t.Fatalf("again: %+v", r)
	}
}

// A workflow an older Kyro kept in its plan phase is dropped on a reopen,
// with a line on the screen and a note for the model; its plan file stays.
func TestPlanPhaseWorkflowIsDroppedOnReopen(t *testing.T) {
	root := t.TempDir()
	plan := filepath.Join(root, ".kyro", "plans", "tags.md")
	os.MkdirAll(filepath.Dir(plan), 0o755)
	os.WriteFile(plan, []byte("# Tags\n"), 0o644)
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	runTool(a, "todo_write", map[string]any{"todos": []map[string]any{{"content": "write the tag tests", "status": "in_progress"}}})
	a.cfg.Log.Event("state", tools.StateRecord{Workflow: &tools.WorkflowRecord{Goal: "add tags", Phase: "plan", PlanFile: ".kyro/plans/tags.md", Started: time.Now()},
		Todos: []tools.Todo{{Content: "write the tag tests", Status: "in_progress"}}})
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"It was dropped.", "Yes."}, &seen)
	defer srv.Close()
	b := agentAt(t, root, srv.URL, path, &recUI{})
	r := reopen(t, b, path)
	if !r.Dropped || r.Phase != "" || r.Notice() != "The workflow was still planning when Kyro closed, so it was not reopened; its plan stays in .kyro/plans/tags.md" {
		t.Fatalf("screen: %+v %q", r, r.Notice())
	}
	if todos, wf := b.State().Snapshot(); wf != nil || b.Stats().Phase != "" || len(todos) != 1 {
		t.Fatalf("no workflow, the task list kept: %+v %+v", wf, todos)
	}
	if b, err := os.ReadFile(plan); err != nil || string(b) != "# Tags\n" {
		t.Fatalf("the plan file stays: %q %v", b, err)
	}
	if err := b.Run(context.Background(), "where were we?"); err != nil {
		t.Fatal(err)
	}
	if first := lastText(seen[0]); !strings.Contains(first, "[Kyro] This session's workflow was still planning when Kyro closed, and it was dropped: a workflow now builds an approved plan. Its plan stays in .kyro/plans/tags.md. Do not carry it on unless the user asks; then plan it with the /plan steps and approve_plan first.") {
		t.Fatalf("the note: %q", first)
	}
	if r := (Resumed{Dropped: true}).Notice(); r != "The workflow was still planning when Kyro closed, so it was not reopened" {
		t.Fatalf("without a plan file: %q", r)
	}

	// A copy of a session whose own workflow is dropped says so too, on
	// the screen and to the model, whether or not the session it copied
	// has a workflow open.
	other := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	startFromPlan(t, other, "the colours")
	for name, of := range map[string]string{"no workflow there": t.TempDir() + "/none.jsonl", "a workflow there": other.cfg.Log.Path} {
		c := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
		c.cfg.Log.Event("state", tools.StateRecord{Workflow: &tools.WorkflowRecord{Goal: "add tags", Phase: "plan", PlanFile: ".kyro/plans/tags.md", Started: time.Now()}})
		c.cfg.CopyOf = of
		if r := c.Resume(); !r.Dropped || r.Elsewhere || r.Notice() != "The workflow was still planning when Kyro closed, so it was not reopened; its plan stays in .kyro/plans/tags.md" {
			t.Fatalf("%s: the copy: %+v", name, r)
		}
		if n := c.takeResumeNote(); !strings.HasPrefix(n, "[Kyro] This session's workflow was still planning when Kyro closed, and it was dropped") {
			t.Fatalf("%s: the copy's note: %q", name, n)
		}
	}
}

// A finished workflow comes back as done: no panel, no note, nothing to
// check. A log from before Kyro kept its state loads as it is.
func TestDoneWorkflowRestoresAsDone(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	now := time.Now()
	a.state.Workflow = &tools.Workflow{Goal: "g", Phase: "done", Results: map[string]string{"final_checks": "passed"},
		PhaseStart: map[string]time.Time{"done": now}, PhaseEnd: map[string]time.Time{"done": now}}
	a.logState()
	path := a.cfg.Log.Path
	a.cfg.Log.Close()

	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	r := reopen(t, b, path)
	if r.Phase != "" || r.Notice() != "" || b.takeResumeNote() != "" {
		t.Fatalf("done: %+v", r)
	}
	if _, wf := b.State().Snapshot(); wf == nil || wf.Phase != "done" || b.Stats().Phase != "" || b.State().Unverified() {
		t.Fatalf("restored as done: %+v", wf)
	}

	old := filepath.Join(t.TempDir(), "old.jsonl")
	os.WriteFile(old, []byte(`{"t":"2026-10-01T10:00:00Z","kind":"message","msg":{"role":"user","content":"hi"}}`+"\n"), 0o600)
	c := agentAt(t, root, "http://127.0.0.1:1", old, &recUI{})
	if r := reopen(t, c, old); r.Phase != "" || len(c.Messages()) != 1 {
		t.Fatalf("an old log: %+v", r)
	}
	if _, wf := c.State().Snapshot(); wf != nil {
		t.Fatal("no workflow in an old log")
	}
}

// The state is written to the log only when it changes.
func TestStateIsLoggedWhenItChanges(t *testing.T) {
	a := agentAt(t, t.TempDir(), "http://127.0.0.1:1", "", &recUI{})
	runTool(a, "workflow", map[string]any{"action": "start", "goal": "add tags"}) // refused: no plan
	startFromPlan(t, a, "add tags")
	runTool(a, "workflow", map[string]any{"action": "status"})
	runTool(a, "workflow", map[string]any{"action": "advance"}) // refused: no result
	b, _ := os.ReadFile(a.cfg.Log.Path)
	if n := strings.Count(string(b), `"kind":"state"`); n != 1 {
		t.Fatalf("%d state records", n)
	}
}

// What is at work as Kyro closes is said for the log.
func TestAtClose(t *testing.T) {
	a := agentAt(t, t.TempDir(), "http://127.0.0.1:1", "", &recUI{})
	if _, busy := a.AtClose(); busy {
		t.Fatal("nothing at work")
	}
	startFromPlan(t, a, "add tags")
	it := a.bg.StartAgent("critic", "break it", func(ctx context.Context, p tools.Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	defer a.bg.StopAll()
	c, busy := a.AtClose()
	if !busy || c.Phase != "build" || len(c.Agents) != 1 || c.Agents[0] != (ClosedAgent{ID: it.ID, Role: "critic"}) {
		t.Fatalf("at close: %+v %v", c, busy)
	}
}

// kd-014: the owner's last reply said the site was "live on
// http://127.0.0.1:8579/ (background job 1, still running)"; the job
// stopped when the session closed, and nothing in the conversation said
// so when it was opened again. Reopened, the screen and the model are
// told which jobs stopped; a close older than the last message is an
// earlier run's and says nothing.
func TestReopenSaysTheJobsThatStoppedAtClose(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	path := a.cfg.Log.Path
	job := `cd /d/Kyro && python -m http.server "$KYRO_PORT" --bind 127.0.0.1`
	a.cfg.Log.Message(provider.Message{Role: "user", Content: "build the landing page"})
	a.cfg.Log.Message(provider.Message{Role: "assistant", Content: "Done. It is live on http://127.0.0.1:8579/ (background job 1, still running)."})
	time.Sleep(5 * time.Millisecond)
	a.cfg.Log.Event("closed", Closed{Jobs: []string{job}})
	a.cfg.Log.Close()

	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	r := reopen(t, b, path)
	if want := "Its background job stopped when Kyro closed: " + job + ". What it served is down until it is started again."; r.Notice() != want {
		t.Fatalf("notice %q, want %q", r.Notice(), want)
	}
	b.mu.Lock()
	note := b.resumeNote
	b.mu.Unlock()
	if !strings.Contains(note, "[Kyro] The background jobs this session left running stopped when Kyro closed ("+job+")") || !strings.Contains(note, "Start them again before you say it runs") {
		t.Fatalf("the model's note: %q", note)
	}
	// Talked on after the reopen, then closed with nothing running: no
	// close is written, and the old one is an earlier run's.
	time.Sleep(5 * time.Millisecond)
	b.cfg.Log.Message(provider.Message{Role: "user", Content: "change the title"})
	b.cfg.Log.Close()
	c := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	if r := reopen(t, c, path); len(r.Jobs) != 0 || r.Notice() != "" {
		t.Fatalf("an older close: %+v %q", r, r.Notice())
	}
}

// kyro --kill, kyro stop and SIGTERM (the console window closed) leave the
// jobs a session started running (tools.LeaveRunning). Its close record
// must not name them as stopped: reopened, the model was told to start
// them again, a second server on a port the first still holds (kd-014
// review). A close that stops them (Esc, Ctrl+C, /exit, Quit) still names
// them.
func TestJobsLeftRunningAtCloseAreNotSaidToStop(t *testing.T) {
	root := t.TempDir()
	a := agentAt(t, root, "http://127.0.0.1:1", "", &recUI{})
	path := a.cfg.Log.Path
	job, err := a.bg.StartShell(tools.DefaultShell(), root, "sleep 30", a.cfg.TmpDir, "")
	if err != nil {
		t.Skip("no shell for a job:", err)
	}
	defer a.bg.StopAll()
	if c, busy := a.AtClose(); !busy || len(c.Jobs) != 1 || c.Jobs[0] != job.Label {
		t.Fatalf("a close that stops the job names it: %+v %v", c, busy)
	}
	defer func(f func() bool) { leftRunning = f }(leftRunning)
	leftRunning = func() bool { return true }
	c, busy := a.AtClose()
	if busy || len(c.Jobs) != 0 {
		t.Fatalf("a close that leaves the job running: %+v %v", c, busy)
	}
	a.cfg.Log.Message(provider.Message{Role: "user", Content: "serve it"})
	a.cfg.Log.Message(provider.Message{Role: "assistant", Content: "It runs on http://127.0.0.1:8579/ (background job 1)."})
	time.Sleep(5 * time.Millisecond)
	if busy {
		a.cfg.Log.Event("closed", c)
	}
	a.cfg.Log.Close()
	b := agentAt(t, root, "http://127.0.0.1:1", path, &recUI{})
	r := reopen(t, b, path)
	b.mu.Lock()
	note := b.resumeNote
	b.mu.Unlock()
	if len(r.Jobs) != 0 || r.Notice() != "" || strings.Contains(note, "Start them again") {
		t.Fatalf("reopened after a close that left the job running: %+v %q %q", r, r.Notice(), note)
	}
}
