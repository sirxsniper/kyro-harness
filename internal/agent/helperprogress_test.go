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
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// heldHelper is a fake model server for one helper: it answers with
// replies in turn, and holds request hold until release is closed, telling
// reached when that request comes.
type heldHelper struct {
	replies          []string
	hold             int
	reached, release chan struct{}
	once             sync.Once
	mu               sync.Mutex
	n                int
}

func (h *heldHelper) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		h.mu.Lock()
		i := h.n
		h.n++
		h.mu.Unlock()
		if i == h.hold {
			h.once.Do(func() { close(h.reached) })
			select {
			case <-h.release:
			case <-r.Context().Done():
				return
			}
		}
		reply := "Built it."
		if i < len(h.replies) {
			reply = h.replies[i]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"weighing the next step\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func todoCall(items ...[2]string) string {
	b, _ := json.Marshal(todoArgs(items...)["todos"])
	return call("todo_write", map[string]string{"todos": string(b)})
}

// A builder at work, as the main model sees it with jobs output: its brief,
// its own task list as it keeps it, each tool call it made in a few words
// with the outcome (the lines read, the lines an edit changed, its tests'
// tally), the files it changed with their lines, its tokens, its last
// words, and an estimate from its steps; with the workflow's timeline.
func TestJobsOutputShowsWhatARealHelperDid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	h := &heldHelper{hold: 6, reached: make(chan struct{}), release: make(chan struct{}), replies: []string{
		todoCall([2]string{"read the code", "in_progress"}, [2]string{"change it", "pending"}, [2]string{"run the tests", "pending"}),
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("edit", map[string]string{"file_path": "a.txt", "old_string": "two", "new_string": "2\nzwei"}),
		todoCall([2]string{"read the code", "completed"}, [2]string{"change it", "completed"}, [2]string{"run the tests", "in_progress"}),
		call("run_shell_command", map[string]string{"command": "printf 'Tests: 2 failed, 10 passed\\n'; exit 1"}),
		"Two tests fail on the empty input; I will guard the parser next.\n" + todoCall([2]string{"read the code", "completed"}, [2]string{"change it", "completed"}, [2]string{"run the tests", "in_progress"}),
	}}
	a, root := newTestAgent(t, h.serve(t), permission.Full, &recUI{}, true)
	a.SetSubagents(2)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	build := tools.Phases[0]
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "the parser", Phase: build, Started: now, PhaseStart: map[string]time.Time{build: now}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}

	it, err := a.spawnBackground("builder", "You are building one step.\nGuard the parser against empty input.\n", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(h.release)
		a.bg.StopAll()
		a.bg.Wait(context.Background(), it.ID, 5*time.Second)
	}()
	select {
	case <-h.reached:
	case <-time.After(20 * time.Second):
		t.Fatal("the helper never reached its last step")
	}
	r := tools.JobsTool{}.Run(context.Background(), a.env, map[string]any{"action": "output", "id": float64(it.ID)})
	got := r.Content
	if miss, ok := inOrderText(got,
		"Task: Guard the parser against empty input\n",
		"Role: builder · phase: ",
		" · 6 tool calls · ",
		"Its task list: 2 done, 1 in progress, 3 in all\n  [x] read the code\n  [x] change it\n  [>] run the tests\n",
		"Latest actions, oldest first:\n",
		"- updated its task list: 0 of 3 done\n",
		"- read a.txt, 3 lines\n",
		"- edited a.txt +2 -1\n",
		"- updated its task list: 2 of 3 done\n",
		"- ran printf 'Tests: 2 failed, 10 passed\\n'; exit 1: 2 failed, 10 passed, exit 1\n",
		"Files changed with edit and write_file: a.txt +2 -1\n",
		"Last words: Two tests fail on the empty input; I will guard the parser next.\n",
		"Estimate: ",
		// The step in progress has had about as long as a step takes so
		// far: a figure or "finishing now", by a few milliseconds.
		"2 of 3 steps done, ",
		"Workflow timeline (",
	); !ok {
		t.Fatalf("missing or out of order: %q\n%s", miss, got)
	}
	if !regexp.MustCompile(`· \d+(\.\d)?k? tokens\n`).MatchString(got) {
		t.Fatalf("its tokens:\n%s", got)
	}
	if strings.Contains(got, "weighing the next step") {
		t.Fatalf("a step with a reply shows the reply, not its reasoning:\n%s", got)
	}
	// It began its work once it had its seat: its steps are timed from there.
	if now, _ := a.bg.Get(it.ID); now.Began.IsZero() || now.Began.Before(now.Started) {
		t.Fatalf("began %v, started %v", now.Began, now.Started)
	}
}

// A helper that changes files with a command is not said to have changed
// none: the view names what its count of changed files covers.
func TestAViewDoesNotSayNoFilesChangedAfterACommandChangedThem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	h := &heldHelper{hold: 2, reached: make(chan struct{}), release: make(chan struct{}), replies: []string{
		call("run_shell_command", map[string]string{"command": "printf 'package a\\n' > gen.go && sed -i.bak 's/two/2/' a.txt"}),
		"I changed the files; now the tests.\n" + call("read_file", map[string]string{"file_path": "a.txt"}),
	}}
	a, root := newTestAgent(t, h.serve(t), permission.Full, &recUI{}, true)
	a.SetSubagents(2)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	it, err := a.spawnBackground("builder", "Build it.\n", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(h.release)
		a.bg.StopAll()
		a.bg.Wait(context.Background(), it.ID, 5*time.Second)
	}()
	select {
	case <-h.reached:
	case <-time.After(20 * time.Second):
		t.Fatal("the helper never reached its second step")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "one\n2\nthree\n" {
		t.Fatalf("the command did not change a.txt: %q", b)
	}
	got := tools.JobsTool{}.Run(context.Background(), a.env, map[string]any{"action": "output", "id": float64(it.ID)}).Content
	if strings.Contains(got, "Files changed: none") || !strings.Contains(got, "Files changed with edit and write_file: none\n") {
		t.Fatalf("the files line:\n%s", got)
	}
}

func inOrderText(s string, parts ...string) (string, bool) {
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if i < 0 {
			return p, false
		}
		at += i + len(p)
	}
	return "", true
}

// Each kind of call reads as a few words with its outcome; a failure says
// so; a command's tests are counted from its output.
func TestActLines(t *testing.T) {
	cases := []struct {
		tool, told, shown, display, output string
		isError                            bool
		want                               string
	}{
		{"read_file", "index.html", "index.html", "index.html · 1240 lines", "", false, "read index.html, 1240 lines"},
		{"edit", "style.css", "style.css", "style.css  +12 -3", "", false, "edited style.css +12 -3"},
		{"write_file", "/home/u/notes/a.js", "~/notes/a.js", "~/notes/a.js · new, +2 lines", "", false, "wrote /home/u/notes/a.js, new, +2 lines"},
		{"run_shell_command", "npm test", "npm test", "exit 1 · 4.1s", "exit_code: 1\nstdout:\n  Tests: 2 failed, 10 passed, 12 total\n", true, "ran npm test: 2 failed, 10 passed, exit 1"},
		{"run_shell_command", "go test ./...", "go test ./...", "exit 1 · 9.0s", "--- FAIL: TestA (0.00s)\n--- FAIL: TestB (0.00s)\nFAIL\n", true, "ran go test ./...: 2 tests failed, exit 1"},
		{"run_shell_command", "go build ./...", "go build ./...", "exit 0 · 2.0s", "exit_code: 0\n", false, "ran go build ./...: exit 0"},
		{"grep_search", "“tag” in internal", "“tag” in internal", "14 matches", "", false, "searched “tag” in internal: 14 matches"},
		{"verify", "the project's checks", "the project's checks", "3 checks passed", "", false, "ran verify (the project's checks): 3 checks passed"},
		{"read_file", "gone.txt", "gone.txt", "gone.txt does not exist", "", true, "read gone.txt, failed: does not exist"},
		{"todo_write", "task list", "task list", "1 of 4 done", "", false, "updated its task list: 1 of 4 done"},
	}
	for _, c := range cases {
		if got := actLine(c.tool, c.told, c.shown, c.display, c.output, c.isError); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.tool, c.told, got, c.want)
		}
	}
	if got := testTally("pytest\n=== 1 failed, 7 passed, 2 skipped in 0.31s ===\nmore\n"); got != "1 failed, 7 passed, 2 skipped" {
		t.Errorf("tally: %q", got)
	}
}

// A change to a file outside the project, such as a throwaway one under
// $KYRO_TMP, is not counted as a file the helper changed.
func TestChangedFileCountsOnlyTheProject(t *testing.T) {
	root := t.TempDir()
	in := &tools.FileChange{Path: filepath.Join(root, "src", "a.go"), Old: []byte("a\nb\n"), New: []byte("a\nc\nd\n")}
	if p, add, del := changedFile(root, in); p != "src/a.go" || add != 2 || del != 1 {
		t.Fatalf("in the project: %q +%d -%d", p, add, del)
	}
	out := &tools.FileChange{Path: filepath.Join(t.TempDir(), "scratch.sh"), New: []byte("x\n")}
	if p, _, _ := changedFile(root, out); p != "" {
		t.Fatalf("outside the project: %q", p)
	}
}

// The main guidance says to answer an update or an ETA from the jobs view.
func TestPromptSaysToAnswerUpdatesFromTheView(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	want := "Asked for an update or an ETA, read jobs output for each agent at work (Kyro's view of its work, with an estimate and its basis) and answer from it in a few lines: done, doing, next, and the ETA with its basis. Never guess what a helper is doing."
	if !strings.Contains(p, want) {
		t.Fatalf("the main prompt lacks %q", want)
	}
	if strings.Contains(p, "check with jobs and say exactly what each agent or job is doing") {
		t.Fatal("the old line is gone")
	}
}
