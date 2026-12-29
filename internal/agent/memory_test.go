package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

const memTestSlug = "app-0a1b2c3d"

// memTest is an agent with a memory of its own on a fake model server that
// gives the replies in order ("Done." after them).
type memTest struct {
	a        *Agent
	root     string
	store    *memory.Store
	seen     *[][]provider.Message
	on, auto bool
}

func newMemTest(t *testing.T, replies ...string) *memTest {
	t.Helper()
	return newMemTestUI(t, &recUI{}, true, replies...)
}

func newMemTestUI(t *testing.T, ui UI, headless bool, replies ...string) *memTest {
	t.Helper()
	home := t.TempDir() // ~ is a test's own: no real ~/.ssh/config
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var seen [][]provider.Message
	srv := fakeQwen(t, replies, &seen)
	t.Cleanup(srv.Close)
	mt := &memTest{seen: &seen, on: true, auto: true}
	mt.store = memory.Open(filepath.Join(t.TempDir(), "memory"), memory.Options{Guard: tools.MemoryGuard, SSHConfig: "-"})
	mt.root = t.TempDir()
	c := provider.New(srv.URL, "")
	mt.a = New(Config{
		Root: mt.root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "qwen3.8-flash-next", Context: 262144}},
		Mode: permission.Full, Headless: headless, System: "test system", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Memory: mt.store, MemProject: memTestSlug, MemoryMode: func() (bool, bool) { return mt.on, mt.auto },
	}, ui)
	return mt
}

func (mt *memTest) run(t *testing.T, text string) {
	t.Helper()
	if err := mt.a.Run(context.Background(), text); err != nil {
		t.Fatal(err)
	}
}

// sent is every message the server was sent, as text, request by request.
func (mt *memTest) sent() []string {
	var out []string
	for _, req := range *mt.seen {
		var b strings.Builder
		for _, m := range req {
			b.WriteString(m.Role + ": " + fmt.Sprint(m.Content) + "\n")
		}
		out = append(out, b.String())
	}
	return out
}

// lastUser is the last request's last user message.
func (mt *memTest) lastUser() string {
	reqs := *mt.seen
	req := reqs[len(reqs)-1]
	for i := len(req) - 1; i >= 0; i-- {
		if req[i].Role == "user" {
			return fmt.Sprint(req[i].Content)
		}
	}
	return ""
}

// fakeSSH writes a stand-in for ssh into the project (run as ./ssh, never
// the real one) that prints its words and exits with code.
func fakeSSH(t *testing.T, root string, code int) {
	t.Helper()
	os.WriteFile(filepath.Join(root, "ssh"), []byte(fmt.Sprintf("#!/bin/sh\necho \"fake ssh: $*\"\nexit %d\n", code)), 0o755)
}

func shellCall(cmd string) string {
	return call("run_shell_command", map[string]string{"command": cmd})
}

// What the message names comes on the user's message, never in the system
// prompt, and only once a conversation.
func TestRecallNoteOnUserMessageNotSystem(t *testing.T) {
	mt := newMemTest(t)
	mt.store.Save(memory.Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50); deploy with deploy/deploy.sh.", Hosts: []string{"192.0.2.50", "ct132"}})
	mt.run(t, "the page on CT 132 is slow, look at it")
	req := (*mt.seen)[0]
	if strings.Contains(fmt.Sprint(req[0].Content), "charades") || req[0].Role != "system" {
		t.Fatalf("the system prompt holds no note: %v", req[0].Content)
	}
	user := mt.lastUser()
	if !strings.Contains(user, "<system-reminder>") || !strings.Contains(user, "[Kyro] From memory (the message names CT 132); search memory for more:\n- [u-") ||
		!strings.Contains(user, "] host · ct132 charades: The charades page runs in LXC CT 132") {
		t.Fatalf("the note on the message: %q", user)
	}
	mt.run(t, "and CT 132 again")
	if strings.Contains(mt.lastUser(), "From memory") {
		t.Fatal("shown once a conversation")
	}
	mt.a.Reset()
	mt.run(t, "CT 132 in a new conversation")
	if !strings.Contains(mt.lastUser(), "From memory") {
		t.Fatal("a new conversation is shown it again")
	}
}

// A task that stands on its own reads nothing from memory.
func TestNoMemoryReadOnUnrelatedRequest(t *testing.T) {
	mt := newMemTest(t)
	mt.store.Save(memory.Note{Kind: "project", Subject: "deploy", Text: "Deploys need the VPN.", Project: memTestSlug})
	mt.store.Record([]memory.HostUse{{Kind: "ssh", Address: "web"}}, memory.Activity{Commands: []string{"uptime"}})
	for _, msg := range []string{"write fizzbuzz.py", "deploy the page", "make the web page faster"} {
		mt.run(t, msg)
		if strings.Contains(mt.lastUser(), "memory") {
			t.Fatalf("%q read memory: %q", msg, mt.lastUser())
		}
	}
}

// A command that reaches a machine records it at the turn's end, with what
// was run there, also when the remote command failed (exit 3: the machine
// was reached); ssh's own failure (255) records nothing.
func TestHostCaptureFromShell(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh root@192.0.2.4 'systemctl status nginx'"), "It is stopped.")
	fakeSSH(t, mt.root, 3)
	mt.run(t, "is nginx running there?")
	hosts := mt.store.Hosts()
	if len(hosts) != 1 || hosts[0].Address != "192.0.2.4" || hosts[0].Users[0] != "root" {
		t.Fatalf("recorded: %+v", hosts)
	}
	act := hosts[0].Activity[0]
	if act.OK || strings.Join(act.Commands, "; ") != "systemctl status nginx" || act.Project != mt.root && !strings.HasSuffix(act.Project, filepath.Base(mt.root)) {
		t.Fatalf("its activity: %+v", act)
	}
}

func TestRecordsNonZeroExit(t *testing.T) {
	for _, c := range []struct {
		code   int
		record bool
		ok     bool
	}{{0, true, true}, {1, true, false}, {3, true, false}, {255, false, false}} {
		mt := newMemTest(t, shellCall("./ssh admin@192.0.2.9 'grep x /etc/hosts'"), "Done.")
		fakeSSH(t, mt.root, c.code)
		mt.run(t, "check it")
		hosts := mt.store.Hosts()
		if (len(hosts) == 1) != c.record || c.record && hosts[0].Activity[0].OK != c.ok {
			t.Errorf("exit %d: %+v", c.code, hosts)
		}
	}
	// A copy is recorded only when it worked.
	mt := newMemTest(t)
	res := tools.Result{Content: "exit_code: 1\nstderr:\nscp: /srv: Permission denied\n", Exit: 1, Ran: true}
	mt.a.memoryTurnNote("copy it")
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "scp a.txt root@192.0.2.50:/srv/"}, res)
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "ssh root@192.0.2.51 uptime"}, tools.Result{Content: "exit_code: 255\nstderr:\nssh: connect to host 192.0.2.51 port 22: Connection timed out\n", Exit: 255, Ran: true})
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "ssh root@192.0.2.52 uptime"}, tools.Result{Content: "exit_code: -1\n", Exit: -1, Ran: true})
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "ssh root@192.0.2.53 uptime"}, tools.Result{Exit: -1})
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "ssh root@192.0.2.54 uptime; echo done"}, tools.Result{Content: "exit_code: 0\nstdout:\ndone\nstderr:\nssh: Could not resolve hostname 192.0.2.54: no\n", Exit: 0, Ran: true})
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "ssh root@192.0.2.55 uptime", "is_background": true}, tools.Result{Exit: -1, Ran: true})
	mt.a.memoryTurnDone()
	if hosts := mt.store.Hosts(); len(hosts) != 0 {
		t.Fatalf("nothing reached: %+v", hosts)
	}
}

// What a machine's record keeps of a command has its secrets hidden: a
// password in the command is kept as [hidden].
func TestActivityScrubbed(t *testing.T) {
	mt := newMemTest(t)
	mt.a.memoryTurnNote("restore the database")
	ok := tools.Result{Content: "exit_code: 0\nstdout:\nok\n", Exit: 0, Ran: true}
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": `ssh root@192.0.2.4 "PGPASSWORD=Tr0ub4dor3xyzQ psql -c 'select 1'"`}, ok)
	mt.a.memoryTurnDone()
	h, found := mt.store.Host("192.0.2.4")
	if !found {
		t.Fatal(mt.store.Hosts())
	}
	if c := strings.Join(h.Activity[0].Commands, " "); strings.Contains(c, "Tr0ub4dor3xyzQ") || !strings.Contains(c, tools.Hidden) {
		t.Fatalf("kept: %q", c)
	}
}

// A password a program takes by a flag of its own is never kept in the
// machine's record, so a conversation in another project that names the
// machine is not shown it.
func TestRecordedPasswordNotRecalled(t *testing.T) {
	mt := newMemTest(t, shellCall(`./ssh root@192.0.2.5 "mysql -uroot -pHunter2xyz -e 'show databases'"`), "Listed.")
	fakeSSH(t, mt.root, 0)
	mt.run(t, "list the databases")
	h, found := mt.store.Host("192.0.2.5")
	if !found {
		t.Fatal(mt.store.Hosts())
	}
	if c := strings.Join(h.Activity[0].Commands, " "); c != "mysql -uroot -p[hidden] -e 'show databases'" {
		t.Fatalf("kept: %q", c)
	}
	other := memory.Open(mt.store.Root(), memory.Options{Guard: tools.MemoryGuard, SSHConfig: "-"})
	hits := other.Recall("is mysql still up on 192.0.2.5?", "other-0b1c2d3e", map[string]bool{})
	if len(hits) != 1 || hits[0].Host == nil {
		t.Fatalf("recalled: %+v", hits)
	}
	if lines := memory.FormatHits(hits, 1800); strings.Contains(lines, "Hunter2xyz") || !strings.Contains(lines, "-p[hidden]") {
		t.Fatalf("shown: %s", lines)
	}
}

// ssh -T git@github.com is git's, not a machine: nothing recorded, no
// reminder, no step more.
func TestGitRemoteNotAMachine(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh -T git@github.com"), "Your key works.")
	fakeSSH(t, mt.root, 1)
	mt.run(t, "does my github key work?")
	if hosts := mt.store.Hosts(); len(hosts) != 0 {
		t.Fatalf("recorded: %+v", hosts)
	}
	if all := strings.Join(mt.sent(), "\n"); strings.Contains(all, "memory has no note") || len(*mt.seen) != 2 {
		t.Fatalf("%d requests: %s", len(*mt.seen), all)
	}
}

// In host mode the machine is recorded when it is turned on, and every
// command run there is work on it; a bare pct is a container on it.
func TestHostModeRecorded(t *testing.T) {
	mt := newMemTest(t)
	h, err := tools.ParseHost("root@192.0.2.4", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mt.a.SetHost(h)
	hosts := mt.store.Hosts()
	if len(hosts) != 1 || hosts[0].Address != "192.0.2.4" || len(hosts[0].Activity) != 1 {
		t.Fatalf("host mode's machine: %+v", hosts)
	}
	mt.a.SetHost(nil)
}

func TestHostModeCommandsAreActivity(t *testing.T) {
	mt := newMemTest(t)
	h, _ := tools.ParseHost("root@192.0.2.4", t.TempDir())
	mt.a.env.Remote.Set(h) // host mode, without the connection SetHost would close
	defer mt.a.env.Remote.Set(nil)
	mt.a.memoryTurnNote("deploy it")
	ok := tools.Result{Content: "exit_code: 0\nstdout:\nok\n", Exit: 0, Ran: true}
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "systemctl reload nginx"}, ok)
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "pct exec 132 -- systemctl reload nginx"}, ok)
	mt.a.memoryAfterTool("run_shell_command", map[string]any{"command": "uptime"}, tools.Result{Content: "exit_code: 255\n", Exit: 255, Ran: true})
	mt.a.memoryTurnDone()
	host, ok1 := mt.store.Host("192.0.2.4")
	ct, ok2 := mt.store.Host("192.0.2.4#ct132")
	if !ok1 || !ok2 {
		t.Fatalf("both: %+v", mt.store.Hosts())
	}
	if got := strings.Join(host.Activity[len(host.Activity)-1].Commands, "; "); got != "systemctl reload nginx; pct exec 132 -- systemctl reload nginx" {
		t.Fatalf("the host's work: %q", got)
	}
	if got := strings.Join(ct.Activity[0].Commands, "; "); got != "systemctl reload nginx" || ct.Via != "192.0.2.4" || !ct.Is("LXC 132") {
		t.Fatalf("the container's: %q %+v", got, ct)
	}
}

// Host mode on a machine memory knows: what it knows joins the host-on
// note on the next message.
func TestHostModeRecallNote(t *testing.T) {
	mt := newMemTest(t)
	mt.store.Save(memory.Note{Kind: "host", Text: "The Proxmox host; containers 132 and 133 hold the pages.", Hosts: []string{"192.0.2.4"}})
	h, _ := tools.ParseHost("root@192.0.2.4:/srv", t.TempDir())
	mt.a.SetHost(h)
	defer mt.a.SetHost(nil)
	mt.run(t, "hello")
	user := mt.lastUser()
	if !strings.Contains(user, "Host mode is on") || !strings.Contains(user, "[Kyro] From memory (host mode works on 192.0.2.4); search memory for more:\n- [u-") || !strings.Contains(user, "The Proxmox host") {
		t.Fatalf("the host-on note: %q", user)
	}
}

// The first command that reaches a machine memory knows gets what it
// knows on its result, once a conversation.
func TestHostFirstContactNote(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh root@192.0.2.4 uptime"), shellCall("./ssh root@192.0.2.4 df -h"), "Fine.")
	fakeSSH(t, mt.root, 0)
	mt.store.Save(memory.Note{Kind: "host", Subject: "proxmox", Text: "The Proxmox host holds the containers.", Hosts: []string{"192.0.2.4"}})
	mt.run(t, "check the box")
	var results []string
	for _, m := range (*mt.seen)[len(*mt.seen)-1] {
		if m.Role == "tool" {
			results = append(results, fmt.Sprint(m.Content))
		}
	}
	if len(results) < 2 || !strings.Contains(results[0], "[Kyro] From memory (this command reaches 192.0.2.4); search memory for more:") || strings.Contains(results[1], "From memory") {
		t.Fatalf("results: %q", results)
	}
	if strings.Contains(strings.Join(mt.sent(), ""), "memory has no note about it") {
		t.Fatal("a machine with a note is not reminded of")
	}
}

// A machine worked on that memory has no note of: one reminder, once a
// conversation.
func TestReminderOncePerMachine(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh root@192.0.2.4 'pct exec 132 -- systemctl reload nginx'"), "Reloaded.", "OK.", shellCall("./ssh root@192.0.2.4 'pct exec 132 -- uptime'"), "Up.", "Fine.")
	fakeSSH(t, mt.root, 0)
	mt.run(t, "reload nginx")
	want := "[Kyro] You worked on 192.0.2.4 CT 132 and memory has no note about it. If you learned what a later conversation will need (what runs there, where its files are, how to deploy), save it with the memory tool (kind host, hosts: 192.0.2.4, CT 132 and the name the user calls it); otherwise just finish."
	n := strings.Count(strings.Join(mt.sent(), "\n"), want)
	if n == 0 {
		t.Fatalf("the reminder: %q", mt.sent())
	}
	before := len(*mt.seen)
	mt.run(t, "is it up?")
	for _, s := range mt.sent()[before:] {
		if strings.Contains(s[strings.LastIndex(s, "user: "):], "memory has no note") {
			t.Fatal("once a conversation")
		}
	}
	// A machine with a note is not asked about.
	mt2 := newMemTest(t, shellCall("./ssh root@192.0.2.4 'pct exec 132 -- uptime'"), "Up.")
	fakeSSH(t, mt2.root, 0)
	mt2.store.Save(memory.Note{Kind: "host", Text: "CT 132 holds the page.", Hosts: []string{"LXC 132"}})
	mt2.run(t, "uptime of it")
	if strings.Contains(strings.Join(mt2.sent(), ""), "memory has no note") {
		t.Fatal("LXC 132 is CT 132")
	}
}

// "remember" with nothing saved: one reminder, one step more at most, both
// reminders in one note.
func TestRememberReminder(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh root@192.0.2.7 uptime"), "Noted.", "I will.")
	fakeSSH(t, mt.root, 0)
	mt.run(t, "remember that the staging box is 192.0.2.7")
	reqs := len(*mt.seen)
	last := mt.lastUser()
	if !strings.Contains(last, memRememberNote) || !strings.Contains(last, "You worked on 192.0.2.7") {
		t.Fatalf("both in one note: %q", last)
	}
	if reqs != 3 {
		t.Fatalf("one step more: %d requests", reqs)
	}
	// A save in the turn is what was asked.
	mt2 := newMemTest(t, call("memory", map[string]string{"action": "save", "kind": "user", "text": "The staging box is 192.0.2.7."}), "Saved.")
	mt2.run(t, "please remember the staging box is 192.0.2.7")
	if strings.Contains(strings.Join(mt2.sent(), ""), memRememberNote) || len(mt2.store.Notes(memory.User, "")) != 1 {
		t.Fatalf("saved, no reminder: %q", mt2.sent())
	}
}

func TestRememberSatisfiedByKyroMD(t *testing.T) {
	ui := &recUI{answers: []PermissionAnswer{{Allow: true}, {Allow: true}}} // Kyro asks before it changes KYRO.md
	mt := newMemTestUI(t, ui, false, call("write_file", map[string]string{"file_path": "KYRO.md", "content": "Always use pnpm."}), "Added to KYRO.md.")
	mt.run(t, "remember to always use pnpm here")
	if b, err := os.ReadFile(filepath.Join(mt.root, "KYRO.md")); err != nil || !strings.Contains(string(b), "pnpm") {
		t.Fatalf("KYRO.md: %q %v", b, err)
	}
	if strings.Contains(strings.Join(mt.sent(), ""), memRememberNote) {
		t.Fatal("a rule in KYRO.md is what was asked")
	}
}

// Automatic saving off: no machine recorded, no reminder; the first
// message says so once.
func TestAutoOffNoRecordsNoReminders(t *testing.T) {
	mt := newMemTest(t, shellCall("./ssh root@192.0.2.4 uptime"), "Up.")
	mt.auto = false
	fakeSSH(t, mt.root, 0)
	mt.run(t, "remember to check 192.0.2.4")
	all := strings.Join(mt.sent(), "")
	if len(mt.store.Hosts()) != 0 || strings.Contains(all, "memory has no note") || strings.Contains(all, memRememberNote) {
		t.Fatal("nothing automatic")
	}
	if !strings.Contains(fmt.Sprint((*mt.seen)[0][1].Content), memAutoOffNote) {
		t.Fatalf("the first message: %v", (*mt.seen)[0][1].Content)
	}
	mt.run(t, "again")
	if strings.Contains(mt.lastUser(), memAutoOffNote) {
		t.Fatal("told once")
	}
}

// Memory off: nothing found, nothing recorded, the tool refuses, and the
// first message says so.
func TestMemoryOffConversation(t *testing.T) {
	mt := newMemTest(t, call("memory", map[string]string{"action": "search", "query": "CT 132"}), "Nothing.")
	mt.on = false
	mt.store.Save(memory.Note{Kind: "host", Text: "CT 132 holds the page.", Hosts: []string{"ct132"}})
	mt.run(t, "look at CT 132")
	all := strings.Join(mt.sent(), "")
	if strings.Contains(all, "From memory") || !strings.Contains(all, memOffNote) || !strings.Contains(all, "Memory is off in this conversation") {
		t.Fatalf("off: %q", all)
	}
}

// The memory tool runs without a question in every mode, and the old
// names reach it.
func TestMemoryLegacyAliases(t *testing.T) {
	mt := newMemTest(t,
		call("save_memory", map[string]string{"fact": "The check command is make test."}),
		call("remember", map[string]string{"text": "The staging box is 192.0.2.7.", "kind": "user"}),
		call("memory_search", map[string]string{"query": "staging box"}),
		"Done.")
	mt.a.SetMode(permission.Ask)
	mt.run(t, "keep these")
	if len(mt.store.Notes(memory.Project, memTestSlug)) != 1 || len(mt.store.Notes(memory.User, "")) != 1 {
		t.Fatalf("saved: %+v %+v", mt.store.Notes(memory.Project, memTestSlug), mt.store.Notes(memory.User, ""))
	}
	if !strings.Contains(strings.Join(mt.sent(), ""), "1 note, 0 machines") {
		t.Fatalf("the search: %q", mt.sent())
	}
	if ui := mt.a.ui.(*recUI); len(ui.asked) != 0 {
		t.Fatalf("asked: %+v", ui.asked)
	}
}

// What memory showed is forgotten with the conversation, in a new one, one
// reopened and a compaction's summary.
func TestMemoryForgetOnFreshStart(t *testing.T) {
	mt := newMemTest(t)
	mt.store.Save(memory.Note{Kind: "host", Text: "CT 132 holds the page.", Hosts: []string{"ct132"}})
	mt.run(t, "CT 132?")
	mt.a.LoadMessages(mt.a.Messages())
	mt.run(t, "CT 132 again")
	if !strings.Contains(mt.lastUser(), "From memory") {
		t.Fatal("a reopened conversation is told again")
	}
	_ = time.Now
}

// What memory brought for a message is shown, as a line of Kyro's under
// it: what, and what in the message named it; nothing when it brought
// nothing.
func TestRecallShownOnScreen(t *testing.T) {
	ui := &recUI{}
	mt := newMemTestUI(t, ui, true)
	mt.store.Save(memory.Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50).", Hosts: []string{"192.0.2.50", "ct132"}})
	mt.run(t, "write fizzbuzz.py")
	mt.run(t, "the page on CT 132 is slow, look at it")
	var lines []string
	ui.mu.Lock()
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.HasPrefix(e.Text, "From memory:") {
			lines = append(lines, e.Text)
		}
	}
	ui.mu.Unlock()
	if len(lines) != 1 || lines[0] != "From memory: ct132 charades (the message names CT 132)" {
		t.Fatalf("lines: %q", lines)
	}
}
