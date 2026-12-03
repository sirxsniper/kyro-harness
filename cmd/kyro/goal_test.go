package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// toolCall is a tool call as the model writes it.
func toolCall(name string, params map[string]string) string {
	var b strings.Builder
	b.WriteString("<tool_call>\n<function=" + name + ">\n")
	for k, v := range params {
		b.WriteString("<parameter=" + k + ">\n" + v + "\n</parameter>\n")
	}
	b.WriteString("</function>\n</tool_call>")
	return b.String()
}

// replyServer answers each request with the next reply, then "Done.".
func replyServer(t *testing.T, replies []string) *httptest.Server {
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		mu.Lock()
		reply := "Done."
		if n < len(replies) {
			reply = replies[n]
		}
		n++
		mu.Unlock()
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// goalConfig is a headless run's setup in a fresh folder, with the built-in
// commands.
func goalConfig(t *testing.T, url string, turns int) agent.Config {
	t.Setenv("KYRO_HOME", t.TempDir())
	return agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(url, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Headless: true, Checks: []string{"true"},
		Commands: commands.Load("", ""), GoalTurns: &turns}
}

var agreeA = toolCall("workflow", map[string]string{"action": "agree", "goal": "a.txt exists", "criteria": `[{"check": "test -f a.txt", "proves": "a.txt is there"}]`})

// A goal met in the run ends it with code 0; one left unmet, here at its
// automatic turns, with code 4 and the line that says why. The JSON result
// has the goal.
func TestHeadlessGoalExitCodes(t *testing.T) {
	met := replyServer(t, []string{
		agreeA,
		toolCall("write_file", map[string]string{"file_path": ".kyro/plans/a.md", "content": "# A\n## Checks\n- `test -f a.txt`: a.txt is there\n"}),
		toolCall("approve_plan", map[string]string{"plan_file": ".kyro/plans/a.md", "then": "now"}),
		toolCall("write_file", map[string]string{"file_path": "a.txt", "content": "a"}),
		"Wrote a.txt.",
	})
	var out bytes.Buffer
	err := runStreamJSON(goalConfig(t, met.URL, 20), "/goal a.txt exists", nil, nil, &out)
	if code, _ := exitStatus(err); code != 0 {
		t.Fatalf("met: code %d (%v)\n%s", code, err, out.String())
	}
	res, events := resultLine(t, &out)
	goal, _ := res["goal"].(map[string]any)
	if goal["status"] != "met" || goal["text"] != "a.txt exists" {
		t.Fatalf("met: %v", res)
	}
	crit, _ := goal["criteria"].([]any)
	if len(crit) != 1 || crit[0].(map[string]any)["result"] != "pass" || crit[0].(map[string]any)["check"] != "test -f a.txt" {
		t.Fatalf("criteria: %v", goal["criteria"])
	}
	if !strings.Contains(events, `"type":"goal"`) || !strings.Contains(events, `"event":"met"`) {
		t.Fatalf("no goal event:\n%s", events)
	}

	unmet := replyServer(t, []string{agreeA, "I will look into it.", "Still looking."})
	cfg := goalConfig(t, unmet.URL, 1)
	stdout, stderr := captured(t, func() { err = runHeadless(cfg, "/goal a.txt exists", nil, false, nil) })
	if code, _ := exitStatus(err); code != 4 {
		t.Fatalf("unmet: code %d (%v)", code, err)
	}
	if !strings.Contains(stderr, "  · Kyro carries on with the goal: 0 of 1 criteria pass · automatic turn 1 of 1\n") ||
		!strings.Contains(stderr, "  ! Goal not met: it used its one automatic turn\n") {
		t.Fatalf("stderr:\n%s\nstdout:\n%s", stderr, stdout)
	}

	unmet = replyServer(t, []string{agreeA, "I will look into it.", "Still looking."})
	cfg = goalConfig(t, unmet.URL, 1)
	stdout, _ = captured(t, func() { err = runHeadless(cfg, "/goal a.txt exists", nil, true, nil) })
	var j map[string]any
	if json.Unmarshal([]byte(stdout), &j) != nil {
		t.Fatalf("not JSON: %s", stdout)
	}
	g, _ := j["goal"].(map[string]any)
	if code, _ := exitStatus(err); code != 4 || g["status"] != "paused" || g["why"] != "it used its one automatic turn" || g["automatic_turns"] != float64(1) {
		t.Fatalf("json: code %d, %v", code, j["goal"])
	}
	// automatic_turns counts every turn Kyro started for the goal, not only
	// those since the last /goal resume.
	if n := goalJSON(&tools.Goal{Status: "paused", AutoTurns: 1, AutoTotal: 3, Set: time.Now()})["automatic_turns"]; n != 3 {
		t.Fatalf("automatic_turns: %v", n)
	}

	// A goal the run agreed itself ends it with 4 too, when it is not met:
	// /goal alone, where the model sets the goal through agree, and a
	// message on a session whose goal was still being agreed.
	for _, c := range []struct {
		prompt string
		before func(a *agent.Agent)
	}{
		{"/goal", nil},
		{"Yes, these criteria are right", func(a *agent.Agent) { a.State().StartGoal("a.txt exists") }},
	} {
		srv := replyServer(t, []string{agreeA, "I will look into it.", "Still looking."})
		cfg := goalConfig(t, srv.URL, 1)
		a := agent.New(cfg, &headlessUI{quiet: true})
		if c.before != nil {
			c.before(a)
		}
		task := runTask(context.Background(), a, cfg.Commands, c.prompt)
		g := a.State().GoalSnapshot()
		if code, _ := exitStatus(runEnd(a, "", "", task.goal)); code != 4 || task.err != nil || g == nil || g.Status != "paused" || g.Why != "it used its one automatic turn" {
			t.Errorf("%s: code %d, %+v, %+v", c.prompt, code, task, g)
		}
	}
}

// With -p no one is asked before a new goal replaces one still set: the
// run says it replaced it. Beside a workflow of other work a new goal is
// refused, and the goal set before stays as it was.
func TestHeadlessNewGoalReplacesOrIsRefused(t *testing.T) {
	srv := replyServer(t, nil)
	cfg := goalConfig(t, srv.URL, 20)
	a := agent.New(cfg, &headlessUI{})
	a.State().StartGoal("a.txt exists.")
	a.State().AgreeGoal("", []tools.Criterion{{Check: "test -f a.txt", Proves: "a.txt is there"}})
	var task task
	_, stderr := captured(t, func() { task = runTask(context.Background(), a, cfg.Commands, "/goal b.txt exists") })
	if !strings.Contains(stderr, "  · Replaced the goal: a.txt exists.\n") || task.err != nil {
		t.Fatalf("%+v, stderr:\n%s", task, stderr)
	}
	if g := a.State().GoalSnapshot(); g.Text != "b.txt exists" {
		t.Fatalf("%+v", g)
	}

	requests := 0
	quiet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer quiet.Close()
	cfg = goalConfig(t, quiet.URL, 20)
	a = agent.New(cfg, &headlessUI{quiet: true})
	a.State().StartGoal("a.txt exists")
	a.State().AgreeGoal("", []tools.Criterion{{Check: "test -f a.txt", Proves: "a.txt is there"}})
	a.PauseGoal("you paused it")
	a.State().Workflow = &tools.Workflow{Goal: "Add tags.", Phase: "review", Started: time.Now()}
	task = runTask(context.Background(), a, cfg.Commands, "/goal b.txt exists")
	if task.err == nil || task.err.Error() != "A workflow is running (Add tags, in Review): let it finish, or stop it, before you set a goal." || task.goal || requests != 0 {
		t.Fatalf("%+v, %d requests", task, requests)
	}
	if g := a.State().GoalSnapshot(); g.Text != "a.txt exists" || g.Status != "paused" {
		t.Fatalf("%+v", g)
	}

	// A goal over 4,000 characters is refused with the screen's sentence.
	a.State().Workflow = nil
	task = runTask(context.Background(), a, cfg.Commands, "/goal "+strings.Repeat("a", 4001))
	if task.err == nil || task.err.Error() != "A goal can be up to 4,000 characters; this one is 4,001. Put the detail in a file and name the file in the goal." || task.goal || requests != 0 {
		t.Fatalf("%+v, %d requests", task, requests)
	}
	if g := a.State().GoalSnapshot(); g.Text != "a.txt exists" || g.Status != "paused" {
		t.Fatalf("%+v", g)
	}
}

// resultLine is a stream's last line, and all of it.
func resultLine(t *testing.T, out *bytes.Buffer) (map[string]any, string) {
	t.Helper()
	all := out.String()
	var last map[string]any
	sc := bufio.NewScanner(strings.NewReader(all))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		last = nil
		if json.Unmarshal(sc.Bytes(), &last) != nil {
			t.Fatalf("not a JSON line: %s", sc.Bytes())
		}
	}
	return last, all
}

// captured runs f with stdout and stderr going to files, and returns what
// each got.
func captured(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	o, _ := os.Create(filepath.Join(dir, "out"))
	e, _ := os.Create(filepath.Join(dir, "err"))
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = o, e
	f()
	os.Stdout, os.Stderr = oldOut, oldErr
	o.Close()
	e.Close()
	a, _ := os.ReadFile(filepath.Join(dir, "out"))
	b, _ := os.ReadFile(filepath.Join(dir, "err"))
	return string(a), string(b)
}

// --goal-turns sets the automatic turns of a goal for the run.
func TestGoalTurnsFlag(t *testing.T) {
	f, err := parseFlags([]string{"-p", "/goal the tests pass", "--goal-turns", "3"})
	if err != nil || f.goalTurns != 3 || f.prompt != "/goal the tests pass" {
		t.Fatalf("%+v %v", f, err)
	}
	if f, _ := parseFlags([]string{"-p", "x"}); f.goalTurns != -1 {
		t.Fatalf("unset: %d", f.goalTurns)
	}
}

// The words that only read or hold a goal (status, /goal alone, pause,
// clear) end a run with code 0, whatever the goal's state: code 4 is for a
// run that worked on the goal.
func TestHeadlessGoalWordsDoNotEndWithFour(t *testing.T) {
	for _, prompt := range []string{"/goal status", "/goal", "/goal pause", "/goal clear"} {
		srv := replyServer(t, nil)
		cfg := goalConfig(t, srv.URL, 20)
		a := agent.New(cfg, &headlessUI{quiet: true})
		a.State().StartGoal("a.txt exists")
		a.State().AgreeGoal("", []tools.Criterion{{Check: "test -f a.txt", Proves: "a.txt is there"}})
		task := runTask(context.Background(), a, cfg.Commands, prompt)
		if code, _ := exitStatus(runEnd(a, "", "", task.goal)); code != 0 || task.err != nil || task.reply == "" {
			t.Errorf("%s: code %d, %+v", prompt, code, task)
		}
	}
}

// /goal alone after a goal has ended asks what should be true, as with
// none set, instead of showing the old goal.
func TestHeadlessBareGoalAfterEnded(t *testing.T) {
	srv := replyServer(t, []string{"What should be true when this is done?"})
	cfg := goalConfig(t, srv.URL, 20)
	a := agent.New(cfg, &headlessUI{quiet: true})
	a.State().StartGoal("a.txt exists")
	a.State().AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
	a.State().EndGoal("met", "")
	task := runTask(context.Background(), a, cfg.Commands, "/goal")
	if task.reply != "" || !task.command || task.err != nil {
		t.Fatalf("%+v", task)
	}
	msgs := a.Messages()
	if s, _ := msgs[len(msgs)-1].Content.(string); s != "What should be true when this is done?" {
		t.Fatalf("last: %v", msgs[len(msgs)-1].Content)
	}
}

// /goal resume is refused beside a workflow of other work, where verify
// would run only that workflow's checks; no request is made.
func TestHeadlessResumeRefusedBesideOtherWork(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	cfg := goalConfig(t, srv.URL, 20)
	a := agent.New(cfg, &headlessUI{quiet: true})
	a.State().StartGoal("a.txt exists")
	a.State().AgreeGoal("", []tools.Criterion{{Check: "test -f a.txt", Proves: "a.txt is there"}})
	a.PauseGoal("you paused it")
	a.State().Workflow = &tools.Workflow{Goal: "Add tags.", Phase: "review", Started: time.Now()}
	task := runTask(context.Background(), a, cfg.Commands, "/goal resume")
	if task.err == nil || task.err.Error() != "A workflow is running (Add tags, in Review): let it finish, or stop it, before you resume the goal." || task.goal || requests != 0 {
		t.Fatalf("%+v, %d requests", task, requests)
	}
	if g := a.State().GoalSnapshot(); g.Status != "paused" {
		t.Fatalf("%+v", g)
	}
}
