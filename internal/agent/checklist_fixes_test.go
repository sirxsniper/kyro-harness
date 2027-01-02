package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The reviews' findings of 2 Jan 2027 (docs/checklist.md §2.0b) in the
// gates: each was a failing repro, now the behaviour it asked for.

// planUI answers the plan box with its answers in turn, then Build it now.
type planUI struct {
	recUI
	ans   []string
	shown []string
}

func (u *planUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	u.recUI.mu.Lock()
	defer u.recUI.mu.Unlock()
	u.shown = append(u.shown, q.Show)
	if len(u.ans) == 0 {
		return "Build it now", nil
	}
	a := u.ans[0]
	u.ans = u.ans[1:]
	return a, nil
}

const bikePlan = "# Bike shop\n## Goal\nA website with an admin dashboard, log-in and bookings.\n## Changes\n- index.html\n## Checklist\n- B1 [must, asked, run] a customer can book a bike\n- B2 [must, asked, run] the admin sees the bookings\n"

// B2: an unrelated "Change it" answer, and a rewrite with the model's own
// items alone, keep the catalog's items: nothing is "(you asked)".
func TestChangeItKeepsFloor(t *testing.T) {
	plan2 := strings.Replace(bikePlan, "## Changes", "Header: blue.\n## Changes", 1)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": ".kyro/plans/site.md", "content": bikePlan}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "now"}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "now"}),
		call("write_file", map[string]string{"file_path": ".kyro/plans/site.md", "content": plan2}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "now"}),
		"Plan approved.",
	}, &seen)
	defer srv.Close()
	ui := &planUI{ans: []string{"Make the header blue"}}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, false)
	a.env.Complete = nil
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		return "", fmt.Errorf("no auditor")
	}
	if err := a.Run(context.Background(), "Build me a full website with an admin dashboard, log-in and bookings for the bike shop."); err != nil {
		t.Fatal(err)
	}
	v := a.State().Checklist()
	if v == nil {
		t.Fatalf("nothing locked; last said: %s", lastSaid(seen))
	}
	if v.Counts().Must <= 2 || v.Find("AUTH.hash") == nil {
		t.Fatalf("the model's %d items alone: %s", v.Counts().Must, v.Render(checklist.Box))
	}
	for _, lo := range v.LeftOut {
		if lo.Why == "you asked" {
			t.Fatalf("%s left out as the user's choice", lo.ID)
		}
	}
}

// S2a: a build handed to an agent of the user's that edits files locks
// Kyro's list at the hand-off.
func TestDelegatedBuildLocks(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "dev", "task": "Build the whole bike shop website: index.html, admin.html, login.html, bookings"}),
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>Bikes</h1>"}),
		"Report: built index.html.",
		"Done: the website with its admin dashboard is built.",
		"Done.", "Done.", "Done.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.env.Complete = nil
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		return "", fmt.Errorf("no auditor")
	}
	a.SetSubagents(1)
	d := t.TempDir()
	writeAgent(t, d, "dev.md", "---\ndescription: Builds features\ntools: read, grep, glob, write, edit\n---\nYou build what you are asked.\n")
	list, _ := LoadAgents(d)
	a.SetAgents(list)
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	if v := a.State().Checklist(); v == nil || !strings.Contains(a.Answer(), "Checklist (Kyro)") {
		t.Fatalf("no list for a delegated build: %v; answer %q", v != nil, a.Answer())
	}
}

// S2b: a build written by a command (a node script) locks Kyro's list
// once the command's files show.
func TestShellWrittenBuildLocks(t *testing.T) {
	a, root, _, _ := clAgent(t, []string{
		call("run_shell_command", map[string]string{"command": "node -e \"require('fs').writeFileSync('index.html','<h1>Bikes</h1>')\""}),
		"Done: the website with its admin dashboard is built.",
		"Done.", "Done.", "Done.",
	}, true)
	// The tree Kyro compares around a command (a session's snapshot).
	a.env.Tree = func() string {
		entries, _ := os.ReadDir(root)
		return fmt.Sprint(len(entries))
	}
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		t.Skip("no node here")
	}
	if v := a.State().Checklist(); v == nil || v.By != "Kyro (no plan)" {
		t.Fatalf("no list for a build written by a command: %+v", v)
	}
}

// S2c: a plan kept for later, then built in the next message without
// approve_plan: its locked list starts at the first change.
func TestKeptPlanBuiltDirectlyStarts(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": ".kyro/plans/site.md", "content": bikePlan}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "keep"}),
		call("approve_plan", map[string]string{"plan_file": ".kyro/plans/site.md", "then": "keep"}),
		"The plan is kept for later.",
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>Bikes</h1>"}),
		"Done: built.", "Done.", "Done.", "Done.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &planUI{ans: []string{"Keep it for later", "Keep it for later"}}, false)
	a.env.Complete = nil
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		return "", fmt.Errorf("no auditor")
	}
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	if v := a.State().Checklist(); v == nil || v.Active {
		t.Fatalf("turn 1: %+v", v)
	}
	if err := a.Run(context.Background(), "ok, go ahead and build it now"); err != nil {
		t.Fatal(err)
	}
	v := a.State().Checklist()
	if !v.Active || v.By != "you" || !strings.Contains(said(seen), "plan kept for later starts with this change") {
		t.Fatalf("the kept list did not start: active=%v by=%q", v.Active, v.By)
	}
}

// S3: headless, a background agent still at work when the model ends its
// reply does not skip the done gate.
func TestBackgroundAgentHeadlessGetsBlock(t *testing.T) {
	main := []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<h1>Bikes</h1>"}),
		call("agent", map[string]string{"role": "reviewer", "task": "Review index.html", "background": "true"}),
		"Done: the website is built; a reviewer is looking at it.",
		"Done: the website is built; a reviewer is looking at it.",
		"Done: the website is built; a reviewer is looking at it.",
	}
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		sub := false
		for _, m := range body.Messages {
			sub = sub || strings.Contains(fmt.Sprint(m.Content), "# Your role")
		}
		reply := "Report: looks fine."
		if sub {
			time.Sleep(3 * time.Second)
		} else {
			mu.Lock()
			if n < len(main) {
				reply = main[n]
			} else {
				reply = "Done."
			}
			n++
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.env.Complete = nil
	a.SetSubagents(2)
	a.clAuditFn = func(ctx context.Context, task string, check func(string) string) (string, error) {
		return "", fmt.Errorf("no auditor")
	}
	if err := a.Run(context.Background(), siteWords); err != nil {
		t.Fatal(err)
	}
	if v := a.State().Checklist(); v == nil || !strings.Contains(a.Answer(), "Checklist (Kyro)") {
		t.Fatalf("no block: %q", a.Answer())
	}
}

// S5: small setup and deploy words with one command that changes the
// system lock nothing.
func TestSmallOpsNoList(t *testing.T) {
	for _, c := range []struct{ words, cmd string }{
		{"Configure nginx to add gzip", "sed -i 's/#gzip on/gzip on/' /etc/nginx/nginx.conf"},
		{"Deploy the fix to the server", "ssh web1 'sudo systemctl restart app'"},
		{"Fix the printer, it's not working", "net stop spooler"},
		{"Install docker", "winget install Docker.DockerDesktop"},
	} {
		a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
		v := a.checker.Shell(c.cmd)
		a.state.NoteWords(c.words)
		a.words = []string{c.words}
		if refuse, _ := a.checklistGate("run_shell_command", map[string]any{"command": c.cmd}, v); refuse != "" || a.state.Checklist() != nil {
			t.Errorf("%q + %q locked a list", c.words, c.cmd)
		}
	}
}

// Q9 and fault 3: reading over SSH and a dry run change nothing; a change
// over SSH, and a command that writes the project, do.
func TestChangeKindOfCommands(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	for cmd, want := range map[string]bool{
		"ssh pve pct status 101":                                  false,
		"ssh pve 'pct list 2>&1 > /dev/null'":                     false,
		"ssh -p 2222 root@pve 'journalctl -u jellyfin -n 50'":     false,
		"ssh pve 'pct create 101 local:vztmpl/debian-12.tar.zst'": true,
		"ssh pve pct start 101":                                   true,
		"python -m pip install --dry-run --quiet pip-audit":       false,
		"curl -s https://example.org/releases.json":               false,
		"echo hi > index.html":                                    true,
	} {
		if p, s := a.changeKind("run_shell_command", map[string]any{"command": cmd}, a.checker.Shell(cmd)); (p || s) != want {
			t.Errorf("%q: project=%v system=%v, want a change=%v", cmd, p, s, want)
		}
	}
	// Starting a builder is a change of the project; a reviewer is not.
	if p, _ := a.changeKind("agent", map[string]any{"role": "builder"}, permission.Verdict{}); !p {
		t.Error("a builder is no change")
	}
	if p, s := a.changeKind("agent", map[string]any{"role": "reviewer"}, permission.Verdict{}); p || s {
		t.Error("a reviewer is a change")
	}
}

// Q5: the model makes the restore point with a command of its own after
// the nudge, proves it, then sends its change: T.backup is not "late".
func TestRestorePointNotLate(t *testing.T) {
	w := call("write_file", map[string]string{"file_path": "backup.cfg", "content": "retries=3"})
	mk := call("run_shell_command", map[string]string{"command": "cp backup.cfg backup.cfg.bak"})
	pr := call("workflow", map[string]string{"action": "prove", "result": "T.backup `sh -c 'test -s backup.cfg.bak'`"})
	a, root, _, _ := clAgent(t, []string{w, mk, call("verify", map[string]string{"checks": "sh -c 'test -s backup.cfg.bak'"}), pr, w, "Fixed the backup config.", "Fixed.", "Fixed.", "Fixed."}, true)
	os.WriteFile(filepath.Join(root, "backup.cfg"), []byte("retries=1"), 0o644)
	if err := a.Run(context.Background(), "my nightly backup stopped working and I don't know why"); err != nil {
		t.Fatal(err)
	}
	v := a.State().Checklist()
	if v == nil {
		t.Fatal("no list")
	}
	if it := v.Find("T.backup"); it == nil || it.Late {
		t.Fatalf("T.backup: %+v", it)
	}
	if strings.Contains(a.Answer(), "Made after the first change: T.backup") {
		t.Fatalf("reported late: %s", a.Answer())
	}
}

// Q1: Kyro's own list that nothing was proven of is held once in all, not
// once per message.
func TestOwnListHeldOnce(t *testing.T) {
	a, _, _, _ := clAgent(t, nil, true)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "run"}}}, "Kyro (no plan)", true)
	a.checklistUserWrote("the database queries are suddenly slow, add an index on users.email")
	a.State().MarkChange(filepath.Join(a.cfg.Root, "query.sql"), tools.Delta{})
	if note := a.checklistEnd(context.Background(), false); note == "" {
		t.Fatal("not held once")
	}
	a.checklistUserWrote("now add one on users.name too")
	time.Sleep(10 * time.Millisecond)
	a.State().MarkChange(filepath.Join(a.cfg.Root, "query.sql"), tools.Delta{})
	if note := a.checklistEnd(context.Background(), false); note != "" {
		t.Fatalf("held again for the next message: %s", note)
	}
	// A list of the user's is held again at the next message.
	b, _, _, _ := clAgent(t, nil, true)
	b.State().LockChecklist(b.env, &checklist.List{Plan: ".kyro/plans/x.md", Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "run"}}}, "you", true)
	for i, w := range []string{"build it", "go on"} {
		b.checklistUserWrote(w)
		time.Sleep(10 * time.Millisecond)
		b.State().MarkChange(filepath.Join(b.cfg.Root, "x.js"), tools.Delta{})
		if note := b.checklistEnd(context.Background(), false); note == "" {
			t.Fatalf("message %d not held", i+1)
		}
	}
}

// Q8: /checklist off goes into the session log at once.
func TestDropChecklistLogged(t *testing.T) {
	a, _, _, _ := clAgent(t, nil, true)
	a.State().LockChecklist(a.env, &checklist.List{Items: []checklist.Item{{ID: "A1", Text: "x", Must: true, Proof: "run"}}}, "you", true)
	if !a.DropChecklist("you dropped it with /checklist off") || a.State().Checklist() != nil || a.DropChecklist("again") {
		t.Fatal("drop")
	}
}
