package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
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
	// It was kept by an earlier Kyro, whose review came before the
	// critique: it goes on at the critique, which the review now follows.
	if r := a.Resume(); r.Phase != "critique" || r.Elsewhere || len(r.Stopped) != 1 || r.Stopped[0].ID != 3 {
		t.Fatalf("the workflow taken back: %+v", r)
	}
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "critique" {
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

// kyro -c on a session another Kyro has open, whose conversation kept its
// pictures: the copy holds the conversation as it is sent from it, pictures
// included, so the signed reasoning after them is sent again unchanged.
func TestCopyKeepsPictures(t *testing.T) {
	dir := t.TempDir()
	msgs := []provider.Message{
		{Role: "user", Content: []provider.Part{
			{Type: "text", Text: "[Attached image: shot.png]\n"},
			{Type: "image_url", ImageURL: &provider.ImageURL{URL: "data:image/png;base64,iVBORw0KGgpmYWtl"}},
			{Type: "text", Text: "what is this?"},
		}},
		{Role: "assistant", Content: "A screen.", Blocks: []provider.Block{{Type: provider.BlockThinking, Text: "look", Signature: "sig-1"}, {Type: provider.BlockText, Text: "A screen."}}},
	}
	log, err := newCopy(dir, "orig.jsonl", msgs)
	if err != nil {
		t.Fatal(err)
	}
	log.Close()
	got, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	live, _ := json.Marshal(msgs)
	copied, _ := json.Marshal(got)
	if string(live) != string(copied) {
		t.Errorf("the copy differs from the conversation it goes on with:\n live %s\n copy %s", live, copied)
	}

	// A conversation with no pictures in it leaves the copy as before.
	plain := []provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "Hello."}}
	log, err = newCopy(dir, "orig.jsonl", plain)
	if err != nil {
		t.Fatal(err)
	}
	log.Close()
	if got, _ := session.Load(log.Path); len(got) != 2 || got[0].Content != "hi" {
		t.Errorf("a plain copy: %#v", got)
	}
}

// kyro -c on a session another Kyro has open: the copy keeps the marks of
// the calls it holds (danger flags, unasked), so it reopens with the same
// chips as the original; a call it does not hold leaves none behind.
func TestCopyKeepsTheCallMarks(t *testing.T) {
	orig, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	call := func(id, cmd string) provider.Message {
		return provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FuncCall{Name: "run_shell_command", Arguments: `{"command":"` + cmd + `"}`}}}}
	}
	msgs := []provider.Message{
		{Role: "user", Content: "push it"},
		call("c0", "git push origin main"),
		{Role: "tool", ToolCallID: "c0", Content: "done"},
		call("c1", "true"),
		{Role: "tool", ToolCallID: "c1", Content: "done"},
		{Role: "assistant", Content: "Pushed."},
	}
	for _, m := range msgs {
		orig.Message(m)
	}
	orig.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c0", "flags": []string{"leave"}, "unasked": true})
	orig.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c1"})
	orig.Event("tool", map[string]any{"tool": "run_shell_command", "id": "c9", "flags": []string{"delete"}})
	orig.Close()
	cp, err := newCopy(t.TempDir(), orig.Path, msgs)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	marks := func(l *session.Log) string {
		a := agent.New(agent.Config{Root: t.TempDir()}, nil)
		a.SetLog(l)
		b, _ := json.Marshal(a.CallMarks())
		return string(b)
	}
	o, _ := session.Append(orig.Path)
	defer o.Close()
	want := `{"c0":{"flags":["leave"],"unasked":true}}`
	if got, from := marks(cp), marks(o); got != want || !strings.Contains(from, `"c0":{"flags":["leave"],"unasked":true}`) {
		t.Fatalf("the copy's marks %s, the original's %s", got, from)
	}
}

// kyro -c on a session another Kyro has open: the copy records the system
// prompt the conversation was sent with, so its signed reasoning goes
// behind the same prompt when the copy goes on.
func TestCopyKeepsTheSentSystem(t *testing.T) {
	dir := t.TempDir()
	orig, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "Hello.", Blocks: []provider.Block{{Type: provider.BlockThinking, Text: "t", Signature: "sig-1"}, {Type: provider.BlockText, Text: "Hello."}}},
	}
	orig.System("the prompt as sent, date Sunday 29 November 2026")
	for _, m := range msgs {
		orig.Message(m)
	}
	orig.Close()
	log, err := newCopy(dir, orig.Path, msgs)
	if err != nil {
		t.Fatal(err)
	}
	log.Close()
	if got, ok := session.SentSystem(log.Path); !ok || got != "the prompt as sent, date Sunday 29 November 2026" {
		t.Errorf("the copy's prompt: %v %q", ok, got)
	}
}

// kyro -c on a session another Kyro has open: the copy records the MCP
// tools the conversation was sent with, as it records the prompt, so its
// signed reasoning goes behind the same tool list when the copy goes on. A
// list recorded empty is copied as empty; none recorded, none copied.
func TestCopyKeepsTheMCPToolList(t *testing.T) {
	msgs := []provider.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "Hello.", Blocks: []provider.Block{{Type: provider.BlockThinking, Text: "t", Signature: "sig-1"}, {Type: provider.BlockText, Text: "Hello."}}},
	}
	for _, listed := range [][]string{{"docs__search"}, {}, nil} {
		orig, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		orig.System("sys prompt")
		if listed != nil {
			orig.MCPTools(listed)
		}
		for _, m := range msgs {
			orig.Message(m)
		}
		orig.Close()
		cp, err := newCopy(t.TempDir(), orig.Path, msgs)
		if err != nil {
			t.Fatal(err)
		}
		cp.Close()
		got, ok := session.SentMCPTools(cp.Path)
		want, wantOK := session.SentMCPTools(orig.Path)
		if ok != wantOK || strings.Join(got, " ") != strings.Join(want, " ") || (listed != nil) != ok {
			t.Errorf("%q: the copy's MCP list %q (%v), the original's %q (%v)", listed, got, ok, want, wantOK)
		}
	}
}

// claudeServer answers like Anthropic's Messages API with a reply of
// signed thinking and text, sig-1 first and sig-2 after, and keeps each
// request's body.
func claudeServer(t *testing.T) (*httptest.Server, func() []map[string]any) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		sig := fmt.Sprintf("sig-%d", len(bodies))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Think."}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"` + sig + `"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello."}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":5}}`,
			`{"type":"message_stop"}`,
		} {
			var head struct {
				Type string `json:"type"`
			}
			json.Unmarshal([]byte(e), &head)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", head.Type, e)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), bodies...)
	}
}

// docsMCP is an MCP server over HTTP with one tool, docs__search.
func docsMCP(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if len(msg.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "search", "description": "Search the docs.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
				"annotations": map[string]any{"readOnlyHint": true}}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// sentTools are the names of the tools a request listed.
func sentTools(body map[string]any) string {
	var out []string
	l, _ := body["tools"].([]any)
	for _, x := range l {
		m, _ := x.(map[string]any)
		n, _ := m["name"].(string)
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

// kyro -c goes on in a copy of a Claude session another Kyro has open, in
// a project whose MCP server's tools were listed directly: the resumed
// request lists the same tools the first session did and replays its signed
// thinking unchanged, so it is not refused and dropped.
func TestContinuedCopyListsTheSameMCPTools(t *testing.T) {
	mcpURL := docsMCP(t)
	root := t.TempDir()
	srv, bodies := claudeServer(t)
	newAgent := func() *agent.Agent {
		ex := ext.New(root, t.TempDir(), "/bin/sh")
		ex.MCP.Start(map[string]config.MCPServer{"docs": {URL: mcpURL}}, "user")
		t.Cleanup(ex.Close)
		return agent.New(agent.Config{
			Root: root, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
			TmpDir: t.TempDir(), MemDir: t.TempDir(), Effort: "xhigh", Ext: ex, MCPConfigured: true,
			Main: agent.Model{Provider: "anthropic", Client: provider.NewKind(provider.KindAnthropic, srv.URL+"/v1", "sk-ant-test"), Info: provider.ModelInfo{
				ID: "claude-opus-5-5", Context: 1000000, MaxOutput: 128000, ToolsNative: true, ReasoningSeparate: true,
				AdaptiveThinking: true, EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
			}},
		}, &headlessUI{quiet: true})
	}
	dir := t.TempDir()
	a := newAgent()
	orig, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(orig)
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	was := sentTools(bodies()[0])
	if !strings.Contains(was, "docs__search") {
		t.Fatalf("the first session did not list the MCP tool: %s", was)
	}
	msgs, err := session.Load(orig.Path)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := newCopy(dir, orig.Path, msgs) // the original stays open in the other window
	if err != nil {
		t.Fatal(err)
	}
	b := newAgent()
	b.SetLog(cp)
	b.LoadMessages(msgs)
	if err := b.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	got := bodies()[1]
	msgsSent, _ := got["messages"].([]any)
	first, _ := json.Marshal(msgsSent[1])
	if !strings.Contains(string(first), `"signature":"sig-1"`) {
		t.Fatalf("the resumed request does not replay sig-1: %s", first)
	}
	if now := sentTools(got); now != was {
		t.Fatalf("the resumed request's tools differ from the ones sig-1 was made behind:\n first   %s\n resumed %s", was, now)
	}
	cp.Close()
	orig.Close()
}
