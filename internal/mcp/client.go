// Package mcp is a small client for the Model Context Protocol over the
// Streamable HTTP and stdio transports. It covers what an agent needs from a
// tool server: initialize, tools/list (with pagination) and tools/call.
//
// Over HTTP every request is a JSON-RPC 2.0 POST to one endpoint. The server answers
// with either a JSON body or a text/event-stream whose data lines carry
// JSON-RPC messages; the client reads until the reply with the matching id
// arrives. The Mcp-Session-Id header given on initialize is sent back on every
// later request, together with the negotiated MCP-Protocol-Version.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// ProtocolVersion is the MCP revision the client asks for. Whatever version
// the server answers with is accepted and sent back on later requests.
const ProtocolVersion = "2025-06-18"

const (
	clientName    = "kyro-harness"
	clientVersion = "1"

	maxResponseBody = 32 << 20 // cap on one response (JSON or event stream)
	maxErrorBody    = 4 << 10  // how much of a failed response is kept in HTTPError
	maxPages        = 100      // tools/list pages before giving up on a cursor loop
)

// Client talks to one MCP server over Streamable HTTP or stdio. It is safe
// for concurrent use. Timeouts and cancellation come from the contexts passed
// to its methods.
type Client struct {
	stdio *stdioTransport // set for a child-process server; the HTTP fields are then unused

	endpoint string
	headers  map[string]string
	hc       *http.Client

	initMu sync.Mutex // serialises Initialize so only one handshake runs

	mu          sync.Mutex
	sessionID   string
	protocol    string // negotiated version, sent as MCP-Protocol-Version
	nextID      int64
	initialized bool
	closed      bool // Close ran: no request is sent and no process started again
}

// ErrClosed is returned by every call made after Close.
var ErrClosed = errors.New("mcp: the server was stopped")

// Tool is one entry of tools/list.
type Tool struct {
	Name        string           `json:"name"`
	Title       string           `json:"title,omitempty"`
	Description string           `json:"description,omitempty"`
	InputSchema map[string]any   `json:"inputSchema,omitempty"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

// ToolAnnotations are the server's hints about what a tool does. A nil hint
// means the server did not say.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// ReadOnly reports whether the server marks the tool as only reading.
func (t Tool) ReadOnly() bool {
	return t.Annotations != nil && t.Annotations.ReadOnlyHint != nil && *t.Annotations.ReadOnlyHint
}

// Destructive reports whether the server marks the tool as able to delete or
// overwrite. As in the protocol, it only counts for tools that are not
// read-only.
func (t Tool) Destructive() bool {
	return !t.ReadOnly() && t.Annotations != nil && t.Annotations.DestructiveHint != nil && *t.Annotations.DestructiveHint
}

// Content is one content item of a tool result. Text items fill Text; image
// and audio items fill Data (base64) and MimeType. Embedded text resources
// are flattened into Text, resource links into Text as their URI.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

// CallResult is the result of tools/call. IsError reports a failure the tool
// itself described in Content (as opposed to a protocol or transport error).
type CallResult struct {
	Content []Content
	IsError bool
}

// HTTPError is returned when the server answers with a non-2xx status, so
// callers can tell, for example, 401/403 (needs credentials) from 429 (rate
// limited).
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	msg := fmt.Sprintf("mcp: HTTP %d", e.Status)
	if t := http.StatusText(e.Status); t != "" {
		msg += " " + t
	}
	if b := strings.TrimSpace(e.Body); b != "" {
		if len(b) > 300 {
			b = b[:300] + "..."
		}
		msg += ": " + b
	}
	return msg
}

// RPCError is a JSON-RPC error object returned by the server.
type RPCError struct {
	Code    int
	Message string
	Data    json.RawMessage
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("mcp: JSON-RPC error %d: %s", e.Code, e.Message)
}

// NewHTTP returns a client for the Streamable HTTP endpoint. headers are sent
// on every request (for example an API key); hc may be nil for a default
// client.
func NewHTTP(endpoint string, headers map[string]string, hc *http.Client) *Client {
	h := make(map[string]string, len(headers))
	for k, v := range headers {
		h[k] = v
	}
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{endpoint: endpoint, headers: h, hc: hc}
}

// Initialize performs the initialize handshake followed by the
// notifications/initialized notification. It does nothing once the client is
// initialized; ListTools and CallTool call it on first use.
func (c *Client) Initialize(ctx context.Context) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.initialized {
		c.mu.Unlock()
		return nil
	}
	// A fresh handshake must not carry a stale session.
	c.sessionID, c.protocol = "", ""
	c.mu.Unlock()

	params := map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": clientName, "version": clientVersion},
	}
	raw, err := c.roundTrip(ctx, "initialize", params)
	if err != nil {
		return err
	}
	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("mcp: initialize: unreadable result: %w", err)
	}
	c.mu.Lock()
	c.protocol = res.ProtocolVersion
	if c.protocol == "" {
		c.protocol = ProtocolVersion
	}
	c.mu.Unlock()

	if err := c.notify(ctx, "notifications/initialized", nil); err != nil {
		return err
	}
	c.mu.Lock()
	c.initialized = true
	c.mu.Unlock()
	return nil
}

// ListTools returns every tool the server offers, following nextCursor.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	var tools []Tool
	cursor := ""
	seen := map[string]bool{}
	for range maxPages {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.call(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var res struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, fmt.Errorf("mcp: tools/list: unreadable result: %w", err)
		}
		tools = append(tools, res.Tools...)
		if res.NextCursor == "" || seen[res.NextCursor] {
			break
		}
		seen[res.NextCursor] = true
		cursor = res.NextCursor
	}
	return tools, nil
}

// CallTool calls the named tool with args.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (*CallResult, error) {
	return c.CallToolMeta(ctx, name, args, nil)
}

// CallToolMeta is CallTool with the request's _meta (nil for none), such
// as the id of the model's call it answers.
func (c *Client) CallToolMeta(ctx context.Context, name string, args map[string]any, meta map[string]any) (*CallResult, error) {
	if args == nil {
		args = map[string]any{}
	}
	params := map[string]any{"name": name, "arguments": args}
	if len(meta) > 0 {
		params["_meta"] = meta
	}
	raw, err := c.call(ctx, "tools/call", params)
	if err != nil {
		return nil, err
	}
	var res struct {
		Content           []rawContent    `json:"content"`
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("mcp: tools/call %s: unreadable result: %w", name, err)
	}
	out := &CallResult{IsError: res.IsError}
	for _, rc := range res.Content {
		out.Content = append(out.Content, rc.flatten())
	}
	if len(out.Content) == 0 {
		if s := bytes.TrimSpace(res.StructuredContent); len(s) > 0 && !bytes.Equal(s, []byte("null")) {
			out.Content = append(out.Content, Content{Type: "text", Text: string(s), MimeType: "application/json"})
		}
	}
	return out, nil
}

// Close ends the session with a DELETE when the server gave a session id,
// or stops the child process of a stdio server. Errors are ignored. The
// client cannot be used again: later calls return ErrClosed and never start
// a new session or process.
func (c *Client) Close(ctx context.Context) error {
	c.mu.Lock()
	sid, proto := c.sessionID, c.protocol
	c.sessionID, c.protocol, c.initialized, c.closed = "", "", false, true
	c.mu.Unlock()
	if c.stdio != nil {
		c.stdio.close()
		return nil
	}
	if sid == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return nil
	}
	c.setHeaders(req, sid, proto)
	if resp, err := c.hc.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
	}
	return nil
}

// call runs a request after making sure the session is initialized. When the
// server answers 404 to a request that carried a session id, the session has
// expired: the client starts a new one and retries once. A stdio server whose
// process stopped before the request is started again and the request sent
// once more; a request the server stopped on is not repeated.
func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err := c.Initialize(ctx); err != nil {
		return nil, err
	}
	if c.stdio != nil {
		raw, err := c.roundTrip(ctx, method, params)
		if err == nil || !errors.Is(err, errNotRunning) || ctx.Err() != nil {
			return raw, err
		}
		c.mu.Lock()
		c.initialized = false
		c.mu.Unlock()
		if err := c.Initialize(ctx); err != nil {
			return nil, err
		}
		return c.roundTrip(ctx, method, params)
	}
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()

	raw, err := c.roundTrip(ctx, method, params)
	var he *HTTPError
	if err == nil || sid == "" || !errors.As(err, &he) || he.Status != http.StatusNotFound {
		return raw, err
	}
	c.mu.Lock()
	if c.sessionID == sid {
		c.sessionID, c.protocol, c.initialized = "", "", false
	}
	c.mu.Unlock()
	if err := c.Initialize(ctx); err != nil {
		return nil, err
	}
	return c.roundTrip(ctx, method, params)
}

// roundTrip sends one request and waits for its reply.
func (c *Client) roundTrip(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	if c.stdio != nil {
		return c.stdio.request(ctx, method, params)
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	sid, proto := c.sessionID, c.protocol
	c.mu.Unlock()

	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", method, err)
	}
	resp, err := c.post(ctx, body, sid, proto)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", method, err)
	}
	defer resp.Body.Close()

	if method == "initialize" {
		if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
			c.mu.Lock()
			c.sessionID = s
			c.mu.Unlock()
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, readHTTPError(resp)
	}

	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType == "text/event-stream" {
		raw, err := c.readStream(ctx, resp.Body, id)
		if err != nil {
			return nil, fmt.Errorf("mcp: %s: %w", method, err)
		}
		return raw, nil
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: reading response: %w", method, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("mcp: %s: empty response (HTTP %d)", method, resp.StatusCode)
	}
	raw, done, err := c.handlePayload(ctx, data, id)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", method, err)
	}
	if !done {
		return nil, fmt.Errorf("mcp: %s: the response held no reply to request %d", method, id)
	}
	return raw, nil
}

// notify sends a JSON-RPC notification (no id, no reply expected).
func (c *Client) notify(ctx context.Context, method string, params any) error {
	if c.stdio != nil {
		return c.stdio.notify(method, params)
	}
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("mcp: %s: %w", method, err)
	}
	c.mu.Lock()
	sid, proto := c.sessionID, c.protocol
	c.mu.Unlock()
	resp, err := c.post(ctx, body, sid, proto)
	if err != nil {
		return fmt.Errorf("mcp: %s: %w", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return readHTTPError(resp)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
	return nil
}

func (c *Client) post(ctx context.Context, body []byte, sid, proto string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.setHeaders(req, sid, proto)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	return c.hc.Do(req)
}

func (c *Client) setHeaders(req *http.Request, sid, proto string) {
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	if proto != "" {
		req.Header.Set("MCP-Protocol-Version", proto)
	}
}

func readHTTPError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	return &HTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
}

// readStream reads a server-sent event stream until the reply to id arrives.
// Notifications, replies to other ids and non-JSON events are skipped.
func (c *Client) readStream(ctx context.Context, body io.Reader, id int64) (json.RawMessage, error) {
	br := bufio.NewReaderSize(io.LimitReader(body, maxResponseBody), 64<<10)
	var data bytes.Buffer
	hasData := false

	dispatch := func() (json.RawMessage, bool, error) {
		payload := append([]byte(nil), data.Bytes()...)
		data.Reset()
		hasData = false
		return c.handlePayload(ctx, payload, id)
	}

	for {
		line, readErr := br.ReadString('\n')
		if line != "" {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if hasData {
					if raw, done, err := dispatch(); err != nil || done {
						return raw, err
					}
				}
			case strings.HasPrefix(line, ":"):
				// comment / keep-alive
			default:
				field, value := line, ""
				if i := strings.IndexByte(line, ':'); i >= 0 {
					field, value = line[:i], strings.TrimPrefix(line[i+1:], " ")
				}
				if field == "data" {
					if hasData {
						data.WriteByte('\n')
					}
					data.WriteString(value)
					hasData = true
				}
			}
		}
		if readErr != nil {
			if hasData {
				if raw, done, err := dispatch(); err != nil || done {
					return raw, err
				}
			}
			if errors.Is(readErr, io.EOF) {
				return nil, fmt.Errorf("the event stream ended before the reply to request %d", id)
			}
			return nil, fmt.Errorf("reading event stream: %w", readErr)
		}
	}
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	} `json:"error,omitempty"`
}

// handlePayload looks for the reply to id in one JSON-RPC message or batch.
// done is false when the payload held only other messages. Requests from the
// server (a method with an id) get a best-effort answer so it does not wait.
func (c *Client) handlePayload(ctx context.Context, payload []byte, id int64) (json.RawMessage, bool, error) {
	payload = bytes.TrimSpace(payload)
	if len(payload) == 0 {
		return nil, false, nil
	}
	var msgs []rpcMessage
	if payload[0] == '[' {
		if err := json.Unmarshal(payload, &msgs); err != nil {
			return nil, false, nil
		}
	} else {
		var m rpcMessage
		if err := json.Unmarshal(payload, &m); err != nil {
			return nil, false, nil
		}
		msgs = []rpcMessage{m}
	}
	for _, m := range msgs {
		if m.Method != "" {
			if len(m.ID) > 0 && string(m.ID) != "null" {
				c.answerServerRequest(ctx, m)
			}
			continue
		}
		if !idMatches(m.ID, id) {
			continue
		}
		if m.Error != nil {
			return nil, true, &RPCError{Code: m.Error.Code, Message: m.Error.Message, Data: m.Error.Data}
		}
		if len(m.Result) == 0 {
			return json.RawMessage("null"), true, nil
		}
		return m.Result, true, nil
	}
	return nil, false, nil
}

// answerServerRequest replies to a request the server sent on a stream:
// ping gets an empty result, anything else "method not found".
func (c *Client) answerServerRequest(ctx context.Context, m rpcMessage) {
	reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	if m.Method == "ping" {
		reply["result"] = map[string]any{}
	} else {
		reply["error"] = map[string]any{"code": -32601, "message": "method not supported by this client: " + m.Method}
	}
	body, err := json.Marshal(reply)
	if err != nil {
		return
	}
	c.mu.Lock()
	sid, proto := c.sessionID, c.protocol
	c.mu.Unlock()
	if resp, err := c.post(ctx, body, sid, proto); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
	}
}

func idMatches(raw json.RawMessage, id int64) bool {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	return s != "" && s == strconv.FormatInt(id, 10)
}

// rawContent is the wire form of a content item, including embedded
// resources and resource links.
type rawContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
	URI      string `json:"uri"`
	Resource *struct {
		URI      string `json:"uri"`
		MimeType string `json:"mimeType"`
		Text     string `json:"text"`
		Blob     string `json:"blob"`
	} `json:"resource"`
}

func (rc rawContent) flatten() Content {
	out := Content{Type: rc.Type, Text: rc.Text, MimeType: rc.MimeType, Data: rc.Data}
	switch rc.Type {
	case "resource":
		if rc.Resource != nil {
			out.Text, out.Data = rc.Resource.Text, rc.Resource.Blob
			if rc.Resource.MimeType != "" {
				out.MimeType = rc.Resource.MimeType
			}
		}
	case "resource_link":
		if out.Text == "" {
			out.Text = rc.URI
		}
	}
	return out
}
