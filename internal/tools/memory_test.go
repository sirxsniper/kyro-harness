package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

const memSlug = "charades-1a2b3c4d"

// memEnv is an env with a memory of its own.
func memEnv(t *testing.T) *Env {
	t.Helper()
	env := newEnv(t)
	env.Memory = memory.Open(filepath.Join(t.TempDir(), "memory"), memory.Options{Guard: MemoryGuard, SSHConfig: "-"})
	env.MemProject = memSlug
	env.SessionPath = filepath.Join(t.TempDir(), "2026-12-28T12-00-05.jsonl")
	return env
}

var reRef = func(s string) string {
	for _, f := range strings.Fields(s) {
		f = strings.Trim(f, ".,()[]")
		if strings.HasPrefix(f, "u-") || strings.HasPrefix(f, "p-") {
			return f
		}
	}
	return ""
}

func TestMemoryToolActions(t *testing.T) {
	env := memEnv(t)
	m := MemoryTool{}
	r := run(t, env, m, map[string]any{"action": "save", "kind": "host", "subject": "ct132 charades", "text": "The charades page runs in LXC CT 132 (192.0.2.50) on Proxmox 192.0.2.4.", "hosts": []any{"192.0.2.4", "CT 132", "charades"}})
	if r.IsError || !strings.HasPrefix(r.Content, "Saved u-") || !strings.Contains(r.Content, "(yours, every project)") || r.Display != "saved · "+firstLine("The charades page runs in LXC CT 132 (192.0.2.50) on Proxmox 192.0.2.4.", 70) {
		t.Fatalf("save: %+v", r)
	}
	uid := reRef(r.Content)
	n := env.Memory.Notes(memory.User, "")[0]
	if n.Source != "model" || n.Session != "2026-12-28T12-00-05" || len(n.Hosts) != 3 {
		t.Fatalf("its record: %+v", n)
	}
	// The same subject updates it, quoting what it said.
	r = run(t, env, m, map[string]any{"action": "save", "kind": "host", "subject": "CT132 charades", "text": "The charades page runs in LXC CT 132 (192.0.2.50); deploy with deploy/deploy.sh."})
	if r.IsError || !strings.HasPrefix(r.Content, "Updated "+uid+" (it said: «The charades page runs in LXC CT 132") || r.Display != "updated · "+firstLine("The charades page runs in LXC CT 132 (192.0.2.50); deploy with deploy/deploy.sh.", 70) {
		t.Fatalf("same subject: %+v", r)
	}
	r = run(t, env, m, map[string]any{"action": "save", "kind": "host", "subject": "ct132 charades", "text": "Backups of it go to the NAS every night at three."})
	if !strings.Contains(r.Content, "That replaced a different fact; if it still holds, add it back with update or save it under its own subject.") {
		t.Fatalf("a different fact: %s", r.Content)
	}
	// A project note by default for kind decision.
	r = run(t, env, m, map[string]any{"action": "save", "kind": "decision", "text": "We deploy with rsync rather than scp because of the many small files."})
	pid := reRef(r.Content)
	if !strings.HasPrefix(pid, "p-") {
		t.Fatalf("a project note: %s", r.Content)
	}
	// Similar, not the same: named.
	r = run(t, env, m, map[string]any{"action": "save", "kind": "decision", "text": "We deploy with rsync rather than scp because of the many small files and links."})
	if !strings.Contains(r.Content, "Similar note "+pid+": «We deploy with rsync") && !strings.HasPrefix(r.Content, "Updated "+pid) {
		t.Fatalf("similar: %s", r.Content)
	}
	// Search: a container, an address, words.
	r = run(t, env, m, map[string]any{"action": "search", "query": "CT 132"})
	if r.IsError || !strings.HasPrefix(r.Content, "1 note, 0 machines (yours and this project's; scope all searches every project):\n- ["+uid+"] host · ct132 charades · ") || r.Display != "searched · 1 found" {
		t.Fatalf("search: %+v", r)
	}
	if r := run(t, env, m, map[string]any{"action": "search", "query": "penguins"}); !strings.Contains(r.Content, "Nothing in memory matches «penguins»") || r.Display != "searched · 0 found" {
		t.Fatalf("nothing: %+v", r)
	}
	// Update and forget by id.
	r = run(t, env, m, map[string]any{"action": "update", "id": pid, "text": "We deploy with rsync -a --delete."})
	if r.IsError || !strings.HasPrefix(r.Content, "Updated "+pid+" (it said: «We deploy with rsync rather than scp") {
		t.Fatalf("update: %+v", r)
	}
	r = run(t, env, m, map[string]any{"action": "forget", "id": pid})
	if r.IsError || !strings.HasPrefix(r.Content, "Forgot "+pid+" («We deploy with rsync -a --delete.»)") || r.Display != "forgot · We deploy with rsync -a --delete." {
		t.Fatalf("forget: %+v", r)
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"action": "update", "text": "x"}, "No memory note ID: search memory to find its id."},
		{map[string]any{"action": "forget", "id": pid}, "no memory note"},
		{map[string]any{"action": "forget", "id": "../../etc/passwd"}, "No memory note"},
		{map[string]any{"action": "forget", "id": "p:other-00000000/20261201-090000"}, "another project's note: change it from that project."},
		{map[string]any{"action": "save", "text": strings.Repeat("x", 601)}, "A memory note holds one fact in at most 600 characters: split this into notes of their own."},
		{map[string]any{"action": "save", "text": "x", "scope": "all"}, "all is for search"},
		{map[string]any{"action": "fly"}, `memory has no action "fly"`},
	} {
		if r := run(t, env, m, c.args); !r.IsError || !strings.Contains(r.Content, c.want) {
			t.Errorf("%v: %s", c.args, r.Content)
		}
	}
}

func TestSecretRefused(t *testing.T) {
	env := memEnv(t)
	for _, text := range []string{
		"The root password is $KYRO_SECRET_1.",
		"Log in with KYRO_SECRET_2 on the box.",
		"The API key is sk-ant-api03-" + strings.Repeat("a1B2", 20) + ".",
		"password: Tr0ub4dor&3xyz",
	} {
		r := run(t, env, MemoryTool{}, map[string]any{"action": "save", "text": text})
		if !r.IsError || r.Content != memSecret {
			t.Errorf("%q: %s", text, r.Content)
		}
	}
	if r := run(t, env, MemoryTool{}, map[string]any{"action": "save", "text": "Key login as root works on 192.0.2.4."}); r.IsError {
		t.Fatalf("how to get in is fine: %s", r.Content)
	}
}

func TestNotesCapTool(t *testing.T) {
	env := memEnv(t)
	env.Memory = memory.Open(t.TempDir(), memory.Options{MaxNotes: 1, SSHConfig: "-"})
	run(t, env, MemoryTool{}, map[string]any{"action": "save", "text": "one fact about zebras"})
	r := run(t, env, MemoryTool{}, map[string]any{"action": "save", "text": "another about penguins"})
	if !r.IsError || r.Content != "Memory for this project holds 1,000 notes, the most it keeps: forget or merge some in /memory first." {
		t.Fatalf("full: %s", r.Content)
	}
}

// save_memory's calls (fact, id, delete) and the aliases' (memory_search
// with a query, remember with a text) still work.
func TestMemoryToolLegacyArgs(t *testing.T) {
	env := memEnv(t)
	m := MemoryTool{}
	r := run(t, env, m, map[string]any{"fact": "The check command is python3 -m unittest -q."})
	if r.IsError || !strings.HasPrefix(r.Content, "Saved p-") {
		t.Fatalf("fact: %+v", r)
	}
	id := strings.TrimPrefix(reRef(r.Content), "p-")
	r = run(t, env, m, map[string]any{"id": id, "fact": "The check command is make test."})
	if r.IsError || !strings.HasPrefix(r.Content, "Updated p-"+id) {
		t.Fatalf("a bare id updates: %+v", r)
	}
	r = run(t, env, m, map[string]any{"query": "check command"})
	if r.IsError || !strings.Contains(r.Content, "make test") {
		t.Fatalf("memory_search {query}: %+v", r)
	}
	r = run(t, env, m, map[string]any{"text": "The staging box is 192.0.2.7."})
	if r.IsError || !strings.HasPrefix(r.Content, "Saved p-") {
		t.Fatalf("remember {text}: %+v", r)
	}
	r = run(t, env, m, map[string]any{"id": "p-" + id, "delete": true})
	if r.IsError || !strings.HasPrefix(r.Content, "Forgot p-"+id) {
		t.Fatalf("id + delete: %+v", r)
	}
	if r := run(t, env, m, map[string]any{}); !r.IsError {
		t.Fatal("nothing asked")
	}
	// Hosts as text, as calls written as text give them.
	r = run(t, env, m, map[string]any{"action": "save", "kind": "host", "text": "The NAS is 192.0.2.9.", "hosts": `["192.0.2.9","nas"]`})
	if r.IsError || len(env.Memory.Notes(memory.User, "")[0].Hosts) != 2 {
		t.Fatalf("hosts as JSON text: %+v %+v", r, env.Memory.Notes(memory.User, ""))
	}
}

func TestMemoryOffRefuses(t *testing.T) {
	env := memEnv(t)
	env.MemoryMode = func() (bool, bool) { return false, false }
	for _, a := range []string{"search", "save", "update", "forget"} {
		r := run(t, env, MemoryTool{}, map[string]any{"action": a, "text": "x", "query": "x", "id": "u-20261228-120000"})
		if !r.IsError || r.Content != memOff {
			t.Errorf("%s: %s", a, r.Content)
		}
	}
	if r := run(t, newEnv(t), MemoryTool{}, map[string]any{"action": "search", "query": "x"}); r.Content != memNotHere {
		t.Fatalf("no memory: %s", r.Content)
	}
}

func TestSubagentSearchOnly(t *testing.T) {
	env := memEnv(t)
	run(t, env, MemoryTool{}, map[string]any{"action": "save", "text": "The page builds with npm run build."})
	env.Sub = "explorer"
	if r := run(t, env, MemoryTool{}, map[string]any{"action": "search", "query": "build"}); r.IsError || !strings.Contains(r.Content, "npm run build") {
		t.Fatalf("a subagent searches: %s", r.Content)
	}
	for _, a := range []string{"save", "update", "forget"} {
		r := run(t, env, MemoryTool{}, map[string]any{"action": a, "text": "x", "id": "p-20261228-120000"})
		if !r.IsError || r.Content != memSubagent {
			t.Errorf("%s: %s", a, r.Content)
		}
	}
	if r := run(t, env, MemoryTool{}, map[string]any{"fact": "x"}); r.Content != memSubagent {
		t.Fatalf("a legacy save too: %s", r.Content)
	}
}

// The search shows machines with what was done there, from every project
// it was used in.
func TestMemorySearchMachines(t *testing.T) {
	env := memEnv(t)
	at := time.Date(2026, 12, 28, 12, 5, 0, 0, time.Local)
	env.Memory.Record(memory.ParseHostCommands(`ssh root@192.0.2.4 "pct exec 132 -- systemctl reload nginx"`, nil), memory.Activity{At: at, Project: `D:\Projects\charades`, Commands: []string{"pct exec 132 -- systemctl reload nginx"}, OK: true})
	env.Memory.Record(memory.ParseHostCommands(`ssh root@192.0.2.4 "pct push 132 dist.tar.gz /srv/blockwood/dist.tar.gz"`, nil), memory.Activity{At: at.Add(-26 * time.Hour), Project: `D:\Projects\blockwood`, Commands: []string{"pct push 132 dist.tar.gz /srv/blockwood/dist.tar.gz"}, OK: true})
	r := run(t, env, MemoryTool{}, map[string]any{"action": "search", "query": "LXC 132"})
	want := "0 notes, 1 machine (yours and this project's; scope all searches every project):\n- machine 192.0.2.4 CT 132 (root) · first 27 Dec, last 28 Dec 12:05 · used in charades, blockwood\n    28 Dec 12:05 charades: pct exec 132 -- systemctl reload nginx\n    27 Dec 10:05 blockwood: pct push 132 dist.tar.gz /srv/blockwood/dist.tar.gz"
	if r.Content != want {
		t.Fatalf("got\n%s\nwant\n%s", r.Content, want)
	}
}

// The old helpers work over the store: /memory and Kyro Desktop's list use
// them until they use the store themselves.
func TestMemorySaveChangeForget(t *testing.T) {
	env := newEnv(t)
	id, err := SaveMemoryNote(env.MemDir, "The check command is python3 -m unittest -q.")
	if err != nil {
		t.Fatal(err)
	}
	notes := MemoryNotes(env.MemDir)
	if len(notes) != 1 || notes[0].ID != id || notes[0].Text != "The check command is python3 -m unittest -q." {
		t.Fatalf("%+v", notes)
	}
	if got := LoadMemory(env.MemDir, 6000); len(got) != 1 || got[0] != "["+id+"] The check command is python3 -m unittest -q." {
		t.Fatalf("%q", got)
	}
	if old, err := UpdateMemoryNote(env.MemDir, id, "The check command is make test."); err != nil || old != "The check command is python3 -m unittest -q." || MemoryNotes(env.MemDir)[0].Text != "The check command is make test." {
		t.Fatalf("change: %q %v", old, err)
	}
	// The memory tool sees what /memory saved, and keeps its old text.
	store := memory.Open(filepath.Dir(env.MemDir), memory.Options{SSHConfig: "-"})
	if n := store.Notes(memory.Project, filepath.Base(env.MemDir)); len(n) != 1 || n[0].Previous != "The check command is python3 -m unittest -q." {
		t.Fatalf("the store's: %+v", n)
	}
	if old, err := DeleteMemoryNote(env.MemDir, id); err != nil || old != "The check command is make test." || len(MemoryNotes(env.MemDir)) != 0 {
		t.Fatalf("forget: %q %v", old, err)
	}
	for _, bad := range []string{"../../etc/passwd", id, "x"} {
		if _, err := DeleteMemoryNote(env.MemDir, bad); err == nil || !strings.Contains(err.Error(), "no memory") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	a, _ := SaveMemoryNote(env.MemDir, "one")
	b, _ := SaveMemoryNote(env.MemDir, "two")
	if a == b || len(MemoryNotes(env.MemDir)) != 2 {
		t.Fatal("two saved in the same second keep ids of their own")
	}
	// A note an older Kyro saved, plain text, is read as it was.
	os.WriteFile(filepath.Join(env.MemDir, "20261126-141530.md"), []byte("Plain old note.\n"), 0o600)
	if MemoryNotes(env.MemDir)[0].Text != "Plain old note." {
		t.Fatal("plain notes")
	}
}

func TestMemoryToolSchemaSize(t *testing.T) {
	b, _ := json.Marshal(map[string]any{"name": MemoryTool{}.Name(), "description": MemoryTool{}.Description(), "parameters": MemoryTool{}.Schema()})
	t.Logf("memory tool: %d characters", len(b))
	if len(b) > 1400 {
		t.Fatalf("the memory tool is %d characters", len(b))
	}
}

// session_search finds the commands run (an ssh, a deploy) and the
// machines host mode worked on, not only what was said.
func TestSessionSearchFindsCommands(t *testing.T) {
	dir := t.TempDir()
	old, _ := session.New(dir)
	old.Message(provider.Message{Role: "user", Content: "restart the page"})
	args, _ := json.Marshal(map[string]any{"command": "ssh root@192.0.2.4 'pct exec 132 -- systemctl restart nginx'"})
	old.Message(provider.Message{Role: "assistant", Content: "Restarting.", ToolCalls: []provider.ToolCall{{ID: "1", Type: "function", Function: provider.FuncCall{Name: "run_shell_command", Arguments: string(args)}}}})
	old.Message(provider.Message{Role: "tool", ToolCallID: "1", Content: "exit_code: 0"})
	old.Event("host", "root@192.0.2.9")
	old.Message(provider.Message{Role: "assistant", Content: "Done."})
	old.Close()
	env := &Env{Root: t.TempDir(), State: NewState(), SessionsDir: dir}
	r := SessionSearch{}.Run(context.Background(), env, map[string]any{"query": "pct exec 132"})
	if r.IsError || !strings.Contains(r.Content, "$ ssh root@192.0.2.4 'pct exec 132 -- systemctl restart nginx'") {
		t.Fatalf("the command: %s", r.Content)
	}
	if r := (SessionSearch{}).Run(context.Background(), env, map[string]any{"query": "host: root@192.0.2.9"}); !strings.Contains(r.Content, "host: root@192.0.2.9") {
		t.Fatalf("host mode: %s", r.Content)
	}
}

// The commands a session ran are shown with their passwords and tokens
// hidden, as a machine's record keeps them: a search from another project
// finds the command, never the value.
func TestSessionSearchHidesSecrets(t *testing.T) {
	root := t.TempDir()
	nas, other := filepath.Join(root, "nas-1a2b3c4d"), filepath.Join(root, "web-5e6f7a8b")
	old, _ := session.New(nas)
	old.Message(provider.Message{Role: "user", Content: "set the database up"})
	for i, cmd := range []string{
		"mysql -uroot -pHunter2xyz -e 'create database app'",
		"curl -H 'Authorization: Bearer ghp_abcdefghijklmnopqrstuvwxyz0123456789' https://api.example.test/",
		"ssh root@192.0.2.4 'echo admin:Hunter2xyz | chpasswd'",
	} {
		args, _ := json.Marshal(map[string]any{"command": cmd})
		id := fmt.Sprint(i)
		old.Message(provider.Message{Role: "assistant", Content: "Running.", ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FuncCall{Name: "run_shell_command", Arguments: string(args)}}}})
		old.Message(provider.Message{Role: "tool", ToolCallID: id, Content: "exit_code: 0"})
	}
	old.Close()
	env := &Env{Root: t.TempDir(), State: NewState(), SessionsDir: other}
	for q, want := range map[string]string{"mysql": "-p[hidden]", "authorization": "Bearer [hidden]", "chpasswd": "echo [hidden] | chpasswd"} {
		r := SessionSearch{}.Run(context.Background(), env, map[string]any{"query": q, "scope": "all"})
		if !strings.Contains(r.Content, want) || strings.Contains(r.Content, "Hunter2xyz") || strings.Contains(r.Content, "ghp_abcdef") {
			t.Errorf("%s: %s", q, r.Content)
		}
	}
}

func TestSessionSearchAllProjects(t *testing.T) {
	root := t.TempDir()
	mine, theirs := filepath.Join(root, "charades-1a2b3c4d"), filepath.Join(root, "blockwood-5e6f7a8b")
	for _, d := range []struct{ dir, text string }{{mine, "the charades deploy works"}, {theirs, "the blockwood deploy works"}} {
		l, _ := session.New(d.dir)
		l.Message(provider.Message{Role: "user", Content: d.text})
		l.Close()
	}
	env := &Env{Root: t.TempDir(), State: NewState(), SessionsDir: mine}
	env.Memory = memory.Open(t.TempDir(), memory.Options{SSHConfig: "-"})
	env.Memory.SetFolder("blockwood-5e6f7a8b", `D:\Projects\blockwood`)
	env.Memory.Save(memory.Note{Text: "x", Project: "blockwood-5e6f7a8b"})
	if r := (SessionSearch{}).Run(context.Background(), env, map[string]any{"query": "deploy works"}); !strings.Contains(r.Content, "1 session match") {
		t.Fatalf("this project's: %s", r.Content)
	}
	r := SessionSearch{}.Run(context.Background(), env, map[string]any{"query": "deploy works", "scope": "all"})
	if !strings.Contains(r.Content, "2 sessions match") || !strings.Contains(r.Content, `in D:\Projects\blockwood`) || !strings.Contains(r.Content, "in charades") {
		t.Fatalf("every project's: %s", r.Content)
	}
}

// Every project's sessions: the newest 200 at most, and the result says it
// stopped there.
func TestSessionSearchAllCapped(t *testing.T) {
	root := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 205; i++ {
		dir := filepath.Join(root, fmt.Sprintf("p%d-00000000", i%3))
		os.MkdirAll(dir, 0o700)
		p := filepath.Join(dir, base.Add(time.Duration(i)*time.Second).Format("2006-01-02T15-04-05")+".jsonl")
		rec, _ := json.Marshal(map[string]any{"t": base, "kind": "message", "msg": provider.Message{Role: "user", Content: fmt.Sprintf("needle number %d", i)}})
		os.WriteFile(p, append(rec, '\n'), 0o600)
		os.Chtimes(p, base.Add(time.Duration(i)*time.Second), base.Add(time.Duration(i)*time.Second))
	}
	env := &Env{Root: t.TempDir(), State: NewState(), SessionsDir: filepath.Join(root, "p0-00000000")}
	r := SessionSearch{}.Run(context.Background(), env, map[string]any{"query": "needle", "scope": "all", "limit": 20})
	if !strings.Contains(r.Content, "(searched the newest 200 sessions)") || !strings.Contains(r.Content, "needle number 204") || strings.Contains(r.Content, "needle number 4\n") {
		t.Fatalf("%.600s", r.Content)
	}
	files, capped := allSessionFiles(root)
	if len(files) != 200 || !capped {
		t.Fatalf("%d files, capped %v", len(files), capped)
	}
}

// A note about a machine or the user is for every project, whatever scope
// the call gave: the RC live run's M1 model saved its host note on CT 132
// with scope project, and M2's conversation in another project never had
// it recalled (and M4's correction went to a second, project's note).
func TestHostAndUserNotesAreForEveryProject(t *testing.T) {
	env := memEnv(t)
	m := MemoryTool{}
	for _, kind := range []string{"host", "user"} {
		r := run(t, env, m, map[string]any{"action": "save", "kind": kind, "scope": "project", "subject": "charades LXC " + kind, "text": "The charades page runs in LXC CT 132 at 192.0.2.50 on the Proxmox host 192.0.2.4.", "hosts": []any{"192.0.2.4", "CT 132"}})
		if r.IsError || !strings.HasPrefix(r.Content, "Saved u-") || !strings.Contains(r.Content, "(yours, every project: a "+kind+" note is for every project)") {
			t.Fatalf("%s note with scope project: %+v", kind, r)
		}
	}
	if got := env.Memory.Notes(memory.Project, memSlug); len(got) != 0 {
		t.Fatalf("kept as the project's: %+v", got)
	}
	// Another project's conversation has it recalled.
	other := memory.Ref(env.Memory.Notes(memory.User, "")[0], "blockwood-9f8e7d6c")
	if hits := env.Memory.Recall("is nginx still up on CT 132?", "blockwood-9f8e7d6c", map[string]bool{}); len(hits) == 0 {
		t.Fatalf("not recalled in another project (%s)", other)
	}
	// Any other kind keeps the scope it is given.
	if r := run(t, env, m, map[string]any{"action": "save", "kind": "decision", "scope": "project", "text": "We deploy the charades page with rsync."}); !strings.HasPrefix(r.Content, "Saved p-") || strings.Contains(r.Content, "every project") {
		t.Fatalf("a decision: %+v", r)
	}
	if r := run(t, env, m, map[string]any{"action": "save", "kind": "host", "text": "The NAS is 192.0.2.9."}); !strings.HasSuffix(r.Content, "(yours, every project).") {
		t.Fatalf("a host note with no scope: %+v", r)
	}
}

// The rule above holds with recall's index: another project's
// conversation whose index was made before the host note was saved (with
// scope project) has it at its next message, and the correction made to
// that one note after it (M4: CT 132 moved to .51), never the old words;
// a decision saved as this project's, naming the same machine, is
// recalled here and not there.
func TestHostNoteReachesAnotherProjectsIndex(t *testing.T) {
	env := memEnv(t)
	m := MemoryTool{}
	const other = "blockwood-9f8e7d6c"
	recall := func(project string) string {
		return memory.FormatHits(env.Memory.Recall("is nginx still up on CT 132?", project, map[string]bool{}), 0)
	}
	// A note of yours first, so both projects' indexes are made with
	// something in them, then nothing recalled for CT 132.
	if r := run(t, env, m, map[string]any{"action": "save", "kind": "user", "text": "The user prefers British English."}); r.IsError {
		t.Fatalf("user note: %+v", r)
	}
	for _, p := range []string{other, memSlug} {
		if got := recall(p); got != "" {
			t.Fatalf("%s before the host note: %q", p, got)
		}
	}
	r := run(t, env, m, map[string]any{"action": "save", "kind": "host", "scope": "project", "subject": "charades LXC", "text": "The charades page runs in LXC CT 132 at 192.0.2.50.", "hosts": []any{"CT 132"}})
	ref := reRef(r.Content)
	if r.IsError || !strings.HasPrefix(ref, "u-") {
		t.Fatalf("host note with scope project: %+v", r)
	}
	for _, p := range []string{other, memSlug} {
		if got := recall(p); !strings.Contains(got, "["+ref+"]") || !strings.Contains(got, "192.0.2.50") {
			t.Fatalf("%s after the host note: %q", p, got)
		}
	}
	if r := run(t, env, m, map[string]any{"action": "update", "id": ref, "text": "The charades page runs in LXC CT 132 at 192.0.2.51 since the move."}); r.IsError {
		t.Fatalf("update: %+v", r)
	}
	for _, p := range []string{other, memSlug} {
		if got := recall(p); !strings.Contains(got, "192.0.2.51") || strings.Contains(got, "192.0.2.50") || strings.Count(got, "\n") != 0 {
			t.Fatalf("%s after the correction: %q", p, got)
		}
	}
	if r := run(t, env, m, map[string]any{"action": "save", "kind": "decision", "scope": "project", "text": "We deploy the charades page to CT 132 with rsync."}); r.IsError || !strings.HasPrefix(r.Content, "Saved p-") {
		t.Fatalf("decision: %+v", r)
	}
	if here, there := recall(memSlug), recall(other); !strings.Contains(here, "rsync") || strings.Contains(there, "rsync") || !strings.Contains(there, "192.0.2.51") {
		t.Fatalf("a project's decision: here %q, there %q", here, there)
	}
}

// The rule holds through update too. The correction of a host note given
// the scope its save had (project) failed with no project for memory
// notes ("") and was lost, the other project still recalling the old
// words; a project's note made a host note stayed that project's. Now the
// host note stays yours with the correction, and one made a host note
// moves to yours, each saying so; a note of yours of another kind moves
// to this project with scope project, and a project's note moved to yours
// on purpose says nothing of the rule.
func TestUpdateKeepsHostNotesForEveryProject(t *testing.T) {
	env := memEnv(t)
	m := MemoryTool{}
	const other = "blockwood-9f8e7d6c"
	recall := func(msg, project string) string {
		return memory.FormatHits(env.Memory.Recall(msg, project, map[string]bool{}), 0)
	}
	r := run(t, env, m, map[string]any{"action": "save", "kind": "host", "scope": "project", "subject": "charades LXC", "text": "The charades page runs in LXC CT 132 at 192.0.2.50.", "hosts": []any{"CT 132"}})
	ref := reRef(r.Content)
	if !strings.HasPrefix(ref, "u-") {
		t.Fatalf("save: %+v", r)
	}
	u := run(t, env, m, map[string]any{"action": "update", "id": ref, "scope": "project", "text": "The charades page runs in LXC CT 132 at 192.0.2.51 since the move."})
	if u.IsError || !strings.HasPrefix(u.Content, "Updated "+ref+" ") || !strings.Contains(u.Content, "It stays yours, for every project: a host note is for every project.") {
		t.Fatalf("update with scope project: %+v", u)
	}
	for _, p := range []string{other, memSlug} {
		if got := recall("is nginx still up on CT 132?", p); !strings.Contains(got, "192.0.2.51") || strings.Contains(got, "192.0.2.50") {
			t.Fatalf("%s after the correction: %q", p, got)
		}
	}
	if got := env.Memory.Notes(memory.Project, memSlug); len(got) != 0 {
		t.Fatalf("moved to the project: %+v", got)
	}
	// A project's decision made a host note.
	d := run(t, env, m, map[string]any{"action": "save", "kind": "decision", "scope": "project", "text": "The backup box is 192.0.2.77 in CT 140."})
	dref := reRef(d.Content)
	if !strings.HasPrefix(dref, "p-") || recall("what runs on CT 140?", other) != "" {
		t.Fatalf("decision: %+v / %q", d, recall("what runs on CT 140?", other))
	}
	k := run(t, env, m, map[string]any{"action": "update", "id": dref, "kind": "host", "hosts": []any{"CT 140"}})
	if k.IsError || !strings.HasPrefix(k.Content, "Updated u-") || !strings.Contains(k.Content, "It is yours now, for every project: a host note is for every project.") {
		t.Fatalf("made a host note: %+v", k)
	}
	if got := recall("what runs on CT 140?", other); !strings.Contains(got, "192.0.2.77") {
		t.Fatalf("another project after the kind changed: %q", got)
	}
	if got := env.Memory.Notes(memory.Project, memSlug); len(got) != 0 {
		t.Fatalf("still the project's: %+v", got)
	}
	// A note of yours of another kind moves to this project.
	y := run(t, env, m, map[string]any{"action": "save", "kind": "decision", "scope": "user", "text": "We keep the charades deploy script in ops/deploy.sh."})
	yref := reRef(y.Content)
	mv := run(t, env, m, map[string]any{"action": "update", "id": yref, "scope": "project", "text": "We keep the charades deploy script in ops/ship.sh."})
	if mv.IsError || !strings.HasPrefix(yref, "u-") || !strings.HasPrefix(mv.Content, "Updated p-") || strings.Contains(mv.Content, "every project") {
		t.Fatalf("a decision of yours moved to the project: %+v / %+v", y, mv)
	}
	if got := env.Memory.Notes(memory.Project, memSlug); len(got) != 1 || got[0].Text != "We keep the charades deploy script in ops/ship.sh." {
		t.Fatalf("this project's notes: %+v", got)
	}
	// And back to yours, on purpose: nothing about the rule.
	back := run(t, env, m, map[string]any{"action": "update", "id": reRef(mv.Content), "scope": "user"})
	if back.IsError || !strings.HasPrefix(back.Content, "Updated u-") || strings.Contains(back.Content, "every project") {
		t.Fatalf("moved back: %+v", back)
	}
}
