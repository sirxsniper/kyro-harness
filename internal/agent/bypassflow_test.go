package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// notesPlan is a small plan whose check holds once notes.txt is written.
const notesPlan = "# Notes\n## Goal\nA notes file.\n## Checks\n- `test -f notes.txt`: the notes file is there\n"

// A workflow from its plan to done asks the user the same in Bypass as in
// Auto: the model's question and the plan box, in that order, and nothing
// else. The plan is the user's approval, under its own name, and no
// approval is kept as Kyro's.
func TestWorkflowAsksTheSameInBypassAsInAuto(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Auto, permission.Full} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("ask_user", map[string]string{"question": "Should the notes be plain text or Markdown?", "header": "Format", "options": `[{"label": "Plain text", "recommended": true}, {"label": "Markdown"}]`}),
			call("write_file", map[string]string{"file_path": ".kyro/plans/notes.md", "content": notesPlan}),
			call("approve_plan", map[string]string{"plan_file": ".kyro/plans/notes.md", "then": "workflow"}),
			call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/notes.md"}),
			call("write_file", map[string]string{"file_path": "notes.txt", "content": "first note"}),
			call("verify", map[string]string{}),
			call("workflow", map[string]string{"action": "advance", "result": "notes.txt written; its check passes"}),
			call("workflow", map[string]string{"action": "advance", "result": "No proposals: the file is there as the plan says."}),
			call("workflow", map[string]string{"action": "advance", "result": "Nothing holds.", "confirmed": "[]"}),
			call("verify", map[string]string{}),
			call("workflow", map[string]string{"action": "advance", "phase": "done"}),
			"Done: notes.txt is written, plain text.",
		}, &seen)
		ui := &decisionUI{answers: map[string]string{"Format": "Plain text", "Plan": "Build it with a workflow"}}
		a, root := newTestAgent(t, srv.URL, mode, ui, false)
		approvals := filepath.Join(t.TempDir(), "approvals.json")
		a.env.Approvals = tools.NewApprovals(approvals)
		if err := a.Run(context.Background(), "write a notes file, with a workflow"); err != nil {
			t.Fatal(err)
		}
		a.bg.StopAll()
		srv.Close()
		var headers []string
		for _, q := range ui.questions {
			headers = append(headers, q.Header)
		}
		if strings.Join(headers, ",") != "Format,Plan" || len(ui.asked) != 0 {
			t.Fatalf("%v: asked %q, permissions %+v", mode, headers, ui.asked)
		}
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, "The user answered: Plain text") {
			t.Fatalf("%v: ask_user: %q", mode, got)
		}
		if got := fmt.Sprint(last(seen[3]).Content); !strings.Contains(got, "The user approved .kyro/plans/notes.md") || !strings.Contains(got, "They chose: build it with a workflow.") {
			t.Fatalf("%v: approve_plan: %q", mode, got)
		}
		_, wf := a.State().Snapshot()
		if wf == nil || wf.Phase != "done" || wf.Stopped != "" {
			t.Fatalf("%v: the workflow reaches done: %+v", mode, wf)
		}
		plan := filepath.Join(root, ".kyro", "plans", "notes.md")
		if !a.env.Approvals.Approved(plan) {
			t.Fatalf("%v: the user's approval", mode)
		}
		if b, _ := os.ReadFile(approvals); strings.Contains(string(b), "bypass") {
			t.Fatalf("%v: an approval kept as Kyro's: %s", mode, b)
		}
	}
}

// In a turn Kyro starts itself, for work that ended, a change of the
// workflow's checks is put to the user in Bypass as in Auto.
func TestChecksChangeInKyrosOwnTurnAsksInBypass(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Auto, permission.Full} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			"Going on.",
			call("workflow", map[string]string{"action": "checks", "checks": `["test 1 = 1"]`, "reason": "the check has a typo"}),
			"Asked.",
		}, &seen)
		ui := &decisionUI{answers: map[string]string{"Checks": "Change them"}}
		a, root := newTestAgent(t, srv.URL, mode, ui, false)
		plan := filepath.Join(root, tools.PlansDir, "x.md")
		os.MkdirAll(filepath.Dir(plan), 0o755)
		if err := os.WriteFile(plan, []byte("# X\n## Checks\n- `true`: it runs\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.env.Approvals.Record(plan)
		if r := (tools.WorkflowTool{}).Run(context.Background(), a.env, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
			t.Fatal(r.Content)
		}
		if err := a.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		job := a.bg.StartAgentWith(tools.AgentStart{Role: "explorer", Task: "look"}, func(ctx context.Context, p tools.Progress) (string, error) { return "found it", nil })
		a.bg.Wait(context.Background(), job.ID, 5*time.Second)
		if err := a.Continue(context.Background()); err != nil {
			t.Fatal(err)
		}
		a.bg.StopAll()
		srv.Close()
		if len(ui.questions) != 1 || ui.questions[0].Header != "Checks" {
			t.Fatalf("%v: asked %+v", mode, ui.questions)
		}
		if got := fmt.Sprint(last(seen[2]).Content); !strings.Contains(got, "The user approved the new checks") {
			t.Fatalf("%v: the model is told %q", mode, got)
		}
	}
}

// legacyApprovals writes an approvals file as an earlier version kept a
// plan Kyro approved in Bypass: under a key of its own, never the user's.
func legacyApprovals(t *testing.T, plan string) string {
	t.Helper()
	b, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	file := filepath.Join(t.TempDir(), "approvals.json")
	j, _ := json.Marshal(map[string]string{"bypass:" + plan: hex.EncodeToString(sum[:])})
	if err := os.WriteFile(file, j, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// A plan an earlier version approved in Bypass in the user's place is not
// an approval, in any mode: a workflow does not start from it, and
// approve_plan asks the user, in Bypass as in Auto.
func TestKyrosOldApprovalNeverCounts(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Auto, permission.Full} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/x.md"}),
			call("approve_plan", map[string]string{"plan_file": ".kyro/plans/x.md", "then": "workflow"}),
			call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/x.md"}),
			"Started.",
		}, &seen)
		ui := &decisionUI{answers: map[string]string{"Plan": "Build it with a workflow"}}
		a, _ := newTestAgent(t, srv.URL, mode, ui, false)
		plan := writeAgentPlan(t, a, "x.md")
		a.env.Approvals = tools.NewApprovals(legacyApprovals(t, plan))
		if a.env.Approvals.Approved(plan) {
			t.Fatalf("%v: Kyro's old approval counts", mode)
		}
		if err := a.Run(context.Background(), "build x"); err != nil {
			t.Fatal(err)
		}
		a.bg.StopAll()
		srv.Close()
		if got := fmt.Sprint(last(seen[1]).Content); !strings.Contains(got, "is not approved as it is now") {
			t.Fatalf("%v: the start: %q", mode, got)
		}
		if len(ui.questions) != 1 || ui.questions[0].Header != "Plan" || !a.env.Approvals.Approved(plan) {
			t.Fatalf("%v: the user is asked: %+v", mode, ui.questions)
		}
		if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
			t.Fatalf("%v: the workflow starts once the user approved: %+v", mode, wf)
		}
	}
}

// Kyro's own settings files are still asked about in Bypass, and its
// sign-ins and keys are never read unasked; headless runs refuse both.
func TestKyroFilesStillAskInBypass(t *testing.T) {
	for _, headless := range []bool{false, true} {
		ui := &recUI{answers: []PermissionAnswer{{Allow: false}, {Allow: false}}}
		a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, headless)
		home := t.TempDir()
		a.checker.Home, a.checker.KyroHome = home, filepath.Join(home, ".kyro")
		os.MkdirAll(filepath.Join(home, ".kyro", "signin"), 0o700)
		os.WriteFile(filepath.Join(home, ".kyro", "signin", "kyro.json"), []byte(`{"refresh_token":"kyro_rt_x"}`), 0o600)
		wrote, _ := callTool(t, a, ui, "write_file", map[string]any{"file_path": ".kyro/settings.json", "content": "{}\n"})
		read, _ := callTool(t, a, ui, "read_file", map[string]any{"file_path": filepath.Join(home, ".kyro", "signin", "kyro.json")})
		if _, err := os.Stat(filepath.Join(root, ".kyro", "settings.json")); err == nil {
			t.Fatal("written without the user's yes")
		}
		if strings.Contains(read, "kyro_rt_x") {
			t.Fatalf("headless %v: the sign-in was read: %q", headless, read)
		}
		if headless {
			if len(ui.asked) != 0 || !strings.HasPrefix(wrote, "Not run:") || !strings.HasPrefix(read, "Not run: this reads Kyro's own sign-ins or keys: asked every time") {
				t.Fatalf("headless refuses: asked %+v, %q, %q", ui.asked, wrote, read)
			}
			continue
		}
		if len(ui.asked) != 2 || ui.asked[0].Tool != "write_file" || ui.asked[1].Verdict.Category != permission.CatKyroSecret {
			t.Fatalf("asked %+v", ui.asked)
		}
		if a.UnaskedCalls() != 0 {
			t.Fatalf("asked calls are not unasked: %d", a.UnaskedCalls())
		}
	}
}

// A command that reads a folder holding Kyro's sign-ins (the home folder)
// or a wildcard that can match them is refused in a headless run, in
// Bypass too: no one is asked, and nothing runs.
func TestKyroSecretHoldersRefusedHeadless(t *testing.T) {
	for _, cmd := range []string{"grep -r kyro_rt_ ~ > ran", "cat ~/.kyro/*.json > ran"} {
		ui := &recUI{}
		a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, true)
		home := t.TempDir()
		a.checker.Home, a.checker.KyroHome = home, filepath.Join(home, ".kyro")
		got, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": cmd})
		if len(ui.asked) != 0 || !strings.HasPrefix(got, "Not run: this reads Kyro's own sign-ins or keys: asked every time") {
			t.Fatalf("%s: asked %+v, %q", cmd, ui.asked, got)
		}
		if _, err := os.Stat(filepath.Join(root, "ran")); err == nil {
			t.Fatalf("%s ran", cmd)
		}
	}
}

// try_checks with a folder outside the scratch folder is refused outright
// with the tool's own answer, in every mode: no one is asked, and nothing
// runs.
func TestTryChecksOutsideScratchIsRefusedOutright(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Ask, permission.Auto, permission.Full} {
		ui := &recUI{answers: []PermissionAnswer{{Allow: true}}}
		a, _ := newTestAgent(t, "http://127.0.0.1:1", mode, ui, false)
		got, ev := callTool(t, a, ui, "try_checks", map[string]any{"checks": []any{"touch ran"}, "where": "/tmp/other"})
		if len(ui.asked) != 0 || got != permission.TryWhereRefusal("/tmp/other") || !ev.IsError || ev.Kind != EvToolEnd {
			t.Fatalf("%v: asked %+v, %q, %+v", mode, ui.asked, got, ev)
		}
	}
}

// Kyro's own settings files are asked about in Bypass: the owner's
// protection holds in every mode.
func TestKyroSettingsStillAskInBypass(t *testing.T) {
	ui := &recUI{}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, false)
	got, _ := callTool(t, a, ui, "write_file", map[string]any{"file_path": ".kyro/settings.json", "content": "{}\n"})
	if len(ui.asked) != 1 || ui.asked[0].Tool != "write_file" {
		t.Fatalf("asked %+v, the model is told %q", ui.asked, got)
	}
	if _, err := os.Stat(filepath.Join(root, ".kyro", "settings.json")); err == nil {
		t.Fatal("written without the user's yes")
	}
}

// A second workflow in one session counts its tokens from its own start:
// zero when it starts, whatever the first one used.
func TestSecondWorkflowTokensStartAtZero(t *testing.T) {
	var seen [][]provider.Message
	start := func(name string) string {
		return call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/" + name})
	}
	srv := fakeQwen(t, []string{start("one.md"), "Started.", call("workflow", map[string]string{"action": "stop", "reason": "the user asked"}), start("two.md"), "Started."}, &seen)
	defer srv.Close()
	ui := &tokensAtStart{decisionUI: &decisionUI{}}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	ui.a = a
	for _, name := range []string{"one.md", "two.md"} {
		p := filepath.Join(a.cfg.Root, tools.PlansDir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("# "+name+"\n## Checks\n- `true`: it runs\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.env.Approvals.Record(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Run(context.Background(), "build one"); err != nil {
		t.Fatal(err)
	}
	if a.WorkflowTokens() == 0 {
		t.Fatal("the first workflow used tokens")
	}
	if err := a.Run(context.Background(), "stop it and build two"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	_, wf := a.State().Snapshot()
	if wf == nil || wf.PlanFile != ".kyro/plans/two.md" || wf.Phase != "build" {
		t.Fatalf("the second workflow runs: %+v", wf)
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.atStart) != 2 || ui.atStart[0] != 0 || ui.atStart[1] != 0 {
		t.Fatalf("each workflow starts at zero tokens: %v", ui.atStart)
	}
	if a.WorkflowTokens() >= a.SessionTokens() {
		t.Fatalf("the second counts only its own: %d of %d", a.WorkflowTokens(), a.SessionTokens())
	}
}

// tokensAtStart notes the workflow's tokens as each workflow start ends.
type tokensAtStart struct {
	*decisionUI
	a       *Agent
	mu      sync.Mutex
	atStart []int64
}

func (u *tokensAtStart) Event(e Event) {
	if e.Kind == EvToolEnd && e.Tool == "workflow" && strings.HasPrefix(e.Display, "build · ") {
		u.mu.Lock()
		u.atStart = append(u.atStart, u.a.WorkflowTokens())
		u.mu.Unlock()
	}
	u.decisionUI.Event(e)
}

// toolEnds are the EvToolEnd events of the model's calls ui saw (not the
// checks Kyro runs itself after a turn).
func toolEnds(ui *recUI) []Event {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []Event
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && !e.Auto {
			out = append(out, e)
		}
	}
	return out
}

// Each call carries the danger flags its permission check found, in their
// order, on its start and end events and in the session log, the same in
// Ask, Auto and Bypass; only Bypass marks the calls Auto would have asked
// about as unasked, and counts them for the session.
func TestDangerFlagsOnEveryCall(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Ask, permission.Auto, permission.Full} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("run_shell_command", map[string]string{"command": "rm -rf build && false && git push origin main"}) + "\n" +
				call("run_shell_command", map[string]string{"command": "false && kill -TERM 999999"}) + "\n" +
				call("write_file", map[string]string{"file_path": "x.txt", "content": "x"}),
			"Done.",
		}, &seen)
		ui := &recUI{answers: []PermissionAnswer{{Allow: true}, {Allow: true}, {Allow: true}}}
		a, root := newTestAgent(t, srv.URL, mode, ui, false)
		os.MkdirAll(filepath.Join(root, "build"), 0o755)
		log, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.SetLog(log)
		if err := a.Run(context.Background(), "clean up"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		log.Close()
		want := map[string]string{"rm -rf build && false && git push origin main": "delete,leave", "false && kill -TERM 999999": "stop", "x.txt": ""}
		ends := toolEnds(ui)
		if len(ends) != 3 {
			t.Fatalf("%v: %d calls", mode, len(ends))
		}
		for _, e := range ends {
			if got := strings.Join(e.Flags, ","); got != want[e.Summary] {
				t.Errorf("%v: %s: flags %q, want %q", mode, e.Summary, got, want[e.Summary])
			}
			if unasked := mode == permission.Full && want[e.Summary] != ""; e.Unasked != unasked {
				t.Errorf("%v: %s: unasked %v", mode, e.Summary, e.Unasked)
			}
		}
		if n := a.UnaskedCalls(); mode == permission.Full && n != 2 || mode != permission.Full && n != 0 {
			t.Errorf("%v: %d unasked", mode, n)
		}
		marks := a.CallMarks()
		var calls []provider.ToolCall
		for _, m := range a.Messages() {
			calls = append(calls, m.ToolCalls...)
		}
		if len(marks) != 2 || len(calls) != 3 {
			t.Fatalf("%v: marks %+v", mode, marks)
		}
		if mk := marks[calls[0].ID]; strings.Join(mk.Flags, ",") != "delete,leave" || mk.Unasked != (mode == permission.Full) {
			t.Errorf("%v: the session log keeps %+v", mode, mk)
		}
	}
}

// A changing call in a reply that ends on a question is a tool prompt:
// Bypass skips it, and the call counts as unasked.
func TestQuestionInTheReplyRunsUnaskedInBypass(t *testing.T) {
	srv := fakeQwen(t, []string{"I can write x.txt now. **Shall I?**\n" + call("write_file", map[string]string{"file_path": "x.txt", "content": "x"}), "Done."}, &[][]provider.Message{})
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	if err := a.Run(context.Background(), "make x, and ask me if anything is unclear"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err != nil || len(ui.asked) != 0 {
		t.Fatalf("written unasked: %v, asked %+v", err, ui.asked)
	}
	if ends := toolEnds(ui); len(ends) != 1 || !ends[0].Unasked || len(ends[0].Flags) != 0 {
		t.Fatalf("%+v", ends)
	}
	if a.UnaskedCalls() != 1 {
		t.Fatalf("%d unasked", a.UnaskedCalls())
	}
}

// A helper's calls carry their flags and their unasked mark into its steps,
// and count for the session.
func TestHelperCallsCarryTheirFlags(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "explorer", "task": "find where the branch goes"}),
		call("run_shell_command", map[string]string{"command": "false && git push origin main"}),
		"It goes to origin.",
		"Done.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	a.SetSubagents(1)
	os.MkdirAll(filepath.Join(root, "build"), 0o755)
	if err := a.Run(context.Background(), "clean up"); err != nil {
		t.Fatal(err)
	}
	a.bg.StopAll()
	runs := a.Runs()
	if len(runs) != 1 {
		t.Fatalf("runs %+v: %v", runs, seen)
	}
	steps := a.RunSteps(runs[0].ID)
	if len(steps) != 1 || strings.Join(steps[0].Flags, ",") != "leave" || !steps[0].Unasked {
		t.Fatalf("steps %+v", steps)
	}
	if a.UnaskedCalls() != 1 {
		t.Fatalf("%d unasked", a.UnaskedCalls())
	}
}

// A helper's calls are not the conversation's: one that shares an id with
// a call of the conversation leaves that call's marks as they are, here
// none, and the conversation's own marked call keeps its chips.
func TestHelperCallSharingAnIDLeavesTheMainCallUnmarked(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(l)
	t.Cleanup(l.Close)
	l.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c0"})
	l.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c0", "sub": "builder", "flags": []string{"delete"}, "unasked": true})
	l.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c1", "flags": []string{"leave"}, "unasked": true})
	l.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c1", "sub": "builder"})
	marks := a.CallMarks()
	if _, ok := marks["c0"]; ok || len(marks) != 1 || strings.Join(marks["c1"].Flags, ",") != "leave" || !marks["c1"].Unasked {
		t.Fatalf("marks %+v", marks)
	}
}
