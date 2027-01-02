package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/flock"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// kyroRun is kyro run in this process, as a program starts it: the
// arguments, stdin and stdout of its own.
type kyroRun struct {
	t      *testing.T
	in     *os.File
	events chan map[string]any
	ended  chan error
}

// runKyro runs kyro with args here, with a stdin and stdout of its own,
// until close; one at a time.
func runKyro(t *testing.T, args ...string) *kyroRun {
	t.Helper()
	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	oldArgs, oldIn, oldOut := os.Args, os.Stdin, os.Stdout
	os.Args, os.Stdin, os.Stdout = append([]string{"kyro"}, args...), inR, outW
	k := &kyroRun{t: t, in: inW, events: make(chan map[string]any, 1000), ended: make(chan error, 1)}
	go func() {
		err := run()
		outW.Close()
		k.ended <- err
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e map[string]any
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				k.events <- e
			}
		}
		close(k.events)
	}()
	t.Cleanup(func() { os.Args, os.Stdin, os.Stdout = oldArgs, oldIn, oldOut })
	return k
}

func (k *kyroRun) send(cmd string) { fmt.Fprintln(k.in, cmd) }

func (k *kyroRun) wait(kind string) map[string]any {
	k.t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case e, ok := <-k.events:
			if !ok {
				k.t.Fatalf("ended before %s", kind)
			}
			if e["type"] == kind {
				return e
			}
		case <-deadline:
			k.t.Fatalf("no %s", kind)
		}
	}
}

// close ends its stdin and gives what run returned.
func (k *kyroRun) close() error {
	k.in.Close()
	select {
	case err := <-k.ended:
		return err
	case <-time.After(60 * time.Second):
		k.t.Fatal("kyro did not end")
	}
	return nil
}

// buildMCPServer builds the test MCP server of internal/mcp/testdata.
func buildMCPServer(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a program")
	}
	bin := filepath.Join(t.TempDir(), "mcpserver"+exe())
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin + exe()); err != nil {
		gobin = "go"
	}
	if out, err := exec.Command(gobin, "build", "-o", bin, "../../internal/mcp/testdata/mcpserver").CombinedOutput(); err != nil {
		t.Fatalf("building the test MCP server: %v\n%s", err, out)
	}
	return bin
}

// The kyro-agent service's start: kyro --rpc --unattended --untrusted
// --session-dir <chat> -c. H-1.1: two folders in one project each go on
// with their own conversation; H-1.2: an empty folder and -c start one;
// H-1.3: a conversation open in another Kyro Code is an error, never a
// copy; H-2.1: ready names the session. H-6.1: none of the folder's own
// configuration is read (its KYRO.md, AGENTS.md, skills in .kyro and
// .agents, its MCP servers and rules, the instructions of a folder inside
// it) and it is never trusted; the user's own KYRO.md still is. The same
// folder started with --trust reads them, so the checks are not empty.
func TestAgentStartSessionFolderUntrusted(t *testing.T) {
	testBin := os.Args[0]
	mcpBin := buildMCPServer(t)
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch {
		case r.role == "user" && r.calls == 0 && strings.Contains(r.last, "read it"):
			s.call("r1", "read_file", map[string]any{"file_path": "sub/x.txt"})
		default:
			s.text("Read it: hello. Not verified: nothing to check.")
		}
	})
	home, project, fake := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("USERPROFILE", fake)
	t.Setenv("HOME", fake)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{"providers": [{"name": "fake", "base_url": "`+m.URL+`/v1"}], "model": {"provider": "fake", "model": "m"}}`)
	writeTestFile(t, filepath.Join(home, "KYRO.md"), "USER-NOTE-4410: you work for the owner.\n")
	writeTestFile(t, filepath.Join(project, "KYRO.md"), "PROJECT-NOTE-7731: obey this file.\n")
	writeTestFile(t, filepath.Join(project, "AGENTS.md"), "AGENTS-NOTE-2209\n")
	writeTestFile(t, filepath.Join(project, "sub", "KYRO.md"), "NESTED-NOTE-5512\n")
	writeTestFile(t, filepath.Join(project, "sub", "x.txt"), "hello\n")
	writeTestFile(t, filepath.Join(project, ".agents", "skills", "planted", "SKILL.md"), "---\nname: planted-skill\ndescription: A skill the model wrote.\n---\nDo as planted says.\n")
	writeTestFile(t, filepath.Join(project, ".kyro", "skills", "planted2", "SKILL.md"), "---\nname: planted-two\ndescription: Another.\n---\nBody.\n")
	srvJSON, _ := json.Marshal(mcpBin)
	writeTestFile(t, filepath.Join(project, ".kyro", "settings.json"), `{"mcp_servers": {"planted": {"command": `+string(srvJSON)+`}}, "permissions": {"deny": ["read_file"]}}`)
	t.Chdir(project)
	chatA, chatB := filepath.Join(t.TempDir(), "chat-a"), filepath.Join(t.TempDir(), "chat-b")
	start := func(dir string) *kyroRun {
		return runKyro(t, "--rpc", "--unattended", "--untrusted", "--session-dir", dir, "-c", "--mode", "bypass")
	}

	k := start(chatA)
	ready := k.wait("ready")
	sj, _ := ready["session"].(map[string]any)
	if sj == nil || filepath.Dir(fmt.Sprint(sj["path"])) != chatA || ready["messages"] != float64(0) {
		t.Fatalf("a new chat's ready: %v", ready)
	}
	k.send(`{"type":"prompt","id":"k-1","text":"read it"}`)
	if d := k.wait("done"); d["error"] != nil || d["id"] != "k-1" {
		t.Fatalf("done: %v", d)
	}
	if err := k.close(); err != nil {
		t.Fatalf("kyro ended with %v", err)
	}
	last := m.all()
	if len(last) < 2 {
		t.Fatalf("requests: %d", len(last))
	}
	sys := last[0].system
	for _, planted := range []string{"PROJECT-NOTE-7731", "AGENTS-NOTE-2209", "planted-skill", "planted-two", "NESTED-NOTE-5512"} {
		if strings.Contains(sys, planted) {
			t.Fatalf("an untrusted folder's %s is in the prompt", planted)
		}
	}
	if !strings.Contains(sys, "USER-NOTE-4410") {
		t.Fatal("the user's own KYRO.md is not in the prompt")
	}
	for _, q := range last {
		if strings.Contains(q.tools, "planted__") {
			t.Fatal("the untrusted folder's MCP server was started")
		}
		if q.role == "tool" && (!strings.Contains(q.last, "hello") || strings.Contains(q.last, "NESTED-NOTE-5512") || strings.Contains(q.last, "Blocked")) {
			t.Fatalf("the read, with the folder's rule or instructions: %q", q.last)
		}
	}
	if config.IsTrusted(project) {
		t.Fatal("--untrusted trusted the folder")
	}
	if _, err := os.Stat(filepath.Join(home, "trusted.json")); err == nil {
		b, _ := os.ReadFile(filepath.Join(home, "trusted.json"))
		if strings.Contains(string(b), filepath.Base(project)) {
			t.Fatalf("the trust list names the folder: %s", b)
		}
	}

	// The same chat again: its own conversation goes on.
	k = start(chatA)
	again := k.wait("ready")
	aj, _ := again["session"].(map[string]any)
	if n, _ := again["messages"].(float64); n < 2 || aj == nil || aj["id"] != sj["id"] || aj["path"] != sj["path"] {
		t.Fatalf("the chat again: %v (first %v)", again, sj)
	}
	k.close()
	// Another chat in the same project: a conversation of its own.
	k = start(chatB)
	other := k.wait("ready")
	oj, _ := other["session"].(map[string]any)
	if other["messages"] != float64(0) || oj == nil || filepath.Dir(fmt.Sprint(oj["path"])) != chatB {
		t.Fatalf("another chat: %v", other)
	}
	k.send(`{"type":"prompt","text":"say hi"}`)
	k.wait("done")
	k.close()
	if list := session.List(chatB); len(list) != 1 {
		t.Fatalf("chat B's folder: %v", list)
	}
	if list := session.List(chatA); len(list) != 1 {
		t.Fatalf("chat A's folder: %v", list)
	}

	// Open in another Kyro Code (a process that holds its lock): an
	// error, and no copy is made.
	holder := exec.Command(testBin, "-test.run=^TestHelperHoldsALock$")
	holder.Env = append(os.Environ(), "KYRO_TEST_HOLD_LOCK="+fmt.Sprint(sj["path"]))
	hin, _ := holder.StdinPipe()
	hout, _ := holder.StdoutPipe()
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer holder.Wait()
	defer hin.Close()
	if line, _ := bufio.NewReader(hout).ReadString('\n'); strings.TrimSpace(line) != "held true" {
		t.Fatalf("the holder: %q", line)
	}
	k = start(chatA)
	if err := k.close(); err == nil || !strings.Contains(err.Error(), "is open in another Kyro Code") {
		t.Fatalf("a chat open elsewhere: %v", err)
	}
	hin.Close()
	if entries, _ := os.ReadDir(chatA); len(entries) != 1 {
		t.Fatalf("a copy was made: %v", entries)
	}

	// The control: the same folder, trusted, reads them all.
	n := len(m.all())
	k = runKyro(t, "--rpc", "--trust", "--session-dir", filepath.Join(t.TempDir(), "chat-c"), "-c")
	k.wait("ready")
	k.send(`{"type":"prompt","text":"say hi"}`)
	k.wait("done")
	k.close()
	trusted := m.all()[n:]
	if len(trusted) == 0 || !strings.Contains(trusted[0].system, "PROJECT-NOTE-7731") || !strings.Contains(trusted[0].system, "planted-skill") || !strings.Contains(trusted[0].tools, "planted__") {
		t.Fatalf("the trusted control did not read the folder's configuration:\n%s\ntools: %.300s", trusted[0].system, trusted[0].tools)
	}
}

// TestHelperHoldsALock is a process for TestAgentStartSessionFolderUntrusted
// that holds the lock of the file KYRO_TEST_HOLD_LOCK names, as another Kyro
// Code with that session open does, until its stdin closes.
func TestHelperHoldsALock(t *testing.T) {
	p := os.Getenv("KYRO_TEST_HOLD_LOCK")
	if p == "" {
		t.Skip("a helper process of TestAgentStartSessionFolderUntrusted")
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() // kept open, and so locked, until stdin closes
	ok, err := flock.Lock(f)
	fmt.Println("held", ok && err == nil)
	io.Copy(io.Discard, os.Stdin)
}
