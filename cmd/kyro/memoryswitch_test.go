package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// kyro memory off (or Kyro Desktop's switch) in another process reaches a
// session already running at its next new conversation: the conversation
// under way keeps its switches, the next one starts with the switches as
// settings.json has them then. Through the whole start (main.go), in rpc
// mode, against a fake model that keeps each request's last message.
func TestMemorySwitchesAtTheNextConversation(t *testing.T) {
	var mu sync.Mutex
	var lasts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			fmt.Fprint(w, `{"data": [{"id": "m", "context_length": 65536}]}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var req struct {
				Messages []provider.Message `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			if n := len(req.Messages); n > 0 {
				lasts = append(lasts, session.FlatText(req.Messages[n-1].Content))
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{"providers": [{"name": "fake", "base_url": "`+srv.URL+`/v1"}], "model": {"provider": "fake", "model": "m"}}`)
	t.Chdir(project)

	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	oldArgs, oldIn, oldOut := os.Args, os.Stdin, os.Stdout
	os.Args, os.Stdin, os.Stdout = []string{"kyro", "--rpc", "--trust"}, inR, outW
	defer func() { os.Args, os.Stdin, os.Stdout = oldArgs, oldIn, oldOut }()
	ended := make(chan error, 1)
	go func() { ended <- run(); outW.Close() }()
	events := make(chan map[string]any, 100)
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e map[string]any
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				events <- e
			}
		}
		close(events)
	}()
	wait := func(kind string) {
		t.Helper()
		deadline := time.After(30 * time.Second)
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatalf("ended before %s", kind)
				}
				if e["type"] == kind {
					return
				}
			case <-deadline:
				t.Fatalf("no %s", kind)
			}
		}
	}
	send := func(cmd map[string]any) {
		b, _ := json.Marshal(cmd)
		fmt.Fprintln(inW, string(b))
	}
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(lasts) == 0 {
			return ""
		}
		return lasts[len(lasts)-1]
	}
	const off = "[Kyro] Memory is off in this conversation"
	const autoOff = "[Kyro] Automatic memory is off"
	wait("ready")
	send(map[string]any{"type": "prompt", "text": "hello"})
	wait("done")
	if strings.Contains(last(), off) || strings.Contains(last(), autoOff) {
		t.Fatalf("memory is on: %q", last())
	}

	// Another process turns memory off.
	other, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	other.Memory = "off"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"type": "prompt", "text": "and again"})
	wait("done")
	if strings.Contains(last(), off) {
		t.Fatalf("the conversation under way changed its switch: %q", last())
	}
	send(map[string]any{"type": "new"})
	wait("new_session")
	send(map[string]any{"type": "prompt", "text": "a new one"})
	wait("done")
	if !strings.Contains(last(), off) {
		t.Fatalf("the next conversation did not take memory off: %q", last())
	}

	// On again with automatic saving off: the next conversation says that.
	other, _ = config.Load()
	other.Memory, other.MemoryAuto = "", "off"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"type": "new"})
	wait("new_session")
	send(map[string]any{"type": "prompt", "text": "one more"})
	wait("done")
	if strings.Contains(last(), off) || !strings.Contains(last(), autoOff) {
		t.Fatalf("memory on, automatic saving off: %q", last())
	}
	inW.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("rpc did not end")
	}
}
