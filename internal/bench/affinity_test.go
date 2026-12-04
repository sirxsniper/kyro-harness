package bench

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Each bench run is a conversation of its own to the server: every request
// of a run names the same session, and the next run another.
func TestEachBenchRunHasItsOwnSessionID(t *testing.T) {
	var mu sync.Mutex
	var ids []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ids = append(ids, r.Header.Get("x-session-affinity"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	m := agent.Model{Provider: "s", Client: provider.New(srv.URL+"/v1", ""), Info: provider.ModelInfo{ID: "m", Context: 131072}}
	root := t.TempDir()
	task := loadOne(t, writeTask(t, root, "hello", "Say hello.", `{"category":"feature","max_steps":4,"timeout_sec":60}`, "true\n", map[string]string{"README": "x\n"}))
	run := func(dir string) []string {
		mu.Lock()
		ids = nil
		mu.Unlock()
		RunTask(context.Background(), task, Options{Model: m}, filepath.Join(t.TempDir(), dir))
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), ids...)
	}
	first, second := run("a"), run("b")
	if len(first) == 0 || len(second) == 0 {
		t.Fatalf("requests: %v %v", first, second)
	}
	for _, run := range [][]string{first, second} {
		for _, id := range run {
			if id == "" || id != run[0] {
				t.Fatalf("one run sent %v", run)
			}
		}
	}
	if first[0] == second[0] {
		t.Fatalf("two runs share %q", first[0])
	}
}
