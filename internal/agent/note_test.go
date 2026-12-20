package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A console's note while a model switch and a wait for memory run shows as
// status: each line on the working line, its last in the conversation, dim,
// and none of it as thinking (so its repeated lines never read as a loop).
// The reply keeps it in its reasoning byte for byte, and sends it back so.
func TestConsoleNoteShowsAsStatus(t *testing.T) {
	note := "\u2060Switching to Nova (Kyro is loaded).\nLoading Nova 40%... 32 s\n" + strings.Repeat("Waiting for memory... 5 s\n", 40) + "Nova is ready after 58 s.\u2060\n\n"
	thinking := "The user says hi.\n"
	var mu sync.Mutex
	var sent []any // each request's last reasoning_content sent back
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		json.Unmarshal(b, &body)
		mu.Lock()
		var back any
		for _, m := range body.Messages {
			if m["role"] == "assistant" {
				back = m["reasoning_content"]
			}
		}
		sent = append(sent, back)
		i := n
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if i == 0 {
			for _, line := range strings.SplitAfter(note, "\n") {
				if line == "" {
					continue
				}
				q, _ := json.Marshal(line)
				fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-kr_00112233aabbccdd\",\"choices\":[{\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%s}}]}\n\n: keep-alive\n\n", q)
			}
			q, _ := json.Marshal(thinking)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", q)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "again"); err != nil {
		t.Fatal(err)
	}
	var shown strings.Builder
	var notices []string
	working := false
	ui.mu.Lock()
	for _, e := range ui.events {
		switch e.Kind {
		case EvReasoning:
			shown.WriteString(e.Text)
		case EvNotice:
			notices = append(notices, e.Level+": "+e.Text)
		case EvStats:
			working = working || e.Stats.Waiting == "Loading Nova 40%... 32 s"
		}
	}
	ui.mu.Unlock()
	if shown.String() != thinking {
		t.Fatalf("shown as thinking: %q", shown.String())
	}
	if len(notices) != 1 || notices[0] != "info: Nova is ready after 58 s." {
		t.Fatalf("notices: %q", notices)
	}
	if !working {
		t.Fatal("the note's lines never showed on the working line")
	}
	var kept string
	for _, m := range a.Messages() {
		if m.Role == "assistant" && m.ReasoningContent != "" {
			kept = m.ReasoningContent
		}
	}
	if kept != note+thinking {
		t.Fatalf("kept %q", kept)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || sent[1] != note+thinking {
		t.Fatalf("sent back %q", sent)
	}
}

// Ultracode works only with thinking on: while the level sent turns
// thinking off it is not sent, whatever the user chose; the filter, which
// needs no thinking, still is.
func TestUltracodeOnlyWithThinking(t *testing.T) {
	row := consoleModel("kyro", true, true, true)
	row["controls"].(map[string]any)["ultracode"].(map[string]any)["needs_thinking"] = true
	row["reasoning_levels"] = []any{
		map[string]any{"level": "off", "value": "none"}, map[string]any{"level": "low", "value": "low"},
		map[string]any{"level": "medium", "value": "medium"}, map[string]any{"level": "xhigh", "value": "xhigh"},
	}
	f := &fakeConsole{rows: []map[string]any{row}}
	base := f.serve(t)
	a := consoleAgent(t, base, "kyro", map[string]bool{"ultracode": true, "filters": false})
	for _, c := range []struct{ effort, sent, ultracode string }{
		{"none", `"none"`, ""}, {"off", `"off"`, ""}, {"low", `"low"`, "true"},
		{"xhigh", `"xhigh"`, "true"}, {"", "", "true"}, {provider.DefaultEffort, "", "true"}, {"minimal", `"minimal"`, ""},
	} {
		a.SetEffort(c.effort)
		f.mu.Lock()
		f.bodies, f.headers = nil, nil
		f.mu.Unlock()
		if err := a.Run(context.Background(), "hi"); err != nil {
			t.Fatal(err)
		}
		r := f.sent("ultracode", "filters", "reasoning_effort")[0]
		if r["reasoning_effort"] != c.sent || r["ultracode"] != c.ultracode || r["filters"] != "false" {
			t.Errorf("effort %q: %v", c.effort, r)
		}
		if on := a.ThinkingOn(); on != (c.ultracode == "true") {
			t.Errorf("effort %q: thinking on %v", c.effort, on)
		}
	}
	// A model that lists minimal runs it as off: no Ultracode there either.
	m := Model{Provider: "console", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: provider.ModelInfo{ID: "k", EffortLevels: []string{"none", "minimal", "low", "high"},
		Controls: map[string]provider.Control{"ultracode": {Type: provider.ControlToggle, Field: "ultracode", Available: true, NeedsThinking: true}}}}
	a.SetEffort("minimal")
	if got := a.toggles(m); len(got) != 0 {
		t.Fatalf("minimal: %v", got)
	}
	a.SetEffort("high")
	if got := a.toggles(m); !got["ultracode"] {
		t.Fatalf("high: %v", got)
	}
	// With no level sent, the model's own default decides.
	a.SetEffort(provider.DefaultEffort)
	m.Info.DefaultEffort = "none"
	if got := a.toggles(m); len(got) != 0 {
		t.Fatalf("no level sent, the model's default none: %v", got)
	}
	m.Info.DefaultEffort = "high"
	if got := a.toggles(m); !got["ultracode"] {
		t.Fatalf("no level sent, the model's default high: %v", got)
	}
}
