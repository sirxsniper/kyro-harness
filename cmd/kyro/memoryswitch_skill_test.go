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
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// kyro memory off in another process never reaches the conversation under
// way, also when a skill changes meanwhile (kyro skill off in another
// terminal), which loads the skills again at the next turn: the
// conversation goes on recalling memory, and only the next one starts
// with memory off. Through the whole start in rpc mode, against a fake
// model that keeps each request's last message.
func TestMemorySwitchNotMidConversationOnSkillChange(t *testing.T) {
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
	writeTestFile(t, filepath.Join(home, "skills", "foo", "SKILL.md"), "---\nname: foo\ndescription: The foo skill. Use when foo is asked for.\n---\nDo foo.\n")
	st := memory.Open(filepath.Join(home, "memory"), memory.Options{})
	for _, n := range []memory.Note{
		{Kind: "host", Subject: "ct131 wiki", Text: "The wiki runs in CT 131.", Hosts: []string{"ct131"}, Scope: memory.User, Source: "user"},
		{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in CT 132.", Hosts: []string{"ct132"}, Scope: memory.User, Source: "user"},
	} {
		if _, err := st.Add(n); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(project)

	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	oldArgs, oldIn, oldOut := os.Args, os.Stdin, os.Stdout
	os.Args, os.Stdin, os.Stdout = []string{"kyro", "--rpc", "--trust"}, inR, outW
	defer func() { os.Args, os.Stdin, os.Stdout = oldArgs, oldIn, oldOut }()
	ended := make(chan error, 1)
	go func() { ended <- run(); outW.Close() }()
	t.Cleanup(func() { // the session's files closed before its folders are removed, on a failure too
		inW.Close()
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
		}
	})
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
	const recalled = "[Kyro] From memory"
	wait("ready")
	send(map[string]any{"type": "prompt", "text": "what runs in CT 131?"})
	wait("done")
	if !strings.Contains(last(), recalled) || !strings.Contains(last(), "wiki") {
		t.Fatalf("not recalled: %q", last())
	}

	// Another process turns memory off, and a skill off.
	other, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	other.Memory = "off"
	other.SkillsDisabled = []string{"foo"}
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"type": "prompt", "text": "and in CT 132?"})
	wait("done")
	if !strings.Contains(last(), recalled) || !strings.Contains(last(), "charades") {
		t.Fatalf("the conversation under way took memory off: %q", last())
	}
	send(map[string]any{"type": "new"})
	wait("new_session")
	send(map[string]any{"type": "prompt", "text": "CT 131 once more"})
	wait("done")
	if !strings.Contains(last(), off) || strings.Contains(last(), recalled) {
		t.Fatalf("the next conversation did not take memory off: %q", last())
	}
}
