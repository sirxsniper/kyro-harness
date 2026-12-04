package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A bench run on Kyro's console sends the models' defaults, so its scores
// compare, whatever the user chose for the conversation: no switch is in
// its requests. And it never names a model the console lists as not
// loaded: the task fails with the line that says so, and nothing is sent.
func TestBenchSendsDefaultsAndOnlyLoadedModels(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var bodies []map[string]json.RawMessage
	rows := []map[string]any{
		{"id": "kyro", "loaded": true, "context_length": 131072, "controls": map[string]any{
			"filters":   map[string]any{"type": "toggle", "field": "filters", "default": true, "available": true},
			"ultracode": map[string]any{"type": "toggle", "field": "ultracode", "default": false, "available": true},
		}},
		{"id": "nova", "loaded": false, "context_length": 131072},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/v1/models" {
			json.NewEncoder(w).Encode(map[string]any{"data": rows})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		json.Unmarshal(raw, &b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	model := func(id string) agent.Model {
		c := provider.New(srv.URL+"/v1", "secret-key")
		ms, err := c.Models(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.ID == id {
				return agent.Model{Provider: "console", Client: c, Info: m}
			}
		}
		t.Fatalf("no %s", id)
		return agent.Model{}
	}
	root := t.TempDir()
	task := loadOne(t, writeTask(t, root, "hello", "Say hello.", `{"category":"feature","max_steps":4,"timeout_sec":60}`, "true\n", map[string]string{"README": "x\n"}))

	RunTask(context.Background(), task, Options{Model: model("kyro")}, filepath.Join(t.TempDir(), "kyro"))
	mu.Lock()
	if len(bodies) == 0 {
		t.Fatal("no request")
	}
	for _, b := range bodies {
		if _, ok := b["ultracode"]; ok {
			t.Errorf("ultracode sent in a bench run")
		}
		if _, ok := b["filters"]; ok {
			t.Errorf("filters sent in a bench run")
		}
	}
	sent := len(bodies)
	mu.Unlock()

	r := RunTask(context.Background(), task, Options{Model: model("nova")}, filepath.Join(t.TempDir(), "nova"))
	if r.Pass || !strings.Contains(r.Error, "nova is not loaded on the server; kyro is.") {
		t.Fatalf("on nova: pass %v, %q", r.Pass, r.Error)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != sent {
		t.Fatalf("%d requests sent on nova", len(bodies)-sent)
	}
	for _, p := range paths {
		if strings.Contains(p, "load") {
			t.Errorf("a request to %s", p)
		}
	}
}
