package tui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /context shows the plan the console's card gives, and the latest waits
// with why and when: here a console that was restarting asked the main
// conversation's call to wait.
func TestContextShowsThePlanAndTheWaits(t *testing.T) {
	oldBase, oldMax := provider.BusyBase, provider.BusyMax
	provider.BusyBase, provider.BusyMax = 10*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { provider.BusyBase, provider.BusyMax = oldBase, oldMax })
	var chats atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[{"id":"nova","object":"model","loaded":true,"meta":{"n_ctx":524288},"context_length":524288,"max_output_tokens":524288}]}`)
		case "/v1/chat/completions":
			io.Copy(io.Discard, r.Body)
			if chats.Add(1) == 1 {
				w.Header().Set("x-should-retry", "true")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":{"message":"Kyro's console is restarting - try again in a few seconds.","type":"server_error","code":"console_restarting"}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := provider.New(srv.URL+"/v1", "")
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "console", Client: c, Info: ms[0]},
		Mode: permission.Full, Headless: true, System: "test", TmpDir: t.TempDir(), MemDir: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(140, 40))
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	view := ansi.Strip(m.contextView())
	if !strings.Contains(view, "Server 1 chat at a time (assumed) · shared pool") {
		t.Fatalf("the plan line:\n%s", view)
	}
	if !strings.Contains(view, "Waited") || !strings.Contains(view, "the main conversation, ") ||
		!strings.Contains(view, "the server asked to wait (HTTP 503: Kyro's console is restarting") {
		t.Fatalf("the latest wait:\n%s", view)
	}
	if !strings.Contains(view, time.Now().Format("15:")) {
		t.Fatalf("the wait's time:\n%s", view)
	}
}
