package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startFake starts a fake helper in b that runs until release is closed,
// with feed called on its progress first; it returns the helper as it is
// once feed has run.
func startFake(t *testing.T, b *Background, s AgentStart, feed func(p Progress)) BackgroundItem {
	t.Helper()
	release, fed := make(chan struct{}), make(chan struct{})
	it := b.StartAgentWith(s, func(ctx context.Context, p Progress) (string, error) {
		feed(p)
		close(fed)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return "done", nil
	})
	t.Cleanup(func() {
		close(release)
		b.Wait(context.Background(), it.ID, 5*time.Second)
	})
	select {
	case <-fed:
	case <-time.After(5 * time.Second):
		t.Fatal("the fake helper never started")
	}
	got, _ := b.Get(it.ID)
	return got
}

// startedAt moves an item's start back, as if it had been running since t.
func startedAt(b *Background, id int, t time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.find(id).Started = t
}

// inOrder reports whether each of parts comes in s after the one before.
func inOrder(s string, parts ...string) (string, bool) {
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if i < 0 {
			return p, false
		}
		at += i + len(p)
	}
	return "", true
}

// A running helper's jobs output is Kyro's view of its work, in order: its
// task, role, time, tool calls, tokens and what it does now; its own task
// list; its latest actions with their outcomes; the files it changed; its
// last words; and an estimate from its steps, with the basis.
func TestJobsOutputGivesAHelpersProgressAndAnEstimateFromItsSteps(t *testing.T) {
	env := newEnv(t)
	env.BG = NewBackground()
	todos := []Todo{
		{Content: "write the lexer", Status: "completed"},
		{Content: "write the parser", Status: "completed"},
		{Content: "wire it in", Status: "in_progress"},
		{Content: "tests", Status: "pending"},
		{Content: "docs", Status: "pending"},
	}
	brief := "You are a builder.\nBuild the parser from the plan.\nMore detail follows."
	it := startFake(t, env.BG, AgentStart{Role: "builder", Task: brief}, func(p Progress) {
		p.Live(func() (int64, []Todo) { return 41_000, todos })
		p.Wrote("Reading the plan first.", false)
		p.Doing("read_file index.html")
		p.Ended("read index.html, 1240 lines")
		p.Doing("edit style.css")
		p.Ended("edited style.css +12 -3")
		p.Changed("style.css", 12, 3)
		p.Doing("run_shell_command npm test")
		p.Ended("ran npm test: 2 failed")
		p.Changed("style.css", 2, 1)
		p.Changed("index.html", 40, 0)
		p.Wrote("The lexer is ", true)
		p.Wrote("done. The tests fail on the empty input; I will guard the lexer next.", false)
		p.Doing("edit lexer.go")
	})
	startedAt(env.BG, it.ID, time.Now().Add(-10*time.Minute))

	r := run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	if r.IsError {
		t.Fatalf("output: %s", r.Content)
	}
	got := r.Content
	if miss, ok := inOrder(got,
		"Agent 1 (builder · Build the parser from the plan) is running.",
		"Task: Build the parser from the plan\n",
		"Role: builder · 10m so far · 3 tool calls · 41k tokens\n",
		"Now: edit lexer.go\n",
		"Its task list: 2 done, 1 in progress, 5 in all\n  [x] write the lexer\n  [x] write the parser\n  [>] wire it in\n  [ ] tests\n  [ ] docs\n",
		"Latest actions, oldest first:\n- read index.html, 1240 lines\n- edited style.css +12 -3\n- ran npm test: 2 failed\n",
		"Files changed with edit and write_file: style.css +14 -4, index.html +40 -0\n",
		"Last words: done. The tests fail on the empty input; I will guard the lexer next.\n",
		"Estimate: about 15m left (rough: 2 of 5 steps done, 5m a step so far)",
	); !ok {
		t.Fatalf("missing or out of order: %q\n%s", miss, got)
	}
	if strings.Contains(got, "Reading the plan first") || strings.Contains(got, "The lexer is") {
		t.Fatalf("the last words are the latest step's reply, not earlier words or its reasoning:\n%s", got)
	}
	if strings.Contains(got, "Workflow timeline") {
		t.Fatalf("no workflow runs, so no timeline:\n%s", got)
	}

	// Its own task list moves on: the estimate follows the steps.
	todos[2].Status, todos[3].Status = "completed", "in_progress"
	r = run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	if !strings.Contains(r.Content, "Estimate: about 7m left (fair: 3 of 5 steps done, 3m 20s a step so far)") {
		t.Fatalf("after a third step:\n%s", r.Content)
	}

	// While it waits, the model is given the same view.
	r = run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(it.ID), "timeout": float64(1)})
	if !strings.Contains(r.Content, "is still running after") || !strings.Contains(r.Content, "Its task list: 3 done") || !strings.Contains(r.Content, "Estimate: about") {
		t.Fatalf("wait that timed out:\n%s", r.Content)
	}
}

// A step in progress that has been at it a while has less left; with every
// step done, the helper is finishing; only the latest twelve actions are
// kept.
func TestAgentEstimateFromItsSteps(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	it := BackgroundItem{Kind: KindAgent, Role: "builder", Started: now.Add(-12 * time.Minute)}
	todos := []Todo{
		{Content: "a", Status: "completed"},
		{Content: "b", Status: "completed"},
		{Content: "c", Status: "in_progress", Started: now.Add(-2 * time.Minute)},
		{Content: "d", Status: "pending"},
	}
	e := agentEstimate(it, todos, nil, nil, time.Time{}, now)
	if !e.Known || e.Left != 10*time.Minute || e.Sure != "rough" || e.Basis != "2 of 4 steps done, 6m a step so far" {
		t.Fatalf("estimate: %+v", e)
	}
	for i := range todos {
		todos[i].Status = "completed"
	}
	if e := agentEstimate(it, todos, nil, nil, time.Time{}, now); !strings.HasPrefix(e.Text(), "finishing now (all 4 steps of its task list are done") {
		t.Fatalf("all done: %q", e.Text())
	}

	b := NewBackground()
	got := startFake(t, b, AgentStart{Role: "reviewer", Task: "Review it"}, func(p Progress) {
		for i := 1; i <= 15; i++ {
			p.Doing("read_file f")
			p.Ended("read f" + string(rune('a'+i)))
		}
	})
	if len(got.Acts) != maxActs || got.Acts[0] != "read fe" || got.Acts[maxActs-1] != "read fp" {
		t.Fatalf("the latest %d actions: %q", maxActs, got.Acts)
	}
}

// writeFlowLog writes to a session log in dir workflows that each took the
// given time in each phase, phase by phase, one after another.
func writeFlowLog(t *testing.T, dir, name string, start time.Time, took ...map[string]time.Duration) {
	t.Helper()
	os.MkdirAll(dir, 0o700)
	var lines []string
	for _, flow := range took {
		at := start
		rec := &WorkflowRecord{Goal: "earlier work", Started: start, PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
		for _, p := range stepPhases() {
			d, ok := flow[p]
			if !ok {
				continue
			}
			rec.PhaseStart[p], rec.PhaseEnd[p] = at, at.Add(d)
			at = at.Add(d)
			rec.Phase = p
			// Each change of phase writes the state again; the last one counts.
			b, _ := json.Marshal(map[string]any{"t": at, "kind": "state", "data": StateRecord{Workflow: rec}})
			lines = append(lines, string(b))
		}
		rec.Phase = flowEnd()
		rec.PhaseStart[flowEnd()], rec.PhaseEnd[flowEnd()] = at, at
		b, _ := json.Marshal(map[string]any{"t": at, "kind": "state", "data": StateRecord{Workflow: rec}})
		lines = append(lines, `{"t":"2026-12-01T10:00:00Z","kind":"user","msg":{"role":"user","content":"\"kind\":\"state\" in a message"}}`, string(b))
		start = at.Add(time.Hour)
	}
	// Appended: a log written to again goes on.
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

// A helper without a task list is estimated from how long its phase took
// in this project's earlier workflows, as the session logs kept them; the
// same workflow in a copied log counts once, and the workflow running now
// not at all.
func TestAHelperWithoutAListIsEstimatedFromEarlierPhaseTimes(t *testing.T) {
	steps := stepPhases()
	if len(steps) < 3 {
		t.Skip("needs three phases")
	}
	first, mid := steps[0], steps[1]
	env := newEnv(t)
	env.BG = NewBackground()
	env.SessionsDir = filepath.Join(t.TempDir(), "sessions")
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	writeFlowLog(t, env.SessionsDir, "2026-11-20T09-00-00.jsonl", base,
		map[string]time.Duration{first: 20 * time.Minute, mid: 4 * time.Minute},
		map[string]time.Duration{first: 30 * time.Minute, mid: 8 * time.Minute})
	// A copy of that session (a fork) holds the same two workflows.
	b, _ := os.ReadFile(filepath.Join(env.SessionsDir, "2026-11-20T09-00-00.jsonl"))
	os.WriteFile(filepath.Join(env.SessionsDir, "2026-11-21T09-00-00.jsonl"), b, 0o600)

	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "a parser", Phase: mid, Started: now.Add(-30 * time.Minute),
		PhaseStart: map[string]time.Time{first: now.Add(-30 * time.Minute), mid: now.Add(-2 * time.Minute)},
		PhaseEnd:   map[string]time.Time{first: now.Add(-2 * time.Minute)}}
	// The workflow running now is in the logs too, with a phase time of its own.
	writeFlowLog(t, env.SessionsDir, "2026-12-04T09-00-00.jsonl", env.State.Workflow.Started,
		map[string]time.Duration{first: 28 * time.Minute})

	it := startFake(t, env.BG, AgentStart{Role: "reviewer", Task: "Review the change", Phase: mid}, func(p Progress) {
		p.Doing("read_file a.go")
	})
	startedAt(env.BG, it.ID, now.Add(-2*time.Minute))
	r := run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	want := "Estimate: about 4m left (rough: " + phaseWords(mid) + " took 4m to 8m in 2 earlier workflows of this project)"
	if !strings.Contains(r.Content, want) {
		t.Fatalf("want %q in:\n%s", want, r.Content)
	}
	if !strings.Contains(r.Content, "Its task list: none\n") || !strings.Contains(r.Content, "Role: reviewer · phase: "+phaseTitle(mid)) {
		t.Fatalf("view:\n%s", r.Content)
	}
	past := pastPhaseTimes(env.SessionsDir, env.State.Workflow.Started)
	if got := past[first]; len(got) != 2 || got[0] != 20*time.Minute || got[1] != 30*time.Minute {
		t.Fatalf("the first phase's earlier times, each workflow once and not the one running: %v", got)
	}

	// Past the time its phase took before, it says so rather than a
	// figure: an earlier phase time is set against the phase's own time.
	env.State.Workflow.PhaseStart[mid] = now.Add(-9 * time.Minute)
	r = run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	if !strings.Contains(r.Content, "Estimate: longer than expected: the phase has run 9m, and "+phaseWords(mid)+" took 4m to 8m") {
		t.Fatalf("past its time:\n%s", r.Content)
	}
	env.State.Workflow.PhaseStart[mid] = now.Add(-2 * time.Minute)

	// An earlier helper of the same role in the same phase this session
	// comes first.
	done := startFake(t, env.BG, AgentStart{Role: "reviewer", Task: "Review the change", Phase: mid}, func(Progress) {})
	env.BG.mu.Lock()
	d := env.BG.find(done.ID)
	d.Started, d.Ended, d.Running, d.State = now.Add(-20*time.Minute), now.Add(-14*time.Minute), false, "finished"
	env.BG.mu.Unlock()
	startedAt(env.BG, it.ID, now.Add(-2*time.Minute))
	r = run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	if !strings.Contains(r.Content, "Estimate: about 4m left (rough: an earlier reviewer run this session took 6m)") {
		t.Fatalf("from this session:\n%s", r.Content)
	}

	// A log that grows is read on: a workflow that ends later counts too.
	writeFlowLog(t, env.SessionsDir, "2026-11-20T09-00-00.jsonl", base.Add(48*time.Hour),
		map[string]time.Duration{first: 10 * time.Minute, mid: 12 * time.Minute})
	if got := pastPhaseTimes(env.SessionsDir, env.State.Workflow.Started)[mid]; len(got) != 3 || got[2] != 12*time.Minute {
		t.Fatalf("after the log grew: %v", got)
	}

	// With nothing to go by there is no figure, and it says why.
	env.SessionsDir = ""
	other := startFake(t, env.BG, AgentStart{Role: "critic", Task: "Break it", Phase: mid}, func(Progress) {})
	r = run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(other.ID)})
	if !strings.Contains(r.Content, "Estimate: none yet: it keeps no task list, and nothing earlier of the same kind to go by") {
		t.Fatalf("no basis:\n%s", r.Content)
	}
}

// A running workflow's timeline goes through its phases in the workflow's
// own order: each finished phase with its time, a skipped one, the current
// one with its time so far and the helper's estimate, and those left with
// the time they took before; then the total, saying what it leaves out.
func TestWorkflowTimeline(t *testing.T) {
	steps := stepPhases()
	if len(steps) < 4 {
		t.Skip("needs four phases")
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	a, b, c := steps[0], steps[1], steps[2]
	wf := &Workflow{Goal: "Add  tags\nto notes", Phase: c, Started: now.Add(-25 * time.Minute),
		PhaseStart: map[string]time.Time{a: now.Add(-25 * time.Minute), c: now.Add(-3 * time.Minute)},
		PhaseEnd:   map[string]time.Time{a: now.Add(-3 * time.Minute)}}
	past := PhaseTimes{}
	for _, p := range steps[3:] {
		past[p] = []time.Duration{4 * time.Minute, 6 * time.Minute, 5 * time.Minute}
	}
	cur := Estimate{Left: 2 * time.Minute, Known: true, Sure: "rough", Basis: "1 of 3 steps done, 1m a step so far"}
	got := workflowTimeline(wf, past, cur, now)
	parts := []string{
		"Workflow timeline (25m so far): Add tags to notes\n",
		"- " + phaseTitle(a) + ": took 22m\n",
		"- " + phaseTitle(b) + ": skipped\n",
		"- " + phaseTitle(c) + ": now, 3m so far; estimate about 2m left (rough: 1 of 3 steps done, 1m a step so far)\n",
	}
	for _, p := range steps[3:] {
		parts = append(parts, "- "+phaseTitle(p)+": about 5m (fair: it took 4m to 6m in 3 earlier workflows of this project)\n")
	}
	if miss, ok := inOrder(got, parts...); !ok {
		t.Fatalf("missing or out of order: %q\n%s", miss, got)
	}
	total := 2*time.Minute + time.Duration(len(steps[3:]))*5*time.Minute
	if want := "Total: " + about(total) + " left (rough)"; !strings.HasSuffix(got, want) {
		t.Fatalf("want the total %q:\n%s", want, got)
	}

	// A phase left with no earlier time is named; the current phase without
	// a helper's estimate goes by its own earlier times.
	last := steps[len(steps)-1]
	delete(past, last)
	past[c] = []time.Duration{10 * time.Minute}
	got = workflowTimeline(wf, past, Estimate{}, now)
	if !strings.Contains(got, "- "+phaseTitle(c)+": now, 3m so far; estimate about 7m left (rough: "+phaseWords(c)+" took 10m in an earlier workflow of this project)") {
		t.Fatalf("current phase from earlier times:\n%s", got)
	}
	if !strings.Contains(got, "- "+phaseTitle(last)+": no earlier time\n") || !strings.Contains(got, ", not counting "+strings.ToLower(phaseTitle(last))) {
		t.Fatalf("a phase with no earlier time:\n%s", got)
	}

	// With nothing earlier at all, there is no total.
	got = workflowTimeline(wf, PhaseTimes{}, Estimate{}, now)
	if !strings.HasSuffix(got, "Total: none yet: not enough earlier times to go by") {
		t.Fatalf("no earlier times:\n%s", got)
	}

	// The jobs list and a helper's output carry the timeline while the
	// workflow runs, and drop it once it is done.
	env := newEnv(t)
	env.BG = NewBackground()
	real := time.Now()
	env.State.Workflow = &Workflow{Goal: "tags", Phase: a, Started: real.Add(-time.Minute), PhaseStart: map[string]time.Time{a: real.Add(-time.Minute)}, PhaseEnd: map[string]time.Time{}}
	it := startFake(t, env.BG, AgentStart{Role: "builder", Task: "Build it", Phase: a}, func(Progress) {})
	for _, args := range []map[string]any{{"action": "list"}, {"action": "output", "id": float64(it.ID)}} {
		r := run(t, env, JobsTool{}, args)
		if !strings.Contains(r.Content, "Workflow timeline (") || !strings.Contains(r.Content, "- "+phaseTitle(a)+": now, ") {
			t.Fatalf("%v:\n%s", args["action"], r.Content)
		}
	}
	env.State.Workflow.Phase = flowEnd()
	if r := run(t, env, JobsTool{}, map[string]any{"action": "list"}); strings.Contains(r.Content, "Workflow timeline") {
		t.Fatalf("a finished workflow has no timeline:\n%s", r.Content)
	}
}

// The jobs tool tells the model to answer an update or an ETA from the
// view, never from a guess.
func TestJobsDescriptionSaysToAnswerFromTheView(t *testing.T) {
	d := JobsTool{}.Description()
	for _, w := range []string{"output (progress, ETA)", "Asked for an update or ETA, answer from output: done, doing, next, ETA, basis. Never guess."} {
		if !strings.Contains(d, w) {
			t.Errorf("the description lacks %q: %s", w, d)
		}
	}
}

// The last words keep about the end of what was written, on one line, cut
// at a word; the brief's line is the one that says what to do.
func TestLastWordsAndBriefLine(t *testing.T) {
	long := strings.Repeat("word ", 200) + "and\nthen   the end."
	got := lastWords(long, 40)
	if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "and then the end.") || len([]rune(got)) > 41 || strings.Contains(got, "  ") {
		t.Fatalf("last words: %q", got)
	}
	if got := briefLine("You are a reviewer.\n\n## Review this:\n- Check the **parser** change.\n"); got != "Check the parser change" {
		t.Fatalf("brief line: %q", got)
	}
	if got := briefLine("Do it:"); got != "Do it:" {
		t.Fatalf("a brief of one lead-in: %q", got)
	}
}

// Once a helper ends, the reader of its tokens and task list goes, so what
// it holds (the helper's whole conversation) is not kept for the session.
func TestAHelpersLiveReaderGoesWhenItEnds(t *testing.T) {
	b := NewBackground()
	release := make(chan struct{})
	it := b.StartAgentWith(AgentStart{Role: "reviewer", Task: "Review it"}, func(ctx context.Context, p Progress) (string, error) {
		p.Live(func() (int64, []Todo) { return 900, []Todo{{Content: "a", Status: "pending"}} })
		<-release
		return "done", nil
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if n, todos := b.Live(it.ID); n == 900 && len(todos) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the live reader was never set")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	if got, ended, _ := b.Wait(context.Background(), it.ID, 5*time.Second); !ended || got.Running {
		t.Fatal("the helper never ended")
	}
	if n, todos := b.Live(it.ID); n != 0 || todos != nil {
		t.Fatalf("after it ended: %d %v", n, todos)
	}
}

// An estimate with nothing to go by says why in words that fit the helper:
// one without a task list is not said to have no step of it done.
func TestAnEstimateWithNothingToGoBySaysWhy(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	it := BackgroundItem{Kind: KindAgent, Role: "builder", Started: now.Add(-time.Minute)}
	if got := agentEstimate(it, nil, nil, nil, time.Time{}, now).Text(); got != "none yet: it keeps no task list, and nothing earlier of the same kind to go by" {
		t.Fatalf("no task list: %q", got)
	}
	todos := []Todo{{Content: "a", Status: "in_progress"}, {Content: "b", Status: "pending"}}
	if got := agentEstimate(it, todos, nil, nil, time.Time{}, now).Text(); got != "none yet: no step of its task list is done, and nothing earlier of the same kind to go by" {
		t.Fatalf("a list with no step done: %q", got)
	}
}

// While a workflow runs, the jobs list gives its timeline even when no
// helper has started yet.
func TestJobsListGivesTheTimelineWithNoAgents(t *testing.T) {
	p := stepPhases()[0]
	env := newEnv(t)
	env.BG = NewBackground()
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "tags", Phase: p, Started: now.Add(-10 * time.Minute),
		PhaseStart: map[string]time.Time{p: now.Add(-10 * time.Minute)}, PhaseEnd: map[string]time.Time{}}
	r := run(t, env, JobsTool{}, map[string]any{"action": "list"})
	if !strings.HasPrefix(r.Content, "No background jobs or agents this session.\n\nWorkflow timeline (10m so far): tags\n- "+phaseTitle(p)+": now, 10m so far") {
		t.Fatalf("list:\n%s", r.Content)
	}
	env.State.Workflow.Phase = flowEnd()
	if r := run(t, env, JobsTool{}, map[string]any{"action": "list"}); r.Content != "No background jobs or agents this session." {
		t.Fatalf("with the workflow done:\n%s", r.Content)
	}
}

// A helper started late in its phase is estimated from the phase's earlier
// times set against the time the phase has run, not only its own, so its
// estimate and the timeline's line for the phase add up.
func TestAnEarlierPhaseTimeIsSetAgainstThePhasesOwnTime(t *testing.T) {
	p := stepPhases()[0]
	env := newEnv(t)
	env.BG = NewBackground()
	env.SessionsDir = filepath.Join(t.TempDir(), "sessions")
	now := time.Now()
	writeFlowLog(t, env.SessionsDir, "2026-12-01T09-00-00.jsonl", now.Add(-72*time.Hour), map[string]time.Duration{p: 12 * time.Minute})
	env.State.Workflow = &Workflow{Goal: "tags", Phase: p, Started: now.Add(-10 * time.Minute),
		PhaseStart: map[string]time.Time{p: now.Add(-10 * time.Minute)}, PhaseEnd: map[string]time.Time{}}
	it := startFake(t, env.BG, AgentStart{Role: "builder", Task: "Build step two", Phase: p}, func(Progress) {})
	startedAt(env.BG, it.ID, now.Add(-2*time.Minute))
	r := run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(it.ID)})
	basis := "(rough: " + phaseWords(p) + " took 12m in an earlier workflow of this project)"
	for _, want := range []string{
		"Estimate: about 2m left " + basis + "\n",
		"- " + phaseTitle(p) + ": now, 10m so far; estimate about 2m left " + basis + "\n",
	} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("want %q in:\n%s", want, r.Content)
		}
	}
}

// The time a helper waited for its turn and its seat on the model's server
// is not counted as time spent on its steps, nor in the times of earlier
// helpers of the same kind; its view says how long it waited.
func TestTimeWaitingToStartIsNotStepTime(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	it := BackgroundItem{Kind: KindAgent, Role: "builder", Started: now.Add(-7 * time.Minute), Began: now.Add(-time.Minute)}
	todos := []Todo{{Content: "a", Status: "completed"}, {Content: "b", Status: "pending"}, {Content: "c", Status: "pending"}, {Content: "d", Status: "pending"}}
	e := agentEstimate(it, todos, nil, nil, time.Time{}, now)
	if e.Text() != "about 3m left (rough: 1 of 4 steps done, 1m a step so far)" {
		t.Fatalf("estimate: %q", e.Text())
	}
	view := agentView(it, 0, todos, e, now)
	if !strings.Contains(view, "Role: builder · 7m so far · waited 6m to start · 0 tool calls\n") {
		t.Fatalf("view:\n%s", view)
	}
	if view := agentView(BackgroundItem{Kind: KindAgent, Role: "builder", Started: now.Add(-7 * time.Minute)}, 0, nil, Estimate{}, now); strings.Contains(view, "waited") {
		t.Fatalf("a helper with no start recorded is not said to have waited:\n%s", view)
	}
	earlier := BackgroundItem{ID: 9, Kind: KindAgent, Role: "builder", State: "finished",
		Started: now.Add(-30 * time.Minute), Began: now.Add(-25 * time.Minute), Ended: now.Add(-21 * time.Minute)}
	if got := sameKind([]BackgroundItem{earlier}, it); len(got) != 1 || got[0] != 4*time.Minute {
		t.Fatalf("an earlier helper's time: %v", got)
	}

	b := NewBackground()
	got := startFake(t, b, AgentStart{Role: "builder", Task: "Build it"}, func(p Progress) { p.Began() })
	if got.Began.IsZero() || got.Began.Before(got.Started) {
		t.Fatalf("began %v, started %v", got.Began, got.Started)
	}
}

// twoCritics starts two critics in the running workflow's phase, 4m in,
// each with 1 step of its task list done: one of 2 steps, one of 5.
func twoCritics(t *testing.T) (*Env, BackgroundItem, BackgroundItem) {
	t.Helper()
	p := stepPhases()[0]
	env := newEnv(t)
	env.BG = NewBackground()
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "tags", Phase: p, Started: now.Add(-10 * time.Minute),
		PhaseStart: map[string]time.Time{p: now.Add(-10 * time.Minute)}, PhaseEnd: map[string]time.Time{}}
	quick := []Todo{{Content: "a", Status: "completed"}, {Content: "b", Status: "pending"}}
	slow := []Todo{{Content: "a", Status: "completed"}, {Content: "b", Status: "pending"}, {Content: "c", Status: "pending"}, {Content: "d", Status: "pending"}, {Content: "e", Status: "pending"}}
	a := startFake(t, env.BG, AgentStart{Role: "critic", Task: "Attack the parser", Phase: p}, func(pr Progress) { pr.Live(func() (int64, []Todo) { return 0, quick }) })
	b := startFake(t, env.BG, AgentStart{Role: "critic", Task: "Attack the lexer", Phase: p}, func(pr Progress) { pr.Live(func() (int64, []Todo) { return 0, slow }) })
	startedAt(env.BG, a.ID, now.Add(-4*time.Minute))
	startedAt(env.BG, b.ID, now.Add(-4*time.Minute))
	return env, a, b
}

// With two helpers at work in one phase, each one's view and the jobs list
// give the same total: the phase ends with its slower helper.
func TestHelpersInOnePhaseGiveOneTotal(t *testing.T) {
	env, a, b := twoCritics(t)
	for _, args := range []map[string]any{{"action": "output", "id": float64(a.ID)}, {"action": "output", "id": float64(b.ID)}, {"action": "list"}} {
		r := run(t, env, JobsTool{}, args)
		if !strings.Contains(r.Content, "Total: about 16m left (rough)") || !strings.Contains(r.Content, "estimate about 16m left (rough: 1 of 5 steps done, 4m a step so far)") {
			t.Fatalf("%v:\n%s", args, r.Content)
		}
	}
}

// The main agent's jobs list gives each running agent's steps done and
// Kyro's estimate.
func TestJobsListGivesEachAgentsStepsAndEstimate(t *testing.T) {
	env, _, _ := twoCritics(t)
	r := run(t, env, JobsTool{}, map[string]any{"action": "list"})
	for _, want := range []string{
		"agent 1 · running 4m · 0 tool calls · critic · ",
		" · 1 of 2 steps done · about 4m left (rough)\n",
		"agent 2 · running 4m · 0 tool calls · critic · ",
		" · 1 of 5 steps done · about 16m left (rough)\n",
	} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("want %q in:\n%s", want, r.Content)
		}
	}
	if got := (Estimate{Over: true, Basis: "x"}).Short(); got != "longer than expected" {
		t.Fatalf("over: %q", got)
	}
	if got := (Estimate{Basis: "x"}).Short(); got != "no estimate yet" {
		t.Fatalf("none: %q", got)
	}
}

// workflow status ends with the timeline too, so a workflow without helpers
// still has an ETA to read; once it is done there is none.
func TestWorkflowStatusGivesTheTimeline(t *testing.T) {
	p := stepPhases()[0]
	env := newEnv(t)
	env.BG = NewBackground()
	now := time.Now()
	env.State.Workflow = &Workflow{Goal: "tags", Phase: p, Started: now.Add(-10 * time.Minute),
		PhaseStart: map[string]time.Time{p: now.Add(-10 * time.Minute)}, PhaseEnd: map[string]time.Time{}}
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "status"})
	if !strings.Contains(r.Content, "\n\nWorkflow timeline (10m so far): tags\n- "+phaseTitle(p)+": now, 10m so far") {
		t.Fatalf("status:\n%s", r.Content)
	}
	env.State.Workflow.Phase = flowEnd()
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "status"}); strings.Contains(r.Content, "Workflow timeline") {
		t.Fatalf("a finished workflow has no timeline:\n%s", r.Content)
	}
}

// Every phase that hands its work to an agent tells the model to answer an
// update or an ETA from the view, never from a guess.
func TestHandOffSaysToAnswerFromTheView(t *testing.T) {
	if !strings.Contains(handOff, "Asked for an update or an ETA, read jobs output for the agent and answer from it (done, doing, next, the ETA and its basis); never guess.") {
		t.Fatalf("hand-off: %s", handOff)
	}
	if strings.Contains(handOff, "look with jobs and say what the agent is on") {
		t.Fatal("the old words are gone")
	}
}
