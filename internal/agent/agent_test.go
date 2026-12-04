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
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

type recUI struct {
	mu      sync.Mutex
	events  []Event
	answers []PermissionAnswer
	asked   []PermissionRequest
}

func (r *recUI) Event(e Event) { r.mu.Lock(); r.events = append(r.events, e); r.mu.Unlock() }
func (r *recUI) Permission(ctx context.Context, p PermissionRequest) PermissionAnswer {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, p)
	if len(r.answers) == 0 {
		return PermissionAnswer{}
	}
	a := r.answers[0]
	r.answers = r.answers[1:]
	return a
}
func (r *recUI) Ask(ctx context.Context, q tools.Question) (string, error) { return "yes", nil }

// fakeQwen replies with a scripted list of assistant contents, one per request,
// streaming them as text so tool calls arrive in Qwen's XML form.
func fakeQwen(t *testing.T, replies []string, seen *[][]provider.Message) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    []provider.ToolDef `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		*seen = append(*seen, body.Messages)
		i := n
		n++
		mu.Unlock()
		if len(body.Tools) == 0 && !strings.Contains(fmt.Sprint(body.Messages[len(body.Messages)-1].Content), "Summarise") {
			t.Errorf("request %d had no tools", i)
		}
		reply := "Done."
		if i < len(replies) {
			reply = replies[i]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50,\"prompt_tokens_details\":{\"cached_tokens\":900}}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
}

func call(name string, params map[string]string) string {
	var b strings.Builder
	b.WriteString("<tool_call>\n<function=" + name + ">\n")
	for k, v := range params {
		b.WriteString("<parameter=" + k + ">\n" + v + "\n</parameter>\n")
	}
	b.WriteString("</function>\n</tool_call>")
	return b.String()
}

func newTestAgent(t *testing.T, srvURL string, mode permission.Mode, ui UI, headless bool) (*Agent, string) {
	root := t.TempDir()
	c := provider.New(srvURL, "")
	c.SendReasoning = true
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "qwen3.8-flash-next", Context: 262144}},
		Mode: mode, Headless: headless, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, ui)
	return a, root
}

func TestLoopDoneGateAndReasoningKept(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		"I'll create it.\n" + call("write_file", map[string]string{"file_path": "hello.txt", "content": "hi"}),
		"Created hello.txt.", // finishes: Kyro runs the project's checks itself
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "create hello.txt"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "hello.txt")); string(b) != "hi" {
		t.Fatalf("file not written: %q", b)
	}
	if len(seen) != 2 {
		t.Fatalf("want 2 model calls (the checks pass without asking the model), got %d", len(seen))
	}
	ran := false
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "verify" && !e.IsError && e.Auto {
			ran = true
		}
	}
	if !ran {
		t.Fatal("Kyro must run the project's checks itself when the model finishes a change")
	}
	// reasoning is sent back on assistant turns
	foundReasoning := false
	for _, m := range seen[1] {
		if m.Role == "assistant" && m.ReasoningContent == "thinking" {
			foundReasoning = true
		}
	}
	if !foundReasoning {
		t.Fatal("reasoning_content was not sent back")
	}
	if a.State().Unverified() {
		t.Fatal("work should be verified at the end")
	}
	st := a.Stats()
	if st.CachePct != 90 || st.CtxUsed != 1050 {
		t.Fatalf("stats: %+v", st)
	}
}

func TestHeadlessAutoRefusesDelete(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "rm -rf build"}),
		"I could not delete build; it needs approval. Not verified.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	os.MkdirAll(filepath.Join(root, "build"), 0o755)
	if err := a.Run(context.Background(), "clean build"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "build")); err != nil {
		t.Fatal("build was deleted without approval")
	}
	toolMsg := seen[1][len(seen[1])-1]
	if toolMsg.Role != "tool" || !strings.Contains(fmt.Sprint(toolMsg.Content), "approval") {
		t.Fatalf("tool result: %+v", toolMsg)
	}
}

func TestAskModeDeclineIsPassedOn(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "x.txt", "content": "x"}),
		"OK, I will not write it. Not verified.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{answers: []PermissionAnswer{{Allow: false, Reason: "use y.txt"}}}
	a, root := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	if err := a.Run(context.Background(), "write x"); err != nil {
		t.Fatal(err)
	}
	if len(ui.asked) != 1 {
		t.Fatalf("want one permission question, got %d", len(ui.asked))
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err == nil {
		t.Fatal("file written despite decline")
	}
	toolMsg := seen[1][len(seen[1])-1]
	if !strings.Contains(fmt.Sprint(toolMsg.Content), "use y.txt") {
		t.Fatalf("reason not passed on: %v", toolMsg.Content)
	}
	// The main prompt leaves this rule to the decline itself.
	if !strings.Contains(fmt.Sprint(toolMsg.Content), "Do not try to reach the same effect another way; ask or stop.") {
		t.Fatalf("what to do after a decline: %v", toolMsg.Content)
	}
}

func TestSummarise(t *testing.T) {
	if s := Summarise("run_shell_command", map[string]any{"command": "go test ./...\necho"}); s != "go test ./..." {
		t.Fatalf("%q", s)
	}
}

// A model that lists levels always gets one: the level asked for, the
// nearest it lists, or with none asked (or one Kyro does not know) the most
// thinking it lists. Rounding never lands on minimal, which a server may run
// as off; only a user who picks minimal gets it.
func TestEffortForPicksWhatTheServerTakes(t *testing.T) {
	info := provider.ModelInfo{EffortLevels: []string{"none", "low", "xhigh"}}
	cases := map[string]string{"xhigh": "xhigh", "off": "none", "medium": "low", "high": "xhigh", "max": "xhigh", "": "xhigh", "weird": "xhigh"}
	for want, sent := range cases {
		if got := effortFor(want, info); got != sent {
			t.Errorf("effortFor(%q) = %q, want %q", want, got, sent)
		}
	}
	if effortFor("low", provider.ModelInfo{EffortLevels: []string{"none"}}) != "" {
		t.Error("rounding must never turn thinking off")
	}
	if effortFor("xhigh", provider.ModelInfo{}) != "" || effortFor("", provider.ModelInfo{}) != "" {
		t.Error("no levels reported: send nothing")
	}
	minimal := provider.ModelInfo{EffortLevels: []string{"none", "minimal", "high", "max"}}
	for want, sent := range map[string]string{"low": "high", "": "max", "minimal": "minimal", "none": "none"} {
		if got := effortFor(want, minimal); got != sent {
			t.Errorf("effortFor(%q) with minimal listed = %q, want %q", want, got, sent)
		}
	}
	if got := effortFor("", provider.ModelInfo{EffortLevels: []string{"none", "minimal"}}); got != "none" {
		t.Errorf("none and minimal listed: %q, want none", got)
	}
	if got := effortFor("", provider.ModelInfo{EffortLevels: []string{"auto"}}); got != "" {
		t.Errorf("only levels Kyro does not know: %q, want the server's own", got)
	}
}
