package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestRPCPromptStateAndMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello from Kyro.\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 32768}},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir()}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- runRPC(cfg, nil, func() (*session.Log, error) { return session.New(t.TempDir()) }, inR, outW)
		outW.Close()
	}()
	events := make(chan map[string]any, 100)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var e map[string]any
			json.Unmarshal(sc.Bytes(), &e)
			events <- e
		}
		close(events)
	}()
	waitFor := func(kind string) map[string]any {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatalf("closed before %s", kind)
				}
				if e["type"] == kind {
					return e
				}
			case <-deadline:
				t.Fatalf("no %s event", kind)
			}
		}
	}
	waitFor("ready")
	fmt.Fprintln(inW, `{"type":"prompt","text":"say hello"}`)
	if e := waitFor("done"); e["reply"] != "Hello from Kyro." {
		t.Fatalf("%v", e)
	}
	fmt.Fprintln(inW, `{"type":"get_messages"}`)
	msgs := waitFor("messages")["messages"].([]any)
	if len(msgs) != 2 || !strings.Contains(fmt.Sprint(msgs[1]), "Hello from Kyro.") {
		t.Fatalf("%v", msgs)
	}
	fmt.Fprintln(inW, `{"type":"get_state"}`)
	if st := waitFor("state"); st["model"] != "m" || st["running"] != false || st["mode"] == "" {
		t.Fatalf("%v", st)
	}
	fmt.Fprintln(inW, `{"type":"nonsense"}`)
	if e := waitFor("error"); !strings.Contains(fmt.Sprint(e["error"]), "unknown command") {
		t.Fatalf("%v", e)
	}
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
