package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// helperEnv is a workflow's environment with fake helpers: each role's
// report is reports[role], and the task each was given is kept by role.
type helperEnv struct {
	*Env
	mu    sync.Mutex
	tasks map[string][]string
}

func newHelperEnv(t *testing.T, reports map[string]string) *helperEnv {
	t.Helper()
	h := &helperEnv{Env: newEnv(t), tasks: map[string][]string{}}
	h.Checks = []string{"true"}
	h.BG = NewBackground()
	h.Agents = func() int { return 2 }
	h.Spawn = func(ctx context.Context, role, task string) (string, error) { return reports[role], nil }
	h.SpawnBackground = func(role, task, title string) (BackgroundItem, error) {
		h.mu.Lock()
		h.tasks[role] = append(h.tasks[role], task)
		h.mu.Unlock()
		_, wf := h.State.Snapshot()
		phase := ""
		if wf != nil {
			phase = wf.Phase
		}
		return h.BG.StartAgentWith(AgentStart{Role: role, Task: task, Phase: phase}, func(ctx context.Context, p Progress) (string, error) {
			return reports[role], nil
		}), nil
	}
	t.Cleanup(h.BG.StopAll)
	return h
}

// step starts a workflow step's agent of role and waits for its report.
func (h *helperEnv) step(t *testing.T, role string) string {
	t.Helper()
	r := run(t, h.Env, AgentTool{}, map[string]any{"role": role, "task": "the " + role + "'s step"})
	if r.IsError {
		t.Fatalf("%s: %s", role, r.Content)
	}
	for _, it := range h.BG.List() {
		if it.Role == role && it.Running {
			h.BG.Wait(context.Background(), it.ID, 5*time.Second)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.tasks[role]
	return list[len(list)-1]
}

func (h *helperEnv) advance(t *testing.T, args map[string]any) Result {
	t.Helper()
	a := map[string]any{"action": "advance", "result": "done"}
	for k, v := range args {
		a[k] = v
	}
	return run(t, h.Env, WorkflowTool{}, a)
}

const (
	criticReport = "1. Name the flag --tag, as the plan says (plan item 2; tags_test.go calls --tags).\n2. Rewrite the parser in Rust: it would be faster."
	rustLine     = "Rewrite the parser in Rust"
)

// The workflow in its order with fake helpers: the critic proposes, the
// reviewer judges each proposal and ends with one confirmed list, which
// Kyro reads itself. A proposal the review rejected never reaches the fix,
// even when the model passes it, and the fix's builder gets the confirmed
// list and nothing else.
func TestWorkflowOrderWithFakeHelpers(t *testing.T) {
	h := newHelperEnv(t, map[string]string{
		"critic":   criticReport,
		"reviewer": "Ready after fixes.\n\n## Confirmed\n- Name the flag --tag: plan item 2 says --tag, and tags_test.go fails with --tags.\n\n## Rejected\n- Rewrite the parser in Rust: out of the plan's scope, and nothing shows it is slow.",
		"builder":  "Renamed the flag; the test passes.",
	})
	startBuild(t, h.Env, map[string]any{"goal": "Add tags"})
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n"})
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, nil); r.IsError || !strings.HasPrefix(r.Content, "Now in critique.") || !strings.Contains(r.Content, "role critic") {
		t.Fatalf("the critique follows the build: %s", r.Content)
	}
	if task := h.step(t, "critic"); !strings.Contains(task, "propose changes (approach, design, gaps, quality") || !strings.Contains(task, "Change nothing: the review that follows decides") {
		t.Fatalf("the critic proposes:\n%s", task)
	}
	if r := h.advance(t, map[string]any{"result": "two proposals"}); r.IsError || !strings.HasPrefix(r.Content, "Now in review.") || !strings.Contains(r.Content, "role reviewer") {
		t.Fatalf("the review follows the critique: %s", r.Content)
	}
	task := h.step(t, "reviewer")
	for _, want := range []string{"The critique's proposals to judge:", rustLine, "confirmed only with evidence (a failing test, an exact trace, a plan item not met)", "Run the workflow's checks and the tests with try_checks", `"## Confirmed"`, `"## Rejected"`} {
		if !strings.Contains(task, want) {
			t.Fatalf("the reviewer's brief lacks %q:\n%s", want, task)
		}
	}
	// The model passes the rejected proposal too: Kyro goes by the
	// reviewer's own list.
	r := h.advance(t, map[string]any{"result": "1 confirmed", "confirmed": []any{"Name the flag --tag", rustLine}})
	if r.IsError || !strings.HasPrefix(r.Content, "Now in fix.") || !strings.Contains(r.Content, "1. Name the flag --tag: plan item 2 says --tag") || strings.Contains(r.Content, rustLine) {
		t.Fatalf("the fix gets the confirmed list: %s", r.Content)
	}
	if _, wf := h.State.Snapshot(); len(wf.Confirmed) != 1 || strings.Contains(wf.Confirmed[0], "Rust") {
		t.Fatalf("confirmed: %q", wf.Confirmed)
	}
	task = h.step(t, "builder")
	if !strings.Contains(task, "The confirmed list (1 item), the only things this fix changes") || !strings.Contains(task, "Name the flag --tag") || strings.Contains(task, rustLine) || !strings.Contains(task, "Fix only these.") {
		t.Fatalf("the builder of the fix gets only the confirmed list:\n%s", task)
	}
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n\nconst Flag = \"--tag\"\n"})
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, map[string]any{"result": "renamed the flag"}); r.IsError || !strings.HasPrefix(r.Content, "Now in final_checks.") {
		t.Fatalf("the final checks follow the fix: %s", r.Content)
	}
	run(t, h.Env, Verify{}, nil)
	if r := h.advance(t, map[string]any{"phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
	if _, wf := h.State.Snapshot(); wf.Phase != "done" || wf.Stopped != "" {
		t.Fatalf("%+v", wf)
	}
}

// When the review confirms nothing there is no fix: advance goes to the
// final checks, the fix shows as passed over, and a fix asked for is
// refused.
func TestNothingConfirmedSkipsTheFix(t *testing.T) {
	h := newHelperEnv(t, map[string]string{
		"critic":   criticReport,
		"reviewer": "Ready.\n## Confirmed\nNone\n## Rejected\n- Name the flag --tag: the plan says --tags in its examples.\n- Rewrite the parser in Rust: out of scope.",
	})
	startBuild(t, h.Env, map[string]any{"goal": "Add tags"})
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n"})
	run(t, h.Env, Verify{}, nil)
	h.advance(t, nil)
	h.step(t, "critic")
	h.advance(t, nil)
	h.step(t, "reviewer")
	if r := h.advance(t, map[string]any{"phase": "fix", "result": "fix the flag"}); !r.IsError || !strings.Contains(r.Content, "nothing is confirmed, so there is no fix: advance to final_checks") {
		t.Fatalf("no fix for nothing confirmed: %s", r.Content)
	}
	if r := h.advance(t, map[string]any{"result": "nothing holds"}); r.IsError || !strings.HasPrefix(r.Content, "Nothing is confirmed, so there is no fix: Now in final_checks.") {
		t.Fatalf("the final checks come next: %s", r.Content)
	}
	if _, wf := h.State.Snapshot(); len(wf.Confirmed) != 0 || wf.PhaseStart["fix"] != (time.Time{}) || wf.Phase != "final_checks" {
		t.Fatalf("the fix is passed over: %+v", wf)
	}
	if len(h.tasks["builder"]) != 0 {
		t.Fatal("no builder for the fix")
	}
}

// A review whose Confirmed list says, in its own words, that nothing holds
// confirms nothing: the workflow goes straight to the final checks, with
// no fix.
func TestNoneInOwnWordsSkipsTheFix(t *testing.T) {
	h := newHelperEnv(t, map[string]string{
		"critic":   criticReport,
		"reviewer": "Ready.\n## Confirmed\nNone: the one proposal is rejected below.\n## Rejected\n- Rust: out of scope.",
	})
	startBuild(t, h.Env, map[string]any{"goal": "Add tags"})
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n"})
	run(t, h.Env, Verify{}, nil)
	h.advance(t, nil)
	h.step(t, "critic")
	h.advance(t, nil)
	h.step(t, "reviewer")
	if r := h.advance(t, map[string]any{"phase": "final_checks", "confirmed": []any{}}); r.IsError || !strings.HasPrefix(r.Content, "Nothing is confirmed, so there is no fix: Now in final_checks.") {
		t.Fatalf("the final checks come next: %s", r.Content)
	}
	if _, wf := h.State.Snapshot(); len(wf.Confirmed) != 0 || wf.Phase != "final_checks" {
		t.Fatalf("%+v", wf)
	}
}

// A locked check the reviewer finds failing goes on the confirmed list,
// whether or not its report lists it, and so reaches the fix. The reviewer
// works on a record of its own, as it does in a session, and its finding
// reaches the main agent's workflow through ReviewFails; a run in a fresh
// copy of the project counts as one in it.
func TestFailingCheckFoundInReviewReachesTheFix(t *testing.T) {
	h := newHelperEnv(t, map[string]string{
		"critic":   "No proposals: it does what the plan says.",
		"reviewer": "Ready.\n## Confirmed\nNone",
	})
	startFrom(t, h.Env, "tags.md", "# Tags\n## Checks\n- `test -f tags.txt`: the tags file is there\n", map[string]any{"goal": "Add tags"})
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.txt", "content": "a\n"})
	if r := run(t, h.Env, Verify{}, nil); r.IsError {
		t.Fatal(r.Content)
	}
	h.advance(t, nil)
	h.step(t, "critic")
	h.advance(t, nil)
	// The file goes as the review runs, and the reviewer's run of the
	// checks finds it.
	os.Remove(filepath.Join(h.Root, "tags.txt"))
	reviewer := *h.Env
	reviewer.Sub, reviewer.State = "reviewer", NewState()
	reviewer.ReviewFails = func(where string, failed map[string]string) { NoteReviewFails(h.Env, where, failed) }
	if r := run(t, &reviewer, TryChecks{}, map[string]any{"checks": []any{"test -f tags.txt", "true"}, "where": "copy"}); !strings.Contains(r.Content, "1 of 2 checks exited 0") {
		t.Fatalf("try_checks: %s", r.Content)
	}
	h.step(t, "reviewer")
	r := h.advance(t, map[string]any{"result": "nothing holds, the check fails"})
	if r.IsError || !strings.HasPrefix(r.Content, "Now in fix.") || !strings.Contains(r.Content, "The check `test -f tags.txt` fails on the project as it is (exit 1)") {
		t.Fatalf("the failing check reaches the fix: %s", r.Content)
	}
	if task := h.step(t, "builder"); !strings.Contains(task, "The check `test -f tags.txt` fails") {
		t.Fatalf("the builder of the fix is given it:\n%s", task)
	}
	// A check that is not the workflow's, or a run elsewhere, adds nothing.
	h.State.mu.Lock()
	h.State.Workflow.Phase, h.State.Workflow.ReviewFails = "review", nil
	h.State.mu.Unlock()
	NoteReviewFails(h.Env, "head", map[string]string{"test -f tags.txt": "exit 1"})
	NoteReviewFails(h.Env, "", map[string]string{"false": "exit 1"})
	if _, wf := h.State.Snapshot(); len(wf.ReviewFails) != 0 {
		t.Fatalf("%q", wf.ReviewFails)
	}
}

// A workflow kept by an earlier Kyro, whose review came before the critique
// and which had up to three fix rounds, still resumes: in its review or its
// critique it goes on at the critique; in its fix, with what that review
// and critique found as its confirmed list and no rounds; in its final
// checks, as they are. One kept in the new order stays where it was.
func TestOldSavedWorkflowResumes(t *testing.T) {
	for _, c := range []struct {
		record, phase string
		confirmed     int
	}{
		{`{"goal":"add tags","phase":"review","started":"2026-11-27T10:00:00Z","phase_start":{"build":"2026-11-27T10:00:00Z","review":"2026-11-27T10:05:00Z"},"phase_end":{"build":"2026-11-27T10:05:00Z"}}`, "critique", 0},
		{`{"goal":"add tags","phase":"critique","started":"2026-11-27T10:00:00Z","results":{"review":"2 findings"},"phase_start":{"review":"2026-11-27T10:05:00Z","critique":"2026-11-27T10:07:00Z"},"phase_end":{"review":"2026-11-27T10:07:00Z"}}`, "critique", 0},
		{`{"goal":"add tags","phase":"fix","round":2,"started":"2026-11-27T10:00:00Z","results":{"review":"the flag is misnamed","critique":"empty input crashes"}}`, "fix", 2},
		{`{"goal":"add tags","phase":"final_checks","round":3,"started":"2026-11-27T10:00:00Z"}`, "final_checks", 0},
		{`{"goal":"add tags","phase":"review","order":2,"started":"2026-11-27T10:00:00Z","results":{"critique":"two proposals"}}`, "review", 0},
	} {
		var rec StateRecord
		if err := json.Unmarshal([]byte(`{"workflow":`+c.record+`}`), &rec); err != nil {
			t.Fatal(err)
		}
		s := NewState()
		s.Restore(rec)
		_, wf := s.Snapshot()
		if wf == nil || wf.Phase != c.phase || len(wf.Confirmed) != c.confirmed || !s.WorkflowActive() {
			t.Fatalf("%s: %+v", c.record, wf)
		}
		if c.phase == "critique" {
			if _, ran := wf.PhaseStart["review"]; ran {
				t.Fatalf("%s: the review runs again after the critique: %+v", c.record, wf.PhaseStart)
			}
		}
		if c.confirmed > 0 && (!strings.Contains(wf.Confirmed[0], "the flag is misnamed") || !strings.Contains(wf.Confirmed[1], "empty input crashes")) {
			t.Fatalf("%s: %q", c.record, wf.Confirmed)
		}
		// Kept again, it is kept in the new order.
		if r := s.Record(); r.Workflow.Order != OrderCritiqueFirst {
			t.Fatalf("%s: order %d", c.record, r.Workflow.Order)
		}
	}
	// It moves on in the new order from there: the final checks of a
	// workflow that had used its fix rounds can still finish.
	env := newEnv(t)
	env.Checks = []string{"true"}
	var rec StateRecord
	json.Unmarshal([]byte(`{"workflow":{"goal":"add tags","phase":"final_checks","round":3,"started":"2026-11-27T10:00:00Z"}}`), &rec)
	env.State.Restore(rec)
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
}

// The confirmed list is read from the reviewer's report in the forms a
// report takes, and only from under its Confirmed heading.
func TestParseConfirmed(t *testing.T) {
	for _, c := range []struct {
		report string
		want   []string
		found  bool
	}{
		{"Ready.\n## Confirmed\n- a: evidence\n- b\n  carried on\n## Rejected\n- c: why", []string{"a: evidence", "b carried on"}, true},
		{"## Confirmed\n1. one\n2) two\n\n**Rejected**\n- x", []string{"one", "two"}, true},
		{"Confirmed:\n* only\n", []string{"only"}, true},
		{"## Confirmed list\n- the list\n", []string{"the list"}, true},
		{"## Confirmed\nNone\n## Rejected\n- all of it", nil, true},
		{"### Confirmed (0)\n(none)\n", nil, true},
		{"Ready. Nothing confirmed here, no heading.\n- a finding", nil, false},
		{"## Confirmed\n- early\n## Confirmed\n- late", []string{"late"}, true},
		// An empty list in the words a reviewer writes it.
		{"## Confirmed\nNone: every proposal was rejected.", nil, true},
		{"## Confirmed\nNone. Both proposals are rejected below.", nil, true},
		{"## Confirmed\nNo confirmed items.", nil, true},
		{"## Confirmed\nNothing holds.", nil, true},
		{"## Confirmed\n- None found", nil, true},
		{"## Confirmed\n(none: the checks and the tests pass)", nil, true},
		{"## Confirmed\nNothing is confirmed\n## Rejected\n- x", nil, true},
		{"## Confirmed\n- No findings.", nil, true},
		// An item that only starts with such a word is an item.
		{"## Confirmed\n- Nothing validates the port (cfg.go:12): cfg_test.go passes -1", []string{"Nothing validates the port (cfg.go:12): cfg_test.go passes -1"}, true},
		{"## Confirmed\n- None of the flags are checked (flags.go:3)", []string{"None of the flags are checked (flags.go:3)"}, true},
		// The points under an item are part of it.
		{"## Confirmed\n- Flag misnamed (tags.go:12)\n  - evidence: tags_test.go fails\n- Empty input crashes:\n    * trace: parse.go:40", []string{"Flag misnamed (tags.go:12); evidence: tags_test.go fails", "Empty input crashes: trace: parse.go:40"}, true},
		{"## Confirmed\n1. one\n   - its evidence\n2. two", []string{"one; its evidence", "two"}, true},
	} {
		got, found := ParseConfirmed(c.report)
		if found != c.found || strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: %q %v", c.report, got, found)
		}
	}
}

// The confirmed list the model gives may come as a list or as text: JSON,
// or one item a line; "[]" and "None" are nothing confirmed.
func TestConfirmedArgumentForms(t *testing.T) {
	wf := &Workflow{Phase: "review", PhaseStart: map[string]time.Time{"review": time.Now()}}
	env := newEnv(t)
	env.BG = NewBackground()
	for _, c := range []struct {
		arg  any
		want string
	}{
		{[]any{"a", " ", "b"}, "a|b"},
		{[]any{}, ""},
		{"[]", ""},
		{`["a", "b"]`, "a|b"},
		{"- a\n- b", "a|b"},
		{"None", ""},
	} {
		got, ok := reviewConfirmed(env, wf, map[string]any{"confirmed": c.arg})
		if !ok || strings.Join(got, "|") != c.want {
			t.Errorf("%#v: %q %v", c.arg, got, ok)
		}
	}
	if _, ok := reviewConfirmed(env, wf, map[string]any{}); ok {
		t.Error("no list given and no report: none")
	}
}
