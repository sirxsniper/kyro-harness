package agent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// quickWaits makes the wait for the first token show at once and often.
func quickWaits(t *testing.T) {
	oldS, oldT := silentNotice, waitTick
	silentNotice, waitTick = 30*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { silentNotice, waitTick = oldS, oldT })
}

const doneReply = "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n" +
	"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":6000,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"

// builderCall sends a call as a builder would, on the same server, and
// returns once the server has it; done is closed when it has ended.
func builderCall(t *testing.T, url string, in <-chan struct{}) (done chan struct{}) {
	done = make(chan struct{})
	c := provider.New(url, "builder")
	go func() {
		defer close(done)
		c.Stream(context.Background(), provider.Request{Model: "m", Messages: []provider.Message{{Role: "user", Content: "build"}},
			Conv: fmt.Sprintf("builder-%p", t), ConvLabel: "the builder"}, nil)
	}()
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		t.Fatal("the builder's call never reached the server")
	}
	return done
}

func waitingLines(ui *recUI) []string {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []string
	for _, e := range ui.events {
		if e.Kind == EvStats && e.Stats.Waiting != "" {
			out = append(out, e.Stats.Waiting)
		}
	}
	return out
}

func anyHas(lines []string, parts ...string) bool {
	for _, l := range lines {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(l, p)
		}
		if ok {
			return true
		}
	}
	return false
}

// The main conversation's call goes out while a builder's call runs on a
// server that answers one request at a time: the working line says the
// builder's reply comes first, then that this conversation is read again,
// and no guess about a busy or offline server is printed.
func TestWaitingLineNamesTheCallAhead(t *testing.T) {
	quickWaits(t)
	hold := make(chan struct{})
	in := make(chan struct{}, 1)
	builderDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer builder" {
			in <- struct{}{}
			<-hold
		} else {
			<-builderDone // one request at a time: this prompt is read after the builder's reply
			time.Sleep(600 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, doneReply)
	}))
	defer srv.Close()
	done := builderCall(t, srv.URL, in)
	go func() { <-done; close(builderDone) }()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	go func() {
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if anyHas(waitingLines(ui), "comes first") {
				break
			}
		}
		time.Sleep(1100 * time.Millisecond) // a reply ahead that takes a while
		close(hold)
	}()
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	lines := waitingLines(ui)
	if !anyHas(lines, "The builder's reply comes first · ", "(the server runs one request at a time, then this conversation is read again)") {
		t.Fatalf("the line names the call ahead: %q", lines)
	}
	// The read is timed from when the builder's reply ended, the whole
	// wait shown after it.
	reading := regexp.MustCompile(`^qwen3\.8-flash-next is reading this conversation again · 0 s \(after the builder's reply; waited [1-9][0-9]* s in all\)$`)
	if !slices.ContainsFunc(lines, reading.MatchString) {
		t.Fatalf("then that this conversation is read: %q", lines)
	}
	if anyHas(lines, "has not started writing yet") || anyHas(lines, "No reply from") {
		t.Fatalf("no guess while what is ahead is known: %q", lines)
	}
	for _, n := range notices(ui, "") {
		if strings.Contains(n, "No reply from") {
			t.Fatalf("nothing printed: the server is busy with Kyro's own call: %q", n)
		}
	}
}

// A side question (/btw) is still being answered as the main conversation
// calls: the line says its reply comes first and, as the server's cache
// still holds this conversation, not that it is read again; no guess about
// a silent server is printed.
func TestWaitingLineNamesASideQuestionAhead(t *testing.T) {
	quickWaits(t)
	hold := make(chan struct{})
	in := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "This is a side question") {
			in <- struct{}{}
			<-hold
		} else {
			<-hold // one request at a time: the side question's reply comes first
			time.Sleep(600 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, doneReply)
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	aside := make(chan error, 1)
	go func() {
		_, err := a.Aside(context.Background(), "what is x?")
		aside <- err
	}()
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		t.Fatal("the side question never reached the server")
	}
	go func() {
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if anyHas(waitingLines(ui), "comes first") {
				break
			}
		}
		time.Sleep(1100 * time.Millisecond)
		close(hold)
	}()
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if err := <-aside; err != nil {
		t.Fatal(err)
	}
	lines := waitingLines(ui)
	if !anyHas(lines, "A side question's reply comes first · ", "(the server runs one request at a time)") {
		t.Fatalf("the line names the side question: %q", lines)
	}
	reading := regexp.MustCompile(`^qwen3\.8-flash-next is reading the prompt · 0 s \(after a side question's reply; waited [1-9][0-9]* s in all\)$`)
	if !slices.ContainsFunc(lines, reading.MatchString) {
		t.Fatalf("then that the prompt is read: %q", lines)
	}
	if anyHas(lines, "read again") || anyHas(lines, "reading this conversation again") {
		t.Fatalf("its cache is kept: nothing is read again: %q", lines)
	}
	if anyHas(lines, "has not started writing yet") || anyHas(lines, "No reply from") {
		t.Fatalf("no guess while what is ahead is known: %q", lines)
	}
	for _, n := range notices(ui, "") {
		if strings.Contains(n, "No reply from") {
			t.Fatalf("nothing printed: the server is answering the side question: %q", n)
		}
	}
}

// Nothing of Kyro's own on the server: the line stays as it was.
func TestWaitingLineWithNothingAheadIsUnchanged(t *testing.T) {
	quickWaits(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": kyro-ping\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(100 * time.Millisecond)
		fmt.Fprint(w, doneReply)
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	lines := waitingLines(ui)
	if !anyHas(lines, "has not started writing yet", "(reading the prompt, or busy with another request)") || anyHas(lines, "first ·") {
		t.Fatalf("today's line: %q", lines)
	}
}

// While the calls ahead run, the line shows the wait since this call went
// out; once they are done, how long this conversation has been read, and
// the whole wait after it, so a long reply ahead never reads as a long read.
func TestAheadText(t *testing.T) {
	two := []string{"the builder", "the reviewer"}
	side := []string{"a side question"}
	for _, c := range []struct {
		labels          []string
		own, done       bool
		waited, reading time.Duration
		want            string
	}{
		{[]string{"the builder"}, false, false, 105 * time.Second, 0,
			"The builder's reply comes first · 1 min 45 s (the server runs one request at a time, then this conversation is read again)"},
		{two, false, false, 20 * time.Second, 0,
			"The builder's and the reviewer's replies come first · 20 s (the server runs one request at a time, then this conversation is read again)"},
		{[]string{"the builder"}, false, true, 125 * time.Second, 5 * time.Second,
			"kyro is reading this conversation again · 5 s (after the builder's reply; waited 2 min 5 s in all)"},
		{two, false, true, 130 * time.Second, 130 * time.Second,
			"kyro is reading this conversation again · 2 min 10 s (after the builder's and the reviewer's replies)"},
		{[]string{"the builder"}, false, true, 8 * time.Second, 9 * time.Second, // never more than the whole wait
			"kyro is reading this conversation again · 8 s (after the builder's reply)"},
		// A side question of this conversation: its cache is kept, so
		// nothing is read again.
		{side, true, false, 40 * time.Second, 0,
			"A side question's reply comes first · 40 s (the server runs one request at a time)"},
		{side, true, true, 42 * time.Second, 2 * time.Second,
			"kyro is reading the prompt · 2 s (after a side question's reply; waited 42 s in all)"},
		// A name that ends in s takes an apostrophe only.
		{[]string{"the docs"}, false, false, 30 * time.Second, 0,
			"The docs' reply comes first · 30 s (the server runs one request at a time, then this conversation is read again)"},
		{[]string{"the tests"}, false, true, 90 * time.Second, 10 * time.Second,
			"kyro is reading this conversation again · 10 s (after the tests' reply; waited 1 min 30 s in all)"},
	} {
		if got := aheadText("kyro", c.labels, c.own, c.done, c.waited, c.reading); got != c.want {
			t.Errorf("%v %v %v %v %v:\n got %q\nwant %q", c.labels, c.own, c.done, c.waited, c.reading, got, c.want)
		}
	}
	for labels, want := range map[string]string{
		"the builder":              "the builder's reply",
		"the builder|the builder":  "the builder's replies",
		"the critic|":              "the critic's and another agent's replies",
		"a|b|c":                    "a's, b's and c's replies",
		"the picture description":  "the picture description's reply",
		"the reviewer|the builder": "the reviewer's and the builder's replies",
		"the docs":                 "the docs' reply",
		"the tests|the builder":    "the tests' and the builder's replies",
		"a side question":          "a side question's reply",
	} {
		if got := repliesOf(strings.Split(labels, "|")); got != want {
			t.Errorf("%q: %q", labels, got)
		}
	}
}

func readSpeed(a *Agent) float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastStats.PrefillTPS
}

// The prompt read speed counts only calls that went out with nothing of
// Kyro's own on the server: one sent while a builder's call ran waited
// behind it, and the last good figure stays.
func TestReadSpeedLeavesOutACallBehindAnother(t *testing.T) {
	hold := make(chan struct{})
	in := make(chan struct{}, 1)
	var building atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer builder" {
			building.Store(true)
			in <- struct{}{}
			<-hold
		} else if building.Load() {
			<-hold // one request at a time: the builder's reply comes first
		}
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, doneReply)
	}))
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	good := readSpeed(a)
	if good <= 0 || good > 6000/0.1 {
		t.Fatalf("6000 tokens read in at least 100 ms: %.0f/s", good)
	}
	done := builderCall(t, srv.URL, in)
	go func() { time.Sleep(300 * time.Millisecond); close(hold) }()
	if err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	<-done
	if got := readSpeed(a); got != good {
		t.Fatalf("a call behind the builder's leaves the figure as it was: %.0f, was %.0f", got, good)
	}
}
