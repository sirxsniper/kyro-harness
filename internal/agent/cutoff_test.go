package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// scripted answers each chat request with the next list of stream chunks
// (the JSON of each data line) and records the raw request bodies.
func scripted(t *testing.T, replies [][]string, bodies *[]map[string]any) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		*bodies = append(*bodies, body)
		i := n
		n++
		mu.Unlock()
		chunks := []string{`{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}
		if i < len(replies) {
			chunks = replies[i]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":50}}\n\ndata: [DONE]\n\n")
	}))
}

func toolDelta(id, name, args string) string {
	b, _ := json.Marshal(args)
	return fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}]}}]}`, id, name, b)
}

func messagesText(body map[string]any) string {
	b, _ := json.Marshal(body["messages"])
	return string(b)
}

func TestMaxTokensIsTheServersOrNone(t *testing.T) {
	var bodies []map[string]any
	srv := scripted(t, nil, &bodies)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.Run(context.Background(), "hi")
	if _, sent := bodies[0]["max_tokens"]; sent {
		t.Fatalf("no output limit reported: no max_tokens sent, got %v", bodies[0]["max_tokens"])
	}
	a.cfg.Main.Info.MaxOutput = 262144
	a.Run(context.Background(), "again")
	if got := bodies[len(bodies)-1]["max_tokens"]; got != float64(262144) {
		t.Fatalf("the server's own limit from /models: got %v", got)
	}
}

func TestCutOffToolCallIsNeverRunNorSentBack(t *testing.T) {
	var bodies []map[string]any
	half := `{"file_path":"big.txt","content":"the first half of a very long fi`
	srv := scripted(t, [][]string{
		{toolDelta("c1", "write_file", `{"file_path":"small.txt","content":"ok"}`),
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c2","type":"function","function":{"name":"write_file","arguments":` + jsonStr(half) + `}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`},
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "write the files")
	if _, err := os.Stat(filepath.Join(root, "big.txt")); err == nil {
		t.Fatal("the cut-off call ran")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "small.txt")); string(b) != "ok" {
		t.Fatal("the whole call before it runs")
	}
	next := messagesText(bodies[1])
	if strings.Contains(next, "the first half") || strings.Contains(next, `"c2"`) {
		t.Fatalf("the cut-off call went back into the conversation: %s", next)
	}
	if !strings.Contains(next, "cut off in the middle of a write_file call") {
		t.Fatalf("the model is told: %s", next)
	}
	said := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "output limit in the middle of a write_file call") {
			said = true
		}
	}
	if !said {
		t.Fatal("the user is told")
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestCutOffTextCallIsTakenOutOfTheText(t *testing.T) {
	var bodies []map[string]any
	text := "Writing it now.\n<tool_call>\n<function=write_file>\n<parameter=file_path>\nbig.txt\n</parameter>\n<parameter=content>\nhalf of it"
	srv := scripted(t, [][]string{
		{`{"choices":[{"delta":{"content":` + jsonStr(text) + `}}]}`, `{"choices":[{"delta":{},"finish_reason":"length"}]}`},
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "write it")
	if _, err := os.Stat(filepath.Join(root, "big.txt")); err == nil {
		t.Fatal("the cut-off call ran")
	}
	next := messagesText(bodies[1])
	if strings.Contains(next, "half of it") || strings.Contains(next, "<parameter") || !strings.Contains(next, "Writing it now.") {
		t.Fatalf("only the text before the call stays: %s", next)
	}
	for _, e := range ui.events {
		if e.Kind == EvText && strings.Contains(e.Text, "<tool_call>") {
			t.Fatal("the cut call was shown as the reply")
		}
	}
}

func TestCutOffReplyCarriesOnThenStops(t *testing.T) {
	var bodies []map[string]any
	cut := []string{`{"choices":[{"delta":{"content":"part"}}]}`, `{"choices":[{"delta":{},"finish_reason":"length"}]}`}
	srv := scripted(t, [][]string{cut, cut, cut, cut}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "explain")
	if len(bodies) != 3 {
		t.Fatalf("carries on twice, then stops: %d requests", len(bodies))
	}
	if !strings.Contains(messagesText(bodies[1]), "Carry on from where it stopped") {
		t.Fatal("asked to carry on")
	}
	stopped := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "Three replies in a row") {
			stopped = true
		}
	}
	if !stopped {
		t.Fatal("says why it stopped")
	}
}
