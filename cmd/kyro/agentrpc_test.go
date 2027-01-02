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
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// kyro --rpc for a program that drives Kyro, as the kyro-agent service's
// runner does (kyro-agent docs/SPEC-kyro-runner.md, section 11): the events
// a program shows (H4), the headers of a turn (H3), nobody to ask (H5),
// the session folder (H1, H2) and an untrusted folder (H6).

// modelReq is one request the stand-in model server got.
type modelReq struct {
	ctx    context.Context
	header http.Header
	calls  int    // the tool results in the conversation
	system string // the first message
	last   string // the last message's text
	role   string // the last message's role
	tools  string // the tools it listed, as sent
	helper bool   // a subagent's request
}

// sse writes one streamed answer.
type sse struct{ w http.ResponseWriter }

func (s sse) text(t string) {
	b, _ := json.Marshal(t)
	fmt.Fprintf(s.w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
}

func (s sse) reasoning(t string) {
	b, _ := json.Marshal(t)
	fmt.Fprintf(s.w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
}

func (s sse) call(id, name string, args map[string]any) {
	a, _ := json.Marshal(args)
	b, _ := json.Marshal(string(a))
	fmt.Fprintf(s.w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n", id, name, b)
	fmt.Fprint(s.w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
}

func (s sse) end() {
	fmt.Fprint(s.w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":7}}\n\ndata: [DONE]\n\n")
}

// scriptedModel is a model server whose answers step gives, one request at
// a time, recording every request.
type scriptedModel struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []modelReq
}

func newScriptedModel(t *testing.T, step func(r modelReq, s sse)) *scriptedModel {
	t.Helper()
	m := &scriptedModel{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "m", "context_length": 65536}]}`)
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		rq := modelReq{ctx: r.Context(), header: r.Header.Clone(), tools: string(body.Tools)}
		for _, msg := range body.Messages {
			if msg.Role == "tool" {
				rq.calls++
			}
			rq.helper = rq.helper || strings.Contains(session.FlatText(msg.Content), "# Your role")
		}
		if n := len(body.Messages); n > 0 {
			rq.system = session.FlatText(body.Messages[0].Content)
			rq.last, rq.role = session.FlatText(body.Messages[n-1].Content), body.Messages[n-1].Role
			if i := strings.Index(rq.last, "<system-reminder>"); i >= 0 {
				rq.last = rq.last[:i]
			}
		}
		m.mu.Lock()
		m.reqs = append(m.reqs, rq)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		s := sse{w}
		step(rq, s)
		s.end()
	}))
	t.Cleanup(m.Server.Close)
	return m
}

func (m *scriptedModel) all() []modelReq {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]modelReq(nil), m.reqs...)
}

// startRPCWith is startRPC on cfg as change leaves it, with a session log.
func startRPCWith(t *testing.T, m *scriptedModel, resumed []provider.Message, change func(*agent.Config)) (*rpcRun, *agent.Config) {
	t.Helper()
	sessDir := t.TempDir()
	log, err := session.New(sessDir)
	if err != nil {
		t.Fatal(err)
	}
	var logMu sync.Mutex
	logs := []*session.Log{log}
	t.Cleanup(func() { // the files are closed before their folder goes
		logMu.Lock()
		defer logMu.Unlock()
		for _, l := range logs {
			l.Close()
		}
	})
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(m.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 65536}},
		Mode: permission.Full, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log, SessionsDir: sessDir}
	if change != nil {
		change(&cfg)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &rpcRun{t: t, in: inW, events: make(chan map[string]any, 1000), done: make(chan error, 1)}
	go func() {
		r.done <- runRPC(cfg, nil, resumed, func() (*session.Log, error) {
			l, err := session.New(sessDir)
			logMu.Lock()
			logs = append(logs, l)
			logMu.Unlock()
			return l, err
		}, inR, outW)
		outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e map[string]any
			json.Unmarshal(sc.Bytes(), &e)
			r.events <- e
		}
		close(r.events)
	}()
	t.Cleanup(func() { provider.SetTurnHeaders(nil) })
	return r, &cfg
}

// until collects the events up to the first of kind, that one last.
func (r *rpcRun) until(kind string) []map[string]any {
	r.t.Helper()
	var got []map[string]any
	deadline := time.After(60 * time.Second)
	for {
		select {
		case e, ok := <-r.events:
			if !ok {
				r.t.Fatalf("closed before %s; got %v", kind, got)
			}
			got = append(got, e)
			if e["type"] == kind {
				return got
			}
		case <-deadline:
			r.t.Fatalf("no %s event; got %v", kind, got)
		}
	}
}

func ofType(evs []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, e := range evs {
		if e["type"] == kind {
			out = append(out, e)
		}
	}
	return out
}

func needsPOSIX(t *testing.T) {
	t.Helper()
	if tools.IsPowerShell(tools.DefaultShell()) {
		t.Skip("needs a POSIX shell")
	}
}

// H-4.1 to H-4.6 and the review's S2 and M4: a prompt is answered at once
// with started; the reasoning, the call's id and arguments, the command's
// whole output as it comes (blank lines too), its exit code, duration and
// display, and done's figures reach the program; done carries the
// prompt's id back. H-4.10: the fields a program read before are there as
// they were.
func TestRPCEventsForAProgram(t *testing.T) {
	needsPOSIX(t)
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch {
		case r.role == "user":
			s.reasoning("The user wants the numbers.")
			s.call("call_1", "run_shell_command", map[string]any{"command": `printf 'one\n\ntwo\n'; exit 3`})
		default:
			s.text("It printed one and two, then failed with 3. Not verified: nothing to check.")
		}
	})
	r, _ := startRPCWith(t, m, nil, nil)
	r.waitFor("ready")
	r.send(`{"type":"prompt","id":"k-1","text":"print the numbers"}`)
	evs := r.until("done")
	if evs[0]["type"] != "started" || evs[0]["id"] != "k-1" {
		t.Fatalf("the first answer to a prompt: %v", evs[0])
	}
	if rs := ofType(evs, "reasoning"); len(rs) == 0 || !strings.Contains(fmt.Sprint(rs[0]["text"]), "wants the numbers") {
		t.Fatalf("reasoning: %v", rs)
	}
	st := ofType(evs, "tool_start")
	if len(st) != 1 || st[0]["call_id"] != "call_1" || st[0]["tool"] != "run_shell_command" {
		t.Fatalf("tool_start: %v", st)
	}
	if args, _ := st[0]["args"].(map[string]any); args["command"] != `printf 'one\n\ntwo\n'; exit 3` || st[0]["summary"] == nil || st[0]["flags"] == nil {
		t.Fatalf("tool_start args: %v", st[0])
	}
	var out strings.Builder
	for _, e := range ofType(evs, "tool_output") {
		if e["call_id"] != "call_1" {
			t.Fatalf("tool_output of another call: %v", e)
		}
		out.WriteString(fmt.Sprint(e["text"]))
	}
	if out.String() != "one\n\ntwo\n" {
		t.Fatalf("the whole output, as it came: %q", out.String())
	}
	end := ofType(evs, "tool_end")
	if len(end) != 1 {
		t.Fatalf("tool_end: %v", end)
	}
	e := end[0]
	if e["call_id"] != "call_1" || e["exit_code"] != float64(3) || e["ran"] != true || e["error"] != true || e["output_more"] != float64(0) {
		t.Fatalf("tool_end: %v", e)
	}
	if !strings.Contains(fmt.Sprint(e["output"]), "one") || !strings.HasPrefix(fmt.Sprint(e["display"]), "exit 3") || e["duration_ms"] == nil || e["result"] == nil {
		t.Fatalf("tool_end output and display: %v", e)
	}
	d := evs[len(evs)-1]
	if in, _ := d["tokens_in"].(float64); d["id"] != "k-1" || d["stopped"] != false || d["calls"] != float64(1) || in < 240 || d["tokens_out"] == float64(0) || d["ms"] == nil {
		t.Fatalf("done: %v", d)
	}
	if !strings.Contains(fmt.Sprint(d["reply"]), "failed with 3") {
		t.Fatalf("done's reply: %v", d)
	}
	r.close()
}

// H-4.4: a file edit's diff and its id come with tool_end; a command that
// never ran (a shell job) has no exit code.
func TestRPCEditDiffAndBackgroundStart(t *testing.T) {
	needsPOSIX(t)
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch r.calls {
		case 0:
			s.call("w1", "write_file", map[string]any{"file_path": "notes.txt", "content": "alpha\nbeta\n"})
		case 1:
			s.call("e1", "edit", map[string]any{"file_path": "notes.txt", "old_string": "beta", "new_string": "gamma"})
		case 2:
			s.call("j1", "run_shell_command", map[string]any{"command": "sleep 30", "is_background": true})
		default:
			s.text("Edited it and started the job. Not verified: nothing to check.")
		}
	})
	r, cfg := startRPCWith(t, m, nil, nil)
	t.Cleanup(tools.StopAllJobs) // before its folder goes: a job runs in it
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"edit it"}`)
	evs := r.until("done")
	var edit, job map[string]any
	for _, e := range ofType(evs, "tool_end") {
		switch e["call_id"] {
		case "e1":
			edit = e
		case "j1":
			job = e
		}
	}
	if edit == nil || !strings.Contains(fmt.Sprint(edit["diff"]), "gamma") || edit["diff_more"] != float64(0) {
		t.Fatalf("the edit's tool_end: %v", edit)
	}
	if _, has := edit["exit_code"]; has {
		t.Fatalf("an edit has no exit code: %v", edit)
	}
	if job == nil || job["exit_code"] != nil {
		t.Fatalf("a background start has a null exit code: %v", job)
	}
	if js := ofType(evs, "job"); len(js) != 1 || js[0]["running"] != true || !strings.Contains(fmt.Sprint(js[0]["label"]), "sleep 30") {
		t.Fatalf("the job's start: %v", js)
	}
	if b, _ := os.ReadFile(filepath.Join(cfg.Root, "notes.txt")); string(b) != "alpha\ngamma\n" {
		t.Fatalf("the file: %q", b)
	}
	if te := ofType(evs, "turn_end"); len(te) != 1 || te[0]["changed"] == nil {
		t.Fatalf("turn_end: %v", te)
	}
	r.close() // stdin closed: the job is stopped with the process's end
}

// H3: the headers of a prompt go on every model request made for its
// turn, its helper's too (H-3.1), none on the next turn that gave none
// (H-3.2); bad ones are refused with an error that carries the command's id
// (H-3.3); they are never written to the session (H-3.4). A compaction's
// headers go on its summary request.
func TestRPCTurnHeaders(t *testing.T) {
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch {
		case strings.Contains(r.last, "Summarise the conversation"):
			s.text("The user asked to find where the server starts; it is in main.go.")
		case r.helper && r.role == "user":
			s.text("Found it in main.go.")
		case r.role == "user" && strings.Contains(r.last, "look for it"):
			s.call("a1", "agent", map[string]any{"role": "explorer", "task": "Find where the server starts.", "title": "Find the start"})
		case r.role == "tool":
			s.text("The explorer found it in main.go. Not verified: nothing to check.")
		default:
			s.text("Hello. Not verified: nothing to check.")
		}
	})
	r, cfg := startRPCWith(t, m, nil, func(c *agent.Config) { c.MaxSubagents = 1 })
	r.waitFor("ready")
	r.send(`{"type":"prompt","id":"k-1","text":"look for it","headers":{"X-Kyro-Agent-Turn":"t.chat.9f2c"}}`)
	r.until("done")
	first := m.all()
	helper := 0
	for _, q := range first {
		if q.header.Get("X-Kyro-Agent-Turn") != "t.chat.9f2c" {
			t.Fatalf("a request of the turn without its header (helper %v): %v", q.helper, q.header)
		}
		if q.helper {
			helper++
		}
	}
	if helper == 0 || len(first) < 3 {
		t.Fatalf("the turn's requests: %d, the helper's %d", len(first), helper)
	}
	r.send(`{"type":"prompt","id":"k-2","text":"say hello"}`)
	r.until("done")
	for _, q := range m.all()[len(first):] {
		if h := q.header.Get("X-Kyro-Agent-Turn"); h != "" {
			t.Fatalf("a turn without headers sent %q", h)
		}
	}
	for _, bad := range []string{
		`{"Authorization":"Bearer x"}`, `{"Cookie":"a=b"}`, `{"X-Api-Key":"k"}`, `{"x-session-affinity":"s"}`, `{"X-Bad Name":"v"}`, `{"Kyro-Turn":"v"}`,
		`{"X-A":"line\nbreak"}`, `{"X-A":""}`, `{"X-A":"1","X-B":"2","X-C":"3","X-D":"4","X-E":"5"}`, `{"X-` + strings.Repeat("a", 65) + `":"v"}`,
	} {
		n := len(m.all())
		r.send(`{"type":"prompt","id":"bad","text":"hi","headers":` + bad + `}`)
		e := r.waitFor("error")
		if e["id"] != "bad" || !strings.HasPrefix(fmt.Sprint(e["error"]), "headers: ") {
			t.Fatalf("headers %s: %v", bad, e)
		}
		if len(m.all()) != n {
			t.Fatalf("headers %s: the prompt ran", bad)
		}
	}
	// A compaction's headers go on its summary request.
	for i := 0; i < 3; i++ {
		r.send(fmt.Sprintf(`{"type":"prompt","text":"say hello %d"}`, i))
		r.until("done")
	}
	n := len(m.all())
	r.send(`{"type":"compact","id":"c-1","headers":{"X-Kyro-Agent-Turn":"c.chat.77aa"}}`)
	evs := r.until("compacted")
	c := evs[len(evs)-1]
	if c["id"] != "c-1" || c["nothing"] != false || c["error"] != nil || c["tokens_before"] == float64(0) {
		t.Fatalf("compacted: %v", c)
	}
	if ph := ofType(evs, "compaction"); len(ph) != 2 || ph[0]["phase"] != "start" || ph[1]["phase"] != "end" || ph[0]["auto"] != false {
		t.Fatalf("the compaction's phases: %v", ph)
	}
	after := m.all()[n:]
	if len(after) == 0 {
		t.Fatal("the compaction asked the model nothing")
	}
	for _, q := range after {
		if q.header.Get("X-Kyro-Agent-Turn") != "c.chat.77aa" {
			t.Fatalf("the summary request without the compaction's header: %v", q.header)
		}
	}
	r.close()
	if b, _ := os.ReadFile(cfg.Log.Path); strings.Contains(string(b), "9f2c") || strings.Contains(string(b), "77aa") || !strings.Contains(string(b), "look for it") {
		t.Fatalf("the session file holds a header, or not the conversation:\n%s", b)
	}
	if provider.TurnHeaders() != nil {
		t.Fatal("the headers stayed set after the turn")
	}
}

// H-3.5 (the review's M1): a helper in the background keeps its turn's
// header only while the turn runs; its requests after done carry none.
// Calls to the test server take turns and the main conversation keeps it
// until its turn ends (provider's gate), so the helper's first request
// goes out only as the turn ends, while the turn's headers come off: it
// may be made with them or without, and reach the server before or after
// done (on CI's Linux runner it came after done, with the header, and was
// taken for one made after the turn). Its answer waits until after done,
// so each request the helper makes once it came is made after the turn
// and must carry none, and each of the main conversation's is the turn's
// and must carry it.
func TestRPCHeadersStopAtDone(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch {
		case r.helper && r.role == "user":
			<-release // the helper's first answer comes after the turn ended
			s.call("g1", "glob", map[string]any{"pattern": "*.go"})
		case r.helper:
			s.text("Nothing there.")
		case r.role == "user":
			s.call("a1", "agent", map[string]any{"role": "explorer", "task": "Look for Go files.", "background": true, "title": "Look for Go files"})
		default:
			s.text("Started a helper. Not verified: nothing to check.")
		}
	})
	r, _ := startRPCWith(t, m, nil, func(c *agent.Config) { c.MaxSubagents = 1 })
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"look in the background","headers":{"X-Kyro-Agent-Turn":"t.bg.1"}}`)
	r.until("done")
	n := len(m.all())
	once.Do(func() { close(release) })
	afterFirst := func() bool { // a request of the helper's made once its first answer came
		for _, q := range m.all() {
			if q.helper && q.calls > 0 {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(30 * time.Second)
	for !afterFirst() {
		if time.Now().After(deadline) {
			t.Fatal("the helper asked nothing after the turn")
		}
		time.Sleep(50 * time.Millisecond)
	}
	main := 0
	for i, q := range m.all() {
		h := q.header.Get("X-Kyro-Agent-Turn")
		switch {
		case !q.helper:
			main++
			if i >= n || h != "t.bg.1" {
				t.Fatalf("the main conversation's request %d (%d came before done): header %q", i, n, h)
			}
		case q.calls > 0 && h != "":
			t.Fatalf("a request of the helper's after done carries the turn's header %q", h)
		}
	}
	if main < 2 {
		t.Fatalf("the main conversation asked %d times", main)
	}
	r.close()
}

// H-5.1: with nobody to ask (--unattended), a question, a plan's approval
// and a call that is always asked about (a new user account, in every mode
// and on every system) come back to the model without an ask or a
// permission event, and the turn ends.
func TestRPCUnattendedAsksNobody(t *testing.T) {
	needsPOSIX(t)
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch r.calls {
		case 0:
			s.call("q1", "ask_user", map[string]any{"question": "Which port?", "options": []any{map[string]any{"label": "8000"}, map[string]any{"label": "9000"}}})
		case 1:
			s.call("p0", "write_file", map[string]any{"file_path": ".kyro/plans/site.md", "content": "# Plan: a page\n\n## Steps\n1. Write index.html\n\n## Checks\n- `true`: it runs\n"})
		case 2:
			s.call("p1", "approve_plan", map[string]any{"plan_file": ".kyro/plans/site.md", "then": "now"})
		case 3:
			s.call("s1", "run_shell_command", map[string]any{"command": "useradd kyro-test-user"})
		default:
			s.text("I went on without asking. Not verified: nothing to check.")
		}
	})
	r, _ := startRPCWith(t, m, nil, func(c *agent.Config) { c.Headless, c.StaysOpen = true, true })
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"make the page"}`)
	evs := r.until("done")
	for _, e := range evs {
		if e["type"] == "ask" || e["type"] == "permission" {
			t.Fatalf("asked with nobody there: %v", e)
		}
	}
	ended := map[string]map[string]any{}
	for _, e := range ofType(evs, "tool_end") {
		ended[fmt.Sprint(e["call_id"])] = e
	}
	for _, id := range []string{"q1", "p1", "s1"} {
		if ended[id] == nil {
			t.Fatalf("no end for %s: %v", id, ofType(evs, "tool_end"))
		}
	}
	if s1 := ended["s1"]; s1["error"] != true || s1["ran"] != false {
		t.Fatalf("the command always asked about: %v", s1)
	}
	if d := evs[len(evs)-1]; d["error"] != nil || d["stopped"] != false {
		t.Fatalf("done: %v", d)
	}
	r.close()
}

// H-5.2: plain --rpc asks the program: a permission event, answered allow
// runs the call, answered deny does not.
func TestRPCPermissionFlow(t *testing.T) {
	m := newScriptedModel(t, func(r modelReq, s sse) {
		switch {
		case r.role == "user" && strings.Contains(r.last, "a.txt"):
			s.call("w1", "write_file", map[string]any{"file_path": "a.txt", "content": "yes\n"})
		case r.role == "user" && strings.Contains(r.last, "b.txt"):
			s.call("w2", "write_file", map[string]any{"file_path": "b.txt", "content": "no\n"})
		default:
			s.text("Done. Not verified: nothing to check.")
		}
	})
	r, cfg := startRPCWith(t, m, nil, func(c *agent.Config) { c.Mode = permission.Ask })
	r.waitFor("ready")
	for _, k := range []struct {
		file  string
		allow bool
	}{{"a.txt", true}, {"b.txt", false}} {
		r.send(`{"type":"prompt","text":"write ` + k.file + `"}`)
		p := r.waitFor("permission")
		if p["tool"] != "write_file" || p["id"] == "" {
			t.Fatalf("permission: %v", p)
		}
		b, _ := json.Marshal(map[string]any{"type": "permission_answer", "id": p["id"], "allow": k.allow})
		r.send(string(b))
		evs := r.until("done")
		end := ofType(evs, "tool_end")
		_, err := os.Stat(filepath.Join(cfg.Root, k.file))
		if len(end) != 1 || end[0]["error"] == k.allow || (err == nil) != k.allow {
			t.Fatalf("%s allowed %v: %v, file: %v", k.file, k.allow, end, err)
		}
	}
	r.send(`{"type":"permission_answer","id":"p99","allow":true}`)
	if e := r.waitFor("error"); e["id"] != "p99" {
		t.Fatalf("an answer to no permission: %v", e)
	}
	r.close()
}

// Every command's answer carries its id back: an error, state, messages,
// new_session; a second prompt while one runs is refused with its id;
// ready and new_session name the session file (H2); a compaction of a
// conversation too short is nothing.
func TestRPCCommandIDsAndSession(t *testing.T) {
	hold := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(hold) }) }
	m := newScriptedModel(t, func(r modelReq, s sse) {
		if strings.Contains(r.last, "wait") {
			<-hold
		}
		s.text("Hi. Not verified: nothing to check.")
	})
	t.Cleanup(release)
	r, cfg := startRPCWith(t, m, nil, nil)
	ready := r.waitFor("ready")
	sj, _ := ready["session"].(map[string]any)
	if sj == nil || sj["path"] != absPath(cfg.Log.Path) || sj["id"] != session.FileID(cfg.Log.Path) {
		t.Fatalf("ready's session: %v (log %s)", ready, cfg.Log.Path)
	}
	r.send(`{"type":"prompt","id":"k-1","text":"wait for me"}`)
	r.waitFor("started")
	r.send(`{"type":"prompt","id":"k-2","text":"again"}`)
	if e := r.waitFor("error"); e["id"] != "k-2" || !strings.Contains(fmt.Sprint(e["error"]), "a turn is running") {
		t.Fatalf("a prompt while one runs: %v", e)
	}
	r.send(`{"type":"get_state","id":"s-1"}`)
	if st := r.waitFor("state"); st["id"] != "s-1" || st["running"] != true {
		t.Fatalf("state: %v", st)
	}
	release()
	if d := r.waitFor("done"); d["id"] != "k-1" {
		t.Fatalf("done: %v", d)
	}
	r.send(`{"type":"get_messages","id":"m-1"}`)
	if ms := r.waitFor("messages"); ms["id"] != "m-1" {
		t.Fatalf("messages: %v", ms)
	}
	r.send(`{"type":"nonsense","id":"x-1"}`)
	if e := r.waitFor("error"); e["id"] != "x-1" {
		t.Fatalf("unknown command: %v", e)
	}
	r.send(`{"type":"new","id":"n-1"}`)
	ns := r.waitFor("new_session")
	nj, _ := ns["session"].(map[string]any)
	if ns["id"] != "n-1" || nj == nil || nj["path"] == sj["path"] || filepath.Dir(fmt.Sprint(nj["path"])) != filepath.Dir(fmt.Sprint(sj["path"])) {
		t.Fatalf("new_session: %v", ns)
	}
	r.send(`{"type":"compact","id":"c-0"}`)
	if c := r.waitFor("compacted"); c["id"] != "c-0" || c["nothing"] != true || c["error"] != nil {
		t.Fatalf("a compaction of nothing: %v", c)
	}
	r.close()
}

// Stop: abort ends the turn with stopped true.
func TestRPCAbortSaysStopped(t *testing.T) {
	m := newScriptedModel(t, func(r modelReq, s sse) {
		s.text("Working on it")
		s.w.(http.Flusher).Flush()
		select {
		case <-r.ctx.Done():
		case <-time.After(20 * time.Second):
		}
	})
	r, _ := startRPCWith(t, m, nil, nil)
	r.waitFor("ready")
	r.send(`{"type":"prompt","id":"k-1","text":"work long"}`)
	r.waitFor("text")
	r.send(`{"type":"abort"}`)
	if d := r.waitFor("done"); d["stopped"] != true || d["id"] != "k-1" {
		t.Fatalf("done after abort: %v", d)
	}
	r.close()
}

// The jsonUI's own mapping: a draft and the compaction's phases for a
// program, nothing of them for -p's stream-json; a subagent's reasoning is
// not the conversation's.
func TestRPCOnlyEvents(t *testing.T) {
	var buf strings.Builder
	ui := newJSONUI(&lockedWriter{w: &buf}, true)
	ui.Event(agent.Event{Kind: agent.EvDraft})
	ui.Event(agent.Event{Kind: agent.EvDraft, Sub: "explorer"})
	ui.Event(agent.Event{Kind: agent.EvReasoning, Text: "hm", Sub: "explorer"})
	ui.Event(agent.Event{Kind: agent.EvCompaction, Compaction: &agent.Compaction{Phase: "failed", Auto: true, Before: 50000, Err: "the summary came back empty"}})
	ui.Event(agent.Event{Kind: agent.EvBackground, Text: "Background job 2 (npm run dev) exited 0 after 3s",
		Background: &tools.BackgroundItem{ID: 2, Kind: tools.KindShell, Label: "npm run dev", State: "exited 0"}})
	ui.Event(agent.Event{Kind: agent.EvBackground, Text: "Agent 3 (explorer) finished", Background: &tools.BackgroundItem{ID: 3, Kind: tools.KindAgent}})
	want := `{"type":"draft"}
{"auto":true,"error":"the summary came back empty","phase":"failed","tokens_before":50000,"type":"compaction"}
{"id":2,"label":"npm run dev","running":false,"state":"exited 0","text":"Background job 2 (npm run dev) exited 0 after 3s","type":"job"}
`
	if buf.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
	var plain strings.Builder
	p := newJSONUI(&lockedWriter{w: &plain}, false)
	p.Event(agent.Event{Kind: agent.EvDraft})
	p.Event(agent.Event{Kind: agent.EvReasoning, Text: "hm"})
	p.Event(agent.Event{Kind: agent.EvToolOutput, Text: "x\n"})
	p.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Output: "secret body"})
	if strings.Contains(plain.String(), "draft") || strings.Contains(plain.String(), "reasoning") || strings.Contains(plain.String(), "tool_output") ||
		strings.Contains(plain.String(), "secret body") || strings.Contains(plain.String(), "call_id") {
		t.Fatalf("stream-json got what is for --rpc: %s", plain.String())
	}
	// Long output keeps its end, long arguments their start.
	long := strings.Repeat("x", rpcOutputMax) + "THE END"
	ev := map[string]any{}
	toolEndFields(ev, agent.Event{Tool: "run_shell_command", Output: long, Ran: true, Exit: 0})
	if o := fmt.Sprint(ev["output"]); len(o) != rpcOutputMax || !strings.HasSuffix(o, "THE END") || ev["output_more"] != len("THE END") || ev["exit_code"] != 0 {
		t.Fatalf("a long output: %d bytes, more %v, exit %v", len(o), ev["output_more"], ev["exit_code"])
	}
	args, cut := clipArgs(map[string]any{"content": strings.Repeat("é", rpcArgMax), "edits": []any{map[string]any{"old_string": "a"}}})
	if c := args["content"].(string); !cut || len(c) > rpcArgMax || !strings.HasPrefix(c, "éé") || args["edits"].([]any)[0].(map[string]any)["old_string"] != "a" {
		t.Fatalf("clipped arguments: %d bytes, cut %v", len(c), cut)
	}
}

// The options for a program: where each goes, and what they refuse.
func TestProgramFlags(t *testing.T) {
	ok := [][]string{
		{"--rpc", "--unattended", "--untrusted", "--session-dir", "s", "-c", "--mode", "bypass"},
		{"-p", "task", "--session-dir", "s", "-c"},
		{"-p", "task", "--untrusted"},
	}
	for _, args := range ok {
		if _, err := parseFlags(args); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
	}
	bad := map[string][]string{
		"--session-dir goes with --rpc or -p":      {"--session-dir", "s"},
		"leave out --resume":                       {"--rpc", "--session-dir", "s", "--resume", "x"},
		"--unattended goes with --rpc":             {"-p", "task", "--unattended"},
		"--untrusted goes with --rpc or -p":        {"--untrusted"},
		"--untrusted and --trust say different":    {"--rpc", "--untrusted", "--trust"},
		"--unattended goes with --rpc (-p never":   {"--unattended"},
		"--session-dir goes with --rpc or -p.":     {"--rc", "--session-dir", "s"},
		"--untrusted works in the folder as it is": {"-p", "task", "--untrusted", "-w"},
	}
	for want, args := range bad {
		if _, err := parseFlags(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: %v, want %q", args, err, want)
		}
	}
}
