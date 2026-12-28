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
	"unicode/utf8"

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
	// The summary took the place of the message that said today's date:
	// the next step is told it again, on its last message, not in one of
	// its own (a user message there would read as a new request).
	if n := strings.Count(all, "[Kyro] Today is "); n != 1 {
		t.Fatalf("today's date told %d times after the summary", n)
	}
	if m := after[len(after)-1]; m.Role == "user" && strings.HasPrefix(fmt.Sprint(m.Content), "[Kyro] Today is") {
		t.Fatalf("the date in a message of its own: %q", m.Content)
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
		os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.txt", i)), []byte(strings.Repeat(fmt.Sprintf("file %d line of text\n", i), 500)), 0o644) // one fits beside the tool list (~5,100 tokens with memory), two do not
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
		"prompt is too long: 1000123 tokens > 1000000 maximum":                             1000000,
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

// fakeBodies answers like fakeSized and keeps every request whole; the
// summary request gets summaryReply.
func fakeBodies(replies []string, summaryReply string, bodies *[]map[string]json.RawMessage) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]json.RawMessage
		json.Unmarshal(raw, &body)
		var msgs []provider.Message
		json.Unmarshal(body["messages"], &msgs)
		mu.Lock()
		*bodies = append(*bodies, body)
		reply := "Done."
		if strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "Summarise the conversation") {
			reply = summaryReply
			if _, hasTools := body["tools"]; !hasTools {
				reply = "SUMMARY-TEXT: plain"
			}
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

func summaryRun(t *testing.T, summaryReply string) ([]map[string]json.RawMessage, *recUI) {
	return summaryRunAt(t, summaryReply, []string{"low", "medium", "xhigh"}, "xhigh")
}

// summaryRunAt is summaryRun on a server listing levels, with the session
// at effort.
func summaryRunAt(t *testing.T, summaryReply string, levels []string, effort string) ([]map[string]json.RawMessage, *recUI) {
	var bodies []map[string]json.RawMessage
	srv := fakeBodies([]string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		"Both tables are read.",
	}, summaryReply, &bodies)
	t.Cleanup(srv.Close)
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	a.cfg.Main.Info.EffortLevels = levels
	a.SetEffort(effort)
	a.SetContextLimit(16000) // the tool list alone is about 4k
	for _, f := range []string{"a", "b", "c"} {
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(strings.Repeat(f+"-row ", 12)+"\n", 112)), 0o644)
	}
	if err := a.Run(t.Context(), "Read a.txt, b.txt and c.txt and tell me what the tables hold."); err != nil {
		t.Fatal(err)
	}
	compacted := false
	for _, e := range ui.events {
		compacted = compacted || e.Kind == EvCompacted
	}
	if !compacted {
		t.Fatal("no compaction: make the files bigger")
	}
	return bodies, ui
}

func isSummary(b map[string]json.RawMessage) bool {
	var msgs []provider.Message
	json.Unmarshal(b["messages"], &msgs)
	return strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "Summarise the conversation")
}

// The summary request is the conversation exactly as last sent (the same
// system prompt, tools and messages, in the same order) with the request
// after it, so the server reads only the request; nothing earlier is
// rewritten.
func TestSummaryRequestReusesTheConversation(t *testing.T) {
	bodies, _ := summaryRun(t, "SUMMARY-TEXT: cached")
	at := -1
	for i, b := range bodies {
		if isSummary(b) {
			at = i
			break
		}
	}
	if at < 1 {
		t.Fatal("no summary request")
	}
	var prev, sum []json.RawMessage
	json.Unmarshal(bodies[at-1]["messages"], &prev)
	json.Unmarshal(bodies[at]["messages"], &sum)
	if len(sum) <= len(prev) {
		t.Fatalf("summary request has %d messages, the one before %d", len(sum), len(prev))
	}
	for i := range prev {
		if string(prev[i]) != string(sum[i]) {
			t.Fatalf("message %d differs from what was last sent:\n%s\n%s", i, prev[i], sum[i])
		}
	}
	if string(bodies[at]["tools"]) != string(bodies[at-1]["tools"]) {
		t.Fatal("the summary request must send the same tools, or the server reads everything again")
	}
	if string(bodies[at]["reasoning_effort"]) != string(bodies[at-1]["reasoning_effort"]) {
		t.Fatalf("the summary request must ask at the conversation's reasoning level (%s), not %s: the level is part of the cache",
			bodies[at-1]["reasoning_effort"], bodies[at]["reasoning_effort"])
	}
	// Every request before the summary grows the one before it.
	for i := 1; i < at; i++ {
		var a, b []json.RawMessage
		json.Unmarshal(bodies[i-1]["messages"], &a)
		json.Unmarshal(bodies[i]["messages"], &b)
		for j := range a {
			if j >= len(b) || string(a[j]) != string(b[j]) {
				t.Fatalf("request %d rewrote message %d of the conversation", i, j)
			}
		}
	}
}

// A model that calls a tool instead of summarising: the old part is sent as
// plain text without tools, and the compaction still happens.
func TestSummaryFallsBackToPlainText(t *testing.T) {
	bodies, ui := summaryRun(t, call("read_file", map[string]string{"file_path": "a.txt"}))
	plain := false
	for _, b := range bodies {
		if _, hasTools := b["tools"]; isSummary(b) && !hasTools {
			plain = true
			// It becomes the only record of the older work: it thinks at
			// the session's level, not less.
			if string(b["reasoning_effort"]) != `"xhigh"` {
				t.Fatalf("the plain-text summary was asked at %s, not the session's xhigh", b["reasoning_effort"])
			}
		}
	}
	if !plain {
		t.Fatal("no plain-text summary request after the tool call")
	}
	for _, e := range ui.events {
		if e.Kind == EvCompacted && strings.Contains(e.Output, "SUMMARY-TEXT: plain") {
			return
		}
	}
	t.Fatal("the plain-text summary must be used")
}

// A session that thinks not at all is never made to think by the fallback.
func TestPlainTextSummaryKeepsThinkingOff(t *testing.T) {
	bodies, _ := summaryRunAt(t, call("read_file", map[string]string{"file_path": "a.txt"}), []string{"none", "low", "medium", "xhigh"}, "none")
	plain := false
	for _, b := range bodies {
		if _, hasTools := b["tools"]; isSummary(b) && !hasTools {
			plain = true
			if string(b["reasoning_effort"]) != `"none"` {
				t.Fatalf("the plain-text summary was asked at %s, not the session's none", b["reasoning_effort"])
			}
		}
	}
	if !plain {
		t.Fatal("no plain-text summary request after the tool call")
	}
}

// The same long request as TestCompactionInsideOneLongRequest, but as the
// second message of the session: cutting at the request's own message would
// keep the whole long turn and free nothing, so the cut falls inside it.
func TestCompactionInsideALongRequestAfterTheFirst(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeSized(t, []string{
		"Hello.",
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		call("read_file", map[string]string{"file_path": "d.txt"}),
		"The tables are read.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	a.SetContextLimit(9000)
	for _, f := range []string{"a", "b", "c", "d"} {
		line := strings.Repeat(f+"-row ", 12) + "\n"
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(line, 110)), 0o644)
	}
	if err := a.Run(t.Context(), "hi"); err != nil {
		t.Fatal(err)
	}
	task := "Read a.txt, b.txt, c.txt and d.txt and tell me what the tables hold."
	if err := a.Run(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	all := ""
	for _, m := range last {
		all += fmt.Sprint(m.Content)
	}
	if strings.Contains(all, "MARKER-a") {
		t.Fatalf("compaction freed nothing: the last of %d requests still holds a.txt", len(seen))
	}
	var after []provider.Message // the first request after a summary
	for i, msgs := range seen {
		if strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "Summarise the conversation") && i+1 < len(seen) {
			after = seen[i+1]
			break
		}
	}
	if after == nil {
		t.Fatal("no request followed a summary")
	}
	// After every summary the request is there: kept as the user wrote it
	// while the cut was before it, carried over word for word once the cut
	// is inside its turn; it is carried at least once here.
	carried := false
	summarised := false
	for _, msgs := range seen {
		head := fmt.Sprint(msgs[1].Content)
		if !strings.HasPrefix(head, "[Summary of the earlier conversation]") {
			continue
		}
		summarised = true
		text := ""
		for _, m := range msgs {
			text += fmt.Sprint(m.Content) + "\n"
		}
		if !strings.Contains(text, task) {
			t.Fatalf("a request after a summary lost the task: %q", head)
		}
		carried = carried || strings.Contains(head, "[The request being worked on, word for word]\n"+task)
	}
	if !summarised || !carried {
		t.Fatalf("the task must be carried over word for word once the cut is inside its turn (summarised %v, carried %v)", summarised, carried)
	}
	if !strings.Contains(all, "MARKER-d") && !strings.Contains(all, "d-row") {
		t.Fatal("the work must carry on after compacting")
	}
}

// The request carried over word for word is the one the turn started with,
// a command's prompt ("[/goal] …") included, and it stays carried when the
// same long turn is compacted again.
func TestCompactionCarriesACommandsRequestEveryTime(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeSized(t, []string{
		"Hello.",
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		call("read_file", map[string]string{"file_path": "d.txt"}),
		"The tables are read.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Auto, &recUI{}, true)
	a.SetContextLimit(9000)
	for _, f := range []string{"a", "b", "c", "d"} {
		line := strings.Repeat(f+"-row ", 12) + "\n"
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(line, 110)), 0o644)
	}
	if err := a.Run(t.Context(), "hi there"); err != nil {
		t.Fatal(err)
	}
	prompt := "[/goal] Read a.txt, b.txt, c.txt and d.txt and tell me what the tables hold."
	if err := a.RunInput(t.Context(), Input{Text: "/goal read the tables", Prompt: prompt}); err != nil {
		t.Fatal(err)
	}
	heads := 0 // summaries cut inside the command's turn
	for _, msgs := range seen {
		head := fmt.Sprint(msgs[1].Content)
		if !strings.HasPrefix(head, "[Summary of the earlier conversation]") {
			continue
		}
		text := ""
		for _, m := range msgs {
			text += fmt.Sprint(m.Content) + "\n"
		}
		if !strings.Contains(text, prompt) {
			t.Fatalf("a request after a summary lost the command's request: %q", head)
		}
		if strings.Contains(head, "[The request being worked on, word for word]") {
			heads++
			if !strings.Contains(head, "[The request being worked on, word for word]\n"+prompt) {
				t.Fatalf("summary %d carried the wrong request: %q", heads, head)
			}
			if strings.Contains(head, "hi there") {
				t.Fatalf("an earlier message was carried as the request: %q", head)
			}
		}
	}
	if heads < 2 {
		t.Fatalf("the long turn must be compacted inside itself more than once here: %d", heads)
	}
}

// A small window and a long system prompt (project instructions) leave the
// plain-text summary no room by the sum; it still gets a part of the window
// and never fails.
func TestCompactSmallWindowLongSystemPrompt(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeSized(t, nil, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.SetContextLimit(8192)
	a.cfg.System = strings.Repeat("Project rule: keep it tidy. ", 450) // 12.6k characters
	big := strings.Repeat("row of data ", 900)                         // 10.8k characters
	a.msgs = []provider.Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: big},
		{Role: "user", Content: "second"},
		{Role: "assistant", Content: big},
		{Role: "user", Content: "third"},
		{Role: "assistant", Content: "ok"},
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Compact panicked: %v", r)
		}
	}()
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		t.Fatal("no summary was asked for")
	}
}

// fitTokens given no budget at all keeps the end of the last message.
func TestFitTokensWithNoBudget(t *testing.T) {
	msgs := []provider.Message{{Role: "user", Content: "start " + strings.Repeat("é", 4000) + " end"}}
	for _, b := range []int{-500, 0, 1} {
		out := fitTokens(msgs, b)
		s := fmt.Sprint(out[0].Content)
		if len(out) != 1 || !strings.HasSuffix(s, " end") || strings.Contains(s, "start") || !utf8.ValidString(s) {
			t.Fatalf("budget %d: %d messages, %.40q", b, len(out), s)
		}
	}
}

// The context report's largest items say what each is: a tool's output
// with its call as the screen sums it up, or which message the user typed;
// the terminal's Largest lines stay as they were.
func TestContextNamesItsLargestItems(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	a.msgs = []provider.Message{
		{Role: "user", Content: "please fix the settings page " + strings.Repeat("and more ", 300)},
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Function: provider.FuncCall{Name: "run_shell_command", Arguments: `{"command":"npm test"}`}}}},
		{Role: "tool", Name: "run_shell_command", ToolCallID: "c1", Content: strings.Repeat("test output line\n", 900)},
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c2", Function: provider.FuncCall{Name: "read_file", Arguments: `{"file_path":"web/settings.css"}`}}}},
		{Role: "tool", Name: "read_file", ToolCallID: "c2", Content: strings.Repeat("body { color: red }\n", 400)},
		{Role: "assistant", Content: "done"},
	}
	r := a.Context()
	if len(r.Items) != 3 {
		t.Fatalf("items = %+v", r.Items)
	}
	if it := r.Items[0]; it.Tool != "run_shell_command" || it.Summary != "npm test" || it.Tokens <= r.Items[1].Tokens {
		t.Fatalf("largest = %+v", it)
	}
	if it := r.Items[1]; it.Tool != "read_file" || !strings.Contains(it.Summary, "settings.css") {
		t.Fatalf("second = %+v", it)
	}
	if it := r.Items[2]; it.User != 1 || it.Tool != "" {
		t.Fatalf("third = %+v", it)
	}
	if len(r.Largest) != 2 || !strings.HasPrefix(r.Largest[0], "run_shell_command output · ") {
		t.Fatalf("the terminal's lines changed: %v", r.Largest)
	}
}
