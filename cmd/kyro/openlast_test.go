package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// TestHoldLastSession is not a test: run by the tests of kyro -c as
// another Kyro that keeps a session open until its stdin closes.
func TestHoldLastSession(t *testing.T) {
	path := os.Getenv("KYRO_TEST_HOLD_LAST_SESSION")
	if path == "" {
		t.Skip("helper process only")
	}
	l, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("open\n")
	bufio.NewReader(os.Stdin).ReadString('\n')
	l.Close()
}

// kyro -c on a session another Kyro has open goes on in a copy of its
// conversation, without its workflow: that Kyro may still be at work on it.
// The model is told the workflow is open in the other window, not that it
// stopped when Kyro closed. Once that Kyro has closed, kyro -c goes back
// from the copy to the session and its workflow.
func TestContinueSessionOpenElsewhere(t *testing.T) {
	dir := t.TempDir()
	orig, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	orig.Message(provider.Message{Role: "user", Content: "add tags"})
	orig.Message(provider.Message{Role: "assistant", Content: "The plan is under review."})
	orig.Event("state", map[string]any{"workflow": map[string]any{"goal": "add tags", "phase": "review"}})
	orig.Event("closed", map[string]any{"phase": "review", "agents": []map[string]any{{"id": 3, "role": "reviewer"}}})
	orig.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldLastSession$")
	cmd.Env = append(os.Environ(), "KYRO_TEST_HOLD_LAST_SESSION="+orig.Path)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "open\n" {
		t.Fatalf("the other Kyro did not open the session: %q", line)
	}

	o, err := openLast(dir)
	if err != nil {
		t.Fatal(err)
	}
	log, resumed, copyOf := o.log, o.resumed, o.copyOf
	if log == nil || log.Path == orig.Path || copyOf != orig.Path || len(resumed) != 2 || o.notice != copyNotice {
		t.Fatalf("not a copy: %+v", o)
	}
	if msgs, _ := session.Load(log.Path); len(msgs) != 2 {
		t.Fatalf("the copy's conversation: %d messages", len(msgs))
	}
	for _, kind := range []string{"state", "closed"} {
		if _, ok := session.LastEvent(log.Path, kind); ok {
			t.Fatalf("the copy took the %s record", kind)
		}
	}

	// The RPC mode goes on with the copy and tells the model where the
	// workflow is.
	var sent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		sent.Store(string(b))
		reply(w, "The other window has it.")
	}))
	defer srv.Close()
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 32768}},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log, CopyOf: copyOf}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &rpcRun{t: t, in: inW, events: make(chan map[string]any, 100), done: make(chan error, 1)}
	go func() {
		r.done <- runRPC(cfg, nil, resumed, func() (*session.Log, error) { return session.New(t.TempDir()) }, inR, outW)
		outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var e map[string]any
			json.Unmarshal(sc.Bytes(), &e)
			r.events <- e
		}
		close(r.events)
	}()
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"where are we?"}`)
	r.waitFor("done")
	r.close()
	s, _ := sent.Load().(string)
	if !strings.Contains(s, "still open in another Kyro window, where its workflow is in its review phase") {
		t.Fatalf("the model is not told the workflow is open elsewhere: %s", s)
	}
	if strings.Contains(s, "when Kyro closed") {
		t.Fatalf("the model is told the workflow stopped: %s", s)
	}

	// The copy closes while the other Kyro still has the session: kyro -c
	// goes on in the copy again, which still leaves the workflow there.
	log.Close()
	again, err := openLast(dir)
	if err != nil || again.log == nil || again.log.Path != log.Path || again.copyOf != orig.Path || again.notice != "" {
		t.Fatalf("with the other still open: %+v %v", again, err)
	}
	again.log.Close()

	// Once the other Kyro has closed, kyro -c goes back from the copy to
	// the session itself, and takes its workflow.
	stdin.Close()
	cmd.Wait()
	back, err := openLast(dir)
	if err != nil || back.log == nil || back.log.Path != orig.Path || back.copyOf != "" || back.notice != backNotice || len(back.resumed) != 2 {
		t.Fatalf("after the other closed: %+v %v", back, err)
	}
	cfg.Log, cfg.CopyOf = back.log, back.copyOf
	a := agent.New(cfg, &headlessUI{quiet: true})
	a.LoadMessages(back.resumed)
	if r := a.Resume(); r.Phase != "review" || r.Elsewhere || len(r.Stopped) != 1 || r.Stopped[0].ID != 3 {
		t.Fatalf("the workflow taken back: %+v", r)
	}
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "review" {
		t.Fatalf("the workflow: %+v", wf)
	}
	back.log.Close()

	// Without the copy, kyro -c goes on in the session itself, now that
	// nothing else has it open.
	if err := os.Remove(log.Path); err != nil {
		t.Fatal(err)
	}
	plain, err := openLast(dir)
	if err != nil || plain.log == nil || plain.log.Path != orig.Path || plain.copyOf != "" || plain.notice != "" {
		t.Fatalf("the session itself: %+v %v", plain, err)
	}
	plain.log.Close()

	if o, err := openLast(t.TempDir()); o.log != nil || o.resumed != nil || o.copyOf != "" || err != nil {
		t.Fatal("no session to go on with")
	}
}
