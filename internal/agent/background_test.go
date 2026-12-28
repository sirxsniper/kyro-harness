package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// twoFaced is a fake Qwen server that tells the main agent from subagents by
// the role in the system prompt and answers each from its own script.
type twoFaced struct {
	mu       sync.Mutex
	main     []string
	sub      []string
	mainSeen [][]provider.Message
	subSeen  [][]provider.Message
	onMain   func(i int)   // called as main request i arrives
	subGate  chan struct{} // subagent requests wait until it is closed
}

func (f *twoFaced) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		isSub := len(body.Messages) > 1 && strings.Contains(fmt.Sprint(body.Messages[1].Content), "# Your role")
		f.mu.Lock()
		var reply string
		var hook func(int)
		i := 0
		if isSub {
			i = len(f.subSeen)
			f.subSeen = append(f.subSeen, body.Messages)
			reply = "No findings."
			if i < len(f.sub) {
				reply = f.sub[i]
			}
		} else {
			i = len(f.mainSeen)
			f.mainSeen = append(f.mainSeen, body.Messages)
			reply = "Done."
			if i < len(f.main) {
				reply = f.main[i]
			}
			hook = f.onMain
		}
		gate := f.subGate
		f.mu.Unlock()
		if hook != nil {
			hook(i)
		}
		if isSub && gate != nil {
			select {
			case <-gate:
			case <-time.After(10 * time.Second):
				t.Error("the subagent's gate was never opened")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func lastText(msgs []provider.Message) string { return fmt.Sprint(msgs[len(msgs)-1].Content) }

func countMsgs(msgs []provider.Message, sub string) int {
	n := 0
	for _, m := range msgs {
		if strings.Contains(fmt.Sprint(m.Content), sub) {
			n++
		}
	}
	return n
}

func (r *recUI) background() (lines []string, items []BackgroundItem) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events {
		if e.Kind == EvBackground {
			items = append(items, *e.Background)
			if e.Text != "" {
				lines = append(lines, e.Text)
			}
		}
	}
	return
}

func waitEnded(t *testing.T, a *Agent, id int) BackgroundItem {
	t.Helper()
	it, ended, _ := a.bg.Wait(context.Background(), id, 10*time.Second)
	if !ended {
		t.Fatalf("%s did not end", it.Name())
	}
	return it
}

// A background reviewer: the tool returns at once, the model is reminded
// once when it tries to finish, and jobs wait hands it the report.
func TestBackgroundReviewerReportAndReminder(t *testing.T) {
	f := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "reviewer", "task": "Review the change", "background": "true"}),
			"The review runs in the background.",
			call("jobs", map[string]string{"action": "wait", "id": "1", "timeout": "30"}),
			"Review done: no findings.",
		},
		sub:     []string{call("glob", map[string]string{"pattern": "*.go"}), "No findings."},
		subGate: make(chan struct{}),
	}
	f.onMain = func(i int) {
		if i == 2 {
			close(f.subGate) // the reviewer may work once the model waits for it
		}
	}
	ui := &recUI{}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, ui, true)
	a.SetSubagents(2)
	if err := a.Run(context.Background(), "change it and have it reviewed"); err != nil {
		t.Fatal(err)
	}
	if len(f.mainSeen) != 4 {
		t.Fatalf("want 4 main calls, got %d", len(f.mainSeen))
	}
	if r := lastText(f.mainSeen[1]); !strings.Contains(r, "Started reviewer as agent 1; its report comes to you when it finishes") {
		t.Fatalf("agent tool result: %s", r)
	}
	if r := lastText(f.mainSeen[2]); !strings.HasPrefix(r, "[Kyro] Still running in the background: agent 1 (reviewer · Review the change).") ||
		!strings.Contains(r, "This run ends with your reply") {
		t.Fatalf("reminder: %s", r)
	}
	if r := lastText(f.mainSeen[3]); !strings.Contains(r, "Agent 1 (reviewer · Review the change) finished after") ||
		!strings.Contains(r, "Its report:\nNo findings.") || !strings.Contains(r, "- glob *.go") {
		t.Fatalf("jobs wait result: %s", r)
	}
	msgs := a.Messages()
	if n := countMsgs(msgs, "Still running in the background"); n != 1 {
		t.Fatalf("the reminder must come once, got %d", n)
	}
	if n := countMsgs(msgs, "[Kyro] Agent 1"); n != 0 {
		t.Fatal("the model read the report with jobs wait, so no note is due")
	}
	lines, items := ui.background()
	if len(lines) != 2 || lines[0] != "Started reviewer as agent 1" || !strings.HasPrefix(lines[1], "Agent 1 (reviewer) finished after") {
		t.Fatalf("screen lines: %q", lines)
	}
	if last := items[len(items)-1]; last.Running || last.Tools != 1 || last.Report != "No findings." {
		t.Fatalf("last item: %+v", last)
	}
	sawActivity := false
	for _, it := range items {
		if it.Activity == "glob *.go" {
			sawActivity = true
		}
	}
	if !sawActivity {
		t.Fatal("the reviewer's tool call was not shown as its activity")
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	for _, e := range ui.events {
		if e.Sub != "" && (e.Kind == EvToolEnd || e.Kind == EvToolStart || e.Kind == EvStats) {
			t.Fatalf("a background agent's own events reached the screen: %+v", e)
		}
	}
	if got := noToday(fmt.Sprint(f.subSeen[0][1].Content)); !strings.HasSuffix(got, "# Your task\nReview the change") || !strings.HasPrefix(got, "# Your role\n") {
		t.Fatalf("the reviewer got its role, then the task: %v", got)
	}
}

// A background agent that ends after the turn: the screen hears at once, the
// model with the user's next message.
func TestBackgroundEndNoteGoesWithNextMessage(t *testing.T) {
	f := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "critic", "task": "Break the parser", "background": "true"}),
			"Started the critic.",
			"I will report when it is done.",
			"It could not break it.",
		},
		sub:     []string{"Could not break it."},
		subGate: make(chan struct{}),
	}
	ui := &recUI{}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, ui, false)
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "break the parser"); err != nil {
		t.Fatal(err)
	}
	if len(f.mainSeen) != 3 {
		t.Fatalf("want 3 main calls in the first turn, got %d", len(f.mainSeen))
	}
	if r := lastText(f.mainSeen[2]); !strings.Contains(r, "agent 1 (critic · Break the parser)") || !strings.Contains(r, "you will be told when each ends") {
		t.Fatalf("reminder: %s", r)
	}
	if it := a.Background(); len(it) != 1 || !it[0].Running {
		t.Fatalf("the critic must outlive the turn: %+v", it)
	}
	close(f.subGate)
	waitEnded(t, a, 1)
	time.Sleep(50 * time.Millisecond) // the end event is sent just after the state changes
	if lines, _ := ui.background(); len(lines) != 2 || !strings.HasPrefix(lines[1], "Agent 1 (critic) finished") {
		t.Fatalf("the screen was not told: %q", lines)
	}
	if err := a.Run(context.Background(), "what did it find?"); err != nil {
		t.Fatal(err)
	}
	req := f.mainSeen[3]
	note := fmt.Sprint(req[len(req)-2].Content)
	if !strings.HasPrefix(note, "[Kyro] Agent 1 (critic) finished after") || !strings.HasSuffix(note, "Its report:\nCould not break it.") {
		t.Fatalf("note before the message: %q", note)
	}
	if lastText(req) != "what did it find?" {
		t.Fatalf("the user's message must follow the note: %q", lastText(req))
	}
	if tt := a.Turns(); len(tt) != 2 || tt[1].Text != "what did it find?" || a.Messages()[tt[1].Msg].Content != "what did it find?" {
		t.Fatalf("turns: %+v", tt)
	}
}

// A background shell job that ends during the turn is told before the next
// call, at the end of the latest tool result: a user message in the middle
// of a turn would make Qwen's template drop the turn's reasoning.
func TestBackgroundShellNoteBeforeNextCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	f := &twoFaced{main: []string{
		call("run_shell_command", map[string]string{"command": "sleep 2; echo built", "is_background": "true"}),
		call("run_shell_command", map[string]string{"command": "sleep 1.5"}),
		"The build finished.",
	}}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, true)
	defer a.bg.StopAll()
	if err := a.Run(context.Background(), "build it"); err != nil {
		t.Fatal(err)
	}
	if r := lastText(f.mainSeen[1]); !strings.Contains(r, "Started background job 1 (running)") {
		t.Fatalf("start: %s", r)
	}
	last := f.mainSeen[2][len(f.mainSeen[2])-1]
	endNote := regexp.MustCompile(`\n\n<system-reminder>\n\[Kyro\] Background job 1 \(sleep 2; echo built\) finished: exit 0 after \d+(\.\d)?s\. Last lines:\nbuilt\n</system-reminder>`)
	if r := fmt.Sprint(last.Content); last.Role != "tool" || !endNote.MatchString(r) {
		t.Fatalf("note at the end of the tool result: %s %q", last.Role, r)
	}
	if n := countMsgs(a.Messages(), "[Kyro] Background job 1"); n != 1 {
		t.Fatalf("one note, got %d", n)
	}
}

func TestBackgroundAgentNeedsSubagents(t *testing.T) {
	f := &twoFaced{main: []string{
		call("agent", map[string]string{"role": "reviewer", "task": "x", "background": "true"}),
		"I will review it myself. Not verified.",
	}}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "review"); err != nil {
		t.Fatal(err)
	}
	if r := lastText(f.mainSeen[1]); !strings.Contains(r, "subagents are turned off") {
		t.Fatalf("result: %s", r)
	}
	if len(a.Background()) != 0 {
		t.Fatal("nothing may start")
	}
}

// A background agent's activity tells the model the path it was given, as
// the shell reads it, while the screen draws the same call with the home
// folder as ~.
func TestBackgroundActivityTellsTheModelThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	plan := filepath.Join(home, "notes", "plan.md")
	os.MkdirAll(filepath.Dir(plan), 0o755)
	os.WriteFile(plan, []byte("# Plan\n"), 0o644)
	f := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "reviewer", "task": "Review the plan", "background": "true"}),
			"The review runs in the background.",
			call("jobs", map[string]string{"action": "wait", "id": "1", "timeout": "30"}),
			"Review done.",
		},
		sub:     []string{call("read_file", map[string]string{"file_path": plan}), "No findings."},
		subGate: make(chan struct{}),
	}
	f.onMain = func(i int) {
		if i == 2 {
			close(f.subGate)
		}
	}
	ui := &recUI{}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, ui, true)
	a.SetSubagents(2)
	if err := a.Run(context.Background(), "have the plan reviewed"); err != nil {
		t.Fatal(err)
	}
	told, shown := "read_file "+filepath.ToSlash(plan), "read_file ~/notes/plan.md"
	if len(f.mainSeen) != 4 {
		t.Fatalf("want 4 main calls, got %d", len(f.mainSeen))
	}
	if r := lastText(f.mainSeen[3]); !strings.Contains(r, "Latest tool calls:\n- "+told) || strings.Contains(r, "~/") {
		t.Fatalf("jobs wait result: %s", r)
	}
	saw := false
	_, items := ui.background()
	for _, it := range items {
		if it.Activity == "" {
			continue
		}
		saw = true
		if it.Activity != told || it.ScreenActivity() != shown {
			t.Errorf("activity %q, on screen %q; want %q and %q", it.Activity, it.ScreenActivity(), told, shown)
		}
		if !strings.Contains(it.Line(), "now: "+told) || !strings.Contains(it.ScreenLine(), "now: "+shown) {
			t.Errorf("lines: %q / %q", it.Line(), it.ScreenLine())
		}
	}
	if !saw {
		t.Fatal("the reviewer's tool call was not its activity")
	}
}
