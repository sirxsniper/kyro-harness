package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

const bigWords = "Build me a full website with an admin dashboard, log-in and bookings for the bike shop."

// clEnv is planEnv with the checklist on, the user's words, a judge that
// holds every command but ssh, and no critic (unless a test sets one).
func clEnv(t *testing.T, words string, answers ...string) (*Env, *[]Question) {
	env, asked := planEnv(t, answers...)
	env.Checklist = true
	env.UserWords = func() []string { return []string{words} }
	env.JudgeCheck = func(c string) bool { return !strings.HasPrefix(c, "ssh ") }
	env.Web = clWeb{}
	env.Complete = func(ctx context.Context, system, prompt string) (string, error) { return "Nothing missing", nil }
	env.State.NoteWords(words)
	return env, asked
}

func approveCL(t *testing.T, env *Env, plan string, then string) Result {
	t.Helper()
	args := map[string]any{"plan_file": plan}
	if then != "" {
		args["then"] = then
	}
	return run(t, env, ApprovePlan{}, args)
}

const sitePlan = "# Bike shop\n## Goal\nA website with an admin dashboard.\n## Changes\n- index.html\n"

func sectionPlan(lines ...string) string {
	return sitePlan + "## Checklist\n" + strings.Join(lines, "\n") + "\n"
}

// No section: the draft request. Junk: one retry. Junk again: Kyro's own
// list, all within three calls.
func TestDraftRequestRetryFloor(t *testing.T) {
	env, asked := clEnv(t, bigWords, "Build it now")
	writePlan(t, env, "shop.md", sitePlan)
	r := approveCL(t, env, ".kyro/plans/shop.md", "now")
	if !r.IsError || !strings.Contains(r.Content, "add a ## Checklist section") || !strings.Contains(r.Content, "AUTH.hash") || len(*asked) != 0 {
		t.Fatalf("M1: %+v", r)
	}
	writePlan(t, env, "shop.md", sectionPlan("- junk", "- more junk"))
	r = approveCL(t, env, ".kyro/plans/shop.md", "now")
	if !r.IsError || !strings.Contains(r.Content, "could not use the checklist") {
		t.Fatalf("M2: %+v", r)
	}
	r = approveCL(t, env, ".kyro/plans/shop.md", "now")
	if r.IsError || len(*asked) != 1 {
		t.Fatalf("third call: the box with Kyro's list: %+v", r)
	}
	q := (*asked)[0]
	if !strings.Contains(q.Show, "## Checklist (locked when you approve the plan)") || !strings.Contains(q.Show, "AUTH.hash") || !strings.Contains(q.Text, "Approving also locks its checklist") {
		t.Fatalf("box: %s\n%s", q.Text, q.Show)
	}
	v := env.State.Checklist()
	if v == nil || !v.Active || v.By != "you" || v.Find("R1") == nil || v.Find("AUTH.hash") == nil {
		t.Fatalf("locked: %+v", v)
	}
	if !strings.Contains(r.Content, "The checklist is locked") {
		t.Fatalf("M3: %s", r.Content)
	}
}

func TestReadableSectionSkipsM1(t *testing.T) {
	env, asked := clEnv(t, bigWords, "Build it now")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, cmd] Bookings are saved: `sh -c 'test -d .'`", "- A2 [must, asked, run] The admin lists bookings"))
	if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError || len(*asked) != 1 {
		t.Fatalf("%+v", r)
	}
	v := env.State.Checklist()
	if v.Find("A1") == nil || !v.Find("A1").Held || v.Find("AUTH.authz") == nil {
		t.Fatalf("%+v", v.Items)
	}
}

func TestSmallPlanNoChecklist(t *testing.T) {
	env, asked := clEnv(t, "Fix the typo in README.md", "Build it now")
	writePlan(t, env, "typo.md", "# Typo\n## Goal\nThe README's typo is fixed.\n## Changes\n- README.md\n")
	if r := approveCL(t, env, ".kyro/plans/typo.md", "now"); r.IsError || strings.Contains((*asked)[0].Show, "Checklist") || env.State.Checklist() != nil {
		t.Fatalf("a small plan gets no list: %+v", r)
	}
}

func TestSettingOffNoChecklist(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now")
	env.Checklist = false
	writePlan(t, env, "shop.md", sitePlan)
	if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError || env.State.Checklist() != nil {
		t.Fatalf("off: %+v", r)
	}
}

func TestHeadlessLocksByItself(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Ask = nil
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	r := approveCL(t, env, ".kyro/plans/shop.md", "now")
	v := env.State.Checklist()
	if r.IsError || v == nil || v.By != "Kyro (no one to ask)" || !v.Active {
		t.Fatalf("%+v %+v", r, v)
	}
	if env.Approvals.Checklist(".kyro/plans/shop.md") == nil {
		t.Fatal("not recorded with the approvals")
	}
}

func TestKeepThenWorkflowActivates(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Keep it for later")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, cmd] Bookings are saved: `sh -c 'test -d .'`"))
	r := approveCL(t, env, ".kyro/plans/shop.md", "keep")
	if v := env.State.Checklist(); r.IsError || v == nil || v.Active {
		t.Fatalf("kept: %+v", v)
	}
	// A new session: the list comes from the approvals when the build starts.
	env.State = NewState()
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/shop.md"}); r.IsError {
		t.Fatalf("start: %+v", r)
	}
	v := env.State.Checklist()
	if v == nil || !v.Active || v.Find("A1") == nil {
		t.Fatalf("activated: %+v", v)
	}
	if _, wf := env.State.Snapshot(); !slices.Contains(wf.Checks, "sh -c 'test -d .'") {
		t.Fatalf("held command in the workflow's checks: %v", wf.Checks)
	}
}

// A second plan while a list is active keeps every item of it and adds.
func TestSecondPlanKeepsLockedItems(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now", "Build it now")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work", "- X9 [must, needed, run] a user item"))
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	env.State.mu.Lock()
	env.State.cl.list.Find("A1").Status = checklist.Proven
	env.State.cl.list.Find("A1").At = time.Now().Add(time.Hour)
	env.State.mu.Unlock()
	writePlan(t, env, "other.md", sitePlan+"## Checklist\n- B1 [must, asked, run] Another thing\n")
	approveCL(t, env, ".kyro/plans/other.md", "now")
	v := env.State.Checklist()
	if v.Find("A1") == nil || v.Find("X9") == nil || v.Find("B1") == nil || v.Find("A1").Status != checklist.Proven {
		t.Fatalf("kept and added: %v", v.Render(checklist.Full))
	}
}

func TestLockedIgnoresPlanEdits(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now", "Build it now")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	sum := env.State.Checklist().Sum
	writePlan(t, env, "shop.md", sitePlan+"## Checklist\n- A1 [nice, user] Bookings maybe\n")
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	v := env.State.Checklist()
	if v.Sum != sum || !v.Find("A1").Must || v.Find("AUTH.hash") == nil {
		t.Fatalf("the lock changed: %v", v.Render(checklist.Full))
	}
}

func lockList(t *testing.T, env *Env, items ...checklist.Item) {
	t.Helper()
	env.State.LockChecklist(env, &checklist.List{Plan: ".kyro/plans/x.md", Items: items}, "you", true)
}

// Only commands the permission check lets run without asking, and that
// change nothing of the system, are held; at most 12.
func TestItemCmdHeldOnlyWhenJudged(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	items := []checklist.Item{{ID: "R1", Must: true, Proof: "cmd", Cmd: "ssh pve pveam list local"}}
	for i := 0; i < 14; i++ {
		items = append(items, checklist.Item{ID: "C" + string(rune('a'+i)), Must: true, Proof: "cmd", Cmd: "sh -c 'exit " + "0" + strings.Repeat(" ", i) + "'"})
	}
	lockList(t, env, items...)
	held := env.State.ChecklistHeld()
	if slices.Contains(held, "ssh pve pveam list local") || len(held) != checklist.MaxHeld {
		t.Fatalf("held: %v", held)
	}
	if checks := ProjectChecks(env); !slices.Contains(checks, held[0]) {
		t.Fatalf("held commands run on every verify: %v", checks)
	}
}

func TestVerifyRecordsItemStaleAndBefore(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env,
		checklist.Item{ID: "A1", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0'"},
		checklist.Item{ID: "B1", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0 '", Flags: []string{"before"}},
		checklist.Item{ID: "F1", Must: true, Proof: "cmd", Cmd: "false"},
	)
	r := run(t, env, Verify{}, nil)
	if !strings.Contains(r.Content, "Checklist: 2 of 3 must proven") {
		t.Fatalf("tail: %s", r.Content)
	}
	v := env.State.Checklist()
	if v.Find("A1").Status != checklist.Proven || v.Find("F1").Status != checklist.Open || !strings.HasPrefix(v.Find("F1").Why, "failed") {
		t.Fatalf("%s", v.Render(checklist.Full))
	}
	// A notes file is no change; a project file is; before items never go stale.
	env.State.MarkChange(filepath.Join(env.Root, "FIX-NOTES.md"), Delta{})
	if env.State.Checklist().Find("A1").Status != checklist.Proven {
		t.Fatal("a notes file made the proof stale")
	}
	env.State.MarkChange(filepath.Join(env.Root, "app.js"), Delta{})
	v = env.State.Checklist()
	if v.Find("A1").Status != checklist.Stale || v.Find("B1").Status != checklist.Proven {
		t.Fatalf("after a change: %s", v.Render(checklist.Full))
	}
	// A system change makes proofs stale too.
	run(t, env, Verify{}, nil)
	env.State.NoteSystemChange()
	if env.State.Checklist().Find("A1").Status != checklist.Stale {
		t.Fatal("system change")
	}
}

// Held commands stay in the checks after a passing verify (a build done
// now clears its plan's checks then) and leave them once flagged.
func TestHeldSurvivesProofAndFlagDrops(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "A1", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0'"},
		checklist.Item{ID: "A2", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0  '"},
		checklist.Item{ID: "A3", Must: true, Proof: "run"}, checklist.Item{ID: "A4", Must: true, Proof: "run"})
	env.State.SetNowChecks([]string{"true"})
	env.State.MarkChange(filepath.Join(env.Root, "a.go"), Delta{})
	run(t, env, Verify{}, nil)
	if !slices.Contains(ProjectChecks(env), "sh -c 'exit 0'") {
		t.Fatal("held command dropped after the proof")
	}
	env.Ask = nil // no one to ask: the model's flag stands
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "flag", "item": "A2", "reason": "needs your router to test"}); r.IsError {
		t.Fatalf("flag: %+v", r)
	}
	if slices.Contains(ProjectChecks(env), "sh -c 'exit 0  '") {
		t.Fatal("a flagged item's command still runs")
	}
}

func TestHeldInWorkflowChecks(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it with a workflow", "Approve")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, cmd] Bookings are saved: `sh -c 'test -d .'`")+"## Checks\n- `true`: it runs\n")
	approveCL(t, env, ".kyro/plans/shop.md", "workflow")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/shop.md"}); r.IsError {
		t.Fatalf("%+v", r)
	}
	_, wf := env.State.Snapshot()
	if !slices.Contains(wf.Checks, "sh -c 'test -d .'") || !slices.Contains(wf.Checks, "true") {
		t.Fatalf("checks: %v", wf.Checks)
	}
	// The running workflow's re-approval keeps it (adoptPlanChecksLocked).
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, cmd] Bookings are saved: `sh -c 'test -d .'`")+"## Checks\n- `true`: it runs\n- `sh -c 'test -d . '`: more\n")
	approveCL(t, env, ".kyro/plans/shop.md", "")
	_, wf = env.State.Snapshot()
	if !slices.Contains(wf.Checks, "sh -c 'test -d .'") {
		t.Fatalf("after re-approval: %v", wf.Checks)
	}
}

func pic(n int, w int, at time.Time, state string) *Pic {
	return &Pic{N: n, W: w, H: 800, Full: true, Reviewed: true, At: at, State: state, Place: "/"}
}

func TestProveRunPicturesCommandCodeAndSrc(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env,
		checklist.Item{ID: "P1", Must: true, Proof: "run"},
		checklist.Item{ID: "P2", Must: true, Proof: "run"},
		checklist.Item{ID: "C1", Must: true, Proof: "code"},
		checklist.Item{ID: "S1", Must: true, Proof: "code", Flags: []string{"src"}},
		checklist.Item{ID: "U1", Must: true, Proof: "user"},
	)
	s := env.State
	s.MarkChange(filepath.Join(env.Root, "app.js"), Delta{})
	later := time.Now().Add(time.Second)
	s.mu.Lock()
	s.pics = append(s.pics, pic(1, 1280, later, ""), pic(2, 1280, later, "clicked Book"), pic(3, 1280, time.Now().Add(-time.Hour), "clicked"))
	s.mu.Unlock()
	prove := func(id, ev string) Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "result": id + " " + ev})
	}
	if r := prove("P1", "#1"); !r.IsError || !strings.Contains(r.Content, "after acting") {
		t.Fatalf("a picture as loaded: %+v", r)
	}
	if r := prove("P1", "#3"); !r.IsError || !strings.Contains(r.Content, "before the last change") {
		t.Fatalf("old picture: %+v", r)
	}
	if r := prove("P1", "#2"); r.IsError {
		t.Fatalf("acted picture: %+v", r)
	}
	if r := prove("P2", "`sh -c 'test -d .'`"); !r.IsError || !strings.Contains(r.Content, "has not run in verify") {
		t.Fatalf("not run: %+v", r)
	}
	run(t, env, Verify{}, map[string]any{"checks": []any{"sh -c 'test -d .'"}})
	if r := prove("P2", "`sh -c 'test -d .'`"); r.IsError {
		t.Fatalf("run in verify: %+v", r)
	}
	notes := filepath.Join(env.Root, "FIX-NOTES.md")
	os.WriteFile(notes, []byte("one\ncause: x\n"), 0o644)
	if r := prove("C1", "FIX-NOTES.md:2"); !r.IsError || !strings.Contains(r.Content, "not written in this work") {
		t.Fatalf("unchanged file: %+v", r)
	}
	s.MarkChange(notes, Delta{})
	if r := prove("C1", "FIX-NOTES.md:9"); !r.IsError {
		t.Fatalf("no such line: %+v", r)
	}
	if r := prove("C1", "FIX-NOTES.md:2"); r.IsError {
		t.Fatalf("code: %+v", r)
	}
	if r := prove("S1", "FIX-NOTES.md:1 https://learn.microsoft.com/x"); !r.IsError || !strings.Contains(r.Content, "not read with web_fetch") {
		t.Fatalf("unread page: %+v", r)
	}
	s.NoteFetched("https://learn.microsoft.com/x")
	if r := prove("S1", "FIX-NOTES.md:1 https://learn.microsoft.com/x"); r.IsError {
		t.Fatalf("src: %+v", r)
	}
	if r := prove("S1", "FIX-NOTES.md:1 http://localhost:8080/"); !r.IsError {
		t.Fatal("a local page is no source")
	}
	if r := prove("U1", "I checked it"); r.IsError || s.Checklist().Find("U1").Status != checklist.ForYou {
		t.Fatalf("user item: %+v", r)
	}
	v := s.Checklist()
	for _, id := range []string{"P1", "P2", "C1", "S1"} {
		if v.Find(id).Status != checklist.Proven {
			t.Errorf("%s: %s", id, v.Find(id).Status)
		}
	}
}

func TestProveLoopBreaker(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "P1", Must: true, Proof: "run"})
	for i := 0; i < 3; i++ {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "item": "P1", "evidence": "#99"}); !r.IsError || strings.Contains(r.Content, "stays open") {
			t.Fatalf("try %d: %+v", i, r)
		}
	}
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "item": "P1", "evidence": "#99"})
	if !r.IsError || !strings.Contains(r.Content, "stays open this turn") {
		t.Fatalf("loop not broken: %+v", r)
	}
	env.State.ChecklistNewTurn()
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "prove", "item": "P1", "evidence": "#99"}); strings.Contains(r.Content, "stays open") {
		t.Fatal("a new turn opens it again")
	}
}

func TestAutoShotProof(t *testing.T) {
	if !browserReady() {
		t.Skip("no browser here: shot items are for the user")
	}
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "UI.look", Must: true, Proof: "shot", Flags: []string{"both"}})
	s := env.State
	s.MarkChange(filepath.Join(env.Root, "index.html"), Delta{})
	later := time.Now().Add(time.Second)
	s.mu.Lock()
	s.pics = append(s.pics, pic(1, 1280, later, ""))
	s.mu.Unlock()
	if s.Checklist().Find("UI.look").Status == checklist.Proven {
		t.Fatal("both widths needed")
	}
	s.mu.Lock()
	s.pics = append(s.pics, pic(2, 390, later, ""))
	s.mu.Unlock()
	if s.Checklist().Find("UI.look").Status != checklist.Proven {
		t.Fatal("pictures wide and narrow prove it with no tool call")
	}
}

func TestProposeInteractiveHeadlessAndLimit(t *testing.T) {
	env, asked := clEnv(t, bigWords, "Yes, change it", "No, keep it")
	lockList(t, env, checklist.Item{ID: "A1", Text: "x", Must: true, Proof: "run"}, checklist.Item{ID: "A2", Text: "y", Must: true, Proof: "run"})
	propose := func(item string) Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "propose", "item": item, "reason": "the user has no email server"})
	}
	if r := propose("drop A2"); r.IsError || env.State.Checklist().Find("A2") != nil || (*asked)[0].Header != "Checklist" {
		t.Fatalf("yes: %+v", r)
	}
	if r := propose("- A1 [nice, user] x"); !r.IsError || !env.State.Checklist().Find("A1").Must {
		t.Fatalf("no: %+v", r)
	}
	if r := propose("- A1 [nice, user] x"); !r.IsError || !strings.Contains(r.Content, "declined") {
		t.Fatalf("declined is not asked again: %+v", r)
	}
	propose("- A3 [must, needed, run] a third one") // the third asked (the box closes unapproved)
	if r := propose("skip A1"); !r.IsError || !strings.Contains(r.Content, "three proposals") {
		t.Fatalf("limit: %+v", r)
	}
	// Headless: an addition applies as nice; nothing else applies.
	env.Ask = nil
	env.State.ChecklistNewTurn()
	if r := propose("- N1 [must, needed, run] a new one"); r.IsError || env.State.Checklist().Find("N1").Must {
		t.Fatalf("headless add: %+v", r)
	}
	if r := propose("drop A1"); !r.IsError || env.State.Checklist().Find("A1") == nil || len(env.State.Checklist().Unapplied) != 1 {
		t.Fatalf("headless drop: %+v", r)
	}
}

func TestFlagCap(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Ask = nil // no one to ask: flagged by the model's word, a third at most
	var items []checklist.Item
	for _, id := range []string{"A1", "A2", "A3", "A4", "A5", "A6"} {
		items = append(items, checklist.Item{ID: id, Must: true, Proof: "run"})
	}
	lockList(t, env, items...)
	flag := func(id string) Result {
		return run(t, env, WorkflowTool{}, map[string]any{"action": "flag", "item": id, "reason": "cannot be done on this machine"})
	}
	if r := flag("A1"); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "flag", "item": "A2", "reason": "no"}); !r.IsError {
		t.Fatal("a reason of a few words")
	}
	if r := flag("A2"); r.IsError {
		t.Fatal(r.Content)
	}
	if r := flag("A3"); !r.IsError || !strings.Contains(r.Content, "prove or propose the rest") {
		t.Fatalf("cap: %+v", r)
	}
	if blk := env.State.Checklist().Render(checklist.Block); !strings.Contains(blk, "Blocked: A1") {
		t.Fatalf("flagged is listed, never passed: %s", blk)
	}
}

func TestGoalMetNeedsChecklist(t *testing.T) {
	env := activeGoal(t, "true", "it runs")
	run(t, env, Verify{}, nil)
	if !env.State.GoalPassing() {
		t.Fatal("criteria pass")
	}
	lockList(t, env, checklist.Item{ID: "A1", Must: true, Proof: "run"})
	if env.State.GoalPassing() {
		t.Fatal("the goal is met only when its checklist is done")
	}
	env.State.FinishChecklist(true, "")
	if !env.State.GoalPassing() {
		t.Fatal("done list")
	}
}

func TestRestoreFromApprovalsAndTamper(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, code] Notes written", "- A2 [must, asked, cmd] saved `true`"))
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	env.State.mu.Lock()
	env.State.cl.list.Find("A1").Status = checklist.Proven
	env.State.cl.list.Find("A2").Status = checklist.Proven
	env.State.mu.Unlock()
	rec := env.State.Record()
	fresh := NewState()
	fresh.RestoreChecklist(rec.Checklist, env.Approvals)
	v := fresh.Checklist()
	if v.Find("A1").Status != checklist.Proven || v.Find("A2").Status != checklist.Open {
		t.Fatalf("restored: %s", v.Render(checklist.Full))
	}
	// The record's definitions weakened by hand: the approvals' stand, and
	// every status is open again.
	rec.Checklist.Find("A2").Must = false
	fresh = NewState()
	fresh.RestoreChecklist(rec.Checklist, env.Approvals)
	v = fresh.Checklist()
	if !v.Find("A2").Must || v.Find("A1").Status != checklist.Open {
		t.Fatalf("tampered: %s", v.Render(checklist.Full))
	}
	// Approvals changed by hand fail their own sum and are not used.
	env.Approvals.mu.Lock()
	env.Approvals.seen[checklistKey(".kyro/plans/shop.md")] = strings.Replace(env.Approvals.seen[checklistKey(".kyro/plans/shop.md")], `"must":true`, `"must":false`, 1)
	env.Approvals.mu.Unlock()
	if env.Approvals.Checklist(".kyro/plans/shop.md") != nil {
		t.Fatal("hand-edited approvals used")
	}
}

func TestCriticOneRound(t *testing.T) {
	env, _ := clEnv(t, bigWords, "Build it now")
	calls := 0
	env.Complete = func(ctx context.Context, system, prompt string) (string, error) {
		calls++
		if system != checklist.CriticRole || !strings.Contains(prompt, "AUTH.hash") {
			t.Errorf("critic task: %s", prompt)
		}
		return "ADD X" + string(rune('0'+calls)) + " [must, needed, run] Something missing " + string(rune('0'+calls)), nil
	}
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	approveCL(t, env, ".kyro/plans/shop.md", "now")
	v := env.State.Checklist()
	if calls != 1 || v.Find("X1") == nil || v.Find("X2") != nil || v.Reviewed != "a fresh reviewer" {
		t.Fatalf("calls %d: %v", calls, v.Render(checklist.Box))
	}
}

func TestCriticFallbacks(t *testing.T) {
	// No helper: the box comes at once and says it was not checked.
	env, asked := clEnv(t, bigWords, "Build it now")
	env.Complete = nil
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError || len(*asked) != 1 || !strings.Contains((*asked)[0].Show, "Not checked for what is missing: no helper model could start") {
		t.Fatalf("no helper: %+v\n%s", r, (*asked)[0].Show)
	}
	// A helper that fails, or answers junk: a note, no stall.
	for _, c := range []struct {
		reply string
		err   error
		note  string
	}{{"", errors.New("connection refused"), "could not run"}, {"What a lovely list.", nil, "could not be read"}} {
		env, asked := clEnv(t, bigWords, "Build it now")
		env.Complete = func(ctx context.Context, system, prompt string) (string, error) { return c.reply, c.err }
		writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
		if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError || !strings.Contains((*asked)[0].Show, c.note) {
			t.Fatalf("%s: %+v\n%s", c.note, r, (*asked)[0].Show)
		}
	}
	// A helper that never answers is stopped within the limit.
	old := criticLimit
	criticLimit = 50 * time.Millisecond
	defer func() { criticLimit = old }()
	env, asked = clEnv(t, bigWords, "Build it now")
	env.Complete = func(ctx context.Context, system, prompt string) (string, error) { <-ctx.Done(); return "", ctx.Err() }
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError || !strings.Contains((*asked)[0].Show, "stopped after") {
		t.Fatalf("timeout: %+v", r)
	}
}

// Change it (B2): what the user names stands, applied by Kyro; what the
// model's rewrite drops that they did not name is put back.
func TestChangeItMarksStand(t *testing.T) {
	env, asked := clEnv(t, bigWords, "Remove AUTH.reset, keep the rest", "Build it now")
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	r := approveCL(t, env, ".kyro/plans/shop.md", "now")
	if !r.IsError || !strings.Contains(r.Content, "Kyro applies what they said of the checklist's items itself (removed AUTH.reset)") {
		t.Fatalf("changes asked: %+v", r)
	}
	// The model sends the plan back with its own item alone.
	writePlan(t, env, "shop.md", sectionPlan("- A1 [must, asked, run] Bookings work"))
	if r := approveCL(t, env, ".kyro/plans/shop.md", "now"); r.IsError {
		t.Fatalf("%+v", r)
	}
	v := env.State.Checklist()
	if v.Find("AUTH.reset") != nil || v.Find("AUTH.hash") == nil || len(*asked) != 2 {
		t.Fatalf("the user's removal, the rest back: %s", v.Render(checklist.Box))
	}
	for _, lo := range v.LeftOut {
		if lo.Why == "you asked" && lo.ID != "AUTH.reset" {
			t.Fatalf("%s said to be the user's choice", lo.ID)
		}
	}
	if v.By != "you" || v.Counts().Must < 15 {
		t.Fatalf("locked: %s", v.Render(checklist.Box))
	}
}

// An item the audit reopened is proven again only once its command or the
// files it runs changed.
func TestAuditReopenNeedsChange(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	test := filepath.Join(env.Root, "t.sh")
	os.WriteFile(test, []byte("exit 0\n"), 0o644)
	lockList(t, env, checklist.Item{ID: "A1", Must: true, Proof: "cmd", Cmd: "sh t.sh"})
	run(t, env, Verify{}, nil)
	if env.State.Checklist().Find("A1").Status != checklist.Proven {
		t.Fatal("proven")
	}
	n, _ := env.State.ApplyAudit(env.Root, map[string]checklist.AuditItem{"A1": {ID: "A1", Met: false, Evidence: "the test asserts nothing"}})
	if n != 1 {
		t.Fatal("reopened")
	}
	run(t, env, Verify{}, nil)
	if v := env.State.Checklist().Find("A1"); v.Status == checklist.Proven || !strings.Contains(v.Why, "audit") {
		t.Fatalf("the same pass proves it again: %+v", v)
	}
	os.WriteFile(test, []byte("test 1 -eq 1\n"), 0o644)
	env.State.MarkChange(test, Delta{})
	run(t, env, Verify{}, nil)
	if v := env.State.Checklist().Find("A1"); v.Status != checklist.Proven {
		t.Fatalf("a changed test proves it: %+v", v)
	}
}

func TestWebOffAfterTwoFailures(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "FIND.1", Must: true, Proof: "code", Flags: []string{"src"}, From: "find"})
	env.State.NoteWebFailed()
	if env.State.Checklist().Find("FIND.1").Proof == "user" {
		t.Fatal("one failure is not the web off")
	}
	env.State.NoteWebFailed()
	it := env.State.Checklist().Find("FIND.1")
	if it.Proof != "user" || it.Status != checklist.ForYou || it.Why != checklist.NotResearched {
		t.Fatalf("%+v", it)
	}
}

func TestResearchLineAfterTwoSameFailures(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Web = clWeb{}
	lockList(t, env, checklist.Item{ID: "A1", Must: true, Proof: "cmd", Cmd: "sh -c 'echo error: 0x80070005 denied; exit 1'"})
	r := run(t, env, Verify{}, nil)
	if strings.Contains(r.Content, "not explained yet") {
		t.Fatal("once is no pattern")
	}
	r = run(t, env, Verify{}, nil)
	if !strings.Contains(r.Content, "not explained yet: search its exact text with web_search") {
		t.Fatalf("research line: %s", r.Content)
	}
	if r = run(t, env, Verify{}, nil); strings.Contains(r.Content, "not explained yet") {
		t.Fatal("said once")
	}
}

type clWeb struct{}

func (clWeb) Search(ctx context.Context, q string, n int) (string, error) { return "", nil }
func (clWeb) Fetch(ctx context.Context, u string, max int) (string, string, error) {
	return "page", "direct", nil
}

func TestFetchRecordsSource(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	env.Web = clWeb{}
	run(t, env, WebFetch{}, map[string]any{"url": "https://pve.proxmox.com/wiki/Linux_Container"})
	env.State.mu.Lock()
	ok := env.State.fetchedLocked("https://pve.proxmox.com/wiki/Linux_Container")
	env.State.mu.Unlock()
	if !ok {
		t.Fatal("fetch not recorded")
	}
}

func TestUnsafeCommandKeepsTSafeOpen(t *testing.T) {
	env, _ := clEnv(t, bigWords)
	lockList(t, env, checklist.Item{ID: "T.safe", Must: true, Proof: "code"})
	env.State.NoteCommand("Get-WinEvent -LogName System -MaxEvents 20")
	if env.State.Checklist().Find("T.safe").Why != "" {
		t.Fatal("a read is safe")
	}
	env.State.NoteCommand("netsh advfirewall set allprofiles state off")
	if it := env.State.Checklist().Find("T.safe"); it.Status != checklist.Open || !strings.Contains(it.Why, "advfirewall") {
		t.Fatalf("%+v", it)
	}
}

func TestShapesStickForAFewMessages(t *testing.T) {
	s := NewState()
	s.NoteWords("fix my Windows issue, I don't know what it is")
	s.NoteWords("the backup task fails every night")
	if !checklist.Strong(s.Shapes()) {
		t.Fatal("kept from the turn before")
	}
	for i := 0; i < 3; i++ {
		s.NoteWords("ok")
	}
	if len(s.Shapes()) != 0 {
		t.Fatal("dropped after a few messages")
	}
}
