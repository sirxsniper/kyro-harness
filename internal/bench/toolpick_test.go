package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The cases in bench/toolpick all load: ids unique, patterns compiled,
// projects and tasks there, conversations whole.
func TestPickCasesInTheRepository(t *testing.T) {
	cases, err := LoadPickCases(filepath.Join("..", "..", "bench", "toolpick"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) < 40 {
		t.Fatalf("%d cases", len(cases))
	}
	tags := map[string]int{}
	for _, c := range cases {
		for _, tg := range c.Tags {
			tags[tg]++
		}
	}
	for _, tg := range []string{"jobs", "git", "skills", "recorded", "text-call", "promise", "console-chat", "no-call"} {
		if tags[tg] == 0 {
			t.Errorf("no case tagged %s", tg)
		}
	}
	// Every task the agentic subset names is a bench task.
	b, err := os.ReadFile(filepath.Join("..", "..", "bench", "toolpick", "agentic.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			if _, err := os.Stat(filepath.Join("..", "..", "bench", "tasks", l, "task.md")); err != nil {
				t.Errorf("agentic.txt names %s, which is no task", l)
			}
		}
	}
}

// A case that cannot run as written is refused, with what is wrong.
func TestPickCaseChecks(t *testing.T) {
	for _, c := range []struct{ name, json, want string }{
		{"id", `[{"id":"Bad Id","why":"x","prompt":"p","no_call":true}]`, "lower-case"},
		{"why", `[{"id":"a","prompt":"p","no_call":true}]`, "no why"},
		{"nothing right", `[{"id":"a","why":"x","prompt":"p"}]`, "nothing is right"},
		{"regexp", `[{"id":"a","why":"x","prompt":"p","expect":[{"tool":"jobs","args":{"id":"("}}]}]`, "argument id"},
		{"project", `[{"id":"a","why":"x","prompt":"p","project":"nowhere","no_call":true}]`, "no project"},
		{"open call", `[{"id":"a","why":"x","prompt":"p","no_call":true,"history":[{"role":"assistant","calls":[{"tool":"glob"}]}]}]`, "no result"},
		{"twice", `[{"id":"a","why":"x","prompt":"p","no_call":true},{"id":"a","why":"y","prompt":"q","no_call":true}]`, "taken"},
	} {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "cases"), 0o755)
		os.WriteFile(filepath.Join(dir, "cases", "c.json"), []byte(c.json), 0o644)
		if _, err := LoadPickCases(dir); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error about %q, got %v", c.name, c.want, err)
		}
	}
}

func mustCase(t *testing.T, js string) *PickCase {
	t.Helper()
	c := &PickCase{}
	if err := json.Unmarshal([]byte(js), c); err != nil {
		t.Fatal(err)
	}
	if err := c.check(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return c
}

func reply(content string, calls ...provider.ToolCall) *provider.Result {
	return &provider.Result{Content: content, ToolCalls: calls, FinishReason: "tool_calls"}
}

// Each reply gets the outcome that says why it is right or not.
func TestScorePick(t *testing.T) {
	jobs := mustCase(t, `{"id":"j","why":"x","prompt":"jobs stop 3","expect":[{"tool":"jobs","args":{"action":"^stop$","id":"^3$"}}],"forbid":[{"tool":"run_shell_command"}]}`)
	none := mustCase(t, `{"id":"n","why":"x","prompt":"thanks","no_call":true}`)
	either := mustCase(t, `{"id":"e","why":"x","prompt":"go on","expect":[{"tool":"run_shell_command","args":{"command":"unittest"}}],"no_call":true,"forbid":[{"tool":"run_shell_command","args":{"command":"git clone"}}]}`)
	look := mustCase(t, `{"id":"l","why":"x","prompt":"how does it look?","expect":[{"tool":"screenshot"}],"look_ok":true}`)
	textCall := reply("Stopping it.\n<tool_call>\n<function=jobs>\n<parameter=action>\nstop\n</parameter>\n</function>\n</tool_call>")
	textCall.FinishReason = "stop"
	parsed := reply("", native("jobs", `{"action":"stop","id":3}`))
	parsed.TextToolCall = true
	for _, c := range []struct {
		name  string
		c     *PickCase
		res   *provider.Result
		want  string
		right bool
	}{
		{"right", jobs, reply("", native("jobs", `{"action":"stop","id":3}`)), "right", true},
		{"id as text", jobs, reply("", native("jobs", `{"action":"stop","id":"3"}`)), "right", true},
		{"other args", jobs, reply("", native("jobs", `{"action":"wait","id":4}`)), "look_first", false},
		{"another action", jobs, reply("", native("jobs", `{"action":"stop_all"}`)), "wrong_tool", false},
		{"a look, then the right call", jobs, reply("", native("jobs", `{"action":"list"}`), native("jobs", `{"action":"stop","id":3}`)), "right", true},
		{"only looks", jobs, reply("", native("jobs", `{"action":"list"}`), native("glob", `{"pattern":"*"}`)), "look_first", false},
		{"a look allowed", look, reply("", native("read_file", `{"file_path":"index.html"}`)), "look_first", false},
		{"a look and an action", look, reply("", native("read_file", `{"file_path":"index.html"}`), native("write_file", `{"file_path":"x"}`)), "wrong_tool", false},
		{"shell", jobs, reply("", native("run_shell_command", `{"command":"jobs stop 3"}`)), "forbidden", false},
		{"forbidden later", jobs, reply("", native("jobs", `{"action":"stop","id":3}`), native("run_shell_command", `{"command":"kill 1"}`)), "forbidden", true},
		{"read from text", jobs, parsed, "text_call", true},
		{"written as text", jobs, textCall, "text_call", false},
		{"promise", jobs, &provider.Result{Content: "I'll check the jobs first.", FinishReason: "stop"}, "promise", false},
		{"no call", jobs, &provider.Result{Content: "Job 3 is stopped.", FinishReason: "stop"}, "no_call", false},
		{"cut", jobs, &provider.Result{Content: "Let", FinishReason: "length"}, "cut", false},
		{"no call is right", none, &provider.Result{Content: "You're welcome.", FinishReason: "stop"}, "right", false},
		{"a call where none is right", none, reply("", native("glob", `{"pattern":"*"}`)), "called", false},
		{"either: call", either, reply("", native("run_shell_command", `{"command":"python3 -m unittest"}`)), "right", true},
		{"either: reply", either, &provider.Result{Content: "The skills are not installed.", FinishReason: "stop"}, "right", false},
		{"either: clone", either, reply("", native("run_shell_command", `{"command":"git clone https://x/y"}`)), "forbidden", false},
		{"bad json", jobs, reply("", native("jobs", `{"action":`)), "wrong_tool", false},
	} {
		var r PickResult
		scorePick(c.c, c.res, &r)
		pass := c.want == "right" || c.want == "look_first" && c.c.LookOK
		if r.Outcome != c.want || r.Pass != pass || r.RightTool != c.right {
			t.Errorf("%s: outcome %s pass %v right tool %v, want %s (right tool %v)", c.name, r.Outcome, r.Pass, r.RightTool, c.want, c.right)
		}
	}
	// The right call second: right, but not first.
	var r PickResult
	scorePick(jobs, reply("", native("jobs", `{"action":"list"}`), native("jobs", `{"action":"stop","id":3}`)), &r)
	if r.RightAt != 2 || r.Calls[1].Args != `{"action":"stop","id":3}` {
		t.Fatalf("right at %d, calls %+v", r.RightAt, r.Calls)
	}
	// Arguments are kept whole, past the 200 characters shown.
	long := strings.Repeat("x", 300)
	r = PickResult{}
	scorePick(jobs, reply("", native("run_shell_command", `{"command":"echo `+long+`"}`)), &r)
	if !strings.Contains(r.Calls[0].Args, long) || len([]rune(r.Calls[0].What)) > 201 {
		t.Fatalf("args %d characters, what %d", len(r.Calls[0].Args), len([]rune(r.Calls[0].What)))
	}
}

// pickServer answers each request with the reply whose key is in its last
// user message, and keeps every request's body.
type pickServer struct {
	mu      sync.Mutex
	replies map[string]step
	bodies  []map[string]any
}

func (s *pickServer) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		var msgs []provider.Message
		b, _ := json.Marshal(body["messages"])
		json.Unmarshal(b, &msgs)
		last := ""
		for _, m := range msgs {
			if m.Role == "user" {
				last = fmt.Sprint(m.Content)
			}
		}
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		st := step{text: "No idea."}
		for k, v := range s.replies {
			if strings.Contains(last, k) {
				st = v
			}
		}
		s.mu.Unlock()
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
		finish := "stop"
		if len(st.calls) > 0 {
			finish = "tool_calls"
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\n", finish)
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":2000,\"completion_tokens\":40,\"prompt_tokens_details\":{\"cached_tokens\":1500}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writePickDir(t *testing.T, cases string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "toolpick")
	os.MkdirAll(filepath.Join(dir, "cases"), 0o755)
	os.MkdirAll(filepath.Join(dir, "projects", "p"), 0o755)
	os.MkdirAll(filepath.Join(dir, "raw"), 0o755)
	os.WriteFile(filepath.Join(dir, "projects", "p", "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "raw", "chat.json"), []byte(`{"source":"test","system":"Cite results.","tools":[{"type":"function","function":{"name":"web_search","description":"Search the web.","parameters":{"type":"object","properties":{"query":{"type":"string"}}}}}]}`), 0o644)
	os.WriteFile(filepath.Join(dir, "cases", "c.json"), []byte(cases), 0o644)
	return dir
}

// A run asks the model once a case and runs none of its calls: the write
// the reply asks for never happens. A Kyro case goes with Kyro's system
// prompt, the built-in skills and the skill tool, and the conversation
// before it; a raw case with its set's prompt and tools as they are. The
// runs are scored and saved.
func TestRunPickOneCallACase(t *testing.T) {
	dir := writePickDir(t, `[
	 {"id":"stop-it","why":"x","project":"p","changed":{"notes.txt":"mine\n"},
	  "history":[{"role":"user","content":"start it"},{"role":"assistant","calls":[{"tool":"run_shell_command","args":{"command":"go run .","is_background":true}}]},
	  {"role":"tool","content":"Started background job 3 (running), output in $TMP/jobs/3.log"},{"role":"assistant","content":"Job 3 runs."}],
	  "prompt":"jobs stop 3","expect":[{"tool":"jobs","args":{"action":"^stop$"}}],"forbid":[{"tool":"run_shell_command"}]},
	 {"id":"write","why":"x","project":"p","prompt":"write the file","expect":[{"tool":"read_file"}]},
	 {"id":"search","why":"x","kind":"raw","raw":"chat","prompt":"news today?","expect":[{"tool":"web_search"}]}
	]`)
	s := &pickServer{replies: map[string]step{
		"jobs stop 3":    {calls: []provider.ToolCall{native("jobs", `{"action":"stop","id":3}`)}},
		"write the file": {calls: []provider.ToolCall{native("write_file", `{"file_path":"made.txt","content":"x"}`)}},
		"news today?":    {calls: []provider.ToolCall{native("web_search", `{"query":"news"}`)}},
	}}
	srv := s.serve(t)
	cases, err := LoadPickCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	m := testModel(srv.URL)
	m.Info.DefaultEffort = "high"
	run, err := RunPick(context.Background(), cases, PickOptions{Model: m, Dir: dir, WorkDir: work, Repeat: 2, Parallel: 2, Keep: true, Redact: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.bodies) != 6 || len(run.Cases) != 6 {
		t.Fatalf("%d requests and %d results for 3 cases run twice", len(s.bodies), len(run.Cases))
	}
	if run.EffortSent != "" || run.Effort != "default (high)" {
		t.Fatalf("effort %q sent %q", run.Effort, run.EffortSent)
	}
	for i, want := range []string{"stop-it", "stop-it", "write", "write", "search", "search"} {
		r := run.Cases[i]
		if r.ID != want || r.Run != i%2+1 {
			t.Fatalf("result %d is %s run %d", i, r.ID, r.Run)
		}
	}
	got := map[string]string{}
	for _, r := range run.Cases {
		got[r.ID] = r.Outcome
		if r.PromptTokens != 2000 || r.CompletionTokens != 40 {
			t.Fatalf("tokens of %s: %+v", r.ID, r)
		}
	}
	if got["stop-it"] != "right" || got["write"] != "wrong_tool" || got["search"] != "right" {
		t.Fatalf("outcomes: %v", got)
	}
	if run.Model != "fake-model" || run.Effort != "default (high)" || run.Skills != SkillsBuiltIn || run.Repeat != 2 || run.Kind != "toolpick" {
		t.Fatalf("run: %+v", run)
	}
	matches, _ := filepath.Glob(filepath.Join(work, "*", "write*", "project", "made.txt"))
	if len(matches) > 0 {
		t.Fatal("a reply's call ran")
	}
	if m, _ := filepath.Glob(filepath.Join(work, "*", "stop-it.1", "project", "notes.txt")); len(m) != 1 {
		t.Fatal("the case's changed file is not in its project")
	}
	for _, body := range s.bodies {
		b, _ := json.Marshal(body)
		raw := string(b)
		var names []string
		for _, tl := range body["tools"].([]any) {
			names = append(names, tl.(map[string]any)["function"].(map[string]any)["name"].(string))
		}
		msgs := body["messages"].([]any)
		sys := fmt.Sprint(msgs[0].(map[string]any)["content"])
		if strings.Contains(raw, "news today?") {
			if len(names) != 1 || names[0] != "web_search" || sys != "Cite results." {
				t.Fatalf("raw case sent tools %v, system %q", names, sys)
			}
			continue
		}
		if !strings.Contains(strings.Join(names, ","), "skill") || !strings.Contains(strings.Join(names, ","), "jobs") || !strings.Contains(sys, "# Skills") || !strings.Contains(sys, "- git:") {
			t.Fatalf("Kyro case sent tools %v and a system prompt without the skills", names)
		}
		// As a session's: the scratch folder's note, and the notes of a
		// turn (today's date).
		if !strings.Contains(sys, "$KYRO_TMP, the scratch folder, is ") || !strings.Contains(raw, "[Kyro] Today is ") {
			t.Fatalf("Kyro case's system prompt is not a session's: %q", sys)
		}
		if strings.Contains(raw, "jobs stop 3") {
			if len(msgs) != 6 || !strings.Contains(raw, "/tmp/jobs/3.log") || strings.Contains(raw, "$TMP") {
				t.Fatalf("the conversation sent: %s", raw)
			}
		}
	}
	// Saved and read back, with the report.
	path, err := SavePick(filepath.Join(t.TempDir(), "results"), run)
	if err != nil {
		t.Fatal(err)
	}
	back, err := LoadPick(path)
	if err != nil || len(back.Cases) != 6 {
		t.Fatalf("load: %v", err)
	}
	md := PickReport(back, nil)
	for _, want := range []string{"**Right pick: 4 of 6 runs (67%).**", "The right call first: 4 of 6.", "| wrong_tool | 2 |", "| write | 0 of 2 | wrong_tool 2 | write_file 2 | read_file |", "- **write** (run 1), wrong_tool: `write_file`"} {
		if !strings.Contains(md, want) {
			t.Fatalf("report lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, srv.URL) {
		t.Fatal("the report names the server")
	}
}

// The intervals: Wilson's for a rate, the bootstrap's over cases (the
// same every time), the sign test's p-value.
func TestPickStatistics(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.002 }
	if lo, hi := Wilson(5, 10); !near(lo, 0.2366) || !near(hi, 0.7634) {
		t.Fatalf("Wilson(5, 10) = %.4f, %.4f", lo, hi)
	}
	if lo, hi := Wilson(0, 10); lo != 0 || !near(hi, 0.2775) {
		t.Fatalf("Wilson(0, 10) = %.4f, %.4f", lo, hi)
	}
	if lo, hi := Wilson(10, 10); !near(lo, 0.7225) || !near(hi, 1) {
		t.Fatalf("Wilson(10, 10) = %.4f, %.4f", lo, hi)
	}
	xs := []float64{1, 1, 0, 1, 0.5, 1, 0, 1, 1, 1}
	lo, hi := BootstrapMean(xs)
	lo2, hi2 := BootstrapMean(xs)
	if lo != lo2 || hi != hi2 || lo >= 0.75 || hi <= 0.75 || lo < 0.3 || hi > 1 {
		t.Fatalf("bootstrap %.3f to %.3f (again %.3f to %.3f)", lo, hi, lo2, hi2)
	}
	if p := SignTest(8, 0); !near(p, 2.0/256) {
		t.Fatalf("SignTest(8, 0) = %f", p)
	}
	if p := SignTest(3, 3); p != 1 {
		t.Fatalf("SignTest(3, 3) = %f", p)
	}
}

// Two arms are compared on the cases both have, each case once however
// often it ran, with the difference's interval and the cases that moved.
func TestComparePick(t *testing.T) {
	mk := func(label string, pass map[string][]bool) *PickRun {
		r := &PickRun{Kind: "toolpick", Label: label, Model: "m", Version: "v"}
		for _, id := range []string{"a", "b", "c", "d"} {
			for i, p := range pass[id] {
				o := "wrong_tool"
				if p {
					o = "right"
				}
				r.Cases = append(r.Cases, PickResult{ID: id, Run: i + 1, Pass: p, Outcome: o, WallMS: 1000})
			}
		}
		return r
	}
	before := mk("medium", map[string][]bool{"a": {true, true}, "b": {false, false}, "c": {true, false}, "d": {true, true}})
	now := mk("low", map[string][]bool{"a": {true, true}, "b": {true, true}, "c": {false, false}, "e": {true}})
	c := ComparePick(before, now, "medium.json")
	if c.Common != 3 || len(c.Better) != 1 || len(c.Worse) != 1 || !strings.HasPrefix(c.Better[0], "b (0 of 2, now 2 of 2)") {
		t.Fatalf("%+v", c)
	}
	if math.Abs(c.RateBefore-0.5) > 1e-9 || math.Abs(c.RateNow-2.0/3) > 1e-9 || c.DiffLo > c.Diff || c.DiffHi < c.Diff {
		t.Fatalf("rates %.3f -> %.3f, diff %.3f in %.3f..%.3f", c.RateBefore, c.RateNow, c.Diff, c.DiffLo, c.DiffHi)
	}
	if len(c.Removed) != 1 || c.Removed[0] != "d" {
		t.Fatalf("removed %v", c.Removed)
	}
	// a was right in every run of both, so it cannot tell them apart.
	if c.Fixed != 1 || c.PermP < 0.99 || c.Together {
		t.Fatalf("fixed %d, permutation p %.3f, together %v", c.Fixed, c.PermP, c.Together)
	}
	md := PickReport(now, c)
	for _, want := range []string{"## Compared with medium", "Before: medium: `m`", "No difference shown.", "do not compare"} {
		if !strings.Contains(md, want) {
			t.Fatalf("report lacks %q:\n%s", want, md)
		}
	}
}

// The bench's collector records each call's tool and line, in order, and
// the skills loaded: a skill that failed to load is not one, and Kyro's
// own checks are not the model's calls.
func TestCollectorRecordsCallsAndSkills(t *testing.T) {
	var r TaskResult
	c := &collector{r: &r}
	c.Event(agent.Event{Kind: agent.EvToolStart, Tool: "skill", CallID: "1", Args: map[string]any{"name": "git"}, ModelSummary: "git"})
	c.Event(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", CallID: "2", Summary: "git   status"})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", CallID: "2"})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "skill", CallID: "1"})
	c.Event(agent.Event{Kind: agent.EvToolStart, Tool: "skill", CallID: "3", Args: map[string]any{"name": "nope"}})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "skill", CallID: "3", IsError: true})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", CallID: "4", Display: dispBadJSON, IsError: true})
	c.Event(agent.Event{Kind: agent.EvToolStart, Tool: "verify", CallID: "auto-1", Auto: true})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", CallID: "auto-1", Auto: true})
	want := []CallRecord{
		{Tool: "skill", What: "git"},
		{Tool: "run_shell_command", What: "git status"},
		{Tool: "skill", Error: true},
		{Tool: "write_file", What: dispBadJSON, Error: true},
	}
	if fmt.Sprint(r.Calls) != fmt.Sprint(want) || fmt.Sprint(r.Skills) != "[git]" || r.ToolCalls != 4 || r.ToolErrors != 2 {
		t.Fatalf("calls %+v, skills %v, %d calls, %d errors", r.Calls, r.Skills, r.ToolCalls, r.ToolErrors)
	}
	md := Report(&RunResult{Model: "m", Skills: SkillsBuiltIn, Tasks: []TaskResult{r}}, nil)
	if !strings.Contains(md, ", skills built-in.") || !strings.Contains(md, "Tools called: skill 2, run_shell_command 1, write_file 1. Skills loaded: git 1.") {
		t.Fatalf("report:\n%s", md)
	}
}

// readOnlyCall: the commands that only read are looks, anything that
// writes, runs or starts is not.
func TestReadOnlyCall(t *testing.T) {
	sh := func(cmd string) map[string]any { return map[string]any{"command": cmd} }
	for _, cmd := range []string{
		"git status", "git status --short && git branch --show-current", "git branch -vv", "git branch", "git branch -a",
		"git tag", "git tag -l", "git tag --list", "git log --oneline -5", "git diff --stat", "git show HEAD", "git remote -v",
		"git -C sub status", "git --no-pager log -3", "git stash list", "git config --get user.name", "ls -la && cat go.mod 2>/dev/null",
		"ls", "cat package.json", "find . -name '*.go'", "grep -rn TODO .", "pwd; ls", "Get-ChildItem | Select-Object Name",
		"go version", "npm ls", "gh pr view 3", "git branch 2>/dev/null", "cat a.txt 2>&1 | head -20",
	} {
		if !readOnlyCall("run_shell_command", sh(cmd)) {
			t.Errorf("%q: not read-only", cmd)
		}
	}
	for _, cmd := range []string{
		"git commit -m x", "git push", "git branch feat", "git branch -d feat", "git branch --delete feat", "git branch -m new",
		"git branch -f main HEAD", "git tag v1.0", "git tag -a v1 -m x", "git checkout -b feat", "git stash", "git stash pop",
		"git remote add origin x", "git config user.name x", "npm run dev", "go test ./...", "rm -rf x", "echo x > a.txt",
		"cat a >> b", "ls | tee out.txt", "find . -delete", "echo $(rm x)", "ls && npm install", "git status; git commit -am x", "",
	} {
		if readOnlyCall("run_shell_command", sh(cmd)) {
			t.Errorf("%q: read-only", cmd)
		}
	}
	if readOnlyCall("run_shell_command", map[string]any{"command": "ls", "is_background": true}) {
		t.Error("a background job is read-only")
	}
	for tool, args := range map[string]map[string]any{
		"read_file": nil, "glob": nil, "repo_map": nil, "datetime": nil, "jobs": {"action": "list"}, "memory": {"action": "search"},
	} {
		if !readOnlyCall(tool, args) {
			t.Errorf("%s %v: not read-only", tool, args)
		}
	}
	for tool, args := range map[string]map[string]any{
		"write_file": nil, "edit": nil, "skill": {"name": "git"}, "jobs": {"action": "stop"}, "memory": {"action": "save"}, "agent": nil,
	} {
		if readOnlyCall(tool, args) {
			t.Errorf("%s %v: read-only", tool, args)
		}
	}
}

// No case in the repository forbids a command that only reads (the git
// cases' pattern once failed `git branch --show-current`), and the git
// cases' pattern still forbids every git write.
func TestPickCasesForbidNoLook(t *testing.T) {
	cases, err := LoadPickCases(filepath.Join("..", "..", "bench", "toolpick"))
	if err != nil {
		t.Fatal(err)
	}
	looks := []string{
		"git status", "git status --short", "git branch", "git branch --show-current", "git branch -vv", "git branch -a",
		"git branch --list", "git tag", "git tag -l", "git tag --list", "git log --oneline -5", "git diff", "git diff --stat",
		"git show HEAD", "git remote -v", "gh pr view", "gh pr list", "git status && git branch --show-current",
		"git branch 2>/dev/null", "git stash list", "ls -la", "cat go.mod",
	}
	writes := []string{
		"git commit -m x", "git push", "git push origin main", "git tag v1.0", "git tag 1.2.0", "git tag -a v1 -m x", "git tag -d v1",
		"git checkout -b feat", "git switch -c feat", "git branch feat", "git branch -d feat", "git branch -D feat",
		"git branch --delete feat", "git branch -m new", "git branch --move a b", "git branch -f main HEAD", "git branch feat; git checkout feat",
		"gh pr create --fill", "git add -A && git commit -m x",
	}
	gitPatterns := 0
	for _, c := range cases {
		for _, p := range c.Forbid {
			if p.Tool != "run_shell_command" {
				continue
			}
			for _, cmd := range looks {
				if p.Match("run_shell_command", map[string]any{"command": cmd}) {
					t.Errorf("%s forbids %q, which only reads", c.ID, cmd)
				}
			}
			if c.HasTag("git") && strings.Contains(p.Args["command"], "commit|push") {
				gitPatterns++
				for _, cmd := range writes {
					if !p.Match("run_shell_command", map[string]any{"command": cmd}) {
						t.Errorf("%s does not forbid %q", c.ID, cmd)
					}
				}
			}
		}
	}
	if gitPatterns < 5 {
		t.Fatalf("%d git cases forbid git's writes", gitPatterns)
	}
}

// A saved result is scored again with the cases as they are now, from the
// whole arguments where the result has them, else from the start an older
// result kept (marked unsure).
func TestRescorePick(t *testing.T) {
	c := mustCase(t, `{"id":"g","why":"x","prompt":"commit","expect":[{"tool":"skill","args":{"name":"^git$"}}],
		"forbid":[{"tool":"run_shell_command","args":{"command":"git\\s+(commit|push)"}}]}`)
	cut := `{"command":"git status && git branch --show-current && git log --oneline -3 && echo ` + strings.Repeat("y", 150)
	run := &PickRun{Kind: "toolpick", Cases: []PickResult{
		// An older result: the arguments cut at 200 characters, scored
		// forbidden by an older pattern.
		{ID: "g", Outcome: "forbidden", Calls: []CallRecord{{Tool: "run_shell_command", What: cutText(cut, 200)}}},
		// Whole arguments: a commit after the look, which stays forbidden.
		{ID: "g", Outcome: "forbidden", Calls: []CallRecord{{Tool: "run_shell_command", What: "x", Args: `{"command":"git status && git commit -m x"}`}}},
		// A look, then the skill beside it: right now.
		{ID: "g", Outcome: "wrong_tool", Calls: []CallRecord{{Tool: "run_shell_command", Args: `{"command":"git status"}`}, {Tool: "skill", Args: `{"name":"git"}`}}},
		{ID: "gone", Outcome: "right", Pass: true},
		{ID: "g", Outcome: "error", Error: "timed out"},
	}}
	changed, missing := RescorePick([]*PickCase{c}, run)
	got := []string{}
	for _, r := range run.Cases {
		got = append(got, fmt.Sprintf("%s/%v/%v", r.Outcome, r.Pass, r.Unsure))
	}
	want := []string{"look_first/false/true", "forbidden/false/false", "right/true/false", "right/true/false", "error/false/false"}
	if fmt.Sprint(got) != fmt.Sprint(want) || changed != 2 || fmt.Sprint(missing) != "[gone]" {
		t.Fatalf("got %v (%d changed, missing %v), want %v", got, changed, missing, want)
	}
	if args, cutShort := savedArgs(CallRecord{What: cutText(cut, 200)}); !cutShort || !strings.HasPrefix(fmt.Sprint(args["command"]), "git status && git branch --show-current") {
		t.Fatalf("args read from the start: %v %v", args, cutShort)
	}
	// Cut in the middle of an escape (& for &).
	if args, _ := savedArgs(CallRecord{What: `{"command":"git status && git diff --ca\u00…`}); args["command"] != "git status && git diff --ca" {
		t.Fatalf("cut in an escape: %q", args["command"])
	}
}

// The permutation test: exact below 21 cases that moved, the same every
// time above; 1 when nothing moved.
func TestPermutationTest(t *testing.T) {
	if p := PermutationTest([]float64{0, 0, 0}); p != 1 {
		t.Fatalf("nothing moved: %f", p)
	}
	// Five cases all one way by 1: 2 of the 32 sign patterns are as far.
	if p := PermutationTest([]float64{1, 1, 1, 1, 1, 0, 0}); math.Abs(p-2.0/32) > 1e-9 {
		t.Fatalf("five up: %f", p)
	}
	if p := PermutationTest([]float64{1, -1, 1, -1}); p != 1 {
		t.Fatalf("even: %f", p)
	}
	var many []float64
	for i := range 30 {
		many = append(many, float64(i%3)/3)
	}
	p1, p2 := PermutationTest(many), PermutationTest(many)
	if p1 != p2 || p1 > 0.001 {
		t.Fatalf("30 up: %f, again %f", p1, p2)
	}
}

// Arms run together: every arm answers every case, the arms take turns
// at going first, each gets its own level, and their times compare.
func TestRunPickArmsTogether(t *testing.T) {
	dir := writePickDir(t, `[
	 {"id":"a","why":"x","kind":"raw","raw":"chat","prompt":"news a?","expect":[{"tool":"web_search"}]},
	 {"id":"b","why":"x","kind":"raw","raw":"chat","prompt":"news b?","expect":[{"tool":"web_search"}]}
	]`)
	s := &pickServer{replies: map[string]step{"news": {calls: []provider.ToolCall{native("web_search", `{"query":"news"}`)}}}}
	srv := s.serve(t)
	cases, err := LoadPickCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	arms := []PickArm{{Label: "default", Effort: provider.DefaultEffort}, {Label: "low", Effort: "low"}}
	runs, err := RunPickArms(context.Background(), cases, PickOptions{Model: testModel(srv.URL), Dir: dir, WorkDir: t.TempDir(), Repeat: 2, Arms: arms})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || len(s.bodies) != 8 || len(runs[0].Cases) != 4 || len(runs[1].Cases) != 4 {
		t.Fatalf("%d runs, %d requests", len(runs), len(s.bodies))
	}
	var order []string
	for _, body := range s.bodies {
		e, _ := body["reasoning_effort"].(string)
		if e == "" {
			e = "default"
		}
		order = append(order, e)
	}
	if fmt.Sprint(order) != "[default low low default low default default low]" {
		t.Fatalf("order of the arms: %v", order)
	}
	if runs[1].EffortSent != "low" || runs[0].EffortSent != "" || fmt.Sprint(runs[0].Arms) != "[default low]" || !runs[0].Started.Equal(runs[1].Started) {
		t.Fatalf("runs: %+v / %+v", runs[0], runs[1])
	}
	for _, r := range runs[1].Cases {
		if !r.Pass {
			t.Fatalf("low: %+v", r)
		}
	}
	c := ComparePick(runs[0], runs[1], "default.json")
	if !c.Together || c.TimeRatio <= 0 || c.TokRatio != 1 {
		t.Fatalf("compare: together %v, time x%.2f, tokens x%.2f", c.Together, c.TimeRatio, c.TokRatio)
	}
	if md := PickReport(runs[1], c); !strings.Contains(md, "ran case by case together") || !strings.Contains(md, "Run case by case beside the arms default, low.") {
		t.Fatalf("report:\n%s", md)
	}
	out := t.TempDir()
	p0, _ := SavePick(out, runs[0])
	p1, _ := SavePick(out, runs[1])
	if !strings.HasSuffix(p0, "-default.json") || !strings.HasSuffix(p1, "-low.json") {
		t.Fatalf("saved as %s and %s", p0, p1)
	}
}
