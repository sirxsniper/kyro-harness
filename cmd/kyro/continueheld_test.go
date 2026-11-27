package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// holdElsewhere has another Kyro keep the session at path open until
// release is called, or the test ends.
func holdElsewhere(t *testing.T, path string) (release func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldLastSession$")
	cmd.Env = append(os.Environ(), "KYRO_TEST_HOLD_LAST_SESSION="+path)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			stdin.Close()
			cmd.Wait()
		})
	}
	t.Cleanup(release)
	if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "open\n" {
		cmd.Process.Kill()
		t.Fatalf("the other Kyro did not open the session: %q", line)
	}
	return release
}

// resumedAgent is the agent kyro -c starts with what openLast opened. The
// model's requests go to srv ("" for none).
func resumedAgent(t *testing.T, o opened, srv string) (*agent.Agent, agent.Resumed) {
	t.Helper()
	if srv == "" {
		srv = "http://127.0.0.1:1"
	}
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv, ""), Info: provider.ModelInfo{ID: "m", Context: 32768}},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: o.log, CopyOf: o.copyOf}
	a := agent.New(cfg, &headlessUI{quiet: true})
	a.LoadMessages(o.resumed)
	return a, a.Resume()
}

// A copy reopened while the session it copied is still open in another
// window, with its workflow running there, keeps the task list the model
// kept in the copy, and the model is still told the workflow is open in
// the other window.
func TestContinueCopyKeepsItsTaskList(t *testing.T) {
	dir := t.TempDir()
	orig := savedSession(t, dir, "review")
	cp := savedCopy(t, dir, orig)
	setPhase(t, cp, "todos")
	holdElsewhere(t, orig)

	o, err := openLast(dir)
	if err != nil || o.log == nil || o.log.Path != cp || o.copyOf != orig || o.notice != "" {
		t.Fatalf("not the copy: %+v %v", o, err)
	}
	defer o.log.Close()

	var sent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		sent.Store(string(b))
		reply(w, "The other window has it.")
	}))
	defer srv.Close()
	a, r := resumedAgent(t, o, srv.URL)
	if r.Phase != "review" || !r.Elsewhere {
		t.Fatalf("resumed: %+v", r)
	}
	todos, wf := a.State().Snapshot()
	if wf != nil {
		t.Fatalf("the copy took the workflow: %+v", wf)
	}
	if len(todos) != 1 || todos[0].Content != "tidy" || todos[0].Status != "pending" {
		t.Fatalf("the copy's task list: %+v", todos)
	}
	st, ok := session.LastEvent(cp, "state")
	var rec tools.StateRecord
	if !ok || json.Unmarshal(st, &rec) != nil || rec.Workflow != nil || len(rec.Todos) != 1 {
		t.Fatalf("the copy's log: %s", st)
	}

	if err := a.Run(context.Background(), "where are we?"); err != nil {
		t.Fatal(err)
	}
	s, _ := sent.Load().(string)
	if !strings.Contains(s, "still open in another Kyro window, where its workflow is in its review phase") {
		t.Fatalf("the model is not told the workflow is open elsewhere: %s", s)
	}
}

// Once kyro -c has gone back from a copy to the session it copied, that
// session is the one the user goes on with. When another window has it
// open again, kyro -c goes on in a fresh copy of its latest conversation,
// not in the older copy, whether its workflow still runs or is done.
func TestContinueCopiesSessionWentBackTo(t *testing.T) {
	for _, phase := range []string{"review", "done"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			orig := savedSession(t, dir, "review")
			cp := savedCopy(t, dir, orig)
			if o := lastOpened(t, dir); o.log.Path != orig {
				t.Fatalf("not back with the workflow: %+v", o)
			}
			l, err := session.Append(orig)
			if err != nil {
				t.Fatal(err)
			}
			l.Message(provider.Message{Role: "user", Content: "and the colours?"})
			l.Close()
			setPhase(t, orig, phase)
			release := holdElsewhere(t, orig)

			o, err := openLast(dir)
			if err != nil || o.log == nil {
				t.Fatalf("nothing opened: %v", err)
			}
			if o.log.Path == orig || o.log.Path == cp || o.copyOf != orig || o.notice != copyNotice || len(o.resumed) != 3 {
				t.Fatalf("not a fresh copy of the session: %+v", o)
			}
			if f, ok := session.LastEvents(o.log.Path, "fork")["fork"]; !ok || forkOf(o.log.Path, f) != orig {
				t.Fatalf("the copy's fork record: %+v", f)
			}
			if msgs, _ := session.Load(o.log.Path); len(msgs) != 3 {
				t.Fatalf("the copy's conversation: %d messages", len(msgs))
			}
			if msgs, _ := session.Load(cp); len(msgs) != 2 {
				t.Fatalf("the older copy was written to: %d messages", len(msgs))
			}

			a, r := resumedAgent(t, o, "")
			if _, wf := a.State().Snapshot(); wf != nil {
				t.Fatalf("the copy took the workflow: %+v", wf)
			}
			if phase == "review" && (r.Phase != "review" || !r.Elsewhere) || phase == "done" && r.Phase != "" {
				t.Fatalf("resumed: %+v", r)
			}
			fresh := o.log.Path
			o.log.Close()

			// With both closed, kyro -c goes back to the session while its
			// workflow runs, and otherwise goes on in the fresh copy.
			release()
			want := fresh
			if phase == "review" {
				want = orig
			}
			if o := lastOpened(t, dir); o.log.Path != want {
				t.Fatalf("after both closed: %+v, want %s", o, want)
			}
		})
	}
}
