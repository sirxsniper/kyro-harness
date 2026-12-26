package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func bgEnv(t *testing.T) *Env {
	t.Helper()
	env := newEnv(t)
	env.BG = NewBackground()
	t.Cleanup(env.BG.StopAll)
	return env
}

// A job's log for Kyro Desktop's work view: its last lines, and whether
// the file has more before them.
func TestLogLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "job.log")
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "tick %d\n", i)
	}
	os.WriteFile(p, []byte(b.String()), 0o644)
	if lines, earlier := LogLines(p, 50, 1<<20); len(lines) != 30 || lines[0] != "tick 1" || earlier {
		t.Fatalf("the whole log: %d lines, earlier %v", len(lines), earlier)
	}
	if lines, earlier := LogLines(p, 10, 1<<20); len(lines) != 10 || lines[0] != "tick 21" || !earlier {
		t.Fatalf("the last 10: %q, earlier %v", lines, earlier)
	}
	if lines, earlier := LogLines(filepath.Join(t.TempDir(), "none.log"), 10, 1<<20); lines != nil || earlier {
		t.Fatalf("no log: %q %v", lines, earlier)
	}
}

func TestJobsToolShellJob(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	var mu sync.Mutex
	var lines []string
	env.BG.SetNotify(func(it BackgroundItem, line string) {
		mu.Lock()
		defer mu.Unlock()
		if line != "" {
			lines = append(lines, line)
		}
	})
	// An end line is told just after waiters wake, so it can reach the
	// screen a moment after wait or stop has returned.
	screen := func(n int) []string {
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			got := slices.Clone(lines)
			mu.Unlock()
			if len(got) >= n || time.Now().After(deadline) {
				return got
			}
		}
	}
	r := run(t, env, RunShell{}, map[string]any{"command": "sleep 2; echo done", "is_background": true})
	if r.IsError || !strings.Contains(r.Content, "Started background job 1 (running)") || !strings.Contains(r.Content, "jobs tool") {
		t.Fatalf("start: %+v", r)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "list"})
	if !strings.Contains(r.Content, "job 1 · running") || !strings.Contains(r.Content, "sleep 2; echo done") {
		t.Fatalf("list: %s", r.Content)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "timeout": float64(20)})
	if r.IsError || !strings.Contains(r.Content, "exited 0") || !strings.Contains(r.Content, "done") {
		t.Fatalf("wait: %+v", r)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "output", "id": "job 1"})
	if !strings.Contains(r.Content, "Last lines:\ndone") {
		t.Fatalf("output: %s", r.Content)
	}
	if got := env.BG.TakeEnded(); len(got) != 0 {
		t.Fatalf("the model read the result with wait, so no note is due: %+v", got)
	}
	if got := screen(2); len(got) != 2 {
		t.Fatalf("screen lines after the first job: %q", got)
	}

	// stop a long job
	r = run(t, env, RunShell{}, map[string]any{"command": "sleep 60", "is_background": true})
	if !strings.Contains(r.Content, "background job 2") {
		t.Fatalf("second start: %s", r.Content)
	}
	start := time.Now()
	r = run(t, env, JobsTool{}, map[string]any{"action": "stop", "id": float64(2)})
	if !strings.Contains(r.Content, "stopped after") || time.Since(start) > 4*time.Second {
		t.Fatalf("stop: %s (%s)", r.Content, time.Since(start))
	}
	it, _ := env.BG.Get(2)
	if it.Running || it.State != "stopped" || it.StoppedBy != "you" {
		t.Fatalf("after stop: %+v", it)
	}
	want := []string{"Started background job 1", "Background job 1 (sleep 2; echo done) exited 0 after", "Started background job 2", "Background job 2 (sleep 60) stopped after"}
	got := screen(len(want))
	if len(got) != len(want) {
		t.Fatalf("screen lines: %q", got)
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Fatalf("line %d: %q, want %q…", i, got[i], w)
		}
	}
}

func TestJobsToolErrorsAndTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	if r := run(t, env, JobsTool{}, map[string]any{"action": "list"}); !strings.Contains(r.Content, "No background") {
		t.Fatalf("empty list: %s", r.Content)
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "wait"}); !r.IsError {
		t.Fatal("wait without an id must fail")
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(9)}); !r.IsError {
		t.Fatal("an unknown id must fail")
	}
	run(t, env, RunShell{}, map[string]any{"command": "sleep 30", "is_background": true})
	r := run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "timeout": float64(1)})
	if r.IsError || !strings.Contains(r.Content, "still running after 1.0s") {
		t.Fatalf("wait timeout: %+v", r)
	}
	// Esc while waiting
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	r = JobsTool{}.Run(ctx, env, map[string]any{"action": "wait", "id": float64(1)})
	if !r.IsError || time.Since(start) > 3*time.Second {
		t.Fatalf("wait must end when interrupted: %+v after %s", r, time.Since(start))
	}
}

func TestEndNotesOnlyForTheMainAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	b := NewBackground()
	defer b.StopAll()
	main, err := b.StartShell(DefaultShell(), t.TempDir(), "echo built", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := b.StartShell(DefaultShell(), t.TempDir(), "echo from critic", t.TempDir(), "critic")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{main.ID, sub.ID} {
		if _, ended, _ := b.Wait(context.Background(), id, 10*time.Second); !ended {
			t.Fatalf("job %d did not end", id)
		}
	}
	if !b.HasEnded() {
		t.Fatal("HasEnded must see the main agent's job")
	}
	got := b.TakeEnded()
	if len(got) != 1 || got[0].ID != main.ID {
		t.Fatalf("want only the main agent's job, got %+v", got)
	}
	note := EndNote(got[0])
	if !regexp.MustCompile(`^\[Kyro\] Background job 1 \(echo built\) finished: exit 0 after \d+\.\ds\. Last lines:\nbuilt`).MatchString(note) {
		t.Fatalf("note: %q", note)
	}
	if len(b.TakeEnded()) != 0 || b.HasEnded() {
		t.Fatal("a note is taken once")
	}
	if l := b.List(); len(l) != 2 || !strings.Contains(l[1].Line(), "started by the critic") {
		t.Fatalf("list: %+v", l)
	}
}

func TestBackgroundAgentStates(t *testing.T) {
	b := NewBackground()
	var mu sync.Mutex
	var seen []BackgroundItem
	b.SetNotify(func(it BackgroundItem, line string) { mu.Lock(); seen = append(seen, it); mu.Unlock() })

	ok := b.StartAgent("reviewer", "Review the diff\nin detail", func(ctx context.Context, p Progress) (string, error) {
		p.Doing("read_file a.go")
		p.Done()
		p.Doing("grep_search \"x\"")
		p.Done()
		return "No findings.", nil
	})
	if ok.Name() != "agent 1" || ok.Label != "reviewer · Review the diff" || !ok.Running {
		t.Fatalf("start: %+v", ok)
	}
	it, ended, _ := b.Wait(context.Background(), ok.ID, 5*time.Second)
	if !ended || it.State != "finished" || it.Report != "No findings." || it.Tools != 2 || len(it.Recent) != 2 || it.Activity != "" {
		t.Fatalf("finished: %+v", it)
	}
	note := EndNote(it)
	if !regexp.MustCompile(`^\[Kyro\] Agent 1 \(reviewer\) finished after \d+\.\ds\. Its report:\nNo findings\.`).MatchString(note) {
		t.Fatalf("note: %q", note)
	}

	bad := b.StartAgent("critic", "break it", func(ctx context.Context, p Progress) (string, error) {
		return "", errors.New("the model server is down")
	})
	it, _, _ = b.Wait(context.Background(), bad.ID, 5*time.Second)
	if it.State != "failed" || !regexp.MustCompile(`failed after \d+\.\ds: the model server is down`).MatchString(EndNote(it)) {
		t.Fatalf("failed: %+v / %q", it, EndNote(it))
	}

	long := b.StartAgent("explorer", "find it", func(ctx context.Context, p Progress) (string, error) {
		p.Doing("glob **/*.go")
		<-ctx.Done()
		return "", ctx.Err()
	})
	if l := b.RunningAgents(); len(l) != 1 || l[0].ID != long.ID {
		t.Fatalf("running agents: %+v", l)
	}
	b.Stop(long.ID, "the user")
	it, ended, _ = b.Wait(context.Background(), long.ID, 5*time.Second)
	if !ended || it.State != "stopped" || !strings.Contains(EndNote(it), "Agent 3 (explorer) was stopped by the user after") {
		t.Fatalf("stopped: %+v / %q", it, EndNote(it))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 8 {
		t.Fatalf("every start, tool call and end is told: %d events", len(seen))
	}
}

func TestBackgroundAgentLongReportIsCut(t *testing.T) {
	b := NewBackground()
	report := func(n int) BackgroundItem {
		it := b.StartAgent("reviewer", "x", func(ctx context.Context, p Progress) (string, error) {
			return strings.Repeat("finding\n", n/8), nil
		})
		it, _, _ = b.Wait(context.Background(), it.ID, 5*time.Second)
		return it
	}
	whole := report(9000)
	if note := EndNote(whole); !strings.Contains(note, whole.Report) || strings.Contains(note, "was cut") {
		t.Fatalf("a 9,000-character report comes whole: %d chars", len(note))
	}
	long := report(30000)
	note := EndNote(long)
	if len(note) > 24500 || !strings.Contains(note, fmt.Sprintf("the jobs tool (action output, id %d) gives it in full", long.ID)) {
		t.Fatalf("note of %d chars: %q", len(note), note[len(note)-200:])
	}
}

func TestForgetSilencesOldWork(t *testing.T) {
	b := NewBackground()
	it := b.StartAgent("reviewer", "x", func(ctx context.Context, p Progress) (string, error) { return "r", nil })
	b.Wait(context.Background(), it.ID, 5*time.Second)
	b.Forget()
	if len(b.TakeEnded()) != 0 {
		t.Fatal("a new conversation is not told about old work")
	}
}

func TestItemIDForms(t *testing.T) {
	cases := map[any]int{float64(3): 3, "3": 3, "job 3": 3, "agent 12": 12, "#4": 4, " Job 7 ": 7}
	for in, want := range cases {
		if got, ok := itemID(map[string]any{"id": in}); !ok || got != want {
			t.Errorf("%v: got %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []any{nil, "", "x", float64(0), "job"} {
		if _, ok := itemID(map[string]any{"id": in}); ok {
			t.Errorf("%v must not be an id", in)
		}
	}
}

func TestTook(t *testing.T) {
	cases := map[time.Duration]string{
		0: "0.0s", 41 * time.Second: "41s", 72 * time.Second: "1m 12s", 5 * time.Minute: "5m",
		2*time.Hour + 3*time.Minute: "2h 3m", 3 * time.Hour: "3h",
	}
	for d, want := range cases {
		if got := Took(d); got != want {
			t.Errorf("Took(%s) = %q, want %q", d, got, want)
		}
	}
}

// The jobs tool is in every request: keep its definition small.
func TestJobsToolDefinitionIsSmall(t *testing.T) {
	b, _ := json.Marshal(Def(JobsTool{}))
	if len(b) > 790 { // about 200 tokens, with until and url for wait and how to answer an update
		t.Fatalf("the jobs tool definition is %d bytes: %s", len(b), b)
	}
}

// stop_all stops every job and agent still running, and says which.
func TestJobsStopAll(t *testing.T) {
	env := newEnv(t)
	env.BG = NewBackground()
	if r := run(t, env, JobsTool{}, map[string]any{"action": "stop_all"}); r.IsError || r.Display != "nothing running" {
		t.Fatalf("nothing running: %+v", r)
	}
	var ids []int
	for _, role := range []string{"reviewer", "critic"} {
		it := env.BG.StartAgentWith(AgentStart{Role: role, Task: "t"}, func(ctx context.Context, p Progress) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		})
		ids = append(ids, it.ID)
	}
	r := run(t, env, JobsTool{}, map[string]any{"action": "stop", "id": "all"})
	if r.IsError || r.Display != "stopped 2 agents" || !strings.Contains(r.Content, "Stopped 2 agents.") {
		t.Fatalf("stop all: %+v", r)
	}
	for _, id := range ids {
		if got, _ := env.BG.Get(id); got.Running {
			t.Fatalf("agent %d still running", id)
		}
	}
	if env.BG.HasEndedOnItsOwn() {
		t.Fatal("work the model stopped does not wake Kyro")
	}
}

// A job's progress bar rewrites its line with \r: the lines the screen and
// the model get show it as it is now, never a bare \r, which would send the
// cursor back and wipe the screen row it is drawn on.
func TestJobTailShowsAProgressBarAsItIsNow(t *testing.T) {
	p := filepath.Join(t.TempDir(), "job.log")
	os.WriteFile(p, []byte("Downloading model\r\n 10% |##        |\r 50% |#####     |\r 90% |######### |"), 0o644)
	want := []string{"Downloading model", " 90% |######### |"}
	if got := lastLines(p, 5, 4096); !slices.Equal(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
	if got := ShellTail(BackgroundItem{Log: p}, 5); got != strings.Join(want, "\n") {
		t.Fatalf("tail %q", got)
	}
	// A bar that ends its line keeps its last state too.
	os.WriteFile(p, []byte("step 1\n 50%\r100%\r\ndone\n"), 0o644)
	if got := lastLines(p, 5, 4096); !slices.Equal(got, []string{"step 1", "100%", "done"}) {
		t.Fatalf("lines %q", got)
	}
}

// An agent's call is kept as the model reads it and as the screen draws
// it: the model's form in its activity, its latest calls and its line, the
// screen's in its screen line, and neither once the call ends.
func TestBackgroundActivityInBothForms(t *testing.T) {
	b := NewBackground()
	told, shown := "write_file C:/Users/sam/.kyro/tmp/probe-sim.js", "write_file ~/.kyro/tmp/probe-sim.js"
	doing, done := make(chan struct{}), make(chan struct{})
	it := b.StartAgent("builder", "Build the city", func(ctx context.Context, p Progress) (string, error) {
		p.DoingShown(told, shown)
		close(doing)
		<-done
		p.Done()
		p.Waiting("waiting for agent 2")
		return "Built.", nil
	})
	<-doing
	got, _ := b.Get(it.ID)
	if got.Activity != told || got.ScreenActivity() != shown || len(got.Recent) != 1 || got.Recent[0] != told {
		t.Errorf("while it runs: %+v", got)
	}
	if !strings.Contains(got.Line(), "now: "+told) || !strings.Contains(got.ScreenLine(), "now: "+shown) {
		t.Errorf("lines: %q / %q", got.Line(), got.ScreenLine())
	}
	if d := describe(got, 5); !strings.Contains(d, "Now: "+told+".") || !strings.Contains(d, "- "+told) || strings.Contains(d, "~/") {
		t.Errorf("the model's view: %s", d)
	}
	close(done)
	got, ended, _ := b.Wait(context.Background(), it.ID, 5*time.Second)
	if !ended || got.Activity != "" || got.ScreenActivity() != "" {
		t.Errorf("after it ends: %+v", got)
	}
}
