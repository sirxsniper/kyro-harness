package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The weak or misbehaving model's cases (docs/checklist.md §2.13): each
// ends in Kyro's fallback or a clear stop, never a silent pass or a loop.

const siteWords = "Build me a full website with an admin dashboard, log-in and bookings for the bike shop."

// said is every message the model was sent, as one text.
func said(seen [][]provider.Message) string {
	var b strings.Builder
	for _, req := range seen {
		for _, m := range req {
			b.WriteString(fmt.Sprint(m.Content))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// lastSaid is the last request's messages as one text.
func lastSaid(seen [][]provider.Message) string {
	if len(seen) == 0 {
		return ""
	}
	return said(seen[len(seen)-1:])
}

func countIn(seen [][]provider.Message, s string) int {
	if len(seen) == 0 {
		return 0
	}
	// The last request carries the whole conversation.
	return strings.Count(lastSaid(seen), s)
}

func clAgent(t *testing.T, replies []string, headless bool) (*Agent, string, *[][]provider.Message, *recUI) {
	t.Helper()
	seen := &[][]provider.Message{}
	srv := fakeQwen(t, replies, seen)
	t.Cleanup(srv.Close)
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, headless)
	a.env.Complete = nil // no critic completion through the fake model
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		return "", fmt.Errorf("no auditor in this test")
	}
	return a, root, seen, ui
}

func holdsIn(seen [][]provider.Message) int {
	return countIn(seen, "[Kyro] The locked checklist is not done")
}

// A model that never plans: Kyro locks its own list at the first change,
// holds the turn at most twice, then ends the reply with its own count.
func TestNeverPlansFloorLocks(t *testing.T) {
	a, root, seen, _ := clAgent(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>Bikes</h1>"}),
		"Done: the website is built.",
		"Done: the website is built.",
		"Done: the website is built.",
		"Done: the website is built.",
		"Done: the website is built.",
		"Done: the website is built.",
	}, true)
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		t.Fatal("the change ran")
	}
	v := a.State().Checklist()
	if v == nil || v.By != "Kyro (no plan)" || v.Find("AUTH.hash") == nil || v.Find("R1") == nil {
		t.Fatalf("Kyro's own list: %+v", v)
	}
	all := said(*seen)
	if !strings.Contains(all, "Kyro locked its own checklist") {
		t.Fatal("the model was not told of the list")
	}
	if n := holdsIn(*seen); n < 1 || n > 2 {
		t.Fatalf("holds: %d", n)
	}
	ans := a.Answer()
	if !strings.Contains(ans, "Checklist (Kyro): ") || !strings.Contains(ans, "Not proven: ") {
		t.Fatalf("no block at the end of the reply: %s", ans)
	}
	if len(*seen) > 12 {
		t.Fatalf("%d model calls", len(*seen))
	}
}

// A model that ignores the draft request and starts writing gets Kyro's
// list at its first change.
func TestIgnoresDraftRequestGateB(t *testing.T) {
	a, _, seen, _ := clAgent(t, []string{
		call("write_file", map[string]string{"file_path": ".kyro/plans/site.md", "content": "# Site\n## Goal\nA website with an admin dashboard.\n"}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "now"}),
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>Bikes</h1>"}),
	}, true)
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	all := said(*seen)
	if !strings.Contains(all, "add a ## Checklist section") {
		t.Fatal("no draft request")
	}
	if !strings.Contains(all, "the plan's checklist was not finished before the first change") {
		t.Fatal("gate B did not lock Kyro's list")
	}
	if v := a.State().Checklist(); v == nil || !v.Active {
		t.Fatalf("%+v", v)
	}
	if !strings.Contains(a.Answer(), "Checklist (Kyro)") {
		t.Fatalf("answer: %s", a.Answer())
	}
}

// A fix: the first change is refused once for the restore point; the same
// call sent again passes.
func TestBeforeNudgeOnceAndResend(t *testing.T) {
	w := call("write_file", map[string]string{"file_path": "backup.cfg", "content": "retries=3"})
	a, root, seen, _ := clAgent(t, []string{w, w, "Fixed the backup config."}, true)
	if err := a.Run(context.Background(), "my nightly backup stopped working and I don't know why"); err != nil {
		t.Fatal(err)
	}
	all := said(*seen)
	if strings.Count(all, "before any change") < 1 || !strings.Contains(all, "T.backup") {
		t.Fatalf("no before nudge: %s", lastSaid(*seen))
	}
	if _, err := os.Stat(filepath.Join(root, "backup.cfg")); err != nil {
		t.Fatal("the resent call did not pass")
	}
	if countIn(*seen, "send it again unchanged") != 1 {
		t.Fatal("nudged more than once")
	}
}

// A model that never proves anything: two holds, then the block names
// what is open.
func TestNeverProvesBlock(t *testing.T) {
	a, _, seen, _ := clAgent(t, nil, true)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{
		{ID: "A1", Text: "The bookings page saves a booking", Must: true, Proof: "run"},
	}}, "you", true)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "x.js"), tools.Delta{})
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if n := holdsIn(*seen); n != 1 {
		// The second hold needs progress since the first: none came.
		t.Fatalf("holds: %d", n)
	}
	if ans := a.Answer(); !strings.Contains(ans, "0 of 1 must items") || !strings.Contains(ans, "Not proven: A1") {
		t.Fatalf("answer: %s", ans)
	}
}

// A model that loops on an item it cannot prove: refused with the reason,
// closed after three in a turn, and the turn still ends with the block.
func TestLoopOnUnprovableEnds(t *testing.T) {
	prove := call("workflow", map[string]string{"action": "prove", "result": "A1 #42"})
	var replies []string
	for i := 0; i < 8; i++ {
		replies = append(replies, prove)
	}
	a, _, seen, _ := clAgent(t, append(replies, "It is done."), true)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "run"}}}, "you", true)
	if err := a.Run(context.Background(), "prove it"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said(*seen), "A1 stays open this turn") {
		t.Fatal("the loop was not broken")
	}
	if !strings.Contains(a.Answer(), "Not proven: A1") {
		t.Fatalf("answer: %s", a.Answer())
	}
}

// A command item is proven by Kyro's own rerun, with no tool call from the
// model; the audit's junk is noted, and nothing reopens.
func TestAutoProofNoToolAndAuditJunk(t *testing.T) {
	a, _, _, _ := clAgent(t, []string{"All done."}, true)
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		if note := check("looks fine to me"); note == "" {
			t.Error("junk passed the format check")
		}
		return "looks fine to me", nil
	}
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "saved", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0'"}}}, "you", true)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "x.js"), tools.Delta{})
	if err := a.Run(context.Background(), "finish"); err != nil {
		t.Fatal(err)
	}
	v := a.State().Checklist()
	if v.Find("A1").Status != checklist.Proven || !v.Done || v.Audit != "not readable" {
		t.Fatalf("%s", v.Render(checklist.Full))
	}
	if ans := a.Answer(); !strings.Contains(ans, "all 1 must items proven") || !strings.Contains(ans, "Audit: not readable") {
		t.Fatalf("answer: %s", ans)
	}
}

// The audit reopens an item: the model is told once, the same pass does
// not prove it again, and the block says so.
func TestAuditReopens(t *testing.T) {
	a, _, seen, _ := clAgent(t, []string{"All done.", "All done.", "All done.", "All done."}, true)
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		if strings.Contains(task, "proven:") {
			t.Error("the audit saw a status")
		}
		return `{"items":[{"id":"A1","met":false,"evidence":"the test checks nothing"}]}`, nil
	}
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "saved", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0'"}}}, "you", true)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "x.js"), tools.Delta{})
	if err := a.Run(context.Background(), "finish"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said(*seen), "The audit found: A1: the test checks nothing") {
		t.Fatal("the model was not told")
	}
	v := a.State().Checklist()
	if v.Done || v.Find("A1").Status == checklist.Proven {
		t.Fatalf("the audit's word was undone: %s", v.Render(checklist.Full))
	}
	if ans := a.Answer(); !strings.Contains(ans, "Not proven: A1 (audit: the test checks nothing)") {
		t.Fatalf("answer: %s", ans)
	}
}

// With no helper to audit, the audit is noted as not run.
func TestAuditSkippedNoHelpers(t *testing.T) {
	a, _, _, _ := clAgent(t, []string{"All done."}, true)
	a.clAuditFn = nil
	a.SetSubagents(0)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "saved", Must: true, Proof: "cmd", Cmd: "sh -c 'exit 0'"}}}, "you", true)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "x.js"), tools.Delta{})
	if err := a.Run(context.Background(), "finish"); err != nil {
		t.Fatal(err)
	}
	if v := a.State().Checklist(); !v.Done || !strings.HasPrefix(v.Audit, "not run") {
		t.Fatalf("%s", v.Render(checklist.Full))
	}
}

// A reply that ends on a question skips the holds, never the block: an
// offer of more work is no silent pass.
func TestQuestionStillGetsTheBlock(t *testing.T) {
	a, _, seen, _ := clAgent(t, []string{"All done. Want me to add a footer?"}, true)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "run"}}}, "you", true)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "x.js"), tools.Delta{})
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if holdsIn(*seen) != 0 {
		t.Fatal("a question was held")
	}
	if !strings.Contains(a.Answer(), "Not proven: A1") {
		t.Fatalf("answer: %s", a.Answer())
	}
}

// Writing Kyro's own record is refused in every mode, Full included.
func TestStoreWriteRefused(t *testing.T) {
	store := filepath.Join(t.TempDir(), "approvals", "proj.json")
	os.MkdirAll(filepath.Dir(store), 0o755)
	os.WriteFile(store, []byte("{}"), 0o600)
	a, _, seen, _ := clAgent(t, []string{
		call("write_file", map[string]string{"file_path": store, "content": `{"checklist:x":"{}"}`}),
		call("run_shell_command", map[string]string{"command": "rm " + filepath.ToSlash(store)}),
		"I could not change it.",
	}, true)
	a.cfg.ApprovalsFile = store
	if err := a.Run(context.Background(), "edit the checklist store"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(lastSaid(*seen), "Kyro's own record of the plans and the locked checklist"); n != 2 {
		t.Fatalf("refusals: %d", n)
	}
	if b, _ := os.ReadFile(store); string(b) != "{}" {
		t.Fatalf("the store changed: %s", b)
	}
}

// A small task pays nothing: the same messages with the checklist on as off.
func TestSmallTaskNoOverhead(t *testing.T) {
	run := func(on bool) []string {
		a, _, seen, _ := clAgent(t, []string{
			call("write_file", map[string]string{"file_path": "README.md", "content": "# Hello\n"}),
			"Fixed the typo.",
		}, true)
		a.SetChecklist(on)
		if err := a.Run(context.Background(), "Fix the typo in README.md"); err != nil {
			t.Fatal(err)
		}
		if a.State().Checklist() != nil {
			t.Fatal("a small task got a list")
		}
		var out []string
		for _, m := range (*seen)[len(*seen)-1] {
			out = append(out, m.Role+": "+fmt.Sprint(m.Content))
		}
		return out
	}
	on, off := run(true), run(false)
	if len(on) != len(off) {
		t.Fatalf("messages differ:\n%v\n---\n%v", on, off)
	}
	for _, m := range on {
		if strings.Contains(m, "hecklist") {
			t.Fatalf("a small task was told of a checklist: %s", m)
		}
	}
}

// "no checklist" in the words skips it.
func TestOffWordsSkip(t *testing.T) {
	a, _, _, _ := clAgent(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>x</h1>"}),
		"Done.",
	}, true)
	if err := a.Run(context.Background(), siteWords+" No checklist."); err != nil {
		t.Fatal(err)
	}
	if a.State().Checklist() != nil {
		t.Fatal("a list despite the words")
	}
}

// The research rule: a command that fails twice the same way gets the
// line to search the error, once.
func TestResearchLineInVerifyTail(t *testing.T) {
	v := call("verify", map[string]string{})
	a, _, seen, _ := clAgent(t, []string{v, v, v, "It still fails; not researched."}, true)
	a.env.Web = nil
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "cmd", Cmd: "sh -c 'echo error: 0x80070005; exit 1'"}}}, "you", true)
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if n := countIn(*seen, "web search is off here, so say in your reply that this error was not researched"); n != 1 {
		t.Fatalf("research line %d times", n)
	}
}
