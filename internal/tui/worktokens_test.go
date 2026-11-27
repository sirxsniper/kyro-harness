package tui

import (
	"context"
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
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The work view writes a token count as the sidebar and the status bar do:
// 4,200 tokens read 4.2k there too, not 4k.
func TestWorkViewTokensReadAsEverywhere(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":4000,\"completion_tokens\":200}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := a.Run(ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	if got := a.WorkflowTokens(); got != 4200 {
		t.Fatalf("%d tokens", got)
	}
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes", Phase: "build", Started: now.Add(-time.Minute),
		PhaseStart: map[string]time.Time{"plan": now.Add(-time.Minute), "build": now}, PhaseEnd: map[string]time.Time{"plan": now}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width, m.height = 120, 40
	m.work = &workView{}
	v := ansi.Strip(m.viewWork())
	if !strings.Contains(v, kTokens(4200)+" tokens") || strings.Contains(v, " 4k tokens") {
		t.Fatalf("the work view:\n%s", v)
	}
}
