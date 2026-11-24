package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// fakeSized is a fake Qwen server that reports the prompt size the way a
// real one does (it grows with the conversation) and answers summary
// requests with a fixed summary.
func fakeSized(t *testing.T, replies []string, seen *[][]provider.Message) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.Unmarshal(raw, &body)
		mu.Lock()
		*seen = append(*seen, body.Messages)
		reply := "Done."
		last := fmt.Sprint(body.Messages[len(body.Messages)-1].Content)
		if strings.Contains(last, "Summarise the conversation") {
			reply = "SUMMARY-TEXT: read a.txt, it holds the alpha table."
		} else {
			if n < len(replies) {
				reply = replies[n]
			}
			n++
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":20}}\n\n", len(raw)*10/35)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
}

func TestCompactionInsideOneLongRequest(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeSized(t, []string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		"Both tables are read.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	a.SetContextLimit(9000)
	for _, f := range []string{"a", "b", "c"} {
		line := strings.Repeat(f+"-row ", 12) + "\n"
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(line, 110)), 0o644)
	}
	task := "Read a.txt, b.txt and c.txt and tell me what the tables hold."
	if err := a.Run(t.Context(), task); err != nil {
		t.Fatal(err)
	}

	compacted := false
	for _, e := range ui.events {
		if e.Kind == EvCompacted {
			compacted = true
		}
	}
	if !compacted {
		t.Fatal("a long request on a small window must compact")
	}
	// The first request after the summary call.
	var after []provider.Message
	for i, msgs := range seen {
		if strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "Summarise the conversation") && i+1 < len(seen) {
			after = seen[i+1]
			break
		}
	}
	if after == nil {
		t.Fatal("no request followed the summary")
	}
	head := fmt.Sprint(after[1].Content) // after the system prompt
	if !strings.Contains(head, "[Summary of the earlier conversation]") || !strings.Contains(head, "SUMMARY-TEXT") {
		t.Fatalf("summary missing: %q", head)
	}
	if !strings.Contains(head, "[The request being worked on, word for word]\n"+task) {
		t.Fatalf("the request must be carried over word for word: %q", head)
	}
	all := ""
	for _, m := range after {
		all += fmt.Sprint(m.Content)
	}
	if strings.Contains(all, "MARKER-a") {
		t.Fatal("the oldest file's contents must be summarised away")
	}
	for i, m := range after {
		if m.Role == "tool" && (i == 0 || after[i-1].Role != "assistant" && after[i-1].Role != "tool") {
			t.Fatalf("message %d: a tool result lost its call", i)
		}
	}
	if got := fmt.Sprint(seen[len(seen)-1][len(seen[len(seen)-1])-1].Content); !strings.Contains(got, "MARKER-c") && !strings.Contains(got, "c-row") {
		t.Fatalf("the work must carry on after compacting; last request ended with %q", got)
	}
}

func TestFitTokensKeepsTheLatest(t *testing.T) {
	var msgs []provider.Message
	for i := 0; i < 10; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, provider.Message{Role: role, Content: fmt.Sprintf("m%d ", i) + strings.Repeat("x", 3500)})
	}
	out := fitTokens(msgs, 3000) // room for about three messages
	if len(out) == 0 || len(out) > 4 || !strings.Contains(fmt.Sprint(out[len(out)-1].Content), "m9 ") {
		t.Fatalf("got %d messages", len(out))
	}
	if !strings.Contains(fmt.Sprint(out[0].Content), "earlier messages left out") {
		t.Fatalf("a note must say what was left out: %.80q", fmt.Sprint(out[0].Content))
	}
	for i := 1; i < len(out); i++ {
		if out[i].Role == out[i-1].Role {
			t.Fatal("roles must alternate")
		}
	}
}

func TestRefusedAsTooLongCompactsAndRetries(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	refused := 0
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.Unmarshal(raw, &body)
		mu.Lock()
		defer mu.Unlock()
		sizes = append(sizes, len(raw))
		tokens := len(raw) * 10 / 35
		if tokens > 9000 { // the server really holds 9k, whatever it reports
			refused++
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"This model's maximum context length is 9000 tokens. Please reduce the length of the messages."}}`)
			return
		}
		reply := "Done."
		last := fmt.Sprint(body.Messages[len(body.Messages)-1].Content)
		switch {
		case strings.Contains(last, "Summarise the conversation"):
			reply = "SUMMARY-TEXT"
		case n < 3:
			reply = call("read_file", map[string]string{"file_path": fmt.Sprintf("f%d.txt", n)})
			n++
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":10}}\n\n", tokens)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true) // reports 262k
	for i := 0; i < 3; i++ {
		os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.txt", i)), []byte(strings.Repeat(fmt.Sprintf("file %d line of text\n", i), 600)), 0o644)
	}
	if err := a.Run(t.Context(), "Read f0.txt, f1.txt and f2.txt."); err != nil {
		t.Fatalf("the refusal must be recovered from: %v", err)
	}
	if refused == 0 {
		t.Fatal("the test server never refused; make the files bigger")
	}
	if w := a.Window(); w >= 9000 || w < 4096 {
		t.Fatalf("window after the refusal = %d, want under the real 9000", w)
	}
	said := false
	for _, e := range ui.events {
		if strings.Contains(e.Text, "refused a prompt") {
			said = true
		}
	}
	if !said {
		t.Fatal("the user must be told")
	}
}

func TestStatedLimit(t *testing.T) {
	cases := map[string]int{
		"This model's maximum context length is 9000 tokens. Please reduce the length":     9000,
		"the request exceeds the available context size (16384 tokens), try increasing it": 16384,
		"input too long: n_ctx_slot = 32768":                                               32768,
		"prompt is too long: 210000 tokens > 200000":                                       0,
		"connection refused": 0,
	}
	for msg, want := range cases {
		if got := statedLimit(fmt.Errorf("%s", msg)); got != want {
			t.Errorf("%q: %d, want %d", msg, got, want)
		}
	}
}

// Every call, the summary call included, asks for at most a quarter of the
// window as its reply.
func TestSummaryReplyWithinAQuarterOfTheWindow(t *testing.T) {
	var seen [][]provider.Message
	inner := fakeSized(t, []string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		"Both tables are read.",
	}, &seen)
	defer inner.Close()
	var mu sync.Mutex
	var asked []int
	summaries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		json.Unmarshal(raw, &body)
		mu.Lock()
		asked = append(asked, body.MaxTokens)
		if strings.Contains(string(raw), "Summarise the conversation") {
			summaries++
		}
		mu.Unlock()
		resp, err := http.Post(inner.URL+r.URL.Path, "application/json", strings.NewReader(string(raw)))
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "text/event-stream")
		io.Copy(w, resp.Body)
	}))
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	a.SetContextLimit(9000)
	for _, f := range []string{"a", "b", "c"} {
		line := strings.Repeat(f+"-row ", 12) + "\n"
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(line, 110)), 0o644)
	}
	if err := a.Run(t.Context(), "Read a.txt, b.txt and c.txt and tell me what the tables hold."); err != nil {
		t.Fatal(err)
	}
	if summaries == 0 {
		t.Fatal("a long request on a small window must compact")
	}
	for i, n := range asked {
		if n > 9000/4 {
			t.Fatalf("request %d asked for %d reply tokens on a 9000-token window", i, n)
		}
	}
}

// After a compaction the status bar shows the new size, and the summary
// carries the task list.
func TestCompactUpdatesContextAndKeepsTaskList(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"The summary."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	big := strings.Repeat("word ", 30000)
	a.LoadMessages([]provider.Message{{Role: "user", Content: "start"}, {Role: "assistant", Content: big}, {Role: "user", Content: "next"}, {Role: "assistant", Content: big}, {Role: "user", Content: "last"}, {Role: "assistant", Content: "ok"}})
	a.state.Todos = []tools.Todo{{Content: "first step", Status: "completed"}, {Content: "second step", Status: "in_progress"}}
	a.mu.Lock()
	a.lastStats.CtxUsed = 90000
	a.mu.Unlock()
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if n := a.Stats().CtxUsed; n <= 0 || n >= 90000 {
		t.Fatalf("context after compacting: %d", n)
	}
	head := fmt.Sprint(a.Messages()[0].Content)
	if !strings.Contains(head, "[The task list now]\n[x] first step\n[~] second step") {
		t.Fatalf("summary head: %q", head)
	}
}
