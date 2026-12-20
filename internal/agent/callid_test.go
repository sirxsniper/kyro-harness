package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// nativeCalls is a server that answers the first request with tool calls
// written natively, in pieces (ids: the server's own, or none), and every
// later one with a short reply.
func nativeCalls(t *testing.T, calls []struct{ id, name, args string }) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if i > 0 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		for k, c := range calls {
			head := map[string]any{"index": k, "type": "function", "function": map[string]any{"name": c.name, "arguments": ""}}
			if c.id != "" {
				head["id"] = c.id
			}
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{head}}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			half := len(c.args) / 2
			for _, piece := range []string{c.args[:half], c.args[half:]} {
				b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{
					map[string]any{"index": k, "function": map[string]any{"arguments": piece}}}}}}})
				fmt.Fprintf(w, "data: %s\n\n", b)
			}
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
	}))
}

// Every event of one call carries the same call id, from the arguments
// being written to its end: the server's id, or one Kyro made up the moment
// the call was first seen. The start carries the call's arguments as the
// model wrote them, a copy; the end how long it ran. Kyro's own checks get
// ids of their own.
func TestToolEventsShareTheCallID(t *testing.T) {
	srv := nativeCalls(t, []struct{ id, name, args string }{
		{"call_server_1", "write_file", `{"file_path":"a.txt","content":"first file"}`},
		{"", "read_file", `{"file_path":"a.txt"}`},
	})
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "write a.txt then read it"); err != nil {
		t.Fatal(err)
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	ids := map[string]map[Kind]bool{}
	var started []Event
	for _, e := range ui.events {
		switch e.Kind {
		case EvToolArgs, EvToolStart, EvToolEnd:
			if e.CallID == "" {
				t.Fatalf("%v of %s has no call id", e.Kind, e.Tool)
			}
			key := e.Tool + " " + e.CallID
			if ids[key] == nil {
				ids[key] = map[Kind]bool{}
			}
			ids[key][e.Kind] = true
			if e.Kind == EvToolStart {
				started = append(started, e)
			}
		}
	}
	if !ids["write_file call_server_1"][EvToolArgs] || !ids["write_file call_server_1"][EvToolStart] || !ids["write_file call_server_1"][EvToolEnd] {
		t.Fatalf("the server's id on every event of its call: %v", ids)
	}
	made := ""
	for key, kinds := range ids {
		if strings.HasPrefix(key, "read_file ") && kinds[EvToolStart] && kinds[EvToolEnd] {
			made = key
		}
	}
	if made == "" {
		t.Fatalf("a call the server gave no id has one of Kyro's on its start and end: %v", ids)
	}
	for _, e := range started {
		if e.Tool == "write_file" && (e.Args["file_path"] != "a.txt" || e.Args["content"] != "first file") {
			t.Fatalf("the start's arguments: %v", e.Args)
		}
	}
	auto := false
	for _, e := range ui.events {
		auto = auto || e.Kind == EvToolEnd && e.Auto && strings.HasPrefix(e.CallID, "auto-")
	}
	if !auto {
		t.Fatal("Kyro's own checks have their own call ids")
	}
}

// The arguments on a start are a copy: what changes them afterwards (a
// secret put in for the command that needs it) never reaches the screen.
func TestCloneArgsIsDeep(t *testing.T) {
	orig := map[string]any{"command": "echo $TOKEN", "env": map[string]any{"A": "1"}, "list": []any{"x"}}
	c := cloneArgs(orig)
	orig["command"] = "echo s3cret"
	orig["env"].(map[string]any)["A"] = "2"
	orig["list"].([]any)[0] = "y"
	if c["command"] != "echo $TOKEN" || c["env"].(map[string]any)["A"] != "1" || c["list"].([]any)[0] != "x" {
		t.Fatalf("copy changed with the original: %v", c)
	}
}

// A background agent's steps and news reach the screen marked Hidden only
// while remote control is on; its warnings reach it as before.
func TestMirroredSwitch(t *testing.T) {
	SetMirrored(true)
	if !Mirrored() {
		t.Fatal("on")
	}
	SetMirrored(false)
	if Mirrored() {
		t.Fatal("off")
	}
	ui := &recUI{}
	s := &bgUI{parent: ui, role: "builder", run: &runRec{Run: Run{ID: 7}}}
	s.Event(Event{Kind: EvNotice, Level: "info", Text: "started with a clean context"})
	if len(ui.events) != 0 {
		t.Fatal("nothing of a background agent's steps reaches the screen while remote control is off")
	}
	SetMirrored(true)
	defer SetMirrored(false)
	s.Event(Event{Kind: EvNotice, Level: "info", Text: "started with a clean context"})
	if len(ui.events) != 1 || !ui.events[0].Hidden || ui.events[0].Run != 7 || ui.events[0].Sub != "builder" {
		t.Fatalf("mirrored step: %+v", ui.events)
	}
}
