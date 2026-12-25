package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newEnv(t *testing.T) *Env {
	t.Helper()
	root := t.TempDir()
	return &Env{Root: root, State: NewState(), TmpDir: t.TempDir(), MemDir: filepath.Join(t.TempDir(), "mem")}
}

func run(t *testing.T, env *Env, tool Tool, args map[string]any) Result {
	t.Helper()
	// A model's calls are never in the same moment. The clock moves in steps
	// (half a millisecond or more on Windows), so wait for the next one.
	for at := time.Now(); !time.Now().After(at); {
		time.Sleep(100 * time.Microsecond)
	}
	return tool.Run(context.Background(), env, args)
}

func TestEditNeedsReadAndUniqueMatch(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Root, "a.go")
	os.WriteFile(p, []byte("package a\n\nfunc A() int { return 1 }\nfunc B() int { return 1 }\n"), 0o644)

	r := run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "return 1", "new_string": "return 2"})
	if !r.IsError || !strings.Contains(r.Content, "read") {
		t.Fatalf("edit before read should fail: %+v", r)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "a.go"})
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "return 1", "new_string": "return 2"})
	if !r.IsError || !strings.Contains(r.Content, "2 places") {
		t.Fatalf("ambiguous edit should fail: %+v", r)
	}
	r = run(t, env, Edit{}, map[string]any{"file_path": "a.go", "old_string": "func A() int { return 1 }", "new_string": "func A() int { return 2 }"})
	if r.IsError {
		t.Fatalf("edit failed: %s", r.Content)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "func A() int { return 2 }") || !strings.Contains(r.Diff, "-3 ") || !strings.Contains(r.Diff, "+3 ") {
		t.Fatalf("file=%s diff=%s", b, r.Diff)
	}
	if !env.State.Unverified() {
		t.Fatal("an edit must leave the work unverified")
	}
}

// A file changed since it was read takes only an edit whose text is in it
// exactly, once; anything looser is refused until it is read again.
func TestEditRefusesChangedFile(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Root, "b.txt")
	os.WriteFile(p, []byte("one\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": p})
	os.WriteFile(p, []byte("one changed elsewhere, one more\n"), 0o644)
	r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "one", "new_string": "two"})
	if !r.IsError || !strings.Contains(r.Content, "changed since") {
		t.Fatalf("want refusal, got %+v", r)
	}
	r = run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "one more", "new_string": "two more"})
	if b, _ := os.ReadFile(p); r.IsError || string(b) != "one changed elsewhere, two more\n" {
		t.Fatalf("an exact edit applies: %+v %q", r, b)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "changed since") {
		t.Fatalf("the file still counts as changed since it was read: %+v", r)
	}
}

func TestWriteNewAndExisting(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, WriteFile{}, map[string]any{"file_path": "dir/new.txt", "content": "hi\n"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "dir/new.txt", "content": "again\n"})
	if r.IsError {
		t.Fatalf("a file this session wrote counts as read: %s", r.Content)
	}
	os.WriteFile(filepath.Join(env.Root, "other.txt"), []byte("x"), 0o644)
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "other.txt", "content": "y"})
	if !r.IsError {
		t.Fatal("overwriting an unread file must fail")
	}
}

func TestDoneGateWithVerify(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "x.go", "content": "package x\n"})
	if !env.State.Unverified() {
		t.Fatal("write must mark unverified")
	}
	r := run(t, env, Verify{}, nil)
	if r.IsError || env.State.Unverified() {
		t.Fatalf("passing verify must clear: %+v", r)
	}
	env.Checks = []string{"false"}
	run(t, env, Edit{}, map[string]any{"file_path": "x.go", "old_string": "package x", "new_string": "package y"})
	r = run(t, env, Verify{}, nil)
	if !r.IsError || !env.State.Unverified() {
		t.Fatalf("failing verify must keep it unverified: %+v", r)
	}
}

func TestDoneGateNeedsScreenshotForUI(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "web/index.html", "content": "<h1>x</h1>"})
	r := run(t, env, Verify{}, nil)
	if !strings.Contains(r.Content, "screenshot") || !env.State.Unverified() {
		t.Fatalf("UI change needs a screenshot: %+v", r)
	}
	if env.State.RecordShot("wide shot", 1280, true) || !env.State.Unverified() {
		t.Fatal("a page needs a narrow shot too")
	}
	if !env.State.RecordShot("narrow shot", 390, true) || env.State.Unverified() {
		t.Fatal("a wide and a narrow screenshot after passing checks must complete verification")
	}
}

func TestOneTrackerPerTask(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "a", "status": "pending"}}})
	if r.IsError {
		t.Fatal(r.Content)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	if !r.IsError {
		t.Fatal("workflow must not start while a task list is open")
	}
	run(t, env, TodoWrite{}, map[string]any{"todos": []any{}})
	startBuild(t, env, map[string]any{"goal": "g"})
	r = run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "a", "status": "pending"}}})
	if !r.IsError {
		t.Fatal("task list must be refused while a workflow runs")
	}
}

// A list too long for the main agent points to a workflow; a subagent,
// which cannot start one, is told to keep its list short.
func TestTooLongATaskList(t *testing.T) {
	var todos []any
	for i := range 13 {
		todos = append(todos, map[string]any{"content": fmt.Sprintf("step %d", i), "status": "pending"})
	}
	env := newEnv(t)
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": todos}); !r.IsError || !strings.Contains(r.Content, "start a workflow instead") {
		t.Fatalf("main: %q", r.Content)
	}
	env.Sub = "builder"
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": todos}); !r.IsError || strings.Contains(r.Content, "workflow") || !strings.Contains(r.Content, "keep it to 12 or fewer") {
		t.Fatalf("subagent: %q", r.Content)
	}
}

func TestWorkflowOrderAndGates(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	wf := WorkflowTool{}
	if r := startBuild(t, env, map[string]any{"goal": "g"}); !strings.HasPrefix(r.Content, "Workflow started at build from the approved plan .kyro/plans/plan.md.") || r.Display != "build · .kyro/plans/plan.md" {
		t.Fatalf("a workflow starts at build: %+v", r)
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "review", "result": "x"}); !r.IsError {
		t.Fatal("build cannot jump to review")
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "critique", "result": "built"}); !r.IsError || !strings.Contains(r.Content, "the build is not finished") {
		t.Fatalf("the build ends only once verify passes: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "critique", "result": "built, tests pass"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "fix", "result": "x"}); !r.IsError || !strings.Contains(r.Content, "from critique you can go to review") {
		t.Fatalf("the review follows the critique: %s", r.Content)
	}
	run(t, env, wf, map[string]any{"action": "advance", "phase": "review", "result": "no proposals"})
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "done", "result": "clean", "confirmed": []any{}}); !r.IsError {
		t.Fatal("the review cannot skip the final checks")
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "final_checks", "result": "nothing to fix", "confirmed": []any{}}); r.IsError {
		t.Fatal(r.Content)
	}
	// The verify that passed in the build does not count.
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "done", "result": "clean"}); !r.IsError || !strings.Contains(r.Content, "final checks") {
		t.Fatalf("done needs a passing verify in the final checks: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "done", "result": "clean"}); r.IsError {
		t.Fatal(r.Content)
	}
}

// The fix is the workflow's one fix: it goes to the final checks, never
// straight to done; the final checks only verify, so there is no way back
// to fix from them, and a change made in them stops the workflow as checks
// failed.
func TestWorkflowOneFixThenFinalChecks(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"test -f ok"}
	wf := WorkflowTool{}
	adv := func(phase string, more ...any) Result {
		args := map[string]any{"action": "advance", "phase": phase, "result": phase + " result"}
		if len(more) > 0 {
			args["confirmed"] = more[0]
		}
		return run(t, env, wf, args)
	}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "ok", "content": "a"})
	run(t, env, Verify{}, nil)
	adv("critique")
	adv("review")
	if r := adv("fix", []any{"name the file", "count the lines"}); r.IsError || !strings.Contains(r.Content, "1. name the file\n2. count the lines") {
		t.Fatalf("the fix is given the confirmed list: %+v", r)
	}
	if r := adv("done"); !r.IsError {
		t.Fatal("fix goes to the final checks, never straight to done")
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "ok", "content": "b"})
	if r := adv("final_checks"); !r.IsError || !strings.Contains(r.Content, "the fix is not finished") {
		t.Fatalf("the fix is proven before the final checks: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	adv("final_checks")
	if r := adv("fix"); !r.IsError || !strings.Contains(r.Content, "the final checks only verify: there is no fix after them") {
		t.Fatalf("no fix after the final checks: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "extra.txt", "content": "late"}); !r.IsError || !strings.Contains(r.Content, "the final_checks phase, which changes no project files") {
		t.Fatalf("no edits in the final checks: %s", r.Content)
	}
	env.State.MarkChanged("extra.txt") // a change a shell command made
	run(t, env, Verify{}, nil)         // passes again, but the change was made in the final checks
	r := adv("done")
	if !r.IsError || !strings.Contains(r.Content, "files changed in the final checks, which only verify") || !strings.Contains(r.Content, "Kyro has stopped the workflow as checks failed") {
		t.Fatalf("a change in the final checks stops the workflow: %s", r.Content)
	}
	if w := env.State.Workflow; w.Phase != "done" || w.Stopped != FinalChecksFailed || w.StoppedIn != "final_checks" {
		t.Fatalf("%+v", w)
	}
}

func TestGlobAndGrep(t *testing.T) {
	env := newEnv(t)
	os.MkdirAll(filepath.Join(env.Root, "src", "deep"), 0o755)
	os.MkdirAll(filepath.Join(env.Root, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(env.Root, "src", "deep", "a.go"), []byte("package a\n// FindMe here\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "node_modules", "x", "b.go"), []byte("FindMe\n"), 0o644)
	r := run(t, env, Glob{}, map[string]any{"pattern": "**/*.go"})
	if !strings.Contains(r.Content, "src/deep/a.go") || strings.Contains(r.Content, "node_modules") {
		t.Fatalf("glob: %s", r.Content)
	}
	lines, err := nativeGrep(context.Background(), grepQuery{pat: "findme"}, env.Root, "*.go", 10)
	if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "a.go:2:") {
		t.Fatalf("grep: %v %v", lines, err)
	}
}

func TestShellExitCodeAndChangeDetection(t *testing.T) {
	env := newEnv(t)
	tree := "a"
	env.Tree = func() string { return tree }
	r := run(t, env, RunShell{}, map[string]any{"command": "echo out; echo err 1>&2; exit 3"})
	if !r.IsError || !strings.Contains(r.Content, "exit_code: 3") || !strings.Contains(r.Content, "stdout:\nout") || !strings.Contains(r.Content, "stderr:\nerr") {
		t.Fatalf("%s", r.Content)
	}
	if env.State.Unverified() {
		t.Fatal("no tree change, must stay verified")
	}
	env.Tree = func() string { s := tree; tree = "b"; return s }
	run(t, env, RunShell{}, map[string]any{"command": "true"})
	if !env.State.Unverified() {
		t.Fatal("a tree change from a command must mark unverified")
	}
}

func TestLineDiffShowsOnlyRealChanges(t *testing.T) {
	a := []byte("package x\n\nfunc main() {\n\tprintln(total(1))\n}\n\n// total adds.\nfunc total(n int) int {\n\treturn n\n}\n")
	b := []byte("package x\n\nfunc main() {\n\tprintln(sum(1))\n}\n\n// sum adds.\nfunc sum(n int) int {\n\treturn n\n}\n")
	d := lineDiff(a, b, 1)
	if strings.Contains(d, "-5 }") || strings.Contains(d, "+5 }") {
		t.Fatalf("unchanged lines marked as changed:\n%s", d)
	}
	if add, del := diffCounts(a, b); add != 3 || del != 3 {
		t.Fatalf("counts %d %d\n%s", add, del, d)
	}
	if !strings.Contains(d, "-4 \tprintln(total(1))") || !strings.Contains(d, "+8 func sum(n int) int {") {
		t.Fatalf("missing changes:\n%s", d)
	}
}

func TestLineDiffRemovedBeforeAdded(t *testing.T) {
	d := lineDiff([]byte("a\nold\nz\n"), []byte("a\nnew\nz\n"), 1)
	if strings.Index(d, "-2 old") > strings.Index(d, "+2 new") {
		t.Fatalf("removed lines must come first:\n%s", d)
	}
}

func TestWriteCountsLines(t *testing.T) {
	env := newEnv(t)
	for _, c := range []struct{ content, want string }{
		{"one line\n", "(1 line)"},
		{"no newline", "(1 line)"},
		{"a\nb\n", "(2 lines)"},
		{"a\nb", "(2 lines)"},
		{"", "(0 lines)"},
	} {
		os.Remove(filepath.Join(env.Root, "n.txt"))
		r := run(t, env, WriteFile{}, map[string]any{"file_path": "n.txt", "content": c.content})
		if r.IsError || !strings.Contains(r.Content, c.want) {
			t.Fatalf("%q: got %q, want %s", c.content, r.Content, c.want)
		}
	}
}

func TestVerifyAlwaysRunsTheProjectChecks(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"false"} // the project's suite fails
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.go", "content": "package a\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"true"}})
	if !r.IsError || !env.State.Unverified() {
		t.Fatalf("a check of the model's choosing must not replace the project's: %+v", r)
	}
	if !strings.Contains(r.Content, "FAIL  false") || !strings.Contains(r.Content, "PASS  true") {
		t.Fatalf("both must run:\n%s", r.Content)
	}
}

func TestEvidenceIsTheLatestProofOfEachKind(t *testing.T) {
	s := NewState()
	s.MarkChanged("a.go")
	s.RecordChecks(true, "t1", "go vet ./..., go test ./... passed")
	s.MarkChanged("a.go")
	s.RecordChecks(true, "t2", "go vet ./..., go test ./... passed")
	s.RecordShot("screenshot at 1280", 1280, true)
	s.RecordShot("screenshot at 390", 390, true)
	s.MarkVerified("t3", "3 checks passed (go vet and 2 more)")
	s.RecordChecks(true, "t3", "go test ./... passed")
	want := []string{"go test ./... passed", "screenshot at 1280", "screenshot at 390"}
	if strings.Join(s.Evidence, " | ") != strings.Join(want, " | ") {
		t.Errorf("Evidence = %q, want %q", s.Evidence, want)
	}
}

func TestOneLineFileSaysOneLine(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, WriteFile{}, map[string]any{"file_path": "one.txt", "content": "hi\n"})
	if r.IsError || !strings.HasSuffix(r.Display, "new, +1 line") {
		t.Fatalf("write display = %q, want it to end in \"new, +1 line\"", r.Display)
	}
	r = run(t, env, ReadFile{}, map[string]any{"file_path": "one.txt"})
	if r.IsError || !strings.HasSuffix(r.Display, "· 1 line") {
		t.Fatalf("read display = %q, want it to end in \"· 1 line\"", r.Display)
	}
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "bare.txt", "content": "hi"})
	if r.IsError || !strings.HasSuffix(r.Display, "new, +1 line") {
		t.Fatalf("write display without a final newline = %q, want it to end in \"new, +1 line\"", r.Display)
	}
}

func TestCommandsGetKyroScratchFolder(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, RunShell{}, map[string]any{"command": "echo \"$KYRO_TMP\"; test -d \"$KYRO_TMP\" && echo exists"})
	if r.IsError || !strings.Contains(r.Content, filepath.Join(env.TmpDir, "scratch")) || !strings.Contains(r.Content, "exists") {
		t.Fatalf("commands must get Kyro's scratch folder:\n%s", r.Content)
	}
}

// Files change only in build and fix while a workflow runs.
func TestWorkflowHoldsChangesToBuildAndFix(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	wf := WorkflowTool{}
	adv := func(phase string) Result {
		return run(t, env, wf, map[string]any{"action": "advance", "phase": phase, "result": phase + " result"})
	}
	write := func(name string) Result {
		return run(t, env, WriteFile{}, map[string]any{"file_path": name, "content": "x"})
	}
	startBuild(t, env, map[string]any{"goal": "g"})
	if r := write("a.txt"); r.IsError {
		t.Fatal(r.Content)
	}
	run(t, env, Verify{}, nil)
	adv("critique")
	if r := write("b.txt"); !r.IsError || !strings.Contains(r.Content, "advance to fix") {
		t.Fatalf("critique changes nothing: %s", r.Content)
	}
	if r := write(".kyro/plans/g.md"); r.IsError {
		t.Fatalf("a plan file is the plan's record: %s", r.Content)
	}
	adv("review")
	if r := write("c.txt"); !r.IsError || !strings.Contains(r.Content, "advance to fix") {
		t.Fatalf("review changes nothing: %s", r.Content)
	}
	env.State.MarkChanged("c.txt") // made by a shell command
	run(t, env, Verify{}, nil)
	none := []any{}
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "final_checks", "result": "nothing holds", "confirmed": none}); !r.IsError || !strings.Contains(r.Content, "the review confirmed 1 item, so the fix comes next") {
		t.Fatalf("a change in the review goes to fix: %s", r.Content)
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "result": "nothing holds", "confirmed": none}); r.IsError || !strings.Contains(r.Content, "Files changed during the critique or the review, which change nothing") {
		t.Fatalf("the change is on the fix's list: %s", r.Content)
	}
	if r := write("c.txt"); r.IsError {
		t.Fatal(r.Content)
	}
	run(t, env, Verify{}, nil)
	adv("final_checks")
	run(t, env, Verify{}, nil)
	if r := adv("done"); r.IsError {
		t.Fatal(r.Content)
	}
	if r := adv("done"); !r.IsError || !strings.Contains(r.Content, "already done") {
		t.Fatalf("after done: %s", r.Content)
	}
	if r := write("d.txt"); r.IsError {
		t.Fatalf("after done, work goes on: %s", r.Content)
	}
}

// The workflow does not move on while an agent it started in the phase it
// leaves is still working.
func TestWorkflowWaitsForItsAgents(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	wf := WorkflowTool{}
	adv := func(phase string) Result {
		return run(t, env, wf, map[string]any{"action": "advance", "phase": phase, "result": phase + " result"})
	}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	adv("verify")
	run(t, env, Verify{}, nil)
	adv("critique")
	adv("review")
	release := make(chan struct{})
	it := env.BG.StartAgentWith(AgentStart{Role: "reviewer", Task: "review", Phase: "review"}, func(ctx context.Context, p Progress) (string, error) {
		<-release
		return "Ready after fixes.\n## Confirmed\n- name the file", nil
	})
	if r := adv("fix"); !r.IsError || !strings.Contains(r.Content, fmt.Sprintf("agent %d (reviewer) is still working", it.ID)) {
		t.Fatalf("leaving review with its reviewer at work: %s", r.Content)
	}
	close(release)
	env.BG.Wait(context.Background(), it.ID, 5*time.Second)
	if r := adv("fix"); r.IsError || !strings.Contains(r.Content, "1. name the file") {
		t.Fatal(r.Content)
	}
}

// A workflow stops when the user asks: the agents and jobs it started stop
// with it, the files stay, and it is kept as stopped in its phase.
func TestWorkflowStopsWhenTheUserAsks(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	before := env.BG.StartAgentWith(AgentStart{Role: "explorer", Task: "older"}, func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	time.Sleep(5 * time.Millisecond)
	wf := WorkflowTool{}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	it := env.BG.StartAgentWith(AgentStart{Role: "reviewer", Task: "review", Phase: "build"}, func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	stop := map[string]any{"action": "stop", "reason": "the user asked to stop it"}

	words := "carry on, looks good"
	env.UserWords = func() []string { return []string{words} }
	if r := run(t, env, wf, stop); !r.IsError || !strings.Contains(r.Content, "stops only when the user asks") {
		t.Fatalf("without the user asking, where no one can be asked, it is refused: %s", r.Content)
	}
	if _, w := env.State.Snapshot(); w.Phase != "build" {
		t.Fatal("the refused stop changed the workflow")
	}

	words = "please stop the workflow"
	r := run(t, env, wf, stop)
	if r.IsError || r.Display != "stopped · build · 1 agent stopped" || !strings.Contains(r.Content, fmt.Sprintf("agent %d", it.ID)) || !strings.Contains(r.Content, "nothing was undone") {
		t.Fatalf("stop: %s / %s", r.Display, r.Content)
	}
	if got, _ := env.BG.Get(it.ID); got.Running {
		t.Fatal("the workflow's agent is still running")
	}
	if got, _ := env.BG.Get(before.ID); !got.Running {
		t.Fatal("an agent started before the workflow is not its to stop")
	}
	env.BG.Stop(before.ID, "test")
	_, w := env.State.Snapshot()
	if w.Phase != "done" || w.Stopped != "the user asked to stop it" || w.StoppedIn != "build" {
		t.Fatalf("kept as stopped in build: %+v", w)
	}
	if b, _ := os.ReadFile(filepath.Join(env.Root, "a.txt")); string(b) != "a" {
		t.Fatal("files stay as they are")
	}
	if r := run(t, env, wf, stop); !r.IsError || !strings.Contains(r.Content, "no workflow is running") {
		t.Fatalf("stopping twice: %s", r.Content)
	}
	startFrom(t, env, "next.md", "# Next\n", nil) // a new workflow can start after a stop
}

// Without the user's own words, the user is asked; their answer decides.
func TestWorkflowStopAsksTheUserFirst(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	env.BG = NewBackground()
	env.UserWords = func() []string { return []string{"how is it going?"} }
	var asked []Question
	answer := "Keep going"
	env.Ask = func(ctx context.Context, q Question) (string, error) {
		asked = append(asked, q)
		return answer, nil
	}
	wf := WorkflowTool{}
	startBuild(t, env, map[string]any{"goal": "g"})
	stop := map[string]any{"action": "stop", "reason": "it is taking long"}
	if r := run(t, env, wf, stop); !r.IsError || r.Display != "workflow kept" || !strings.Contains(r.Content, "Do not try to reach the same effect another way; ask or stop.") {
		t.Fatalf("kept: %s", r.Content)
	}
	if len(asked) != 1 || asked[0].Header != "Workflow" || !strings.Contains(asked[0].Text, "Stop the workflow in the Build phase? Reason given: it is taking long") || asked[0].Options[0] != "Stop it" || asked[0].Other != "Keep going" {
		t.Fatalf("question: %+v", asked)
	}
	answer = "Stop it"
	if r := run(t, env, wf, stop); r.IsError || r.Display != "stopped · build" {
		t.Fatalf("stopped after the yes: %s / %s", r.Display, r.Content)
	}
}

func TestStopWordsAreTheUsersRequest(t *testing.T) {
	for _, s := range []string{"stop", "Stop the workflow", "cancel it please", "abort", "ok enough", "leave it", "don't build that", "kill the agents", "forget it", "scrap this plan"} {
		if !stopWords.MatchString(s) {
			t.Errorf("%q asks to stop", s)
		}
	}
	// The words only let the model stop without asking; it still has to
	// choose to stop, so "add a stop button" matching is harmless.
	for _, s := range []string{"how is it going?", "carry on", "fix the stopwatch test", "what's the endpoint", "the end date is wrong"} {
		if stopWords.MatchString(s) {
			t.Errorf("%q does not ask to stop", s)
		}
	}
}

// Naming the phase it is in when only one comes next moves to that one;
// where there is a choice, it is asked to name it.
func TestAdvanceNamingTheCurrentPhase(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	wf := WorkflowTool{}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "build", "result": "built"}); r.IsError {
		t.Fatalf("build named in build moves to critique: %s", r.Content)
	}
	if _, w := env.State.Snapshot(); w.Phase != "critique" {
		t.Fatalf("phase %s", w.Phase)
	}
	run(t, env, wf, map[string]any{"action": "advance", "phase": "critique", "result": "no proposals"})
	if _, w := env.State.Snapshot(); w.Phase != "review" {
		t.Fatalf("phase %s", w.Phase)
	}
	// From the review the confirmed list chooses: it is asked for when no
	// reviewer's report gives it.
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "review", "result": "x"}); !r.IsError || !strings.Contains(r.Content, "Give confirmed: each item with its evidence") {
		t.Fatalf("the confirmed list is asked for: %s", r.Content)
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "phase": "review", "result": "x", "confirmed": []any{}}); r.IsError || !strings.HasPrefix(r.Content, "Nothing is confirmed, so there is no fix: Now in final_checks.") {
		t.Fatalf("nothing confirmed goes to the final checks: %s", r.Content)
	}
}

// The user writes while a long check runs: verify stops it after a short
// grace, says so, and nothing counts as verified.
func TestVerifyStopsForTheUser(t *testing.T) {
	old := VerifyGrace
	VerifyGrace = 2 * time.Second // the first check ends within it, on a slow machine too
	defer func() { VerifyGrace = old }()
	env := newEnv(t)
	env.Checks = []string{"true"}
	wrote := make(chan struct{})
	close(wrote)
	env.UserSignal = func() <-chan struct{} { return wrote }
	start := time.Now()
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sleep 30", "true"}})
	if time.Since(start) > 10*time.Second {
		t.Fatalf("verify did not stop for the user: %s", time.Since(start))
	}
	if !r.IsError || r.Display != "verify paused for your message" || !strings.Contains(r.Content, "STOPPED  sleep 30") || !strings.Contains(r.Content, "nothing counts as verified") {
		t.Fatalf("%+v", r)
	}
	if env.State.PassedSince(time.Time{}) {
		t.Fatal("a stopped verify proves nothing")
	}
	// Checks that end within the grace finish as usual.
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"true"}})
	if r.IsError {
		t.Fatalf("quick checks finish: %+v", r)
	}
}
