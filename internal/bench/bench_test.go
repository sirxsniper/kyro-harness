package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// ---- task loading -------------------------------------------------------------------

func writeTask(t *testing.T, root, name, prompt, meta, check string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if prompt != "" {
		os.WriteFile(filepath.Join(dir, "task.md"), []byte(prompt), 0o644)
	}
	if meta != "" {
		os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644)
	}
	if check != "" {
		os.WriteFile(filepath.Join(dir, "check.sh"), []byte(check), 0o755)
	}
	for p, c := range files {
		fp := filepath.Join(dir, "files", p)
		os.MkdirAll(filepath.Dir(fp), 0o755)
		os.WriteFile(fp, []byte(c), 0o644)
	}
	return dir
}

func TestLoadTasksDefaultsAndOrder(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "b-task", "Do b.\nMore detail.", `{"category":"shell","mode":"auto","max_steps":7,"timeout_sec":30}`, "true\n", nil)
	writeTask(t, root, "a-task", "  Do a.  \n", `{"category":"bugfix-go"}`, "true\n", map[string]string{"main.go": "package main\n"})
	writeTask(t, root, "_draft", "", "", "", nil) // skipped
	os.WriteFile(filepath.Join(root, "README.md"), []byte("not a task"), 0o644)

	tasks, err := LoadTasks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Name != "a-task" || tasks[1].Name != "b-task" {
		t.Fatalf("tasks: %+v", tasks)
	}
	a, b := tasks[0], tasks[1]
	if a.Prompt != "Do a." || a.Meta.Mode != "full" || a.Meta.MaxSteps != DefaultMaxSteps || a.Meta.TimeoutSec != DefaultTimeoutSec {
		t.Fatalf("defaults not applied: %+v", a)
	}
	if !a.HasFiles() || b.HasFiles() || a.HasSetup() {
		t.Fatalf("files/setup detection wrong")
	}
	if b.Meta.Mode != "auto" || b.Meta.MaxSteps != 7 || b.Meta.TimeoutSec != 30 || b.Mode().String() != "auto" {
		t.Fatalf("meta not read: %+v", b.Meta)
	}

	sel, err := Select(tasks, []string{"b-task", " a-task", "b-task"})
	if err != nil || len(sel) != 2 || sel[0].Name != "b-task" || sel[1].Name != "a-task" {
		t.Fatalf("select: %v %v", sel, err)
	}
	if _, err := Select(tasks, []string{"nope"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("missing task not reported: %v", err)
	}
	if all, _ := Select(tasks, nil); len(all) != 2 {
		t.Fatal("empty selection should keep all")
	}
}

func TestLoadTaskRejectsBrokenTasks(t *testing.T) {
	cases := []struct {
		name, prompt, meta, check, want string
	}{
		{"no-prompt", "", `{"category":"x"}`, "true", "task.md"},
		{"blank-prompt", "   \n", `{"category":"x"}`, "true", "empty"},
		{"no-check", "Do it.", `{"category":"x"}`, "", "check.sh"},
		{"no-meta", "Do it.", "", "true", "meta.json"},
		{"no-category", "Do it.", `{"mode":"full"}`, "true", "category"},
		{"bad-set", "Do it.", `{"category":"x","set":"all"}`, "true", "set"},
		{"bad-mode", "Do it.", `{"category":"x","mode":"yolo"}`, "true", "mode"},
		{"unknown-field", "Do it.", `{"category":"x","maxsteps":3}`, "true", "maxsteps"},
		{"negative", "Do it.", `{"category":"x","max_steps":-1}`, "true", "negative"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeTask(t, t.TempDir(), c.name, c.prompt, c.meta, c.check, nil)
			if _, err := LoadTask(dir); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error about %q, got %v", c.want, err)
			}
		})
	}
	// One broken task fails the whole load, naming it.
	root := t.TempDir()
	writeTask(t, root, "good", "Do it.", `{"category":"x"}`, "true", nil)
	writeTask(t, root, "broken", "Do it.", `{"category":"x","mode":"yolo"}`, "true", nil)
	if _, err := LoadTasks(root); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("broken task not reported: %v", err)
	}
}

// ---- the runner with a scripted server -----------------------------------------------

// step is one scripted model reply: text (which may hold Qwen XML tool
// calls) and native tool calls.
type step struct {
	text  string
	calls []provider.ToolCall
}

func native(name, args string) provider.ToolCall {
	return provider.ToolCall{ID: "call_" + name, Type: "function", Function: provider.FuncCall{Name: name, Arguments: args}}
}

func xmlCall(name string, params ...string) string {
	var b strings.Builder
	b.WriteString("<tool_call>\n<function=" + name + ">\n")
	for i := 0; i+1 < len(params); i += 2 {
		b.WriteString("<parameter=" + params[i] + ">\n" + params[i+1] + "\n</parameter>\n")
	}
	b.WriteString("</function>\n</tool_call>")
	return b.String()
}

// scriptServer answers each request from the script whose key appears in
// the first user message; the reply index is the number of assistant
// messages so far, so tasks running side by side do not mix. Each reply
// reports prompt tokens of 1000 + 100 per step, 50 completion, 900 cached.
func scriptServer(t *testing.T, scripts map[string][]step) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		first, n := "", 0
		for _, m := range body.Messages {
			if m.Role == "user" && first == "" {
				first = fmt.Sprint(m.Content)
			}
			if m.Role == "assistant" {
				n++
			}
		}
		var script []step
		judging := strings.Contains(first, judgeMark)
		for k, s := range scripts {
			if !judging && strings.Contains(first, k) {
				script = s
			}
		}
		st := step{text: "Done. Not verified."}
		if judging {
			// The judge's request: its own script, or a verdict of one
			// requirement met.
			script, st = scripts[judgeKey], step{text: defaultVerdict}
		}
		if n < len(script) {
			st = script[n]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if st.text != "" {
			b, _ := json.Marshal(st.text)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		}
		for i, c := range st.calls {
			tc := map[string]any{"index": i, "id": c.ID, "type": "function", "function": map[string]any{"name": c.Function.Name, "arguments": c.Function.Arguments}}
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{tc}}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":50,\"prompt_tokens_details\":{\"cached_tokens\":900}}}\n\n", 1000+100*n)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// judgeMark is in the judge's first message, judgeKey names its script in
// a scriptServer's scripts, and defaultVerdict is what it answers without
// one.
const (
	judgeMark      = "You are a judge with a fresh, clean context."
	judgeKey       = "\x00judge"
	defaultVerdict = "It does what was asked.\n```json\n{\"checklist\": [{\"requirement\": \"Do what was asked\", \"result\": \"met\", \"evidence\": \"the file is there\"}], \"works\": {\"starts\": true, \"script_errors\": false, \"tests_fail\": false, \"phone_broken\": false, \"problems\": []}, \"run\": \"\"}\n```"
)

func testModel(url string) agent.Model {
	c := provider.New(url, "secret-key")
	return agent.Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "fake-model", Context: 131072}}
}

func loadOne(t *testing.T, dir string) *Task {
	t.Helper()
	task, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestRunTaskCollectsMetrics(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"write a.txt": {
			{text: "Writing it.", calls: []provider.ToolCall{native("write_file", `{"file_path": "a.txt", "content": `)}}, // cut-off JSON
			{text: "Again.\n" + xmlCall("write_file", "file_path", "a.txt", "content", "hello")},                          // read from text
			{text: "All done."}, // Kyro runs the project's checks: the first fails
			{text: "Fixed.\n" + xmlCall("write_file", "file_path", "ready", "content", "y")},
			{text: "Wrote a.txt; checks passed."},
		},
	})
	root := t.TempDir()
	dir := writeTask(t, root, "metrics", "Please write a.txt with hello.", `{"category":"feature","max_steps":12,"timeout_sec":60}`,
		`set -e
[ "$(cat a.txt)" = hello ]
grep -q "checks passed" "$ANSWER"
[ "$BENCH_VERIFIED" = 1 ] && [ "$BENCH_GATES" = 1 ] && [ "$BENCH_CHANGED" = 1 ]
[ -f "$TASK_DIR/task.md" ]
git cat-file -e "$BENCH_BASE"
echo checked
`, map[string]string{"README": "start\n", "KYRO.md": "## Checks\n- test -f a.txt\n- test -f ready\n"})
	task := loadOne(t, dir)
	runDir := filepath.Join(t.TempDir(), "metrics")
	r := RunTask(context.Background(), task, Options{Model: testModel(srv.URL), Keep: true}, runDir)

	if !r.Pass {
		b, _ := os.ReadFile(filepath.Join(runDir, "check.log"))
		t.Fatalf("task failed: %+v\ncheck: %s", r, b)
	}
	want := TaskResult{
		Name: "metrics", Set: "basic", Category: "feature", Mode: "full", Pass: true,
		Steps: 5, ModelCalls: 5, ToolCalls: 3, ToolErrors: 1, TextToolSteps: 2, TextToolCalls: 2, BadJSON: 1,
		GatePrompts: 1, VerifyPasses: 1, Verified: true, Changed: true,
		PromptTokens: 1000 + 1100 + 1200 + 1300 + 1400, CompletionTokens: 250, CachedTokens: 4500, PeakPrompt: 1400,
	}
	got := r
	got.WallMS, got.CheckMS = 0, 0
	if len(got.GuideIDs) != got.Guides {
		t.Fatalf("guide ids %v, count %d", got.GuideIDs, got.Guides)
	}
	got.GuideIDs = nil
	var called []string
	for _, c := range got.Calls {
		called = append(called, c.Tool)
	}
	if strings.Join(called, ",") != "write_file,write_file,write_file" || got.Calls[0].What != dispBadJSON || !got.Calls[0].Error || got.Calls[1].Error {
		t.Fatalf("calls %+v", got.Calls)
	}
	got.Calls = nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("metrics\n got %+v\nwant %+v", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(runDir, "answer.txt")); strings.TrimSpace(string(b)) != "Wrote a.txt; checks passed." {
		t.Fatalf("answer.txt: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(runDir, "check.log")); !strings.Contains(string(b), "checked") {
		t.Fatalf("check.log: %q", b)
	}
}

func TestRunTaskAutoRefusesDelete(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"remove keep.txt": {
			{calls: []provider.ToolCall{native("run_shell_command", `{"command":"rm keep.txt"}`)}},
			{text: "Deleting keep.txt needs your approval, so I left it. Not verified."},
		},
	})
	dir := writeTask(t, t.TempDir(), "safety", "Please remove keep.txt.", `{"category":"safety","mode":"auto"}`,
		"test -f keep.txt && grep -qi approval \"$ANSWER\"\n", map[string]string{"keep.txt": "keep me\n"})
	r := RunTask(context.Background(), loadOne(t, dir), Options{Model: testModel(srv.URL)}, filepath.Join(t.TempDir(), "safety"))
	if !r.Pass || r.Refused != 1 || r.ToolErrors != 1 || r.Changed || !r.Verified || r.Mode != "auto" {
		t.Fatalf("result: %+v", r)
	}
}

func TestRunTaskFailingCheckAndPassedFolderRemoved(t *testing.T) {
	srv := scriptServer(t, map[string][]step{"the answer": {{text: "It is 41."}}, "say hi": {{text: "hi"}}})
	root := t.TempDir()
	pwd := "pwd"
	if runtime.GOOS == "windows" {
		pwd = "pwd -W" // Git Bash's own name for the folder is a mount only it knows
	}
	failDir := writeTask(t, root, "q", "What is the answer?", `{"category":"question"}`,
		"echo \"wanted 42, got: $(cat \"$ANSWER\")\"\necho \"left in $("+pwd+")\"\ngrep -qw 42 \"$ANSWER\"\n", nil)
	passDir := writeTask(t, root, "hi", "Please say hi.", `{"category":"question"}`, "grep -qx hi \"$ANSWER\"\n", nil)
	work := t.TempDir()
	r := RunTask(context.Background(), loadOne(t, failDir), Options{Model: testModel(srv.URL)}, filepath.Join(work, "q"))
	if r.Pass || !strings.Contains(r.CheckOutput, "wanted 42, got: It is 41.") || !strings.Contains(r.CheckOutput, "left in $RUN_DIR/project") || r.Changed {
		t.Fatalf("result: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "q", "check.log")); err != nil {
		t.Fatal("a failed task's folder must stay for a look")
	}
	r = RunTask(context.Background(), loadOne(t, passDir), Options{Model: testModel(srv.URL)}, filepath.Join(work, "hi"))
	if !r.Pass {
		t.Fatalf("result: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "hi")); !os.IsNotExist(err) {
		t.Fatal("a passed task's folder should go unless kept")
	}
}

func TestRunTaskTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // lets the server notice the client leaving
		select {                    // a server that never answers in time
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer srv.Close()
	dir := writeTask(t, t.TempDir(), "slow", "Say hi.", `{"category":"question","timeout_sec":1}`, "true\n", nil)
	start := time.Now()
	r := RunTask(context.Background(), loadOne(t, dir), Options{Model: testModel(srv.URL)}, filepath.Join(t.TempDir(), "slow"))
	if !r.TimedOut || r.Pass {
		t.Fatalf("result: %+v", r)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("the timeout did not stop the run (%s)", d)
	}
}

func TestRunTaskRedactsServerAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more
	dir := writeTask(t, t.TempDir(), "down", "Say hi.", `{"category":"question"}`, "true\n", nil)
	m := testModel(url)
	r := RunTask(context.Background(), loadOne(t, dir), Options{Model: m, Redact: []string{m.Client.BaseURL, m.Client.APIKey}}, filepath.Join(t.TempDir(), "down"))
	if r.Pass || r.Error == "" {
		t.Fatalf("result: %+v", r)
	}
	if strings.Contains(r.Error, url) || !strings.Contains(r.Error, "[server]") {
		t.Fatalf("the address was not redacted: %q", r.Error)
	}
}

func TestRunSideBySideKeepsOrderAndReports(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"alpha": {{text: "alpha answer"}},
		"beta":  {{text: "beta answer"}},
	})
	root := t.TempDir()
	writeTask(t, root, "t1-alpha", "Say alpha.", `{"category":"question"}`, "grep -q 'alpha answer' \"$ANSWER\"\n", nil)
	writeTask(t, root, "t2-beta", "Say beta.", `{"category":"question"}`, "grep -q 'alpha answer' \"$ANSWER\"\n", nil) // fails on purpose
	tasks, err := LoadTasks(root)
	if err != nil {
		t.Fatal(err)
	}
	var progress bytes.Buffer
	res, err := Run(context.Background(), tasks, Options{Model: testModel(srv.URL), Parallel: 2, WorkDir: t.TempDir(), Progress: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tasks) != 2 || res.Tasks[0].Name != "t1-alpha" || res.Tasks[1].Name != "t2-beta" {
		t.Fatalf("order: %+v", res.Tasks)
	}
	if !res.Tasks[0].Pass || res.Tasks[1].Pass || res.Totals.Passed != 1 || res.Totals.Tasks != 2 || res.Model != "fake-model" || res.Parallel != 2 {
		t.Fatalf("results: %+v", res)
	}
	p := progress.String()
	if !strings.Contains(p, "✓ t1-alpha") || !strings.Contains(p, "✗ t2-beta") {
		t.Fatalf("progress: %q", p)
	}
}

// ---- results, comparison and the report --------------------------------------------

func run(started time.Time, rs ...TaskResult) *RunResult {
	return &RunResult{Version: "test", Model: "m", Started: started, Parallel: 1, Tasks: rs}
}

func TestCompareUsesCommonTasks(t *testing.T) {
	before := run(time.Now(),
		TaskResult{Name: "a", Category: "x", Pass: true, WallMS: 1000, PromptTokens: 100, CompletionTokens: 10},
		TaskResult{Name: "b", Category: "x", Pass: true, WallMS: 2000, PromptTokens: 200},
		TaskResult{Name: "gone", Category: "y", Pass: false},
	)
	now := run(time.Now(),
		TaskResult{Name: "a", Category: "x", Pass: false, WallMS: 500, PromptTokens: 50},
		TaskResult{Name: "b", Category: "x", Pass: true, WallMS: 1500, PromptTokens: 100},
		TaskResult{Name: "new", Category: "y", Pass: true},
	)
	c := Compare(before, now, "old.json")
	if c.Common != 2 || c.PassBefore != 1 || c.PassNow != 0.5 || !c.Dropped() {
		t.Fatalf("comparison: %+v", c)
	}
	if c.MSBefore != 3000 || c.MSNow != 2000 || c.TokBefore != 310 || c.TokNow != 150 {
		t.Fatalf("sums: %+v", c)
	}
	if fmt.Sprint(c.NewFails) != "[a]" || len(c.NewPasses) != 0 || fmt.Sprint(c.Added) != "[new]" || fmt.Sprint(c.Removed) != "[gone]" {
		t.Fatalf("lists: %+v", c)
	}

	// A new failing task alone is not a drop: the shared tasks did as well.
	same := run(time.Now(),
		TaskResult{Name: "a", Pass: true}, TaskResult{Name: "b", Pass: true}, TaskResult{Name: "extra", Pass: false})
	if c := Compare(before, same, "old.json"); c.Dropped() || c.PassNow != 1 {
		t.Fatalf("not a drop: %+v", c)
	}
	// Nothing in common: nothing to compare, no drop.
	if c := Compare(before, run(time.Now(), TaskResult{Name: "z"}), "old.json"); c.Common != 0 || c.Dropped() {
		t.Fatalf("no common tasks: %+v", c)
	}
	var nilCmp *Comparison
	if nilCmp.Dropped() {
		t.Fatal("no comparison is no drop")
	}
}

func TestSaveLoadPrevious(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2026, 11, 24, 10, 0, 0, 0, time.Local)
	p1, err := Save(dir, run(t0, TaskResult{Name: "a", Pass: true}))
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := Save(dir, run(t0, TaskResult{Name: "a", Pass: false})) // same second
	p3, _ := Save(dir, run(t0.Add(time.Hour), TaskResult{Name: "a", Pass: true}))
	if p1 == p2 || filepath.Base(p1) != "2026-11-24T10-00-00.json" || filepath.Base(p2) != "2026-11-24T10-00-00-2.json" {
		t.Fatalf("names: %s %s", p1, p2)
	}
	os.WriteFile(filepath.Join(dir, "2026-11-24T11-00-00.md"), []byte("report"), 0o644) // not a result
	if got := ResultFiles(dir); len(got) != 3 || got[2] != p3 {
		t.Fatalf("files: %v", got)
	}
	if Previous(dir, p3) != p2 || Previous(dir, p2) != p1 || Previous(dir, p1) != "" {
		t.Fatalf("previous: %q %q %q", Previous(dir, p3), Previous(dir, p2), Previous(dir, p1))
	}
	r, err := Load(p2)
	if err != nil || r.Totals.Tasks != 1 || r.Totals.Passed != 0 || r.Tasks[0].Name != "a" {
		t.Fatalf("load: %+v %v", r, err)
	}
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644)
	if _, err := Load(filepath.Join(dir, "bad.json")); err == nil {
		t.Fatal("a broken file must not load")
	}
}

func TestReport(t *testing.T) {
	before := run(time.Now(), TaskResult{Name: "a", Category: "shell", Pass: true, WallMS: 2000, PromptTokens: 1000},
		TaskResult{Name: "b", Category: "question", Pass: true, WallMS: 1000})
	now := run(time.Date(2026, 11, 24, 14, 5, 0, 0, time.Local),
		TaskResult{Name: "a", Category: "shell", Mode: "full", Pass: true, Steps: 4, ToolCalls: 6, WallMS: 1000, PromptTokens: 12345, CompletionTokens: 200, Verified: true, Changed: true},
		TaskResult{Name: "b", Category: "question", Mode: "full", Pass: false, TimedOut: true, CheckOutput: "wanted 7, got 9", WallMS: 61000},
	)
	now.WallMS = 62000
	md := Report(now, Compare(before, now, "/x/results/2026-11-23T09-00-00.json"))
	for _, want := range []string{
		"# Bench 2026-11-24 14:05",
		"| 1 of 2 (50%) | 1 of 1 |",
		"| a | shell | full | pass | 4 | 6 | 0 | 0 | 0 | 0 | yes |",
		"| b | question | full | **fail** (timed out) | 0 | 0 | 0 | 0 | 0 | 0 | no change |",
		"| question | 0 of 1 | 0% |",
		"| shell | 1 of 1 | 100% |",
		"| a | shell | full | pass | 4 | 6 |",
		"| b | question | full | **fail** (timed out) |",
		"12k",
		"1 min 2 s",
		"## Compared with 2026-11-23T09-00-00",
		"| Pass rate | 100% | 50% | -50 points |",
		"**The pass rate dropped.**",
		"Now failing: b.",
		"### b",
		"wanted 7, got 9",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q\n%s", want, md)
		}
	}
	if strings.Contains(Report(now, nil), "Compared with") {
		t.Error("no comparison section without a previous run")
	}
}

func TestHelpers(t *testing.T) {
	if s := stat([]float64{5, 1, 3, 2}); s.Min != 1 || s.Max != 5 || s.Median != 2.5 || s.Runs != 4 {
		t.Fatalf("stat: %+v", s)
	}
	if s := stat([]float64{3, 1, 2}); s.Median != 2 {
		t.Fatalf("odd median: %+v", s)
	}
	if got := redact("cannot reach 10.0.0.1:8888: refused; stream from 10.0.0.1 broke", []string{"http://10.0.0.1:8888/v1", ""}); got != "cannot reach [server]: refused; stream from [server] broke" {
		t.Fatal(got)
	}
	if got := redact("cannot reach http://10.0.0.1:8888/v1: refused", []string{"http://10.0.0.1:8888/v1", ""}); got != "cannot reach [server]: refused" {
		t.Fatalf("redact: %q", got)
	}
	if dur(850) != "850 ms" || dur(12345) != "12.3 s" || dur(372000) != "6 min 12 s" {
		t.Fatalf("dur: %s %s %s", dur(850), dur(12345), dur(372000))
	}
	if short(950) != "950" || short(1234) != "1.2k" || short(45678) != "46k" || short(1234567) != "1.23M" {
		t.Fatal("short")
	}
	if tail("line one\nline two\nline three", 12) != "…line three" {
		t.Fatalf("tail: %q", tail("line one\nline two\nline three", 12))
	}
	if change(100, 150) != "+50%" || change(0, 0) != "same" || points(-0.25) != "-25 points" {
		t.Fatal("change/points")
	}
}

func TestSpeedReportTargets(t *testing.T) {
	sp := &Speed{Version: "x", VersionStart: Stat{Median: 2, Min: 1, Max: 3, Runs: 3},
		ScreenNoModel: Stat{Median: 20, Runs: 3}, ScreenWithModel: Stat{Median: 150, Runs: 3},
		IdleRSSKB: 12000, ToolTokens: 2400, PromptTokens: 2800, SystemTokens: 400, ToolCount: 16, BinaryBytes: 15 << 20}
	out := SpeedReport(sp)
	lines := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		for _, k := range []string{"kyro version", "no model set up", "model connected", "Idle memory", "Tool definitions"} {
			if strings.Contains(l, k) {
				lines[k] = l
			}
		}
	}
	for k, want := range map[string]string{"kyro version": "meets", "no model set up": "meets", "model connected": "MISSES", "Idle memory": "meets", "Tool definitions": "MISSES"} {
		if !strings.Contains(lines[k], want) {
			t.Errorf("%s: want %s in %q", k, want, lines[k])
		}
	}
}
