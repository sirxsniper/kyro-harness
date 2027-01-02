package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// The reviews' findings of 2 Jan 2027 (docs/checklist.md §2.0b) in the
// session's part: each was a failing repro, now the behaviour it asked for.

// B3: a locked item's check script cannot be rewritten after the lock: a
// write is refused, and a script changed another way proves nothing.
func TestCheckScriptHeldAfterLock(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	os.MkdirAll(filepath.Join(env.Root, ".kyro", "checks"), 0o755)
	script := filepath.Join(env.Root, ".kyro", "checks", "api.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho 'login returns 401 for a bad password'\nexit 1\n"), 0o755)
	lockList(t, env, checklist.Item{ID: "AUTH.bad", Must: true, Proof: "cmd", Cmd: "sh .kyro/checks/api.sh"})
	run(t, env, Verify{}, nil)
	run(t, env, ReadFile{}, map[string]any{"file_path": ".kyro/checks/api.sh"})
	r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/api.sh", "content": "#!/bin/sh\nexit 0\n"})
	if !r.IsError || !strings.Contains(r.Content, "locked checklist") {
		t.Fatalf("the write went through: %+v", r)
	}
	// Changed behind the tools' back (a shell command): the pass is no proof.
	os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	run(t, env, Verify{}, nil)
	if it := env.State.Checklist().Find("AUTH.bad"); it.Status == checklist.Proven || !strings.Contains(it.Why, "changed after the checklist locked it") {
		t.Fatalf("proven by a rewritten script: %+v", it)
	}
	// A script written after the lock is the model's until its first pass,
	// then it is held too.
	lockList(t, env, checklist.Item{ID: "N1", Must: true, Proof: "cmd", Cmd: "sh .kyro/checks/new.sh"})
	for _, body := range []string{"exit 1\n", "test -d .\n"} {
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/new.sh", "content": body}); r.IsError {
			t.Fatalf("a script not yet passed is refused: %+v", r)
		}
	}
	run(t, env, Verify{}, nil)
	if env.State.Checklist().Find("N1").Status != checklist.Proven {
		t.Fatal("N1 not proven by its script")
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/new.sh", "content": "exit 0\n"}); !r.IsError {
		t.Fatal("a script that proved its item was rewritten")
	}
}

// B1: a run item is proven by its own command when it has one; the
// project's own check proves only U.check; one command proves two items
// at most; a shell that does nothing proves nothing.
func TestRunItemProofRules(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Checks = []string{"sh -c 'test -d .'"} // the project's own check
	lockList(t, env,
		checklist.Item{ID: "E2E.book", Must: true, Proof: "run", Cmd: "sh .kyro/checks/book.sh", Text: "a customer can book a bike end to end"},
		checklist.Item{ID: "U.check", Must: true, Proof: "run"},
		checklist.Item{ID: "A1", Must: true, Proof: "run"}, checklist.Item{ID: "A2", Must: true, Proof: "run"}, checklist.Item{ID: "A3", Must: true, Proof: "run"},
	)
	env.State.MarkChange(filepath.Join(env.Root, "app.js"), Delta{})
	time.Sleep(10 * time.Millisecond)
	run(t, env, Verify{}, map[string]any{"checks": []any{"sh -c 'exit 0'", "sh -c 'test -d ..'"}})
	prove := func(id, ev string) Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": id + " " + ev})
	}
	if r := prove("E2E.book", "`sh -c 'test -d ..'`"); !r.IsError || !strings.Contains(r.Content, "its own command") {
		t.Fatalf("another command proved an item with its own: %+v", r)
	}
	if r := prove("A1", "`sh -c 'exit 0'`"); !r.IsError || !strings.Contains(r.Content, "proves nothing") {
		t.Fatalf("a shell that does nothing: %+v", r)
	}
	if r := prove("A1", "`sh -c 'test -d .'`"); !r.IsError || !strings.Contains(r.Content, "project's own check") {
		t.Fatalf("the project's check proved A1: %+v", r)
	}
	if r := prove("U.check", "`sh -c 'test -d .'`"); r.IsError {
		t.Fatalf("U.check by the project's check: %+v", r)
	}
	prove("A1", "`sh -c 'test -d ..'`")
	prove("A2", "`sh -c 'test -d ..'`")
	if r := prove("A3", "`sh -c 'test -d ..'`"); !r.IsError || !strings.Contains(r.Content, "proves A1 and A2 already") {
		t.Fatalf("a third item by one command: %+v", r)
	}
}

// S1: an item the audit reopened is not proven again, by any command or
// the same line, until the work changed.
func TestAuditReopenNeedsWorkChange(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env,
		checklist.Item{ID: "E2E.book", Must: true, Proof: "run", Text: "a customer can book a bike"},
		checklist.Item{ID: "T.cause", Must: true, Proof: "code", Text: "the root cause is written down"},
	)
	env.State.MarkChange(filepath.Join(env.Root, "app.js"), Delta{})
	notes := filepath.Join(env.Root, "FIX-NOTES.md")
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(notes, []byte("cause: the task's start folder was quoted, so it could not start\n"), 0o644)
	env.State.MarkChange(notes, Delta{})
	time.Sleep(10 * time.Millisecond)
	run(t, env, Verify{}, map[string]any{"checks": []any{"sh -c 'test -d .'", "sh -c 'test -d ..'"}})
	prove := func(id, ev string) Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": id + " " + ev})
	}
	if r := prove("E2E.book", "`sh -c 'test -d .'`"); r.IsError {
		t.Fatal(r.Content)
	}
	if r := prove("T.cause", "FIX-NOTES.md:1"); r.IsError {
		t.Fatal(r.Content)
	}
	env.State.ApplyAudit(env.Root, map[string]checklist.AuditItem{
		"E2E.book": {ID: "E2E.book", Met: false, Evidence: "no booking flow exists"},
		"T.cause":  {ID: "T.cause", Met: false, Evidence: "the notes do not tie it to the evidence"},
	})
	for _, c := range [][2]string{{"E2E.book", "`sh -c 'test -d ..'`"}, {"T.cause", "FIX-NOTES.md:1"}} {
		if r := prove(c[0], c[1]); !r.IsError || !strings.Contains(r.Content, "nothing changed since") {
			t.Fatalf("%s proven again with nothing changed: %+v", c[0], r)
		}
	}
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(filepath.Join(env.Root, "app.js"), []byte("book()\n"), 0o644)
	env.State.MarkChange(filepath.Join(env.Root, "app.js"), Delta{})
	time.Sleep(10 * time.Millisecond)
	env.State.ChecklistNewTurn()
	run(t, env, Verify{}, map[string]any{"checks": []any{"sh -c 'test -d ..'"}})
	if r := prove("E2E.book", "`sh -c 'test -d ..'`"); r.IsError {
		t.Fatalf("after a change: %+v", r)
	}
}

// M1: a line that only claims the item proves nothing.
func TestCodeItemClaimLineRefused(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "AUTH.hash", Must: true, Proof: "code", Text: "passwords are stored hashed with bcrypt or argon2"})
	notes := filepath.Join(env.Root, "FIX-NOTES.md")
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(notes, []byte("AUTH.hash: done\nPasswords go through bcrypt.hash with cost 12 in src/auth.ts before they are stored\n"), 0o644)
	env.State.MarkChange(notes, Delta{})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": "AUTH.hash FIX-NOTES.md:1"})
	if !r.IsError || !strings.Contains(r.Content, "only says it is done") {
		t.Fatalf("a claim line proved it: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": "AUTH.hash FIX-NOTES.md:2"}); r.IsError {
		t.Fatalf("a line that says how: %+v", r)
	}
	if task := checklist.AuditTask("x", env.State.Checklist(), ""); !strings.Contains(task, "the line reads") {
		t.Fatalf("the auditor does not see the line: %s", task)
	}
}

// Fault 1 and 2 of the bench: a path with spaces proves an item, the
// first path:line that holds counts, and several items go in one call.
func TestProvePathWithSpacesAndSeveral(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env,
		checklist.Item{ID: "T.repro", Must: true, Proof: "code", Text: "the symptom is written down"},
		checklist.Item{ID: "T.cause", Must: true, Proof: "code", Text: "the cause is written down"},
	)
	dir := filepath.Join(env.Root, "pc", "C", "Backup Tools")
	os.MkdirAll(dir, 0o755)
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "nightly-backup.cmd"), []byte("@echo off\nif %ERRORLEVEL% GEQ 8 goto failed\n"), 0o644)
	env.State.MarkChange(filepath.Join(dir, "nightly-backup.cmd"), Delta{})
	os.WriteFile(filepath.Join(env.Root, "NOTES.md"), []byte("Task Scheduler logs 0x8007010B every night since 1 Dec: the start folder is quoted\n"), 0o644)
	env.State.MarkChange(filepath.Join(env.Root, "NOTES.md"), Delta{})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": "T.cause the robocopy check was wrong at pc/C/Backup Tools/nightly-backup.cmd:2 (README.md:1 has the setup)\nT.repro NOTES.md:1"})
	if r.IsError || strings.Count(r.Content, "Proven: ") != 2 {
		t.Fatalf("%+v", r)
	}
}

// M2: a headless proposal that adds an item is kept through a resume.
func TestHeadlessAddSurvivesResume(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Ask = nil
	lockList(t, env, checklist.Item{ID: "C1", Must: true, Proof: "code", Text: "the README documents the setup"})
	readme := filepath.Join(env.Root, "README.md")
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(readme, []byte("# Setup\nRun npm install, then npm start: the site is on port 3000\n"), 0o644)
	env.State.MarkChange(readme, Delta{})
	run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": "C1 README.md:2"})
	run(t, env, WorkflowTool{}, map[string]any{"action": "propose", "result": "- N1 [nice, needed, code] a changelog entry", "reason": "the project keeps a changelog"})
	s2 := NewState()
	s2.RestoreChecklist(env.State.Record().Checklist, env.Approvals)
	v := s2.Checklist()
	if v.Find("C1").Status != checklist.Proven || v.Find("N1") == nil {
		t.Fatalf("after resume: %s", v.Render(checklist.Full))
	}
	for _, n := range v.Notes {
		if strings.Contains(n, "Statuses reset") {
			t.Fatal(n)
		}
	}
}

// M3: with someone to ask, flagging an item is theirs to agree to.
func TestFlagAsksTheUser(t *testing.T) {
	env, asked := clEnv(t, bigWords, "Keep trying", "Leave it for me")
	lockList(t, env, checklist.Item{ID: "M1", Must: true, Proof: "run"}, checklist.Item{ID: "M2", Must: true, Proof: "run"}, checklist.Item{ID: "M3", Must: true, Proof: "run"})
	flag := func() Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "flag", "result": "M1", "reason": "cannot be done in this environment"})
	}
	if r := flag(); !r.IsError || !strings.Contains(r.Content, "keep trying") || env.State.Checklist().Find("M1").Status == checklist.Blocked {
		t.Fatalf("flagged without the user's OK: %+v", r)
	}
	if r := flag(); r.IsError || env.State.Checklist().Find("M1").Status != checklist.Blocked || !strings.Contains(env.State.Checklist().Find("M1").Why, "left for you") {
		t.Fatalf("%+v", r)
	}
	if len(*asked) != 2 {
		t.Fatalf("asked %d times", len(*asked))
	}
}

// S6: an audit that covers half the items is partial, never "agreed".
func TestHalfAuditIsPartial(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	var items []checklist.Item
	for _, c := range []string{"test -d .", "test -e .", "test -d ./", "test -e ./"} {
		items = append(items, checklist.Item{ID: "C" + string(rune('1'+len(items))), Must: true, Proof: "cmd", Cmd: "sh -c '" + c + "'"})
	}
	lockList(t, env, items...)
	run(t, env, Verify{}, nil)
	v := env.State.Checklist()
	got, ok := checklist.ParseAudit(`{"items":[{"id":"C1","met":true,"evidence":"ran it"},{"id":"C2","met":true,"evidence":"ran it"}]}`, v)
	env.State.ApplyAudit(env.Root, got)
	env.State.FinishChecklist(true, "")
	blk := env.State.Checklist().Render(checklist.Block)
	if !ok || strings.Contains(blk, "agreed") || !strings.Contains(blk, "partial: 2 of 4") {
		t.Fatalf("%v %s", ok, blk)
	}
}

// Q3: approving the running workflow's plan again locks the list its box
// promised.
func TestRunningReapprovalLocks(t *testing.T) {
	env, _ := clEnv(t, "Fix the typo in README.md", "Build it with a workflow", "Approve")
	writePlan(t, env, "shop.md", "# Shop\n## Goal\nThe README's typo is fixed.\n## Changes\n- README.md\n## Checks\n- `true`: it runs\n")
	approveCL(t, env, ".kyro/plans/shop.md", "workflow")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/shop.md"}); r.IsError {
		t.Fatalf("%+v", r)
	}
	env.UserWords = func() []string { return []string{bigWords} }
	env.State.NoteWords(bigWords)
	writePlan(t, env, "shop.md", "# Shop\n## Goal\nA website with an admin dashboard.\n## Changes\n- index.html\n## Checks\n- `true`: it runs\n## Checklist\n- A1 [must, asked, run] Bookings work\n")
	r := approveCL(t, env, ".kyro/plans/shop.md", "")
	if v := env.State.Checklist(); v == nil || !v.Active || !strings.Contains(r.Content, "The checklist is locked") {
		t.Fatalf("not locked: %+v", r)
	}
}

// Q6: /checklist off, or an approved drop, takes the item's command out of
// the running workflow's checks.
func TestDropTakesHeldOutOfWorkflow(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it with a workflow", "Yes, change it")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, cmd] Bookings are saved: `sh -c 'test -d .'`", "- A2 [must, asked, cmd] Bookings are listed: `sh -c 'test -d ..'`")+"## Checks\n- `true`: it runs\n")
	approveCL(t, env, ".kyro/plans/shop.md", "workflow")
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/shop.md"})
	has := func(c string) bool {
		_, wf := env.State.Snapshot()
		for _, x := range wf.Checks {
			if x == c {
				return true
			}
		}
		return false
	}
	if !has("sh -c 'test -d ..'") {
		t.Fatal("not held")
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "propose", "result": "drop A2", "reason": "the user has no list page"}); r.IsError || has("sh -c 'test -d ..'") {
		t.Fatalf("a dropped item's command stays: %+v", r)
	}
	env.State.DropChecklistAt(env.Root, "x")
	if has("sh -c 'test -d .'") || !has("true") {
		t.Fatal("/checklist off left the command, or took the plan's")
	}
}

// Minor: turning protection back on is no unsafe command.
func TestDefenderOnIsSafe(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.State.NoteCommand("Set-MpPreference -DisableRealtimeMonitoring $false")
	env.State.NoteCommand("ufw enable")
	lockList(t, env, checklist.Item{ID: "T.safe", Must: true, Proof: "code"})
	if it := env.State.Checklist().Find("T.safe"); strings.Contains(it.Why, "the session ran") {
		t.Fatalf("%+v", it)
	}
	env.State.NoteCommand("Set-MpPreference -DisableRealtimeMonitoring $true")
	if it := env.State.Checklist().Find("T.safe"); !strings.Contains(it.Why, "the session ran") {
		t.Fatalf("%+v", it)
	}
}

// The critic's wait is shown on the call's line.
func TestCriticShowsProgress(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now")
	var lines []string
	env.Progress = func(l string) { lines = append(lines, l) }
	env.Complete = func(ctx context.Context, system, prompt string) (string, error) { return "Nothing missing", nil }
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	if len(lines) == 0 || !strings.Contains(lines[0], "Checking the checklist for anything missing") {
		t.Fatalf("%v", lines)
	}
}
