// Package fakemodel is a scripted model server for Kyro Desktop's tests: an
// OpenAI-compatible API (/v1/models, /v1/chat/completions, streamed or not)
// and Anthropic's Messages API (/v1/messages), playing turns from a script
// (plain text, reasoning, tool calls of any tool, waits, errors, drops,
// hangs, long outputs) and recording every request for the tests to read.
// It listens on 127.0.0.1 only, never on a reserved port, and holds no key.
//
// Control endpoints, for tests that drive it from outside the process
// (the E2E specs): GET /_fake/requests (?since=N), DELETE /_fake/requests,
// GET and PUT /_fake/script, POST /_fake/reset, GET /_fake/health.
package fakemodel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ReservedPorts are never listened on (the owner's own servers use them).
var ReservedPorts = map[int]bool{8080: true, 8090: true, 8091: true, 8092: true, 8888: true, 18080: true}

// Options configure a server.
type Options struct {
	// Addr is where to listen: "127.0.0.1:0" (default) takes a free port.
	Addr string
	// Script is what it plays (nil: an empty script, every request "OK.").
	Script *Script
	// KeepBodies keeps each request's whole body in its record.
	KeepBodies bool
	// MaxRequests is how many records are kept (0: 5,000), oldest dropped.
	MaxRequests int
	// Log, when set, gets one line per request.
	Log io.Writer
}

// Server is a running fake model server.
type Server struct {
	opts Options
	ln   net.Listener
	srv  *http.Server
	done chan struct{}

	mu     sync.Mutex
	script *Script
	used   []int // answers given, by turn
	reqs   []Request
	n      int
	// re caches compiled patterns.
	re map[string]*regexp.Regexp
}

// Start starts a server.
func Start(o Options) (*Server, error) {
	if o.Addr == "" {
		o.Addr = "127.0.0.1:0"
	}
	if o.MaxRequests <= 0 {
		o.MaxRequests = 5000
	}
	host, port, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return nil, err
	}
	if p, _ := strconv.Atoi(port); ReservedPorts[p] {
		return nil, fmt.Errorf("port %d is reserved: take another (127.0.0.1:0 picks a free one)", p)
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return nil, fmt.Errorf("the fake server listens on this computer only (127.0.0.1), not %q", host)
	}
	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return nil, err
	}
	if p := ln.Addr().(*net.TCPAddr).Port; ReservedPorts[p] {
		ln.Close()
		return Start(o) // the system handed out a reserved one: take another
	}
	s := &Server{opts: o, ln: ln, done: make(chan struct{}), re: map[string]*regexp.Regexp{}}
	s.SetScript(o.Script)
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	return s, nil
}

// Addr is host:port.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// URL is the OpenAI-compatible base URL, as a server's base_url in
// settings.json: http://127.0.0.1:<port>/v1.
func (s *Server) URL() string { return "http://" + s.Addr() + "/v1" }

// Close stops the server; streams that hang end.
func (s *Server) Close() error {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.srv.Shutdown(ctx)
	if err != nil {
		s.srv.Close()
	}
	return nil
}

// SetScript replaces the script; every turn's count starts again.
func (s *Server) SetScript(sc *Script) {
	if sc == nil {
		sc = &Script{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = sc
	s.used = make([]int, len(sc.Turns))
}

// Script is the script being played.
func (s *Server) Script() *Script {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.script
}

// Requests are the requests so far, oldest first.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// Chats are the chat requests so far (chat completions and messages), the
// model lists and control calls left out.
func (s *Server) Chats() []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Turn != "" || strings.HasSuffix(r.Path, "/chat/completions") || strings.HasSuffix(r.Path, "/messages") {
			out = append(out, r)
		}
	}
	return out
}

// ClearRequests forgets the requests so far.
func (s *Server) ClearRequests() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = nil
}

// Reset forgets the requests and starts every turn's count again.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = nil
	s.used = make([]int, len(s.script.Turns))
}

// WaitRequests waits until n chat requests came (or the time is up).
func (s *Server) WaitRequests(n int, within time.Duration) []Request {
	end := time.Now().Add(within)
	for {
		c := s.Chats()
		if len(c) >= n || time.Now().After(end) {
			return c
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// record adds a request's record and returns its number.
func (s *Server) record(r Request) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	r.N = s.n
	s.reqs = append(s.reqs, r)
	if over := len(s.reqs) - s.opts.MaxRequests; over > 0 {
		s.reqs = append([]Request(nil), s.reqs[over:]...)
	}
	return r.N
}

// update changes a record already kept.
func (s *Server) update(n int, f func(*Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.reqs) - 1; i >= 0; i-- {
		if s.reqs[i].N == n {
			f(&s.reqs[i])
			if s.opts.Log != nil {
				r := s.reqs[i]
				fmt.Fprintf(s.opts.Log, "%d %s %s model=%s turn=%s status=%d %s\n", r.N, r.Method, r.Path, r.Model, r.Turn, r.Status, r.Outcome)
			}
			return
		}
	}
}

func (s *Server) pattern(p string) *regexp.Regexp {
	if re, ok := s.re[p]; ok {
		return re
	}
	re, err := regexp.Compile(p)
	if err != nil {
		re = regexp.MustCompile(regexp.QuoteMeta(p))
	}
	s.re[p] = re
	return re
}

// pick takes the turn that answers a request: the first whose match holds
// and that has answers left, else the default.
func (s *Server) pick(api string, p parsed) (Turn, Model, Script) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc := *s.script
	m := sc.model(p.model)
	for i, t := range sc.Turns {
		if t.Times > 0 && s.used[i] >= t.Times {
			continue
		}
		if !s.matches(t.Match, api, p) {
			continue
		}
		s.used[i]++
		if t.Name == "" {
			t.Name = "turn" + strconv.Itoa(i+1)
		}
		return t, m, sc
	}
	if sc.Default != nil {
		t := *sc.Default
		t.Name = "default"
		return t, m, sc
	}
	return Turn{Name: "default", Reply: []Step{{Text: "OK."}}}, m, sc
}

func (s *Server) matches(m Match, api string, p parsed) bool {
	re := func(pat, v string) bool { return pat == "" || s.pattern(pat).MatchString(v) }
	switch {
	case m.API != "" && m.API != api,
		m.After != "" && m.After != p.lastRole,
		m.User != "" && (p.lastRole != "user" || !re(m.User, p.user)),
		m.ToolResult != "" && (p.lastRole != "tool" || !re(m.ToolResult, p.toolResult)),
		m.Tool != "" && (p.lastRole != "tool" || m.Tool != p.toolName),
		!re(m.System, p.system),
		m.NotSystem != "" && s.pattern(m.NotSystem).MatchString(p.system),
		!re(m.Any, p.body),
		!re(m.Model, p.model),
		m.Tools != nil && *m.Tools != (len(p.tools) > 0),
		m.Images != nil && *m.Images != (p.imagesLast > 0):
		return false
	}
	return true
}

// ServeHTTP routes a request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/_fake/") {
		s.control(w, r)
		return
	}
	api := "openai"
	if r.Header.Get("anthropic-version") != "" || strings.HasSuffix(path, "/messages") {
		api = "anthropic"
	}
	rec := Request{At: time.Now().UnixMilli(), API: api, Method: r.Method, Path: path, UserAgent: r.UserAgent(),
		HasKey: r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != ""}
	trimmed := strings.TrimPrefix(path, "/v1")
	switch {
	case r.Method == http.MethodGet && trimmed == "/models":
		rec.Status = 200
		n := s.record(rec)
		if api == "anthropic" {
			s.anthropicModels(w)
		} else {
			s.openAIModels(w)
		}
		s.update(n, func(q *Request) { q.Outcome = "done" })
	case r.Method == http.MethodGet && strings.HasPrefix(trimmed, "/models/"):
		id := strings.TrimPrefix(trimmed, "/models/")
		rec.Status = 200
		n := s.record(rec)
		s.oneModel(w, api, id)
		s.update(n, func(q *Request) { q.Outcome = "done" })
	case r.Method == http.MethodPost && trimmed == "/chat/completions":
		s.chat(w, r, rec, "openai")
	case r.Method == http.MethodPost && trimmed == "/messages":
		rec.API = "anthropic"
		s.chat(w, r, rec, "anthropic")
	default:
		rec.Status = 404
		n := s.record(rec)
		writeError(w, api, &Error{Status: 404, Message: "the fake model server has no " + r.Method + " " + path, Type: "not_found"})
		s.update(n, func(q *Request) { q.Outcome = "error" })
	}
}

// chat answers a chat request with the turn that takes it.
func (s *Server) chat(w http.ResponseWriter, r *http.Request, rec Request, api string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
	rec.Size = len(body)
	if s.opts.KeepBodies {
		rec.Body = append(json.RawMessage(nil), body...)
	}
	var p parsed
	if err == nil {
		if api == "anthropic" {
			p, err = anthropicRequest(body)
		} else {
			p, err = openAIRequest(body)
		}
	}
	if err != nil {
		rec.Status = 400
		n := s.record(rec)
		writeError(w, api, &Error{Status: 400, Message: "the request is not JSON: " + err.Error(), Type: "invalid_request_error"})
		s.update(n, func(q *Request) { q.Outcome = "error" })
		return
	}
	rec.Model, rec.Stream, rec.Tools, rec.System, rec.Messages = p.model, p.stream, p.tools, p.system, p.messages
	rec.LastRole, rec.User, rec.Notes, rec.ToolResult, rec.ToolName, rec.ToolResults = p.lastRole, p.user, p.notes, p.toolResult, p.toolName, p.results
	rec.Images, rec.ImagesLast, rec.Effort, rec.MaxTokens = p.images, p.imagesLast, p.effort, p.maxTokens
	t, m, sc := s.pick(api, p)
	rec.Turn = t.Name
	// What the model cannot take is refused as a server would.
	var refuse *Error
	switch {
	case m.RejectTools && len(p.tools) > 0:
		refuse = &Error{Status: 400, Message: "this model does not support tools", Type: "invalid_request_error", Code: "tools_not_supported"}
	case !m.Vision && !m.AcceptImages && p.images > 0:
		refuse = &Error{Status: 400, Message: "image input is not supported by this model", Type: "invalid_request_error", Code: "image_not_supported"}
	}
	if refuse != nil {
		rec.Status = refuse.Status
		n := s.record(rec)
		writeError(w, api, refuse)
		s.update(n, func(q *Request) { q.Outcome = "error" })
		return
	}
	n := s.record(rec)
	pl := &player{s: s, w: w, r: r, api: api, p: p, t: t, m: m, sc: sc, n: n}
	status, outcome := pl.play()
	s.update(n, func(q *Request) { q.Status, q.Outcome = status, outcome })
	if outcome == "dropped" {
		panic(http.ErrAbortHandler) // the connection is cut, not ended
	}
}

// control serves the /_fake/ endpoints.
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch strings.TrimPrefix(r.URL.Path, "/_fake/") {
	case "health":
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "url": s.URL(), "requests": len(s.Requests())})
	case "requests":
		switch r.Method {
		case http.MethodDelete:
			s.ClearRequests()
			w.Write([]byte("{}"))
		default:
			since, _ := strconv.Atoi(r.URL.Query().Get("since"))
			out := []Request{}
			for _, q := range s.Requests() {
				if q.N > since {
					out = append(out, q)
				}
			}
			json.NewEncoder(w).Encode(out)
		}
	case "script":
		switch r.Method {
		case http.MethodPut, http.MethodPost:
			b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
			sc, err := ParseScript(b)
			if err != nil {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			s.SetScript(sc)
			w.Write([]byte("{}"))
		default:
			json.NewEncoder(w).Encode(s.Script())
		}
	case "reset":
		s.Reset()
		w.Write([]byte("{}"))
	default:
		w.WriteHeader(404)
		w.Write([]byte(`{"error":"no such control"}`))
	}
}

// openAIModels lists the script's models as an OpenAI-compatible server
// with the details the engine reads.
func (s *Server) openAIModels(w http.ResponseWriter) {
	var data []map[string]any
	for _, m := range s.Script().models() {
		data = append(data, openAIRow(m))
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

func openAIRow(m Model) map[string]any {
	owner := m.OwnedBy
	if owner == "" {
		owner = "fake"
	}
	row := map[string]any{"id": m.ID, "object": "model", "created": 1767225600, "owned_by": owner}
	var caps []string
	if !m.NoTools {
		caps = append(caps, "tools")
	}
	if m.Vision {
		caps = append(caps, "vision")
		row["input_modalities"] = []string{"text", "image"}
	}
	if m.Reasoning && !m.NoReasoning {
		caps = append(caps, "reasoning")
		row["reasoning"] = map[string]any{"in_content": m.ThinkTags}
	}
	row["capabilities"] = caps
	if m.Context > 0 {
		row["context_length"] = m.Context
	}
	if m.MaxOutput > 0 {
		row["max_output_tokens"] = m.MaxOutput
	}
	if len(m.Efforts) > 0 {
		row["supported_reasoning_efforts"] = m.Efforts
	}
	if m.Loaded != nil {
		row["loaded"] = *m.Loaded
	}
	return row
}

// anthropicModels lists the models as Anthropic's API does.
func (s *Server) anthropicModels(w http.ResponseWriter) {
	var data []map[string]any
	ms := s.Script().models()
	for _, m := range ms {
		data = append(data, anthropicRow(m))
	}
	w.Header().Set("Content-Type", "application/json")
	first, last := "", ""
	if len(ms) > 0 {
		first, last = ms[0].ID, ms[len(ms)-1].ID
	}
	json.NewEncoder(w).Encode(map[string]any{"data": data, "has_more": false, "first_id": first, "last_id": last})
}

func anthropicRow(m Model) map[string]any {
	sup := func(b bool) map[string]any { return map[string]any{"supported": b} }
	effort := map[string]any{"supported": len(m.Efforts) > 0}
	for _, l := range []string{"low", "medium", "high", "xhigh", "max"} {
		has := false
		for _, e := range m.Efforts {
			has = has || e == l
		}
		effort[l] = sup(has)
	}
	thinking := m.Reasoning && !m.NoReasoning
	return map[string]any{
		"type": "model", "id": m.ID, "display_name": m.ID, "created_at": "2026-01-01T00:00:00Z",
		"max_input_tokens": m.Context, "max_tokens": m.MaxOutput,
		"capabilities": map[string]any{
			"image_input": sup(m.Vision),
			"thinking": map[string]any{"supported": thinking, "types": map[string]any{
				"adaptive": sup(thinking), "enabled": sup(thinking), "disabled": sup(true),
			}},
			"effort": effort,
		},
	}
}

func (s *Server) oneModel(w http.ResponseWriter, api, id string) {
	for _, m := range s.Script().models() {
		if m.ID != id {
			continue
		}
		w.Header().Set("Content-Type", "application/json")
		if api == "anthropic" {
			json.NewEncoder(w).Encode(anthropicRow(m))
		} else {
			json.NewEncoder(w).Encode(openAIRow(m))
		}
		return
	}
	writeError(w, api, &Error{Status: 404, Message: "model " + id + " not found", Type: "not_found_error"})
}

// writeError sends an error answer in the API's shape.
func writeError(w http.ResponseWriter, api string, e *Error) {
	status := e.Status
	if status == 0 {
		status = 500
	}
	typ := e.Type
	if typ == "" {
		typ = errorType(status)
	}
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(status)
	}
	for k, v := range e.Headers {
		w.Header().Set(k, v)
	}
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(e.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	var body any
	if api == "anthropic" {
		body = map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}}
	} else {
		er := map[string]any{"message": msg, "type": typ}
		if e.Code != "" {
			er["code"] = e.Code
		}
		body = map[string]any{"error": er}
	}
	json.NewEncoder(w).Encode(body)
}

func errorType(status int) string {
	switch status {
	case 400, 413:
		return "invalid_request_error"
	case 401:
		return "authentication_error"
	case 403:
		return "permission_error"
	case 404:
		return "not_found_error"
	case 429:
		return "rate_limit_error"
	case 529, 503:
		return "overloaded_error"
	}
	return "api_error"
}
