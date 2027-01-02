package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// Client is a model server's client: an OpenAI-compatible chat completions
// server, or Anthropic's Messages API (Kind).
type Client struct {
	Kind        string // KindOpenAI ("" counts as one) or KindAnthropic
	BaseURL     string // e.g. http://host:8888/v1
	APIKey      string
	HTTP        *http.Client
	IdleTimeout time.Duration // no bytes for this long ends the call
	// SendReasoning sends reasoning_content back on assistant turns: the
	// model's row says it thinks (ReasoningBack).
	SendReasoning bool
	// Preset is the preset the server was added as (KyroPreset for a Kyro
	// console; "" when not known).
	Preset string
	// reasoningField is set once the server has streamed reasoning in its
	// own reasoning_content field: a server that writes the field reads it
	// back, whatever the model is called.
	reasoningField atomic.Bool
	ant            antState // Anthropic only: the SDK services, and what they read of the models
	list           listed   // the models the server last listed (loaded.go)
}

// ReasoningFieldSeen reports a server that has streamed reasoning in its
// own reasoning_content field, which then gets each reply's reasoning back.
func (c *Client) ReasoningFieldSeen() bool { return c != nil && c.reasoningField.Load() }

// MarkReasoningField says the server streams reasoning in its own field,
// as a reopened session's log recorded: the first request sends the
// earlier reasoning back, as the requests before it were closed did.
func (c *Client) MarkReasoningField() {
	if c != nil {
		c.reasoningField.Store(true)
	}
}

// Kinds of server.
const (
	KindOpenAI    = "openai"    // any OpenAI-compatible server
	KindAnthropic = "anthropic" // Anthropic's Messages API
)

// New makes a client of an OpenAI-compatible server with sensible defaults.
func New(baseURL, apiKey string) *Client {
	return NewKind(KindOpenAI, baseURL, apiKey)
}

// NewKind makes a client of the given kind of server.
func NewKind(kind, baseURL, apiKey string) *Client {
	if kind == "" {
		kind = KindOpenAI
	}
	c := &Client{
		Kind:        kind,
		BaseURL:     strings.TrimRight(SecureAddress(baseURL), "/"),
		APIKey:      apiKey,
		HTTP:        &http.Client{Transport: Transport(), CheckRedirect: keepKeyHome},
		IdleTimeout: DefaultIdle,
	}
	if kind == KindAnthropic {
		// Anthropic keeps every conversation's cache: calls never take turns.
		gateFor(c.BaseURL).sideBySide()
	}
	return c
}

// keepKeyHome follows a server's redirects without its key: a redirect to
// another host, or from https to http, has the key headers taken off, and
// the turn's headers (SetTurnHeaders). Go
// takes off Authorization itself, but not x-api-key, which Anthropic and
// many other servers read. At most 10 redirects are followed, as by default.
func keepKeyHome(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	first := via[0].URL
	if !strings.EqualFold(req.URL.Host, first.Host) || first.Scheme == "https" && req.URL.Scheme != "https" {
		for _, h := range []string{"Authorization", "X-Api-Key"} {
			req.Header.Del(h)
		}
		dropTurnHeaders(req)
	}
	return nil
}

// DefaultIdle is how long a stream may send nothing at all (not even a
// keep-alive line) before the call counts as dropped.
const DefaultIdle = 3 * time.Minute

// Transport is the HTTP transport for model servers: HTTP/2 where offered,
// with health pings so a connection that died silently fails in about 45
// seconds instead of hanging, no limit on how long the first answer may
// take (reading a long prompt can take minutes), and a bounded TLS setup.
func Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ForceAttemptHTTP2 = true
	t.IdleConnTimeout = 90 * time.Second
	t.TLSHandshakeTimeout = 15 * time.Second
	t.ResponseHeaderTimeout = 0
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 15 * time.Second}
	return t
}

// APIError is a non-2xx answer from the server.
type APIError struct {
	Status int
	Body   string
	Header http.Header // the answer's headers (nil when not kept)
	Host   string      // the server's host, as its address names it ("" when not known)
	// Line is the answer as one plain line, for a server whose errors Kyro
	// reads closely (Anthropic); "" for the usual reading of the body.
	Line string
	// Retryable: the server's own error type says a new try may work (an
	// overloaded or briefly failing server, a rate limit).
	Retryable bool
	// Final: the server's own error code says no new try can work until
	// something on the account changes (a monthly usage limit reached),
	// whatever its status and headers say.
	Final bool
}

func (e *APIError) Error() string {
	if line := e.signInLine(); line != "" {
		return line
	}
	if code, _, msg := e.parts(); strings.HasPrefix(code, "cloud_") && msg != "" {
		return msg // Kyro Cloud's own words, plain and starting "Kyro Cloud"
	}
	if e.Quota() {
		return e.Message() // a weekly limit is news, not a failure
	}
	if e.Line != "" {
		return e.Line
	}
	if e.EngineDown() {
		return "The Kyro engine is down. Try again once it is back."
	}
	if line := e.gatewayLine(true); line != "" {
		return line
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
	return fmt.Sprintf("HTTP %d: %s", e.Status, cutRunes(b, 300))
}

// gatewayWords say what a proxy's or a tunnel's error page means, by its
// code: the server behind it, not the proxy, is what failed.
var gatewayWords = map[int]string{
	502: "the server behind it gave a bad answer",
	503: "the server is unavailable",
	504: "the server behind it did not answer in time",
	530: "the tunnel to the server is down",
}

// gatewayMeaning is what an error page from a proxy or a tunnel (502,
// 503, 504, 520 to 530 with an HTML body) means ("" for any other answer:
// a short JSON or plain-text body is said as it is).
func (e *APIError) gatewayMeaning() string {
	words, ok := gatewayWords[e.Status]
	if !ok && e.Status >= 520 && e.Status <= 530 {
		words, ok = "the connection to the server behind it failed", true
	}
	if !ok || !htmlBody(e.Body, e.Header) {
		return ""
	}
	return words
}

// gatewayLine is such a page as one plain line, with the host when withHost
// is set and the host is known; a line that names the host already, as the
// retry notice does, leaves it out.
func (e *APIError) gatewayLine(withHost bool) string {
	words := e.gatewayMeaning()
	switch {
	case words == "":
		return ""
	case !withHost || e.Host == "":
		return fmt.Sprintf("HTTP %d: %s", e.Status, words)
	}
	return fmt.Sprintf("HTTP %d from %s: %s", e.Status, e.Host, words)
}

// htmlBody reports an answer that is a web page: its type says so, or it
// starts as one.
func htmlBody(body string, h http.Header) bool {
	if strings.Contains(strings.ToLower(h.Get("Content-Type")), "text/html") {
		return true
	}
	b := strings.ToLower(strings.TrimSpace(body))
	return strings.HasPrefix(b, "<!doctype html") || strings.HasPrefix(b, "<html") || strings.HasPrefix(b, "<head") ||
		strings.HasPrefix(b, "<") && strings.Contains(b, "</html>")
}

// newReq is a request to the server at path, with Kyro's User-Agent and the
// key.
func (c *Client) newReq(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("x-api-key", c.APIKey)
	}
	withTurnHeaders(req) // a program's headers for the turn (kyro --rpc), when it gave some
	return req, nil
}

// wireReq is a chat request in the OpenAI format. It never carries
// parallel_tool_calls (a server that honours false gives one call a reply)
// nor a grammar or response_format of Kyro's own beside the tools.
type wireReq struct {
	Model         string         `json:"model"`
	Messages      []Message      `json:"messages"`
	Tools         []ToolDef      `json:"tools,omitempty"`
	ToolChoice    string         `json:"tool_choice,omitempty"`
	Stream        bool           `json:"stream"`
	StreamOptions map[string]any `json:"stream_options,omitempty"`
	MaxTokens     int            `json:"max_tokens,omitempty"`
	MaxCompletion int            `json:"max_completion_tokens,omitempty"`
	Effort        string         `json:"reasoning_effort,omitempty"`
	Temperature   *float64       `json:"temperature,omitempty"`
	TopP          *float64       `json:"top_p,omitempty"`
	TopK          *int           `json:"top_k,omitempty"`
	MinP          *float64       `json:"min_p,omitempty"`
}

type wireChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content          *string `json:"content"`
			ReasoningContent *string `json:"reasoning_content"`
			Reasoning        *string `json:"reasoning"`
			// Refusal is the model declining, in its words (OpenAI's
			// refusal field): never the reply.
			Refusal   *string `json:"refusal"`
			ToolCalls []struct {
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
		Code    any    `json:"code"`
		Type    string `json:"type"`
	} `json:"error"`
}

// Complete is a non-streaming convenience wrapper (used for summaries).
func (c *Client) Complete(ctx context.Context, r Request) (*Result, error) {
	return c.Stream(ctx, r, nil)
}

// Models lists the server's models with whatever details it reports.
func (c *Client) Models(ctx context.Context) ([]ModelInfo, error) {
	if c.Kind == KindAnthropic {
		return c.antModels(ctx)
	}
	req, err := c.newReq(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	// The live figures of an answer that comes while the list is on its way
	// are newer than the list's own.
	sent := gateFor(c.BaseURL).answersSeen()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &ConnError{URL: c.BaseURL, Err: err}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return nil, &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("unexpected /models answer: %w", err)
	}
	var out []ModelInfo
	llama, console := false, false
	for _, d := range list.Data {
		out = append(out, parseModel(d))
		llama = llama || llamaRow(d)
		console = console || consoleCardRow(d)
	}
	// llama.cpp reports the live window and its slots in /props, not
	// /models.
	c.planFromProps(ctx, out, llama)
	c.noteLiveSince(resp.Header, false, sent) // the list is being read now: nothing to check its figures against
	c.remember(out)
	c.list.mu.Lock()
	c.list.console = console
	c.list.mu.Unlock()
	gateFor(c.BaseURL).setPlans(out, sent)
	return out, nil
}

func parseModel(d map[string]any) ModelInfo {
	m := ModelInfo{}
	m.ID, _ = d["id"].(string)
	m.OwnedBy, _ = d["owned_by"].(string)
	m.Mode, _ = d["mode"].(string)
	if caps, ok := d["capabilities"].(map[string]any); ok {
		if cc, ok := caps["completion_chat"].(bool); ok && !cc {
			m.noChat = true
		}
	}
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
	// Levels the row lists itself; capabilities.effort counts only without
	// them, as Kyro's console fills it with every level whatever the model
	// takes.
	efforts, capEfforts := map[string]bool{}, map[string]bool{}
	switch caps := d["capabilities"].(type) {
	case []any:
		for _, x := range caps {
			switch s, _ := x.(string); s {
			case "vision":
				m.Vision = true
			case "tools":
				m.ToolsNative = true
			case "reasoning":
				m.Reasons = true
			}
		}
	case map[string]any:
		if yes(caps["vision"]) {
			m.Vision = true
		}
		if yes(caps["tools"]) {
			m.ToolsNative = true
		}
		if yes(caps["reasoning"]) {
			m.Reasons = true
		}
		if e, ok := caps["effort"].(map[string]any); ok {
			for k, v := range e {
				if lv, ok := v.(map[string]any); ok && yes(lv["supported"]) {
					capEfforts[k] = true
				}
			}
		}
	}
	if yes(d["supports_reasoning"]) || yes(d["reasoning"]) {
		m.Reasons = true
	}
	if yes(d["supports_vision"]) {
		m.Vision = true
	}
	if t, ok := d["tools"].(map[string]any); ok {
		m.ToolsNative, _ = t["available"].(bool)
	} else if yes(d["supports_function_calling"]) || yes(d["tool_call"]) {
		m.ToolsNative = true
	}
	m.Controls = parseControls(d["controls"])
	var topFirst []string // reasoning.supported_efforts: the model's own levels, top level first
	reasonDefault := ""   // reasoning.default
	if r, ok := d["reasoning"].(map[string]any); ok {
		if inContent, ok := r["in_content"].(bool); ok {
			m.ReasoningSeparate = !inContent
		}
		if em, ok := r["effort_mapping"].(map[string]any); ok {
			for k := range em {
				efforts[k] = true
			}
		}
		list, _ := r["supported_efforts"].([]any)
		for _, l := range effortList(list) {
			if l != "off" && !slices.Contains(topFirst, l) {
				topFirst = append(topFirst, l)
			}
		}
		reasonDefault, _ = r["default"].(string)
		if reasonDefault == "" {
			reasonDefault, _ = r["default_effort"].(string)
		}
	}
	// lists of levels: [{"effort": "low"}], [{"level": "off", "value": "none"}] or ["low", …]
	for _, key := range []string{"supported_reasoning_levels", "reasoning_levels", "reasoning_efforts", "supported_reasoning_efforts"} {
		list, _ := d[key].([]any)
		for _, l := range effortList(list) {
			efforts[l] = true
		}
	}
	// The level the server uses when none is sent, where the row says it.
	byEffort, _ := d["default_reasoning_effort"].(string)
	byLevel, _ := d["default_reasoning_level"].(string)
	byControl, _ := m.Controls["reasoning"].Default.(string)
	m.DefaultEffort = cmp.Or(byEffort, byLevel, byControl, reasonDefault)
	if len(efforts) == 0 {
		// A select control for reasoning_effort offers the model's levels.
		for _, c := range m.Controls {
			if c.Type == ControlSelect && c.Field == "reasoning_effort" {
				for _, o := range c.Options {
					efforts[o] = true
				}
			}
		}
	}
	if len(efforts) == 0 {
		efforts = capEfforts
	}
	delete(efforts, "off") // "off" is a label; the value sent is "none"
	if len(topFirst) > 0 {
		// The model's own list says its levels and their order: it alone
		// counts, least first as Kyro keeps them.
		m.Reasons = true
		for i := len(topFirst) - 1; i >= 0; i-- {
			m.EffortLevels = append(m.EffortLevels, topFirst[i])
		}
	} else {
		for k := range efforts {
			m.EffortLevels = append(m.EffortLevels, k)
		}
		SortEfforts(m.EffortLevels)
	}
	if l, ok := d["loaded"].(bool); ok {
		m.LoadReported, m.Loaded = true, l
	} else if st, ok := d["status"].(map[string]any); ok {
		// llama.cpp's router and Kyro's engine: status.value is loaded,
		// loading or unloaded, and naming one not loaded loads it.
		if v, _ := st["value"].(string); v != "" {
			m.LoadReported, m.Loaded = true, v == "loaded"
		}
	}
	consoleCard(&m, d)
	m.Description = readDescription(d)
	m.Parallel, m.Live = parseParallel(d["parallel"]), parseLive(d["parallel_live"])
	if consoleCardRow(d) {
		m.Parallel = consolePlan(m.Parallel, d) // what a console's card leaves out
	}
	guaranteed(m.Parallel, d)
	if m.Parallel != nil && m.Parallel.ContextPerChat > 0 {
		m.Context = m.Parallel.ContextPerChat // each chat's own hard window
	}
	return m
}

// effortList reads a list of reasoning levels: ["low", …], [{"effort":
// "low"}] or [{"level": "off", "value": "none"}], in its order.
func effortList(list []any) []string {
	var out []string
	for _, x := range list {
		switch v := x.(type) {
		case string:
			if v != "" {
				out = append(out, v)
			}
		case map[string]any:
			for _, f := range []string{"effort", "value", "level"} {
				if s, _ := v[f].(string); s != "" {
					out = append(out, s)
					break
				}
			}
		}
	}
	return out
}

// parseControls reads a /models row's "controls": {"name": {"type":
// "toggle", "field": "...", "default": true, "available": true,
// "description": "...", "options": [...]}}. A control with no field, or of
// a type Kyro does not know, is left out.
func parseControls(v any) map[string]Control {
	raw, _ := v.(map[string]any)
	var out map[string]Control
	for name, x := range raw {
		d, _ := x.(map[string]any)
		c := Control{}
		c.Type, _ = d["type"].(string)
		c.Field, _ = d["field"].(string)
		c.Available, _ = d["available"].(bool)
		c.Description, _ = d["description"].(string)
		c.NeedsThinking, _ = d["needs_thinking"].(bool)
		switch def := d["default"].(type) {
		case bool:
			if c.Type == ControlToggle {
				c.Default = def
			}
		case string:
			if c.Type == ControlSelect {
				c.Default = def
			}
		}
		opts, _ := d["options"].([]any)
		for _, o := range opts {
			switch v := o.(type) {
			case string:
				c.Options = append(c.Options, v)
			case map[string]any:
				for _, f := range []string{"value", "effort", "level", "id"} {
					if s, _ := v[f].(string); s != "" {
						c.Options = append(c.Options, s)
						break
					}
				}
			}
		}
		if c.Field == "" || c.Type != ControlToggle && c.Type != ControlSelect {
			continue
		}
		if out == nil {
			out = map[string]Control{}
		}
		out[name] = c
	}
	return out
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

// Ping measures how long /models takes to answer.
func (c *Client) Ping(ctx context.Context) (time.Duration, error) {
	if c.Kind == KindAnthropic {
		return c.antPing(ctx)
	}
	start := time.Now()
	req, err := c.newReq(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode/100 != 2 {
		// The answer is kept, so a proxy's error page reads as one line.
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return 0, &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return time.Since(start), nil
}
