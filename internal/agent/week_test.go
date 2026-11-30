package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// weekReply is one scripted answer of a server with a weekly limit.
type weekReply struct {
	text    string            // the reply (a tool call or text); "" with status
	status  int               // non-200: an error answer with body
	body    string            // the error body
	headers map[string]string // extra headers
}

type weekServer struct {
	mu       sync.Mutex
	replies  []weekReply
	requests [][]provider.Message
	paths    []string
	hangRole string // a subagent with this role waits until it is stopped
	cached   int    // prompt tokens each reply says came from the cache
}

// fromRole reports whether a request comes from a subagent of this role.
// The role is told in the conversation's first messages, not only in the
// system prompt, so each message is looked at.
func fromRole(msgs []provider.Message, role string) bool {
	for _, m := range msgs {
		if strings.Contains(fmt.Sprint(m.Content), "You are a "+role) {
			return true
		}
	}
	return false
}

func (s *weekServer) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.Method+" "+r.URL.Path)
		if r.URL.Path != "/chat/completions" {
			s.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if s.hangRole != "" && fromRole(body.Messages, s.hangRole) {
			s.mu.Unlock()
			<-r.Context().Done() // a background agent at work, until stopped
			return
		}
		i := len(s.requests)
		s.requests = append(s.requests, body.Messages)
		rep := weekReply{text: "Done."}
		if i < len(s.replies) {
			rep = s.replies[i]
		}
		s.mu.Unlock()
		for k, v := range rep.headers {
			w.Header().Set(k, v)
		}
		if rep.status != 0 && rep.status != 200 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(rep.status)
			w.Write([]byte(rep.body))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(rep.text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":20,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\n", s.cached)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (s *weekServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func notices(ui *recUI, level string) []string {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []string
	for _, e := range ui.events {
		if e.Kind == EvNotice && (level == "" || e.Level == level) {
			out = append(out, e.Text)
		}
	}
	return out
}

const quotaBody = `{"error":{"type":"insufficient_quota","code":"insufficient_quota","message":"Weekly limit reached (quota exceeded) - resets Mon 30 Nov 09:00 (UK time), in 5 days 15 hours."}}`

func week(pct string) map[string]string {
	return map[string]string{"x-kyro-week-used-percent": pct, "x-ratelimit-reset-tokens": "2d4h0m0s"}
}

// (a) Every answer updates the week.
func TestWeekFromAnswers(t *testing.T) {
	s := &weekServer{replies: []weekReply{{text: "Hello.", headers: week("42")}}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	w := a.Week()
	if w == nil || w.UsedPct != 42 || w.State != "open" || time.Until(w.ResetsAt) < 51*time.Hour {
		t.Fatalf("week: %+v", w)
	}
	if len(notices(ui, "limit")) != 0 {
		t.Fatal("an open week says nothing")
	}
}

// (b) The week's last turn ends the turn after its reply: no done gate, no
// finish reminder, no compaction, no new agents; background agents stop. The
// next message is refused with a calm notice, without a retry.
func TestWeekLastTurnThenRefused(t *testing.T) {
	s := &weekServer{hangRole: "critic", replies: []weekReply{
		{text: call("write_file", map[string]string{"file_path": "a.txt", "content": "a"}), headers: week("97")},
		{text: "Wrapping up: a.txt is written but not verified.", headers: map[string]string{"x-kyro-week-used-percent": "100", "x-kyro-last-turn": "1", "x-ratelimit-reset-tokens": "2d4h0m0s"}},
		{status: 429, body: quotaBody, headers: map[string]string{"retry-after": "486000", "x-should-retry": "false"}},
		{status: 429, body: quotaBody, headers: map[string]string{"retry-after": "486000", "x-should-retry": "false"}},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	defer a.bg.StopAll()
	a.SetSubagents(1)

	// A background agent is running when the week ends.
	if _, err := a.spawnBackground("critic", "try to break a.txt", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(); n != 2 {
		t.Fatalf("the turn ends after the last reply: %d requests", n)
	}
	last := a.Messages()[len(a.Messages())-1]
	if last.Role != "assistant" || !strings.HasPrefix(fmt.Sprint(last.Content), "Wrapping up") {
		t.Fatalf("the last reply is kept: %+v", last)
	}
	if got := notices(ui, "limit"); len(got) != 1 || !strings.HasPrefix(got[0], "Weekly limit reached · resets ") {
		t.Fatalf("notice: %q", got)
	}
	if w := a.Week(); w == nil || w.State != "last_turn" || !w.Closed(time.Now()) {
		t.Fatalf("week: %+v", w)
	}
	if it := waitEnded(t, a, 1); it.State != "stopped" || !strings.Contains(it.StoppedBy, "weekly limit reached") {
		t.Fatalf("background agents stop: %+v", it)
	}
	if !a.State().Unverified() {
		t.Fatal("the unverified change stays shown as unverified")
	}

	// Nothing else is sent once the week is closed.
	if err := a.maybeCompact(context.Background()); err != nil || s.count() != 2 {
		t.Fatal("no compaction call after the last turn")
	}
	if _, err := a.spawn(context.Background(), "explorer", "find it"); err == nil || s.count() != 2 {
		t.Fatal("no new subagent after the last turn")
	}
	if a.IdleCompactWorth(1) {
		t.Fatal("no idle compaction after the last turn")
	}

	// The next message is refused: a calm notice, not an error, no retry.
	if err := a.Run(context.Background(), "and the readme?"); err != nil {
		t.Fatalf("a refusal is not an error: %v", err)
	}
	if n := s.count(); n != 3 {
		t.Fatalf("one request, no retry: %d", n)
	}
	got := notices(ui, "limit")
	if len(got) != 2 || got[1] != "Weekly limit reached (quota exceeded) - resets Mon 30 Nov 09:00 (UK time), in 5 days 15 hours." {
		t.Fatalf("the server's message: %q", got)
	}
	for _, n := range notices(ui, "") {
		if strings.Contains(n, "HTTP 429") || strings.Contains(n, "Not done yet") {
			t.Fatalf("no error line and no gate: %q", n)
		}
	}
	if w := a.Week(); w == nil || w.State != "closed" || time.Until(w.ResetsAt) < 134*time.Hour {
		t.Fatalf("closed until the reset the server gave: %+v", w)
	}
	// /compact says why it cannot, and sends nothing.
	if err := a.Compact(context.Background(), ""); err != nil || s.count() != 3 {
		t.Fatal("compaction is not attempted while the week is closed")
	}
}

// A subagent refused for the weekly limit reports it instead of failing.
func TestWeekSubagentRefused(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: call("agent", map[string]string{"role": "explorer", "task": "find the config"})},
		{status: 429, body: `{"type":"error","error":{"type":"rate_limit_error","message":"Weekly limit reached - resets Mon 30 Nov 09:00"}}`},
		{status: 429, body: quotaBody},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "find it"); err != nil {
		t.Fatalf("not an error: %v", err)
	}
	if n := s.count(); n != 3 {
		t.Fatalf("requests: %d", n)
	}
	var report string
	for _, m := range a.Messages() {
		if m.Role == "tool" && m.Name == "agent" {
			report = fmt.Sprint(m.Content)
		}
	}
	if !strings.Contains(report, "Stopped: weekly limit reached.") {
		t.Fatalf("the subagent's report: %q", report)
	}
}

// (c) A server that sends none of this is treated exactly as before.
func TestWeekNotAKyroServer(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: "Hello."},
		{status: 429, body: `{"error":{"type":"rate_limit","message":"Too many requests, slow down"}}`},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil || a.Week() != nil {
		t.Fatalf("no week: %+v %v", a.Week(), err)
	}
	if err := a.RefreshWeek(context.Background(), true); err != nil || a.Week() != nil {
		t.Fatalf("no /usage here: %+v %v", a.Week(), err)
	}
	err := a.Run(context.Background(), "again")
	if err == nil || !strings.HasPrefix(err.Error(), "HTTP 429: Too many requests") {
		t.Fatalf("an ordinary 429 stays an error: %v", err)
	}
	if len(notices(ui, "limit")) != 0 {
		t.Fatal("no weekly notice")
	}
}

func TestWeekLine(t *testing.T) {
	reset := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)
	if got := WeekLine(&provider.Week{ResetsAt: reset}); got != "Weekly limit reached · resets Mon 09:00" {
		t.Fatal(got)
	}
	if got := WeekLine(nil); got != "Weekly limit reached" {
		t.Fatal(got)
	}
	_ = tools.Image{}
}

// Another server's quota refusal (out of credit) is said calmly too, but no
// week appears.
func TestQuotaFromAnotherServer(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{status: 429, body: `{"error":{"type":"insufficient_quota","code":"insufficient_quota","message":"You exceeded your current quota, please check your plan and billing details."}}`},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatalf("a quota refusal is not an error: %v", err)
	}
	if got := notices(ui, "limit"); len(got) != 1 || !strings.HasPrefix(got[0], "You exceeded your current quota") || a.Week() != nil {
		t.Fatalf("notice %q, week %+v", got, a.Week())
	}
}

// The week is made on first use, which may come from several goroutines at
// once: they all get the same one.
func TestWeekBoxIsOneForEveryCaller(t *testing.T) {
	for try := 0; try < 200; try++ {
		a := &Agent{}
		got := make([]*weekBox, 8)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range got {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				got[i] = a.box()
			}(i)
		}
		close(start)
		wg.Wait()
		for i, b := range got {
			if b == nil || b != got[0] {
				t.Fatalf("try %d: caller %d got another week", try, i)
			}
		}
	}
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	if c := a.child("explorer", &recUI{}); c.box() != a.box() {
		t.Fatal("a subagent shares its parent's week")
	}
}
