package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// kyro -p: what the run left running, a program started with & inside a
// command, is stopped when the run ends, and named on stderr or in the
// JSON result.
func TestHeadlessStopsWhatTheRunLeft(t *testing.T) {
	if tools.IsPowerShell(tools.DefaultShell()) {
		t.Skip("needs a POSIX shell")
	}
	const left = "sleep 30 > /dev/null 2>&1 &"
	for _, asJSON := range []bool{false, true} {
		var mu sync.Mutex
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			text := "Started it.\nNot verified: nothing to check."
			if n == 0 {
				b, _ := json.Marshal(map[string]any{"command": left})
				text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
			}
			n++
			mu.Unlock()
			q, _ := json.Marshal(text)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
		}))
		cfg := agent.Config{
			Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
			Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
		}
		out, errs := captured(t, func() { runHeadless(cfg, "start it", nil, asJSON, nil) })
		srv.Close()
		if !asJSON {
			if !strings.Contains(errs, "  · Stopped what the run left running: job 1 ("+left+")") {
				t.Errorf("stderr: %s", errs)
			}
			continue
		}
		var res struct {
			Stopped []struct {
				Job     int    `json:"job"`
				Command string `json:"command"`
			} `json:"stopped"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Stopped) != 1 || res.Stopped[0].Job != 1 || res.Stopped[0].Command != left {
			t.Errorf("json (%v): %s", err, out)
		}
	}
}
