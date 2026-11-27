package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer is a minimal Streamable HTTP MCP endpoint.
type fakeServer struct {
	t        *testing.T
	sse      bool   // answer requests as event streams
	version  string // protocolVersion answered on initialize
	status   int    // when set, every POST gets this status
	expireAt int    // when > 0, the n-th tools/call gets 404 once (session expired)

	mu       sync.Mutex
	sessions int
	calls    int
	log      []seen
	deleted  []string
	answers  []string // bodies of client replies to server requests
}

type seen struct {
	method, session, protocol, accept, contentType, apiKey string
}

func (f *fakeServer) handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		f.deleted = append(f.deleted, r.Header.Get("Mcp-Session-Id"))
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	if f.status != 0 {
		http.Error(w, `{"error":"nope"}`, f.status)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		f.t.Errorf("bad request body %q: %v", body, err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.log = append(f.log, seen{
		method:      msg.Method,
		session:     r.Header.Get("Mcp-Session-Id"),
		protocol:    r.Header.Get("MCP-Protocol-Version"),
		accept:      r.Header.Get("Accept"),
		contentType: r.Header.Get("Content-Type"),
		apiKey:      r.Header.Get("x-api-key"),
	})
	f.mu.Unlock()

	if msg.Method == "" { // a reply from the client to one of our requests
		f.mu.Lock()
		f.answers = append(f.answers, string(body))
		f.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if strings.HasPrefix(msg.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	var result any
	var rpcErr map[string]any
	switch msg.Method {
	case "initialize":
		f.mu.Lock()
		f.sessions++
		sid := fmt.Sprintf("sess-%d", f.sessions)
		f.mu.Unlock()
		w.Header().Set("Mcp-Session-Id", sid)
		v := f.version
		if v == "" {
			v = ProtocolVersion
		}
		result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "fake"}}
	case "tools/list":
		var p struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		switch p.Cursor {
		case "":
			result = map[string]any{"tools": []any{
				map[string]any{"name": "echo", "description": "Echo back", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}},
				map[string]any{"name": "fail", "description": "Always fails"},
			}, "nextCursor": "page2"}
		case "page2":
			result = map[string]any{"tools": []any{map[string]any{"name": "picture", "description": "Returns an image"}}}
		default:
			rpcErr = map[string]any{"code": -32602, "message": "bad cursor"}
		}
	case "tools/call":
		f.mu.Lock()
		f.calls++
		n := f.calls
		f.mu.Unlock()
		if f.expireAt > 0 && n == f.expireAt {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		switch p.Name {
		case "echo":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": fmt.Sprint(p.Arguments["text"])}}}
		case "fail":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "it broke"}}, "isError": true}
		case "picture":
			result = map[string]any{"content": []any{
				map[string]any{"type": "image", "data": "aGVsbG8=", "mimeType": "image/png"},
				map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///a.txt", "mimeType": "text/plain", "text": "embedded"}},
			}}
		case "structured":
			result = map[string]any{"content": []any{}, "structuredContent": map[string]any{"answer": 42}}
		default:
			rpcErr = map[string]any{"code": -32602, "message": "unknown tool: " + p.Name}
		}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "method not found"}
	}

	reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		reply["error"] = rpcErr
	} else {
		reply["result"] = result
	}
	out, _ := json.Marshal(reply)

	if !f.sse {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	// A comment, a progress notification, a server ping request and a reply
	// to another id come first; the client must skip or answer them.
	fmt.Fprint(w, ": keep-alive\n\n")
	fmt.Fprint(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":1}}\n\n")
	fmt.Fprint(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"srv-1\",\"method\":\"ping\"}\n\n")
	fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":999999,\"result\":{}}\n\n")
	if fl != nil {
		fl.Flush()
	}
	// The real reply, split over two data lines (joined with a newline,
	// which is still valid JSON), with CRLF line endings.
	s := string(out)
	half := strings.Index(s, ",")
	fmt.Fprintf(w, "event: message\r\ndata: %s\r\ndata: %s\r\n\r\n", s[:half+1], s[half+1:])
}

func newFake(t *testing.T, f *fakeServer) (*Client, *httptest.Server) {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return NewHTTP(srv.URL, map[string]string{"x-api-key": "k1"}, srv.Client()), srv
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestJSONResponses(t *testing.T) {
	f := &fakeServer{}
	c, _ := newFake(t, f)

	if err := c.Initialize(ctx(t)); err != nil {
		t.Fatal(err)
	}
	tools, err := c.ListTools(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools {
		names = append(names, tl.Name)
	}
	if got := strings.Join(names, ","); got != "echo,fail,picture" {
		t.Fatalf("tools across pages = %q", got)
	}
	if tools[0].InputSchema["type"] != "object" || tools[0].Description != "Echo back" {
		t.Fatalf("schema not decoded: %+v", tools[0])
	}

	res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) != 1 || res.Content[0].Type != "text" || res.Content[0].Text != "hello" {
		t.Fatalf("echo result = %+v", res)
	}

	res, err = c.CallTool(ctx(t), "fail", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || res.Content[0].Text != "it broke" {
		t.Fatalf("fail result = %+v", res)
	}

	res, err = c.CallTool(ctx(t), "picture", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Content[0].Data != "aGVsbG8=" || res.Content[0].MimeType != "image/png" {
		t.Fatalf("image content = %+v", res.Content[0])
	}
	if res.Content[1].Text != "embedded" || res.Content[1].MimeType != "text/plain" {
		t.Fatalf("resource content = %+v", res.Content[1])
	}

	res, err = c.CallTool(ctx(t), "structured", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != `{"answer":42}` {
		t.Fatalf("structured content = %+v", res.Content)
	}
}

func TestSSEResponses(t *testing.T) {
	f := &fakeServer{sse: true}
	c, _ := newFake(t, f)

	tools, err := c.ListTools(ctx(t)) // lazy initialize over SSE too
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 3 {
		t.Fatalf("got %d tools", len(tools))
	}
	res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "over sse"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Content[0].Text != "over sse" {
		t.Fatalf("result = %+v", res)
	}
	_, err = c.CallTool(ctx(t), "nosuch", nil)
	var re *RPCError
	if !errors.As(err, &re) || re.Code != -32602 {
		t.Fatalf("want RPCError -32602 over SSE, got %v", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.answers) == 0 || !strings.Contains(f.answers[0], `"id":"srv-1"`) || !strings.Contains(f.answers[0], `"result":{}`) {
		t.Fatalf("server ping not answered: %q", f.answers)
	}
}

func TestSessionAndHeaders(t *testing.T) {
	f := &fakeServer{version: "2025-03-26"} // an older version must be accepted as is
	c, _ := newFake(t, f)

	if _, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListTools(ctx(t)); err != nil {
		t.Fatal(err)
	}

	f.mu.Lock()
	log := append([]seen(nil), f.log...)
	f.mu.Unlock()

	if log[0].method != "initialize" || log[0].session != "" || log[0].protocol != "" {
		t.Fatalf("initialize must carry no session or version: %+v", log[0])
	}
	if log[1].method != "notifications/initialized" {
		t.Fatalf("second message = %q", log[1].method)
	}
	for i, s := range log {
		if s.accept != "application/json, text/event-stream" || s.contentType != "application/json" || s.apiKey != "k1" {
			t.Fatalf("request %d headers: %+v", i, s)
		}
		if i == 0 {
			continue
		}
		if s.session != "sess-1" || s.protocol != "2025-03-26" {
			t.Fatalf("request %d (%s) session=%q protocol=%q", i, s.method, s.session, s.protocol)
		}
	}

	// Initialize again is a no-op.
	if err := c.Initialize(ctx(t)); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	sessions := f.sessions
	f.mu.Unlock()
	if sessions != 1 {
		t.Fatalf("initialize ran %d times", sessions)
	}

	if err := c.Close(ctx(t)); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	deleted := append([]string(nil), f.deleted...)
	f.mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "sess-1" {
		t.Fatalf("DELETE sessions = %q", deleted)
	}
	// A closed client opens no new session.
	if _, err := c.CallTool(ctx(t), "echo", nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("a call after Close: %v, want ErrClosed", err)
	}
	f.mu.Lock()
	sessions = f.sessions
	f.mu.Unlock()
	if sessions != 1 {
		t.Fatalf("a call after Close started session %d", sessions)
	}
}

func TestExpiredSessionStartsAgain(t *testing.T) {
	f := &fakeServer{expireAt: 2}
	c, _ := newFake(t, f)
	for i := range 3 {
		res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": i})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if res.Content[0].Text != fmt.Sprint(i) {
			t.Fatalf("call %d result %+v", i, res)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sessions != 2 {
		t.Fatalf("sessions = %d, want 2 (one restart)", f.sessions)
	}
	last := f.log[len(f.log)-1]
	if last.session != "sess-2" {
		t.Fatalf("after restart the session is %q", last.session)
	}
}

func TestJSONRPCError(t *testing.T) {
	f := &fakeServer{}
	c, _ := newFake(t, f)
	_, err := c.CallTool(ctx(t), "nosuch", nil)
	var re *RPCError
	if !errors.As(err, &re) {
		t.Fatalf("want *RPCError, got %T %v", err, err)
	}
	if re.Code != -32602 || !strings.Contains(re.Message, "unknown tool") {
		t.Fatalf("error = %+v", re)
	}
	if !strings.Contains(err.Error(), "-32602") {
		t.Fatalf("message lacks the code: %v", err)
	}
}

func TestHTTPErrors(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
		f := &fakeServer{status: status}
		c, _ := newFake(t, f)
		_, err := c.ListTools(ctx(t))
		var he *HTTPError
		if !errors.As(err, &he) {
			t.Fatalf("status %d: want *HTTPError, got %T %v", status, err, err)
		}
		if he.Status != status || !strings.Contains(he.Body, "nope") {
			t.Fatalf("status %d: got %+v", status, he)
		}
	}
}

func TestStreamWithoutReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\n")
	}))
	defer srv.Close()
	c := NewHTTP(srv.URL, nil, nil)
	err := c.Initialize(ctx(t))
	if err == nil || !strings.Contains(err.Error(), "ended before the reply") {
		t.Fatalf("want stream-ended error, got %v", err)
	}
}

func TestContextTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	c := NewHTTP(srv.URL, nil, nil)
	cx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := c.Initialize(cx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
}

func TestConcurrentCalls(t *testing.T) {
	f := &fakeServer{sse: true}
	c, _ := newFake(t, f)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": i})
			if err != nil {
				errs <- err
				return
			}
			if res.Content[0].Text != fmt.Sprint(i) {
				errs <- fmt.Errorf("call %d got %q", i, res.Content[0].Text)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sessions != 1 {
		t.Fatalf("concurrent first use ran initialize %d times", f.sessions)
	}
}
