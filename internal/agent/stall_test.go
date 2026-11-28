package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A reply that starts and then sends nothing shows how long nothing has
// come, not its last writing speed.
func TestStalledReplySaysSo(t *testing.T) {
	old, oldTick := stallNotice, stallTick
	stallNotice, stallTick = 150*time.Millisecond, 50*time.Millisecond
	defer func() { stallNotice, stallTick = old, oldTick }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Working on it\"}}]}\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(600 * time.Millisecond)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\" now.\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	ui := &statsUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	defer a.bg.StopAll()
	a.ui = ui
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if !ui.saw("has sent nothing for") {
		t.Fatalf("no stall line among: %q", ui.waits())
	}
}

type statsUI struct {
	recUI
	mu sync.Mutex
	w  []string
}

func (u *statsUI) Event(e Event) {
	if e.Kind == EvStats && e.Stats.Waiting != "" {
		u.mu.Lock()
		u.w = append(u.w, e.Stats.Waiting)
		u.mu.Unlock()
	}
	u.recUI.Event(e)
}

func (u *statsUI) waits() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.w...)
}

func (u *statsUI) saw(s string) bool {
	for _, w := range u.waits() {
		if strings.Contains(w, s) {
			return true
		}
	}
	return false
}
