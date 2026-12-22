package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

func TestTaskFlags(t *testing.T) {
	parse := func(args ...string) (*startFlags, error) { return parseInto(&startFlags{bg: true}, args) }
	for _, args := range [][]string{
		{"fix the tests", "--mode", "auto"},
		{"--mode", "auto", "fix the tests"},
		{"--mode", "auto", "fix", "the", "tests"},
		{"-p", "fix the tests", "--mode", "auto"},
	} {
		f, err := parse(args...)
		if err != nil || f.prompt != "fix the tests" || f.mode != "auto" {
			t.Errorf("%q: %v, prompt %q, mode %q", args, err, f.prompt, f.mode)
		}
	}
	if _, err := parse("fix", "the", "tests", "--mode", "auto"); err == nil || !strings.Contains(err.Error(), `kyro bg "fix the tests" --mode auto`) {
		t.Errorf("words before an option: %v", err)
	}
	if _, err := parseFlags([]string{"--mode", "auto", "bg", "fix the tests"}); err == nil || !strings.Contains(err.Error(), "after bg") {
		t.Errorf("an option before bg: %v", err)
	}
	if f, err := parseFlags([]string{"-C", t.TempDir(), "bg", "fix the tests"}); err != nil || f.command == nil {
		t.Errorf("-C before bg: %v", err)
	}
	for _, word := range []string{"", " ", "--rc", "--rpc", "--kill"} {
		if err := runBG([]string{word}); err == nil {
			t.Errorf("kyro bg %q ran", word)
		}
	}
	long := strings.Repeat("word ", 30)
	for prompt, want := range map[string]string{"one line": "one line", "first\nsecond": "first…", long: strings.TrimSpace(long[:60]) + "…"} {
		if got := taskTitle(&startFlags{prompt: prompt}); got != want {
			t.Errorf("title of %q = %q", prompt, got)
		}
	}
}

var taskIDRE = regexp.MustCompile(`(?m)^([0-9a-f]{6,})\r?$`)

// bgTask starts kyro bg with args and returns the run's id.
func (e *kyroEnv) bgTask(args ...string) string {
	e.t.Helper()
	out, code := e.runKyro(e.proj, append([]string{"bg"}, args...)...)
	m := taskIDRE.FindStringSubmatch(out)
	if code != 0 || m == nil {
		e.t.Fatalf("kyro bg: %d\n%s", code, out)
	}
	return m[1]
}

// TestTaskInTheBackground: kyro bg gives the prompt back while the task
// runs, kyro ps, logs, wait and stop know it, and --resume goes on with it.
func TestTaskInTheBackground(t *testing.T) {
	e := newKyroEnv(t)
	b, _ := os.ReadFile(filepath.Join(e.home, "settings.json"))
	mark := filepath.ToSlash(filepath.Join(e.home, "attention.txt"))
	hook, _ := json.Marshal("echo called >> '" + mark + "'")
	writeTestFile(t, filepath.Join(e.home, "settings.json"),
		strings.TrimSuffix(strings.TrimSpace(string(b)), "}")+`, "hooks": {"attention": [{"command": `+string(hook)+`}]}}`)
	go1 := make(chan struct{})
	e.model.reply = func(last string, n int) []string {
		if strings.Contains(last, "count the files") {
			<-go1
		}
		return nil
	}
	id := e.bgTask("count the files", "--trust", "--name", "Counting")
	var got bg.Entry
	for _, en := range e.psJSON(false) {
		if en.ID == id {
			got = en
		}
	}
	if got.Kind != bg.KindTask || got.State != bg.StateWorking || got.Conversation.Title != "Counting" || got.ModelName != "Velo" {
		t.Fatalf("kyro ps: %+v", got)
	}
	if out, code := e.runKyro(e.proj, "wait", id, "--timeout", "0"); code != waitedLong || !strings.Contains(out, "still runs") {
		t.Fatalf("wait --timeout: %d\n%s", code, out)
	}
	if out, code := e.runKyro(e.proj, "--resume", id, "-p", "more"); code != 1 || !strings.Contains(out, "runs in the background") {
		t.Fatalf("resume of a running task: %d\n%s", code, out)
	}
	close(go1)
	if out, code := e.runKyro(e.proj, "wait", id); code != 0 || strings.TrimSpace(out) != "Hello from the fake model." {
		t.Fatalf("wait: %d\n%s", code, out)
	}
	if out, code := e.runKyro(e.proj, "logs", id); code != 0 || !strings.Contains(out, "Hello from the fake model.") {
		t.Fatalf("logs: %d\n%s", code, out)
	}
	if b, err := os.ReadFile(mark); err != nil || strings.TrimSpace(string(b)) != "called" {
		t.Errorf("the attention hook: %q, %v", b, err)
	}
	if out, code := e.runKyro(e.proj, "--resume", id, "-p", "and the folders?"); code != 0 || !strings.Contains(out, "Hello from") {
		t.Fatalf("resume: %d\n%s", code, out)
	}
	other := t.TempDir()
	if out, code := e.runKyro(other, "--resume", id, "-p", "x", "--trust"); code != 1 || !strings.Contains(out, "ran in another folder") {
		t.Fatalf("resume from another folder: %d\n%s", code, out)
	}
}

// A stopped task says so, with code 1, and one that cannot start says why
// at once and leaves no run behind.
func TestTaskStoppedAndNotStarted(t *testing.T) {
	e := newKyroEnv(t)
	if out, code := e.runKyro(e.proj, "bg", "hello", "--trust", "--model", "no-such-model"); code != 1 || taskIDRE.MatchString(out) || strings.TrimSpace(out) == "" {
		t.Fatalf("a start that fails: %d\n%s", code, out)
	}
	if ds, _ := filepath.Glob(filepath.Join(e.home, "run", "*", "result.txt")); len(ds) != 0 {
		t.Fatalf("it left %v", ds)
	}
	over := make(chan struct{})
	t.Cleanup(func() { close(over) }) // before the model server closes
	e.model.reply = func(string, int) []string { <-over; return nil }
	id := e.bgTask("--trust", "think for long")
	e.wait("the model is asked", func() bool { return len(e.model.seen()) > 0 })
	if out, code := e.runKyro(e.proj, "stop", id, "--timeout", "10"); code != 0 || !strings.Contains(out, "kyro --resume "+id) {
		t.Fatalf("stop: %d\n%s", code, out)
	}
	if out, code := e.runKyro(e.proj, "wait", id); code != 1 || !strings.Contains(out, "Stopped by kyro stop.") {
		en, _ := bg.ReadEnded(id)
		t.Fatalf("wait after stop: %d\n%s\n%+v", code, out, en)
	}
}
