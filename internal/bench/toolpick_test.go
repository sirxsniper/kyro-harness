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
		{"other args", jobs, reply("", native("jobs", `{"action":"list"}`)), "wrong_tool", false},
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
		if r.Outcome != c.want || r.Pass != (c.want == "right") || r.RightTool != c.right {
			t.Errorf("%s: outcome %s pass %v right tool %v, want %s (right tool %v)", c.name, r.Outcome, r.Pass, r.RightTool, c.want, c.right)
		}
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
	for _, want := range []string{"**Right first pick: 4 of 6 runs (67%", "| wrong_tool | 2 |", "| write | 0 of 2 | wrong_tool 2 | write_file 2 | read_file |", "- **write** (run 1), wrong_tool: `write_file`"} {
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
	md := PickReport(now, c)
	if !strings.Contains(md, "## Compared with medium") || !strings.Contains(md, "Before: medium: `m`") || !strings.Contains(md, "The interval holds 0") {
		t.Fatalf("report:\n%s", md)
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
