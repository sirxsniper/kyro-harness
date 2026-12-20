package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// rpcRun is kyro --rpc served on pipes, talking to a stand-in model server.
type rpcRun struct {
	t      *testing.T
	in     *io.PipeWriter
	events chan map[string]any
	done   chan error
}

func startRPC(t *testing.T, model http.HandlerFunc, resumed []provider.Message) *rpcRun {
	t.Helper()
	return startRPCOn(t, model, resumed, provider.ModelInfo{ID: "m", Context: 32768})
}

// startRPCOn is startRPC on a model the server describes as info.
func startRPCOn(t *testing.T, model http.HandlerFunc, resumed []provider.Message, info provider.ModelInfo) *rpcRun {
	t.Helper()
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: info},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir()}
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
	return r
}

func (r *rpcRun) send(cmd string) { fmt.Fprintln(r.in, cmd) }

func (r *rpcRun) waitFor(kind string) map[string]any {
	r.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case e, ok := <-r.events:
			if !ok {
				r.t.Fatalf("closed before %s", kind)
			}
			if e["type"] == kind {
				return e
			}
		case <-deadline:
			r.t.Fatalf("no %s event", kind)
		}
	}
}

func (r *rpcRun) close() error {
	r.in.Close()
	return <-r.done
}

// reply streams one answer the way an OpenAI-compatible server does.
func reply(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
	fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func TestRPCPromptStateAndMessages(t *testing.T) {
	r := startRPC(t, func(w http.ResponseWriter, req *http.Request) {
		io.ReadAll(req.Body)
		reply(w, "Hello from Kyro.")
	}, nil)
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"say hello"}`)
	if e := r.waitFor("done"); e["reply"] != "Hello from Kyro." {
		t.Fatalf("%v", e)
	}
	r.send(`{"type":"get_messages"}`)
	msgs := r.waitFor("messages")["messages"].([]any)
	if len(msgs) != 2 || !strings.Contains(fmt.Sprint(msgs[1]), "Hello from Kyro.") {
		t.Fatalf("%v", msgs)
	}
	r.send(`{"type":"get_state"}`)
	if st := r.waitFor("state"); st["model"] != "m" || st["running"] != false || st["mode"] == "" || st["effort"] != "default" {
		t.Fatalf("%v", st)
	}
	r.send(`{"type":"nonsense"}`)
	if e := r.waitFor("error"); !strings.Contains(fmt.Sprint(e["error"]), "unknown command") {
		t.Fatalf("%v", e)
	}
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
}

// The "done" event of a turn that wrote no reply carries no reply, never the
// previous turn's: a program would read an old answer as the new one.
func TestRPCDoneCarriesOnlyItsOwnReply(t *testing.T) {
	var calls atomic.Int32
	r := startRPC(t, func(w http.ResponseWriter, req *http.Request) {
		io.ReadAll(req.Body)
		if calls.Add(1) > 1 {
			http.Error(w, "server overloaded", http.StatusBadRequest)
			return
		}
		reply(w, "The answer is 42.")
	}, nil)
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"what is the answer?"}`)
	if e := r.waitFor("done"); e["reply"] != "The answer is 42." {
		t.Fatalf("first done: %v", e)
	}
	r.send(`{"type":"prompt","text":"now something else"}`)
	e := r.waitFor("done")
	r.close()
	if e["reply"] != "" || e["error"] == nil {
		t.Fatalf("the failed turn's done: %v", e)
	}
}

// A reply cut off by abort is not glued in front of the next turn's reply.
func TestRPCAbortedReplyIsNotCarriedOver(t *testing.T) {
	var calls atomic.Int32
	r := startRPC(t, func(w http.ResponseWriter, req *http.Request) {
		io.ReadAll(req.Body)
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"I will delete the whole \"}}]}\n\n")
			w.(http.Flusher).Flush()
			<-req.Context().Done()
			return
		}
		reply(w, "Fine, nothing deleted.")
	}, nil)
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"clean up"}`)
	r.waitFor("text")
	r.send(`{"type":"abort"}`)
	r.waitFor("done")
	r.send(`{"type":"prompt","text":"no, stop"}`)
	e := r.waitFor("done")
	r.close()
	if e["reply"] != "Fine, nothing deleted." {
		t.Fatalf("second reply is %q", e["reply"])
	}
}

// kyro --rpc -c goes on with the last session: its messages are loaded.
func TestRPCContinuesResumedConversation(t *testing.T) {
	var sent atomic.Value
	r := startRPC(t, func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		sent.Store(string(b))
		reply(w, "It was 42.")
	}, []provider.Message{{Role: "user", Content: "remember 42"}, {Role: "assistant", Content: "Noted: 42."}})
	if e := r.waitFor("ready"); e["messages"] != float64(2) {
		t.Fatalf("ready: %v", e)
	}
	r.send(`{"type":"get_messages"}`)
	if msgs := r.waitFor("messages")["messages"].([]any); len(msgs) != 2 {
		t.Fatalf("messages: %v", msgs)
	}
	r.send(`{"type":"prompt","text":"what was it?"}`)
	r.waitFor("done")
	r.close()
	if s, _ := sent.Load().(string); !strings.Contains(s, "remember 42") {
		t.Fatalf("the model did not get the earlier conversation: %s", s)
	}
}

// A reply with tool calls keeps its <next> suggestion in the conversation,
// as it came: get_messages shows the reply without it. get_state shows the
// reasoning level as sent: with none picked, default and the model's own.
func TestRPCShowsRepliesWithoutTheSuggestion(t *testing.T) {
	r := startRPCOn(t, func(w http.ResponseWriter, req *http.Request) {
		io.ReadAll(req.Body)
		reply(w, "Done.")
	}, []provider.Message{
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "Reading it first.\n<next>Now run the tests</next>", ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FuncCall{Name: "read_file", Arguments: `{"file_path":"a.go"}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "package a"},
	}, provider.ModelInfo{ID: "m", Context: 32768, DefaultEffort: "high"})
	r.waitFor("ready")
	r.send(`{"type":"get_messages"}`)
	msgs := r.waitFor("messages")["messages"].([]any)
	if len(msgs) != 2 || fmt.Sprint(msgs[1].(map[string]any)["text"]) != "Reading it first." {
		t.Fatalf("messages: %v", msgs)
	}
	r.send(`{"type":"get_state"}`)
	if st := r.waitFor("state"); st["effort"] != "default (high)" {
		t.Fatalf("state: %v", st)
	}
	r.close()
}

// A compaction runs like a turn: state and abort are answered while it runs.
func TestRPCCompactRunsBesideCommands(t *testing.T) {
	started := make(chan struct{}, 1)
	r := startRPC(t, func(w http.ResponseWriter, req *http.Request) {
		io.ReadAll(req.Body)
		started <- struct{}{}
		<-req.Context().Done() // the summary never comes
	}, []provider.Message{
		{Role: "user", Content: strings.Repeat("one ", 2000)}, {Role: "assistant", Content: strings.Repeat("two ", 2000)},
		{Role: "user", Content: strings.Repeat("three ", 2000)}, {Role: "assistant", Content: strings.Repeat("four ", 2000)},
		{Role: "user", Content: "five"}, {Role: "assistant", Content: "six"},
	})
	r.waitFor("ready")
	r.send(`{"type":"compact"}`)
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("the compaction did not ask the model")
	}
	r.send(`{"type":"get_state"}`)
	if st := r.waitFor("state"); st["running"] != true {
		t.Fatalf("state while compacting: %v", st)
	}
	r.send(`{"type":"prompt","text":"hi"}`)
	if e := r.waitFor("error"); !strings.Contains(fmt.Sprint(e["error"]), "running") {
		t.Fatalf("a prompt during the compaction: %v", e)
	}
	r.send(`{"type":"abort"}`)
	r.waitFor("compacted")
	r.send(`{"type":"get_state"}`)
	if st := r.waitFor("state"); st["running"] != false {
		t.Fatalf("state after abort: %v", st)
	}
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
}

// An ask event carries what the question is about, such as a goal's
// criteria, beside the question itself.
func TestRPCAskCarriesShown(t *testing.T) {
	outR, outW := io.Pipe()
	ui := newJSONUI(outW, true)
	got := make(chan string, 1)
	go func() {
		a, _ := ui.Ask(context.Background(), tools.Question{Text: "Are these the success criteria for this goal?", Show: "Goal: The tests pass\n\n1. `go test ./...`: the tests pass\n", Options: []string{"Yes, these are right"}})
		got <- a
	}()
	rd := bufio.NewReader(outR)
	line, err := rd.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var e map[string]any
	json.Unmarshal(line, &e)
	if e["type"] != "ask" || e["question"] != "Are these the success criteria for this goal?" || e["show"] != "Goal: The tests pass\n\n1. `go test ./...`: the tests pass\n" {
		t.Fatalf("%s", line)
	}
	ui.answer(e["id"].(string), "Yes, these are right")
	if a := <-got; a != "Yes, these are right" {
		t.Fatalf("answer %q", a)
	}
	// A question with nothing to show sends no show.
	go ui.Ask(context.Background(), tools.Question{Text: "Which one?"})
	line, _ = rd.ReadBytes('\n')
	e = nil
	json.Unmarshal(line, &e)
	if _, ok := e["show"]; ok || e["question"] != "Which one?" {
		t.Fatalf("%s", line)
	}
	ui.answer(e["id"].(string), "")
}
