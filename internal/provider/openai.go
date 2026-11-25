package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// Client is an OpenAI-compatible chat completions client.
type Client struct {
	BaseURL     string // e.g. http://host:8888/v1
	APIKey      string
	HTTP        *http.Client
	IdleTimeout time.Duration // no bytes for this long ends the call
	// SendReasoning sends reasoning_content back on assistant turns
	// (Qwen3.8 keeps its reasoning across tool calls).
	SendReasoning bool
	// reasoningField is set once the server has streamed reasoning in its
	// own reasoning_content field: a server that writes the field reads it
	// back, whatever the model is called.
	reasoningField atomic.Bool
}

// New makes a client with sensible defaults.
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL:     strings.TrimRight(baseURL, "/"),
		APIKey:      apiKey,
		HTTP:        &http.Client{},
		IdleTimeout: 10 * time.Minute,
	}
}

// APIError is a non-2xx answer from the server.
type APIError struct {
	Status int
	Body   string
	Header http.Header // the answer's headers (nil when not kept)
}

func (e *APIError) Error() string {
	if e.Quota() {
		return e.Message() // a weekly limit is news, not a failure
	}
	b := strings.TrimSpace(e.Body)
	var j struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(b), &j) == nil && j.Error.Message != "" {
		b = j.Error.Message
	}
	if len(b) > 300 {
		b = b[:300] + "…"
	}
	return fmt.Sprintf("server answered %d: %s", e.Status, b)
}

func (c *Client) newReq(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("x-api-key", c.APIKey)
	}
	return req, nil
}

type wireReq struct {
	Model         string         `json:"model"`
	Messages      []Message      `json:"messages"`
	Tools         []ToolDef      `json:"tools,omitempty"`
	Stream        bool           `json:"stream"`
	StreamOptions map[string]any `json:"stream_options,omitempty"`
	MaxTokens     int            `json:"max_tokens,omitempty"`
	Effort        string         `json:"reasoning_effort,omitempty"`
	Temperature   *float64       `json:"temperature,omitempty"`
	TopP          *float64       `json:"top_p,omitempty"`
	TopK          *int           `json:"top_k,omitempty"`
	MinP          *float64       `json:"min_p,omitempty"`
}

type wireChunk struct {
	Choices []struct {
		Delta struct {
			Content          *string `json:"content"`
			ReasoningContent *string `json:"reasoning_content"`
			Reasoning        *string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CachedTokens int `json:"cached_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream sends a request and streams the reply into onDelta. It returns the
// whole reply once the stream ends.
func (c *Client) Stream(ctx context.Context, r Request, onDelta func(Delta)) (*Result, error) {
	msgs := r.Messages
	if !c.SendReasoning && !c.reasoningField.Load() {
		msgs = make([]Message, len(r.Messages))
		copy(msgs, r.Messages)
		for i := range msgs {
			msgs[i].ReasoningContent = ""
		}
	}
	body := wireReq{
		Model: r.Model, Messages: msgs, Tools: r.Tools, Stream: true,
		StreamOptions: map[string]any{"include_usage": true},
		MaxTokens:     r.MaxTokens, Effort: r.Effort,
		Temperature: r.Temperature, TopP: r.TopP, TopK: r.TopK, MinP: r.MinP,
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := c.newReq(ctx, http.MethodPost, "/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")

	start := time.Now()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &ConnError{URL: c.BaseURL, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header}
	}

	// Idle watchdog: long reasoning is fine as long as bytes keep arriving.
	idle := c.IdleTimeout
	if idle <= 0 {
		idle = 10 * time.Minute
	}
	timer := time.AfterFunc(idle, func() {
		cancel(fmt.Errorf("no data from the model server for %s", idle))
	})
	defer timer.Stop()

	res := &Result{Week: WeekFromHeaders(resp.Header, time.Now()), LastTurn: resp.Header.Get("x-kyro-last-turn") == "1"}
	var content, reasoning strings.Builder
	type partial struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*partial{}
	var first time.Time
	var last time.Time

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		timer.Reset(idle)
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		if data == "" {
			continue
		}
		var ch wireChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil && ch.Error.Message != "" {
			return nil, errors.New("model server error: " + ch.Error.Message)
		}
		if ch.Usage != nil {
			res.Usage.PromptTokens = ch.Usage.PromptTokens
			res.Usage.CompletionTokens = ch.Usage.CompletionTokens
			if ch.Usage.PromptTokensDetails != nil {
				res.Usage.CachedTokens = ch.Usage.PromptTokensDetails.CachedTokens
			} else if ch.Usage.CachedTokens > 0 {
				res.Usage.CachedTokens = ch.Usage.CachedTokens
			}
		}
		for _, choice := range ch.Choices {
			d := choice.Delta
			var out Delta
			if d.ReasoningContent != nil && *d.ReasoningContent != "" {
				out.Reasoning = *d.ReasoningContent
				c.reasoningField.Store(true)
			} else if d.Reasoning != nil && *d.Reasoning != "" {
				out.Reasoning = *d.Reasoning
			}
			if d.Content != nil && *d.Content != "" {
				out.Content = *d.Content
			}
			for _, tc := range d.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &partial{}
					calls[tc.Index] = p
				}
				if tc.ID != "" {
					p.id = tc.ID
				}
				if tc.Function.Name != "" {
					if p.name == "" {
						out.ToolName = tc.Function.Name
					}
					p.name += tc.Function.Name
				}
				p.args.WriteString(tc.Function.Arguments)
			}
			if out.Content != "" || out.Reasoning != "" || out.ToolName != "" || len(d.ToolCalls) > 0 {
				now := time.Now()
				if first.IsZero() {
					first = now
					res.TTFT = now.Sub(start)
				}
				last = now
				res.Chunks++
			}
			content.WriteString(out.Content)
			reasoning.WriteString(out.Reasoning)
			if onDelta != nil && (out.Content != "" || out.Reasoning != "" || out.ToolName != "") {
				onDelta(out)
			}
			if choice.FinishReason != nil {
				res.FinishReason = *choice.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return nil, cause
		}
		return nil, &BrokenError{Err: err}
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if !first.IsZero() {
		res.GenTime = last.Sub(first)
	}

	res.Content = content.String()
	res.Reasoning = reasoning.String()
	if res.Reasoning == "" {
		if th, rest := SplitThink(res.Content); th != "" {
			res.Reasoning, res.Content = th, rest
		}
	} else if tail, rest, ok := leakedThink(res.Content); ok {
		// The server split the reasoning off but missed its end: the last of
		// it and the closing tag came in the reply. They belong to the
		// reasoning, not the answer the history keeps.
		res.Reasoning = strings.TrimSpace(res.Reasoning + "\n" + tail)
		res.Content = rest
	}
	// Calls the model wrote at the end of its reasoning come first: it
	// meant them before anything it sent after.
	var thought []ToolCall
	if len(r.Tools) > 0 {
		if tc, rest := trailingCalls(res.Reasoning, SchemaTypes(r.Tools)); len(tc) > 0 {
			thought, res.Reasoning = tc, rest
		}
	}
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for n, i := range idx {
		p := calls[i]
		id := p.id
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e6, n)
		}
		args := strings.TrimSpace(p.args.String())
		if args == "" {
			args = "{}"
		}
		res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Type: "function", Function: FuncCall{Name: p.name, Arguments: args}})
	}
	if len(res.ToolCalls) == 0 {
		if tc, rest := ParseTextToolCalls(res.Content, SchemaTypes(r.Tools)); len(tc) > 0 {
			res.ToolCalls, res.Content, res.TextToolCall = tc, rest, true
		}
	}
	if len(thought) > 0 {
		seen := map[string]bool{}
		for _, c := range thought {
			seen[c.Function.Name+"\x00"+canonJSON(c.Function.Arguments)] = true
		}
		all := thought
		for _, c := range res.ToolCalls { // the same call sent both ways runs once
			if !seen[c.Function.Name+"\x00"+canonJSON(c.Function.Arguments)] {
				all = append(all, c)
			}
		}
		res.ToolCalls, res.ThoughtCalls = all, len(thought)
	}
	return res, nil
}

// Complete is a non-streaming convenience wrapper (used for summaries).
func (c *Client) Complete(ctx context.Context, r Request) (*Result, error) {
	return c.Stream(ctx, r, nil)
}

// Models lists the server's models with whatever details it reports.
func (c *Client) Models(ctx context.Context) ([]ModelInfo, error) {
	req, err := c.newReq(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return nil, &APIError{Status: resp.StatusCode, Body: string(b)}
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("unexpected /models answer: %w", err)
	}
	var out []ModelInfo
	for _, d := range list.Data {
		out = append(out, parseModel(d))
	}
	// llama.cpp reports the live context in /props, not /models.
	for i := range out {
		if out[i].Context == 0 {
			if n := c.llamaCtx(ctx); n > 0 {
				out[i].Context = n
			}
		}
	}
	return out, nil
}

func parseModel(d map[string]any) ModelInfo {
	m := ModelInfo{}
	m.ID, _ = d["id"].(string)
	m.OwnedBy, _ = d["owned_by"].(string)
	num := func(v any) int {
		switch x := v.(type) {
		case float64:
			return int(x)
		case int:
			return x
		}
		return 0
	}
	if cx, ok := d["context"].(map[string]any); ok { // dgpp
		m.Context = num(cx["request_limit_tokens"])
		if m.Context == 0 {
			m.Context = num(cx["position_ceiling_tokens"])
		}
	}
	for _, k := range []string{"max_model_len", "context_length", "context_window", "max_context_length"} {
		if m.Context == 0 {
			m.Context = num(d[k])
		}
	}
	if meta, ok := d["meta"].(map[string]any); ok && m.Context == 0 {
		m.Context = num(meta["n_ctx_train"])
	}
	for _, k := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens", "output_token_limit"} {
		if m.MaxOutput == 0 {
			m.MaxOutput = num(d[k])
		}
	}
	if tp, ok := d["top_provider"].(map[string]any); ok && m.MaxOutput == 0 { // OpenRouter
		m.MaxOutput = num(tp["max_completion_tokens"])
	}
	if lim, ok := d["limits"].(map[string]any); ok && m.MaxOutput == 0 {
		m.MaxOutput = num(lim["max_output_tokens"])
	}
	if arch, ok := d["architecture"].(map[string]any); ok { // OpenRouter style
		if mods, ok := arch["input_modalities"].([]any); ok {
			for _, x := range mods {
				if s, _ := x.(string); s == "image" {
					m.Vision = true
				}
			}
		}
	}
	if mods, ok := d["input_modalities"].([]any); ok {
		for _, x := range mods {
			if s, _ := x.(string); s == "image" {
				m.Vision = true
			}
		}
	}
	yes := func(v any) bool { b, _ := v.(bool); return b }
	efforts := map[string]bool{}
	switch caps := d["capabilities"].(type) {
	case []any:
		for _, x := range caps {
			switch s, _ := x.(string); s {
			case "vision":
				m.Vision = true
			case "tools":
				m.ToolsNative = true
			}
		}
	case map[string]any:
		if yes(caps["vision"]) {
			m.Vision = true
		}
		if yes(caps["tools"]) {
			m.ToolsNative = true
		}
		if e, ok := caps["effort"].(map[string]any); ok {
			for k, v := range e {
				if lv, ok := v.(map[string]any); ok && yes(lv["supported"]) {
					efforts[k] = true
				}
			}
		}
	}
	if yes(d["supports_vision"]) {
		m.Vision = true
	}
	if t, ok := d["tools"].(map[string]any); ok {
		m.ToolsNative, _ = t["available"].(bool)
	} else if yes(d["supports_function_calling"]) || yes(d["tool_call"]) {
		m.ToolsNative = true
	}
	if r, ok := d["reasoning"].(map[string]any); ok {
		if inContent, ok := r["in_content"].(bool); ok {
			m.ReasoningSeparate = !inContent
		}
		if em, ok := r["effort_mapping"].(map[string]any); ok {
			for k := range em {
				efforts[k] = true
			}
		}
	}
	// lists of levels: [{"effort": "low"}], [{"level": "off", "value": "none"}] or ["low", …]
	for _, key := range []string{"supported_reasoning_levels", "reasoning_levels", "reasoning_efforts", "supported_reasoning_efforts"} {
		list, _ := d[key].([]any)
		for _, x := range list {
			switch v := x.(type) {
			case string:
				efforts[v] = true
			case map[string]any:
				for _, f := range []string{"effort", "value", "level"} {
					if s, _ := v[f].(string); s != "" {
						efforts[s] = true
						break
					}
				}
			}
		}
	}
	for _, key := range []string{"default_reasoning_effort", "default_reasoning_level"} {
		if s, _ := d[key].(string); s != "" && m.DefaultEffort == "" {
			m.DefaultEffort = s
		}
	}
	delete(efforts, "off") // "off" is a label; the value sent is "none"
	for k := range efforts {
		m.EffortLevels = append(m.EffortLevels, k)
	}
	SortEfforts(m.EffortLevels)
	return m
}

// EffortRank orders reasoning levels from none to the most.
var EffortRank = map[string]int{"none": 0, "minimal": 1, "low": 2, "medium": 3, "high": 4, "xhigh": 5, "max": 6}

// SortEfforts puts reasoning levels in order, least thinking first; levels
// Kyro does not know go last, by name.
func SortEfforts(l []string) {
	sort.Slice(l, func(i, j int) bool {
		ri, iok := EffortRank[l[i]]
		rj, jok := EffortRank[l[j]]
		switch {
		case iok && jok:
			return ri < rj
		case iok != jok:
			return iok
		}
		return l[i] < l[j]
	})
}

func (c *Client) llamaCtx(ctx context.Context) int {
	base := strings.TrimSuffix(c.BaseURL, "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/props", nil)
	if err != nil {
		return 0
	}
	cl := &http.Client{Timeout: 3 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0
	}
	var p struct {
		Settings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p) != nil {
		return 0
	}
	return p.Settings.NCtx
}

// Ping measures how long /models takes to answer.
func (c *Client) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	req, err := c.newReq(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return 0, &APIError{Status: resp.StatusCode}
	}
	return time.Since(start), nil
}
