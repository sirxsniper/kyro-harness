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

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// claudeModel is the main model on the fake Anthropic server at url.
func claudeModel(url string) Model {
	return Model{Provider: "anthropic", Client: provider.NewKind(provider.KindAnthropic, url+"/v1", "sk-ant-test"), Info: provider.ModelInfo{
		ID: "claude-opus-5-5", Context: 1000000, MaxOutput: 128000, Vision: true, ToolsNative: true, ReasoningSeparate: true,
		AdaptiveThinking: true, EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
	}}
}

// resumeClaude reads the session at path back into a new agent on the fake
// server at url, as kyro -c does, with the system prompt it would start with.
func resumeClaude(t *testing.T, path, url, system string, setup func(b *Agent)) *Agent {
	t.Helper()
	loaded, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := claudeAgent(t, url, &recUI{})
	if system != "" {
		b.mu.Lock()
		b.cfg.System = system
		b.mu.Unlock()
	}
	if setup != nil {
		setup(b)
	}
	l2, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	b.SetLog(l2)
	t.Cleanup(l2.Close)
	b.LoadMessages(loaded)
	return b
}

// A request Anthropic refuses as too large (413 request_too_large) is made
// smaller by compacting, and the step is tried once more. The byte limit
// says nothing about the context window, which is kept as it is.
func TestClaudeTooLargeCompactsAndTriesAgain(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		[]string{"HTTP 413 Request exceeds the maximum allowed number of bytes."},
		claudeReply("", "", "The user asked for three files; all were written.", "", "", [4]int{50, 0, 0, 20}),
		claudeReply("Go on.", "sig-1", "Done.", "", "", [4]int{30, 0, 0, 5}),
	)
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	a.LoadMessages([]provider.Message{
		{Role: "user", Content: "write a.txt"}, {Role: "assistant", Content: "Written."},
		{Role: "user", Content: "write b.txt"}, {Role: "assistant", Content: "Written."},
		{Role: "user", Content: "write c.txt"}, {Role: "assistant", Content: "Written."},
	})
	before := a.window()
	if err := a.Run(context.Background(), "and now the README"); err != nil {
		t.Fatal(err)
	}
	got := bodies()
	if len(got) != 3 {
		t.Fatalf("%d requests, want the refused one, the summary and the step again", len(got))
	}
	first, _ := walk(got[2], "messages", 0, "content", 0, "text").(string)
	if !strings.HasPrefix(first, summaryHead) {
		t.Fatalf("the step was not sent again after a compaction: %v", walk(got[2], "messages"))
	}
	compacted, said := false, false
	for _, e := range ui.events {
		compacted = compacted || e.Kind == EvCompacted
		said = said || e.Kind == EvNotice && strings.Contains(e.Text, "too large")
	}
	if !compacted || !said {
		t.Fatalf("compacted %v, said %v", compacted, said)
	}
	if a.window() != before {
		t.Fatalf("the window was learned from a byte limit: %d then %d", before, a.window())
	}
	if last := a.Messages()[len(a.Messages())-1]; last.Content != "Done." {
		t.Fatalf("the step did not complete: %+v", last)
	}
}

// mcpServer is an MCP server over HTTP with one tool, docs__search.
func mcpServer(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if len(msg.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "search", "description": "Search the docs.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
				"annotations": map[string]any{"readOnlyHint": true}}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// claudeMCPAgent is an agent on Claude in root, with the MCP server at
// mcpURL set up as a project's settings do; mode is the MCPTools setting.
func claudeMCPAgent(t *testing.T, url, root, mcpURL, mode string) *Agent {
	ex := ext.New(root, t.TempDir(), "/bin/sh")
	ex.MCP.Start(map[string]config.MCPServer{"docs": {URL: mcpURL}}, "user")
	t.Cleanup(ex.Close)
	return New(Config{
		Root: root, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), Effort: "xhigh", Ext: ex, MCPConfigured: true, MCPTools: mode,
		Main: claudeModel(url),
	}, &recUI{})
}

// resumeInto reads the session at path back into b, as kyro -c does.
func resumeInto(t *testing.T, b *Agent, path string) {
	t.Helper()
	loaded, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	l2, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	b.SetLog(l2)
	t.Cleanup(l2.Close)
	b.LoadMessages(loaded)
}

func toolNames(body map[string]any) string {
	var out []string
	l, _ := body["tools"].([]any)
	for _, x := range l {
		m, _ := x.(map[string]any)
		n, _ := m["name"].(string)
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

// kyro -c of a Claude session in a project with a small MCP server: its
// tools were listed in the first session, and the resumed request lists the
// same ones, as the signed reasoning it replays was made behind them. A
// session that kept them off the list goes on without them.
func TestClaudeResumeKeepsMCPToolList(t *testing.T) {
	mcpURL := mcpServer(t)
	for _, first := range []string{"", "on_demand"} {
		root := t.TempDir()
		srv, bodies := fakeAnthropic(t, claudeReply("Think.", "sig-1", "Hello.", "", "", [4]int{100, 0, 0, 10}))
		a := claudeMCPAgent(t, srv.URL, root, mcpURL, first)
		log, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.SetLog(log)
		t.Cleanup(log.Close)
		if err := a.Run(context.Background(), "hello"); err != nil {
			t.Fatal(err)
		}
		was := toolNames(bodies()[0])
		if listed := strings.Contains(was, "docs__search"); listed != (first == "") {
			t.Fatalf("%q: the first session's tools: %s", first, was)
		}
		log.Close()

		srv2, bodies2 := fakeAnthropic(t, claudeReply("Ok.", "sig-2", "Fine.", "", "", [4]int{10, 0, 0, 5}))
		b := claudeMCPAgent(t, srv2.URL, root, mcpURL, "")
		resumeInto(t, b, log.Path)
		if err := b.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		got := bodies2()[0]
		if walk(got, "messages", 1, "content", 0, "signature") != "sig-1" {
			t.Fatalf("%q: the resumed request does not replay sig-1: %v", first, walk(got, "messages", 1))
		}
		if now := toolNames(got); now != was {
			t.Fatalf("%q: the resumed request's tools differ from the ones sig-1 was made behind:\n first   %s\n resumed %s", first, was, now)
		}
	}
}

// promptOn is the system prompt as Kyro before 0.1.81 wrote it, dated the
// day d days from today (a session such a Kyro began, reopened now).
func promptOn(root string, d int) string {
	return datedPrompt(SystemPrompt(root, "/bin/bash", "", "", "", ""), time.Now().AddDate(0, 0, d))
}

// datedPrompt is p as an older Kyro wrote it, with the date in its
// Environment line.
func datedPrompt(p string, day time.Time) string {
	return strings.Replace(p, ", git repository: ", ", date "+day.Format(dateLayout)+", git repository: ", 1)
}

// A helper agent started in a Claude session resumed on a later day shares
// the main agent's kept prompt, dated the day the session began, and is told
// today's date in its first message.
func TestResumedHelperKnowsToday(t *testing.T) {
	root := t.TempDir()
	today := time.Now().Format(dateLayout)
	srv, _ := fakeAnthropic(t, claudeReply("T1", "sig-1", "Hello.", "", "", [4]int{100, 0, 0, 30}))
	a, _ := claudeAgent(t, srv.URL, &recUI{})
	a.mu.Lock()
	a.cfg.System = promptOn(root, -1)
	a.mu.Unlock()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	t.Cleanup(log.Close)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	log.Close()

	srv2, bodies2 := fakeAnthropic(t,
		claudeReply("Ask a reviewer.", "sig-2", "", "agent", `{"role":"reviewer","task":"what is the date today?"}`, [4]int{10, 0, 0, 5}),
		claudeReply("Report.", "sig-r", "It is today.", "", "", [4]int{10, 0, 0, 5}),
		claudeReply("Done.", "sig-3", "Done.", "", "", [4]int{10, 0, 0, 5}))
	b := resumeClaude(t, log.Path, srv2.URL, promptOn(root, 0), func(b *Agent) { b.SetSubagents(2) })
	if err := b.Run(context.Background(), "ask a reviewer"); err != nil {
		t.Fatal(err)
	}
	got := bodies2()
	if len(got) < 2 {
		t.Fatalf("%d requests", len(got))
	}
	sys, _ := json.Marshal(got[1]["system"])
	msgs, _ := json.Marshal(got[1]["messages"])
	if main, _ := json.Marshal(got[0]["system"]); string(sys) != string(main) {
		t.Fatal("the helper no longer shares the main agent's prompt")
	}
	if strings.Contains(string(sys), today) || !strings.Contains(string(msgs), "[Kyro] Today is "+today+".") {
		t.Fatalf("the helper is not told today's date (%s): %s", today, msgs)
	}

	// On the day the prompt was written, its task says the day, and no
	// change of it.
	srv3, bodies3 := fakeAnthropic(t,
		claudeReply("Ask.", "sig-1", "", "agent", `{"role":"reviewer","task":"look"}`, [4]int{10, 0, 0, 5}),
		claudeReply("Report.", "sig-r", "Fine.", "", "", [4]int{10, 0, 0, 5}),
		claudeReply("Done.", "sig-3", "Done.", "", "", [4]int{10, 0, 0, 5}))
	c, _ := claudeAgent(t, srv3.URL, &recUI{})
	c.mu.Lock()
	c.cfg.System = promptOn(root, 0)
	c.mu.Unlock()
	c.SetSubagents(2)
	if err := c.Run(context.Background(), "ask a reviewer"); err != nil {
		t.Fatal(err)
	}
	if m, _ := json.Marshal(bodies3()[1]["messages"]); strings.Contains(string(m), "Today's date is") {
		t.Fatalf("a note on a day that did not change: %s", m)
	}
}

// /fork of a Claude conversation begun yesterday replays the signed
// thinking behind the prompt it was made behind, recorded in the new log so
// that kyro -c of the fork sends it too; today's date is told as a note.
func TestClaudeForkKeepsTheSentSystem(t *testing.T) {
	root := t.TempDir()
	srv, bodies := fakeAnthropic(t,
		claudeReply("T1", "sig-1", "Hello.", "", "", [4]int{100, 0, 0, 30}),
		claudeReply("T2", "sig-2", "Again.", "", "", [4]int{10, 0, 0, 5}))
	a, _ := claudeAgent(t, srv.URL, &recUI{})
	a.mu.Lock()
	a.cfg.System = promptOn(root, -1)
	a.mu.Unlock()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	t.Cleanup(log.Close)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(walk(bodies()[0], "system"))

	msgs, keep, err := a.ForkPoint(len(a.Turns()))
	if err != nil {
		t.Fatal(err)
	}
	l2, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(l2)
	t.Cleanup(l2.Close)
	a.Fork(msgs, keep)
	if sent, ok := session.SentSystem(l2.Path); !ok || sent != promptOn(root, -1) {
		t.Fatalf("the fork's log does not hold the prompt it goes on under (%v)", ok)
	}
	if err := a.Run(context.Background(), "go on in the fork"); err != nil {
		t.Fatal(err)
	}
	got := bodies()[1]
	forked, _ := json.Marshal(got["system"])
	m, _ := json.Marshal(got["messages"])
	if !strings.Contains(string(m), `"signature":"sig-1"`) {
		t.Fatalf("the fork does not replay sig-1: %s", m)
	}
	if string(forked) != string(first) {
		t.Fatalf("the fork sends sig-1 behind another system prompt:\n made behind %.200s\n sent behind %.200s", first, forked)
	}
	if !strings.Contains(string(m), "Today's date is now "+time.Now().Format(dateLayout)) {
		t.Fatalf("the fork is not told today's date: %s", m)
	}

	// A fork of a conversation with no signed reasoning starts afresh,
	// with today's prompt.
	q := fakeQwen(t, []string{"Hello.", "Again."}, new([][]provider.Message))
	defer q.Close()
	c, _ := newTestAgent(t, q.URL, permission.Full, &recUI{}, true)
	c.mu.Lock()
	c.cfg.System = promptOn(root, -1)
	c.mu.Unlock()
	if err := c.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	cm, ck, _ := c.ForkPoint(len(c.Turns()))
	c.Fork(cm, ck)
	c.mu.Lock()
	sys := c.cfg.System
	c.mu.Unlock()
	if sys != SystemPrompt(root, "/bin/bash", "", "", "", "") {
		t.Fatalf("a fork without signed reasoning kept yesterday's dated prompt: %.200s", sys)
	}
}

// The vision model on Claude declines to describe a picture: the main model,
// which cannot see, is told it was declined and why, never handed an empty
// description as if the picture showed nothing.
func TestVisionRefusalIsSaid(t *testing.T) {
	srv, _ := fakeAnthropic(t, []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"The screen shows"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"Declined by a safety classifier."}},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	})
	var seen [][]provider.Message
	q := fakeQwen(t, []string{"ok"}, &seen)
	defer q.Close()
	a, _ := newTestAgent(t, q.URL, permission.Full, &recUI{}, true) // cannot see
	cm := claudeModel(srv.URL)
	a.SetHelpers(&cm, nil)
	shot := tools.Image{MIME: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfake"), Note: "shot.png"}
	if err := a.RunWith(context.Background(), "what is on this screen?", []tools.Image{shot}); err != nil {
		t.Fatal(err)
	}
	user := fmt.Sprint(seen[0][1].Content)
	if !strings.Contains(user, "Not shown") || !strings.Contains(user, "declined to answer (cyber): Declined by a safety classifier.") || strings.Contains(user, "as seen by") {
		t.Fatalf("the vision model's refusal is not told: %q", user)
	}
}

// A picture sent while the main model could see but did not sign its
// reasoning, then /model to Claude: the Claude reply's signed thinking is
// made behind the picture, so the session log is written again with it, and
// kyro -c sends the same turns in front of that thinking.
func TestSwitchToClaudeKeepsEarlierPicture(t *testing.T) {
	var seen [][]provider.Message
	q := fakeQwen(t, []string{"I see a screen.", "Still a screen."}, &seen)
	defer q.Close()
	a, _ := newTestAgent(t, q.URL, permission.Full, &recUI{}, true)
	a.mu.Lock()
	a.cfg.Main.Info.Vision = true
	a.mu.Unlock()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	t.Cleanup(log.Close)
	shot := tools.Image{MIME: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfake"), Note: "shot.png"}
	if err := a.RunWith(context.Background(), "what is on this screen?", []tools.Image{shot}); err != nil {
		t.Fatal(err)
	}
	qwen := a.Model()

	srv, bodies := fakeAnthropic(t, claudeReply("Think.", "sig-1", "A login form.", "", "", [4]int{100, 0, 0, 10}))
	a.SetModel(claudeModel(srv.URL))
	if err := a.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	// Another picture on the model that does not sign, between two
	// stretches on Claude: kept as well.
	a.SetModel(qwen)
	if err := a.RunWith(context.Background(), "and this one?", []tools.Image{shot}); err != nil {
		t.Fatal(err)
	}
	srvB, bodiesB := fakeAnthropic(t, claudeReply("Think.", "sig-2", "Both are forms.", "", "", [4]int{100, 0, 0, 10}))
	a.SetModel(claudeModel(srvB.URL))
	if err := a.Run(context.Background(), "compare them"); err != nil {
		t.Fatal(err)
	}
	if sentA, _ := json.Marshal(walk(bodies()[0], "messages")); !strings.Contains(string(sentA), `"type":"image"`) {
		t.Fatalf("the first Claude request did not carry the picture: %s", sentA)
	}
	sentMsgs := walk(bodiesB()[0], "messages").([]any)
	sent, _ := json.Marshal(sentMsgs)
	if strings.Count(string(sent), `"type":"image"`) != 2 {
		t.Fatalf("the second Claude request did not carry both pictures: %s", sent)
	}
	log.Close()

	srv2, bodies2 := fakeAnthropic(t, claudeReply("Ok.", "sig-3", "Fine.", "", "", [4]int{10, 0, 0, 5}))
	b := resumeClaude(t, log.Path, srv2.URL, "", nil)
	if err := b.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	resumed := walk(bodies2()[0], "messages").([]any)
	if len(resumed) <= len(sentMsgs) {
		t.Fatalf("resumed: %d messages", len(resumed))
	}
	again, _ := json.Marshal(resumed[:len(sentMsgs)])
	if string(again) != string(sent) {
		t.Fatalf("kyro -c sends other turns in front of sig-2:\n sent %s\n then %s", sent, again)
	}

	// A session only ever on a model that does not sign keeps writing
	// pictures as text.
	q2 := fakeQwen(t, []string{"A screen."}, new([][]provider.Message))
	defer q2.Close()
	c, _ := newTestAgent(t, q2.URL, permission.Full, &recUI{}, true)
	c.mu.Lock()
	c.cfg.Main.Info.Vision = true
	c.mu.Unlock()
	l3, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.SetLog(l3)
	t.Cleanup(l3.Close)
	if err := c.RunWith(context.Background(), "look", []tools.Image{shot}); err != nil {
		t.Fatal(err)
	}
	l3.Close()
	if back, _ := session.Load(l3.Path); session.HasPictures(back...) {
		t.Fatal("a session on a model that does not sign kept its pictures")
	}
}

// Anthropic, when it asks for a wait longer than a call makes (retry-after:
// 600), is not asked sooner: the call ends at once, and a goal waits at
// least the server's time before its next try, saying so.
func TestGoalWaitsForTheServersRetryAfter(t *testing.T) {
	quickRetries(t)
	oldWaits, oldJitter := goalRetryWaits, goalJitter
	t.Cleanup(func() { goalRetryWaits, goalJitter = oldWaits, oldJitter })
	goalRetryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var waits []time.Duration
	goalJitter = func(d time.Duration) time.Duration { waits = append(waits, d); cancel(); return 0 }
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("retry-after", "600")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your per-minute rate limit"}}`)
	}))
	t.Cleanup(srv.Close)
	ui := &recUI{}
	a, _ := claudeAgent(t, srv.URL, ui)
	setGoalOn(a, "false")
	a.Run(ctx, "go on")
	mu.Lock()
	defer mu.Unlock()
	if n != 1 {
		t.Fatalf("%d requests before the server's time", n)
	}
	if len(waits) != 1 || waits[0] < 599*time.Second || waits[0] > 600*time.Second {
		t.Fatalf("the goal waits %v, the server asked for 10 min", waits)
	}
	said := false
	for _, e := range goalEvents(ui) {
		said = said || strings.HasPrefix(e, "retry: ") && strings.Contains(e, "Kyro tries again in 10 min")
	}
	if !said {
		t.Fatalf("the goal's line: %q", goalEvents(ui))
	}
}
