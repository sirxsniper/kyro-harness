package fakemodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func start(t *testing.T, sc *Script) *Server {
	t.Helper()
	s, err := Start(Options{Script: sc, KeepBodies: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// oaiReply is a streamed OpenAI-compatible reply put together as the
// engine puts it together.
type oaiReply struct {
	content, reasoning string
	calls              map[int]*struct{ id, name, args string }
	finish             string
	usage              map[string]any
	done               bool
	errMsg             string
	chunks             int
}

func postChat(t *testing.T, s *Server, body any) (*http.Response, error) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", s.URL()+"/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret-key")
	return http.DefaultClient.Do(req)
}

func readOAI(t *testing.T, r io.Reader) (oaiReply, error) {
	t.Helper()
	out := oaiReply{calls: map[int]*struct{ id, name, args string }{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			out.done = true
			continue
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage map[string]any `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			t.Fatalf("a chunk is not JSON: %s", data)
		}
		out.chunks++
		if ch.Error != nil {
			out.errMsg = ch.Error.Message
		}
		if ch.Usage != nil {
			out.usage = ch.Usage
		}
		for _, c := range ch.Choices {
			out.content += c.Delta.Content
			out.reasoning += c.Delta.ReasoningContent
			for _, tc := range c.Delta.ToolCalls {
				p := out.calls[tc.Index]
				if p == nil {
					p = &struct{ id, name, args string }{}
					out.calls[tc.Index] = p
				}
				if tc.ID != "" {
					p.id = tc.ID
				}
				p.name += tc.Function.Name
				p.args += tc.Function.Arguments
			}
			if c.FinishReason != nil {
				out.finish = *c.FinishReason
			}
		}
	}
	return out, sc.Err()
}

func chatBody(user string, extra map[string]any) map[string]any {
	b := map[string]any{
		"model": "fake-model", "stream": true,
		"messages": []any{
			map[string]any{"role": "system", "content": "You are Kyro, a coding agent."},
			map[string]any{"role": "user", "content": user},
		},
		"tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "write"}}},
	}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func TestStreamsReasoningTextAndToolCallsInPieces(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{{
		Name:  "write",
		Match: Match{User: "^make a file"},
		Reply: []Step{
			{Reasoning: "I will write the file."},
			{Text: "Writing it now for {{user}}."},
			{Tool: "write", Args: json.RawMessage(`{"path":"a.txt","content":"hello {{n}}"}`)},
		},
		Usage: &Usage{Prompt: 1234},
	}}})
	resp, err := postChat(t, s, chatBody("make a file please", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
		t.Fatalf("status %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r, err := readOAI(t, resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if r.reasoning != "I will write the file." || r.content != "Writing it now for make a file please." {
		t.Fatalf("reasoning %q content %q", r.reasoning, r.content)
	}
	if len(r.calls) != 1 || r.calls[0].name != "write" || r.calls[0].id == "" {
		t.Fatalf("calls %+v", r.calls)
	}
	var args map[string]string
	if err := json.Unmarshal([]byte(r.calls[0].args), &args); err != nil || args["content"] != "hello 1" {
		t.Fatalf("args %q: %v", r.calls[0].args, err)
	}
	if r.finish != "tool_calls" || !r.done || r.usage["prompt_tokens"] != float64(1234) {
		t.Fatalf("finish %q done %v usage %v", r.finish, r.done, r.usage)
	}
	if r.chunks < 8 {
		t.Fatalf("only %d chunks: the reply did not stream in pieces", r.chunks)
	}
	reqs := s.Chats()
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	q := reqs[0]
	if q.Turn != "write" || q.User != "make a file please" || q.LastRole != "user" || !q.HasKey || q.Outcome != "done" ||
		len(q.Tools) != 1 || q.Tools[0] != "write" || !strings.Contains(q.System, "Kyro") || len(q.Body) == 0 {
		t.Fatalf("record %+v", q)
	}
	if bytes.Contains(q.Body, []byte("secret-key")) {
		t.Fatal("the key went into the record")
	}
}

func TestToolResultsPickTheNextTurn(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{
		{Name: "call", Match: Match{User: "run it"}, Reply: []Step{{Tool: "shell", Args: json.RawMessage(`{"command":"echo hi"}`), ID: "c1"}}},
		{Name: "after", Match: Match{Tool: "shell", ToolResult: "hi"}, Reply: []Step{{Text: "It said {{tool_result}}."}}},
	}})
	body := chatBody("x", nil)
	body["messages"] = []any{
		map[string]any{"role": "user", "content": "run it"},
		map[string]any{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "shell", "arguments": "{}"}}}},
		map[string]any{"role": "tool", "tool_call_id": "c1", "content": "hi\n"},
	}
	resp, err := postChat(t, s, body)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := readOAI(t, resp.Body)
	resp.Body.Close()
	if r.content != "It said hi." || r.finish != "stop" {
		t.Fatalf("content %q finish %q", r.content, r.finish)
	}
	q := s.Chats()[0]
	if q.Turn != "after" || q.ToolName != "shell" || q.ToolResults["c1"] != "hi\n" || q.LastRole != "tool" {
		t.Fatalf("record %+v", q)
	}
}

func TestTimesAndTheDefault(t *testing.T) {
	s := start(t, &Script{
		Turns:   []Turn{{Name: "once", Times: 1, Match: Match{User: "hi"}, Reply: []Step{{Text: "first"}}}},
		Default: &Turn{Reply: []Step{{Text: "echo: {{user}}"}}},
	})
	for i, want := range []string{"first", "echo: hi"} {
		resp, err := postChat(t, s, chatBody("hi", nil))
		if err != nil {
			t.Fatal(err)
		}
		r, _ := readOAI(t, resp.Body)
		resp.Body.Close()
		if r.content != want {
			t.Fatalf("request %d: %q, want %q", i, r.content, want)
		}
	}
	if got := s.Chats(); got[0].Turn != "once" || got[1].Turn != "default" {
		t.Fatalf("turns %q %q", got[0].Turn, got[1].Turn)
	}
}

func TestErrorsBeforeAndDuringTheStream(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{
		{Match: Match{User: "limit"}, Reply: []Step{{Error: &Error{Status: 429, Message: "Weekly limit reached", RetryAfter: 3, Headers: map[string]string{"x-should-retry": "false"}}}}},
		{Match: Match{User: "big"}, Reply: []Step{{Error: &Error{Status: 413, Message: "the prompt is too long"}}}},
		{Match: Match{User: "mid"}, Reply: []Step{{Text: "partial"}, {Error: &Error{Message: "the model crashed"}}}},
	}})
	resp, _ := postChat(t, s, chatBody("limit", nil))
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "3" || resp.Header.Get("x-should-retry") != "false" || !strings.Contains(string(b), "Weekly limit reached") {
		t.Fatalf("429: %d %v %s", resp.StatusCode, resp.Header, b)
	}
	resp, _ = postChat(t, s, chatBody("big", nil))
	resp.Body.Close()
	if resp.StatusCode != 413 {
		t.Fatalf("413: %d", resp.StatusCode)
	}
	resp, _ = postChat(t, s, chatBody("mid", nil))
	r, _ := readOAI(t, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || r.content != "partial" || r.errMsg != "the model crashed" || r.done {
		t.Fatalf("mid-stream error: %d %+v", resp.StatusCode, r)
	}
}

func TestDropCutsTheConnection(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{{Match: Match{User: "drop"}, Reply: []Step{{Text: "half an ans"}, {Drop: true}}}}})
	resp, err := postChat(t, s, chatBody("drop", nil))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err == nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("a dropped stream read to its end: %v", err)
	}
	if q := s.Chats()[0]; q.Outcome != "dropped" {
		t.Fatalf("outcome %q", q.Outcome)
	}
}

func TestHangEndsWhenTheClientGivesUp(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{{Match: Match{User: "hang"}, Reply: []Step{{Text: "x"}, {Hang: true}}}}})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	b, _ := json.Marshal(chatBody("hang", nil))
	req, _ := http.NewRequestWithContext(ctx, "POST", s.URL()+"/chat/completions", bytes.NewReader(b))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	io.ReadAll(resp.Body)
	resp.Body.Close()
	if time.Since(start) > 2*time.Second {
		t.Fatal("the hang did not end with the client")
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Chats()[0].Outcome != "hung" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if q := s.Chats()[0]; q.Outcome != "hung" {
		t.Fatalf("outcome %q", q.Outcome)
	}
}

func TestPacingKeepsTheRate(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{{Match: Match{User: "long"}, Reply: []Step{{Long: 300, TPS: 1000}}}}})
	t0 := time.Now()
	resp, err := postChat(t, s, chatBody("long", nil))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := readOAI(t, resp.Body)
	resp.Body.Close()
	took := time.Since(t0)
	if n := len(strings.Fields(r.content)); n != 300 {
		t.Fatalf("%d words", n)
	}
	if took < 250*time.Millisecond || took > 3*time.Second {
		t.Fatalf("300 tokens at 1,000 a second took %v", took)
	}
	if r.usage["completion_tokens"] != float64(300) {
		t.Fatalf("usage %v", r.usage)
	}
}

func TestWaitsSendKeepAlives(t *testing.T) {
	s := start(t, &Script{Turns: []Turn{{Match: Match{User: "slow"}, Reply: []Step{{WaitMS: 1100, Ping: true}, {Text: "late"}}}}})
	resp, err := postChat(t, s, chatBody("slow", nil))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), ": ping") || !strings.Contains(string(b), "late") {
		t.Fatalf("body %s", b)
	}
}

func TestModelsAndWhatTheyRefuse(t *testing.T) {
	s := start(t, &Script{Models: []Model{
		{ID: "plain", Context: 32768, NoTools: true, RejectTools: true},
		{ID: "seer", Context: 262144, Vision: true, Reasoning: true, Efforts: []string{"low", "high"}},
		{ID: "thinker", Reasoning: true, ThinkTags: true},
	}, Default: &Turn{Reply: []Step{{Reasoning: "hmm"}, {Text: "done"}, {Tool: "write"}}}})
	resp, err := http.Get(s.URL() + "/models")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list.Data) != 3 || list.Data[0]["context_length"] != float64(32768) {
		t.Fatalf("models %v", list.Data)
	}
	caps := func(i int) string { b, _ := json.Marshal(list.Data[i]["capabilities"]); return string(b) }
	if caps(0) != "null" && strings.Contains(caps(0), "tools") || !strings.Contains(caps(1), "vision") || !strings.Contains(caps(1), "tools") {
		t.Fatalf("capabilities %s %s", caps(0), caps(1))
	}
	// Tools to a model that refuses them.
	resp, _ = postChat(t, s, chatBody("x", map[string]any{"model": "plain"}))
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("tools to plain: %d", resp.StatusCode)
	}
	// A picture to a model without vision, then to one with it.
	pic := []any{map[string]any{"type": "text", "text": "look"}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}}}
	body := chatBody("", map[string]any{"model": "thinker"})
	body["messages"] = []any{map[string]any{"role": "user", "content": pic}}
	resp, _ = postChat(t, s, body)
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("a picture to thinker: %d", resp.StatusCode)
	}
	body["model"] = "seer"
	resp, _ = postChat(t, s, body)
	r, _ := readOAI(t, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || r.reasoning != "hmm" || len(r.calls) != 1 {
		t.Fatalf("seer: %d %+v", resp.StatusCode, r)
	}
	if q := s.Chats(); q[len(q)-1].ImagesLast != 1 || q[len(q)-1].User != "look" {
		t.Fatalf("record %+v", q[len(q)-1])
	}
	// Reasoning in <think> tags inside the content.
	resp, _ = postChat(t, s, chatBody("x", map[string]any{"model": "thinker"}))
	r, _ = readOAI(t, resp.Body)
	resp.Body.Close()
	if r.reasoning != "" || r.content != "<think>\nhmm\n</think>\n\ndone" {
		t.Fatalf("think tags: %+v", r)
	}
}

func TestNotStreamed(t *testing.T) {
	s := start(t, &Script{Default: &Turn{Reply: []Step{{Reasoning: "r"}, {Text: "whole"}, {Tool: "read", Args: json.RawMessage(`{"path":"x"}`)}}}})
	resp, err := postChat(t, s, chatBody("x", map[string]any{"stream": false}))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					Function struct{ Name, Arguments string } `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	m := out.Choices[0].Message
	if m.Content != "whole" || m.ReasoningContent != "r" || m.ToolCalls[0].Function.Name != "read" || out.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("%+v", out)
	}
}

// The notes Kyro adds after a user message (today's date at a conversation's
// first message) are not the user's words: a turn's user pattern and
// {{user}} see the words alone, as typed, and the record keeps the notes
// apart; both APIs, a note in the text or in a part or block of its own.
func TestKyrosNotesAreNotTheUsersWords(t *testing.T) {
	s := start(t, &Script{
		Turns:   []Turn{{Name: "exact", Match: Match{User: "^write one$"}, Reply: []Step{{Text: "matched {{user}}."}}}},
		Default: &Turn{Reply: []Step{{Text: "Fake reply to: {{user}}"}}},
	})
	date := "<system-reminder>\n[Kyro] Today is Tuesday 29 December 2026.\n</system-reminder>"
	ask := func(body map[string]any) string {
		resp, err := postChat(t, s, body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		r, _ := readOAI(t, resp.Body)
		return r.content
	}
	if got := ask(chatBody("write one\n\n"+date, nil)); got != "matched write one." {
		t.Fatalf("openai: %q", got)
	}
	parts := []any{map[string]any{"type": "text", "text": "write one"}, map[string]any{"type": "text", "text": date}}
	if got := ask(chatBody("", map[string]any{"messages": []any{map[string]any{"role": "user", "content": parts}}})); got != "matched write one." {
		t.Fatalf("openai parts: %q", got)
	}
	// What the user typed with a marker of its own (Kyro moves it in by a space) is all words.
	typed := "see\n\n <system-reminder> here"
	if got := ask(chatBody(typed, nil)); got != "Fake reply to: "+typed {
		t.Fatalf("typed marker: %q", got)
	}
	// Anthropic: the note in a text block of its own (provider.antNoteBlocks).
	b, _ := json.Marshal(map[string]any{"model": "fake-model", "max_tokens": 100, "messages": []any{map[string]any{"role": "user", "content": parts}}})
	req, _ := http.NewRequest("POST", "http://"+s.Addr()+"/v1/messages", bytes.NewReader(b))
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(out), "matched write one.") {
		t.Fatalf("anthropic: %s", out)
	}
	got := s.Chats()
	if len(got) != 4 {
		t.Fatalf("%d chats", len(got))
	}
	for i, q := range got {
		user, notes := "write one", date
		if i == 2 {
			user, notes = typed, ""
		}
		if q.User != user || q.Notes != notes {
			t.Fatalf("chat %d: user %q notes %q", i+1, q.User, q.Notes)
		}
	}
}

func TestAnthropicMessagesStream(t *testing.T) {
	s := start(t, &Script{Models: []Model{{ID: "claude-fake", Context: 200000, MaxOutput: 64000, Vision: true, Reasoning: true, Efforts: []string{"low", "high"}}},
		Turns: []Turn{
			{Match: Match{API: "anthropic", User: "hello"}, Reply: []Step{{Reasoning: "thinking it over"}, {Text: "Hi there."}, {Tool: "read", Args: json.RawMessage(`{"path":"go.mod"}`)}}},
			{Match: Match{API: "anthropic", Tool: "read"}, Reply: []Step{{Text: "Read {{tool_result}}"}}},
		}})
	post := func(body map[string]any) string {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", "http://"+s.Addr()+"/v1/messages", bytes.NewReader(b))
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", "k")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return string(out)
	}
	out := post(map[string]any{"model": "claude-fake", "stream": true, "max_tokens": 1000, "system": "be brief",
		"messages": []any{map[string]any{"role": "user", "content": "hello"}}, "tools": []any{map[string]any{"name": "read"}}})
	var thinking, text, partial strings.Builder
	var events []string
	stop := ""
	for _, block := range strings.Split(out, "\n\n") {
		lines := strings.SplitN(block, "\n", 2)
		if len(lines) < 2 || !strings.HasPrefix(lines[0], "event: ") {
			continue
		}
		events = append(events, strings.TrimPrefix(lines[0], "event: "))
		var ev struct {
			Delta struct {
				Type, Thinking, Text, PartialJSON string
				StopReason                        string `json:"stop_reason"`
			} `json:"delta"`
		}
		var raw map[string]any
		json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &raw)
		json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &ev)
		if d, ok := raw["delta"].(map[string]any); ok {
			if pj, ok := d["partial_json"].(string); ok {
				partial.WriteString(pj)
			}
		}
		thinking.WriteString(ev.Delta.Thinking)
		text.WriteString(ev.Delta.Text)
		if ev.Delta.StopReason != "" {
			stop = ev.Delta.StopReason
		}
	}
	if thinking.String() != "thinking it over" || text.String() != "Hi there." || partial.String() != `{"path":"go.mod"}` || stop != "tool_use" {
		t.Fatalf("thinking %q text %q json %q stop %q\n%s", thinking.String(), text.String(), partial.String(), stop, out)
	}
	if events[0] != "message_start" || events[len(events)-1] != "message_stop" || !strings.Contains(out, "signature_delta") {
		t.Fatalf("events %v", events)
	}
	// The tool's result comes back as a tool_result block.
	out = post(map[string]any{"model": "claude-fake", "stream": true, "max_tokens": 1000, "messages": []any{
		map[string]any{"role": "user", "content": "hello"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "read", "input": map[string]any{}}}},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": "module x"}}},
	}})
	var after strings.Builder
	for _, line := range strings.Split(out, "\n") {
		var ev struct {
			Delta struct{ Text string } `json:"delta"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil {
			after.WriteString(ev.Delta.Text)
		}
	}
	if after.String() != "Read module x" {
		t.Fatalf("after the tool: %q", after.String())
	}
	q := s.Chats()
	if q[1].ToolName != "read" || q[1].LastRole != "tool" || q[0].System != "be brief" {
		t.Fatalf("records %+v", q)
	}
	// Its model list.
	req, _ := http.NewRequest("GET", "http://"+s.Addr()+"/v1/models", nil)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, _ := http.DefaultClient.Do(req)
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list.Data) != 1 || list.Data[0]["max_input_tokens"] != float64(200000) || list.Data[0]["type"] != "model" {
		t.Fatalf("anthropic models %v", list.Data)
	}
}

func TestControlEndpoints(t *testing.T) {
	s := start(t, nil)
	put, _ := http.NewRequest("PUT", "http://"+s.Addr()+"/_fake/script", strings.NewReader(`{"turns":[{"match":{"user":"x"},"reply":[{"text":"from the new script"}]}]}`))
	resp, err := http.DefaultClient.Do(put)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("put: %v %v", err, resp)
	}
	resp.Body.Close()
	resp, _ = postChat(t, s, chatBody("x", nil))
	r, _ := readOAI(t, resp.Body)
	resp.Body.Close()
	if r.content != "from the new script" {
		t.Fatalf("content %q", r.content)
	}
	resp, _ = http.Get("http://" + s.Addr() + "/_fake/requests?since=0")
	var reqs []Request
	json.NewDecoder(resp.Body).Decode(&reqs)
	resp.Body.Close()
	if len(reqs) != 1 || reqs[0].User != "x" {
		t.Fatalf("requests %+v", reqs)
	}
	bad, _ := http.NewRequest("PUT", "http://"+s.Addr()+"/_fake/script", strings.NewReader(`{"turns":[{"match":{"user":"("}}]}`))
	resp, _ = http.DefaultClient.Do(bad)
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("a bad pattern was taken: %d", resp.StatusCode)
	}
}

func TestReservedPortsAndOtherHostsAreRefused(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8080", "127.0.0.1:18080", "0.0.0.0:0"} {
		if s, err := Start(Options{Addr: addr}); err == nil {
			s.Close()
			t.Fatalf("listened on %s", addr)
		}
	}
}

func TestScriptFilesParse(t *testing.T) {
	for _, name := range []string{"smoke", "tools", "kinds"} {
		if _, err := LoadScript("scripts/" + name + ".json"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
