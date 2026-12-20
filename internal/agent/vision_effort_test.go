package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A picture described by a separate vision model is asked at the session's
// reasoning level exactly as picked, whatever that server lists; with none
// picked none is sent, and the server chooses.
func TestPictureDescriptionAtTheSessionsLevel(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		json.Unmarshal(raw, &b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"A login form.\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	im := tools.Image{MIME: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}, Note: "screenshot"}
	for _, c := range []struct {
		effort string
		levels []string
		want   string
	}{
		{"xhigh", []string{"none", "low", "medium", "high", "xhigh"}, `"xhigh"`}, {"xhigh", []string{"low", "high"}, `"xhigh"`}, {"xhigh", nil, `"xhigh"`},
		{provider.DefaultEffort, []string{"low", "high"}, ""}, {provider.DefaultEffort, nil, ""},
	} {
		a.SetEffort(c.effort)
		a.SetHelpers(&Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "v", Vision: true, EffortLevels: c.levels}}, nil)
		if got, err := a.describe(context.Background(), im); err != nil || got != "A login form." {
			t.Fatalf("describe: %q, %v", got, err)
		}
		mu.Lock()
		got := string(bodies[len(bodies)-1]["reasoning_effort"])
		mu.Unlock()
		if got != c.want {
			t.Fatalf("%s, levels %v: sent %q, want %q", c.effort, c.levels, got, c.want)
		}
	}
}
