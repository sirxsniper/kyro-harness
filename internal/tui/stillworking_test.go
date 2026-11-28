package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A turn that ends with background work still going gives its own figures
// first and the work still going on under them, so the figures never read
// as that work's.
func TestTurnFiguresComeBeforeTheWorkStillGoing(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := `Started the job.`
		if n == 0 {
			b, _ := json.Marshal(map[string]any{"command": "sleep 30", "is_background": true})
			text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
		}
		n++
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
	}, NewBridge())
	if err := a.Run(context.Background(), "run it in the background"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, it := range a.Background() {
			a.StopBackground(it.ID)
		}
	}()
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 30))
	m.running, m.turnID = true, 1
	m.toolCount = 2
	m.turnStart = time.Now().Add(-(3*time.Minute + 18*time.Second))
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	out := ansi.Strip(m.printed[len(m.printed)-1](120))
	figures, still := strings.Index(out, "2 tool calls · 3m 18s"), strings.Index(out, "◈ Still working: job 1")
	if figures < 0 || still < 0 {
		t.Fatalf("both lines are there:\n%s", out)
	}
	if figures > still {
		t.Fatalf("the turn's figures come first:\n%s", out)
	}
	rows := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if last := rows[len(rows)-1]; !strings.Contains(last, "Still working") {
		t.Fatalf("the work still going on is the last line:\n%s", out)
	}
}
