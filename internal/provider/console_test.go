package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// consoleRow is a /models row as Kyro's console writes it.
func consoleRow(id string, loaded, filters, ultracode bool) map[string]any {
	return map[string]any{
		"id": id, "object": "model", "loaded": loaded, "context_length": 262144,
		"controls": map[string]any{
			"filters":   map[string]any{"type": "toggle", "field": "filters", "default": true, "available": filters, "description": "The model's filter; false is uncensored."},
			"ultracode": map[string]any{"type": "toggle", "field": "ultracode", "default": false, "available": ultracode, "description": "Extra passes, slower and smarter."},
			"reasoning": map[string]any{"type": "select", "field": "reasoning_effort", "available": true, "default": "high", "options": []any{"low", map[string]any{"value": "medium"}, "high"}},
		},
	}
}

// console is a fake Kyro console: its /models rows can change, and it
// keeps every request it is sent.
type console struct {
	mu    sync.Mutex
	rows  []map[string]any
	paths []string // every request, as "METHOD /path"
	chats []map[string]json.RawMessage
	reply func(w http.ResponseWriter) // the chat answer (nil: "Done.")
}

func (c *console) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.paths = append(c.paths, r.Method+" "+r.URL.Path)
		rows := c.rows
		reply := c.reply
		c.mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
		case "/v1/chat/completions":
			raw, _ := io.ReadAll(r.Body)
			var b map[string]json.RawMessage
			json.Unmarshal(raw, &b)
			c.mu.Lock()
			c.chats = append(c.chats, b)
			c.mu.Unlock()
			if reply != nil {
				reply(w)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (c *console) set(rows ...map[string]any) {
	c.mu.Lock()
	c.rows = rows
	c.mu.Unlock()
}

func (c *console) sent() ([]map[string]json.RawMessage, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]json.RawMessage(nil), c.chats...), append([]string(nil), c.paths...)
}

// The console's controls and loaded flags are read from each row; a
// control with no field, or of a kind Kyro does not know, is left out.
func TestControlsAreParsed(t *testing.T) {
	row := consoleRow("kyro", true, true, false)
	row["controls"].(map[string]any)["broken"] = map[string]any{"type": "toggle", "available": true}
	row["controls"].(map[string]any)["dial"] = map[string]any{"type": "dial", "field": "dial", "available": true}
	m := parseModel(row)
	if !m.LoadReported || !m.Loaded || m.NotLoaded() {
		t.Fatalf("loaded: %+v", m)
	}
	want := map[string]Control{
		"filters":   {Type: ControlToggle, Field: "filters", Default: true, Available: true, Description: "The model's filter; false is uncensored."},
		"ultracode": {Type: ControlToggle, Field: "ultracode", Default: false, Available: false, Description: "Extra passes, slower and smarter."},
		"reasoning": {Type: ControlSelect, Field: "reasoning_effort", Default: "high", Available: true, Options: []string{"low", "medium", "high"}},
	}
	if !reflect.DeepEqual(m.Controls, want) {
		t.Fatalf("controls:\n got %#v\nwant %#v", m.Controls, want)
	}
	if !m.Controls["filters"].DefaultOn() || m.Controls["ultracode"].DefaultOn() {
		t.Fatal("the toggles' defaults")
	}
	nova := parseModel(consoleRow("nova", false, false, false))
	if !nova.NotLoaded() || strings.Contains(nova.Summary(), "loaded") {
		t.Fatalf("nova: %+v, %q", nova, nova.Summary())
	}
	// Another server's row has neither.
	plain := parseModel(map[string]any{"id": "gpt", "context_length": 128000})
	if plain.LoadReported || plain.NotLoaded() || plain.Controls != nil || strings.Contains(plain.Summary(), "loaded") {
		t.Fatalf("a plain row: %+v", plain)
	}
}

// The toggles go in the request body beside reasoning_effort, each a JSON
// true or false, and only when there are some; a field Kyro sets itself is
// never changed by one.
func TestTogglesGoAsBooleans(t *testing.T) {
	con := &console{}
	srv := con.serve(t)
	c := New(srv.URL+"/v1", "key")
	ctx := context.Background()
	r := Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}, Effort: "high"}
	if _, err := c.Complete(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Toggles = map[string]bool{"filters": false, "ultracode": true, "model": true, "stream": false}
	if _, err := c.Complete(ctx, r); err != nil {
		t.Fatal(err)
	}
	chats, _ := con.sent()
	if len(chats) != 2 {
		t.Fatalf("requests: %d", len(chats))
	}
	for _, f := range []string{"filters", "ultracode"} {
		if _, ok := chats[0][f]; ok {
			t.Errorf("%s sent with no toggles", f)
		}
	}
	got := chats[1]
	if string(got["filters"]) != "false" || string(got["ultracode"]) != "true" {
		t.Fatalf("toggles: filters %s, ultracode %s", got["filters"], got["ultracode"])
	}
	if string(got["model"]) != `"kyro"` || string(got["stream"]) != "true" || string(got["reasoning_effort"]) != `"high"` {
		t.Fatalf("Kyro's own fields changed: model %s, stream %s, effort %s", got["model"], got["stream"], got["reasoning_effort"])
	}
	if !json.Valid(mustJSON(t, got)) {
		t.Fatal("the body is not JSON")
	}
}

// A server's toggle never sends a field that limits a reply to one call, or
// a grammar or format of its own beside the tools, true or false; the
// other toggles go as before.
func TestTogglesNeverSendCallLimitsOrFormats(t *testing.T) {
	con := &console{}
	srv := con.serve(t)
	c := New(srv.URL+"/v1", "key")
	r := Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}, Tools: oddTools[4:], Toggles: map[string]bool{
		"parallel_tool_calls": false, "response_format": true, "grammar": true, "json_schema": false, "guided_json": true, "ultracode": true,
	}}
	if _, err := c.Complete(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	chats, _ := con.sent()
	if len(chats) != 1 {
		t.Fatalf("requests: %d", len(chats))
	}
	for _, f := range []string{"parallel_tool_calls", "response_format", "grammar", "json_schema", "guided_json"} {
		if v, ok := chats[0][f]; ok {
			t.Errorf("%s sent from a toggle: %s", f, v)
		}
	}
	if string(chats[0]["ultracode"]) != "true" || string(chats[0]["tool_choice"]) != `"auto"` {
		t.Fatalf("ultracode %s, tool_choice %s", chats[0]["ultracode"], chats[0]["tool_choice"])
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A request naming a model the console lists as not loaded is never sent,
// and nothing ever asks to load one. The list is read again first, so a
// model loaded since is sent to; a server that does not say what is loaded
// is sent to as before.
func TestNotLoadedModelIsNeverSent(t *testing.T) {
	old := listAgain
	listAgain = 0
	t.Cleanup(func() { listAgain = old })
	con := &console{}
	con.set(consoleRow("kyro", true, true, false), consoleRow("kryo", false, true, false), consoleRow("nova", false, false, false))
	srv := con.serve(t)
	c := New(srv.URL+"/v1", "key")
	ctx := context.Background()
	if _, err := c.Models(ctx); err != nil {
		t.Fatal(err)
	}
	if !c.ReportsLoaded() {
		t.Fatal("the console says what is loaded")
	}
	for _, model := range []string{"nova", "kryo", "unlisted"} {
		_, err := c.Complete(ctx, Request{Model: model, Messages: []Message{{Role: "user", Content: "hi"}}})
		var nl *NotLoadedError
		if !errors.As(err, &nl) || nl.Model != model {
			t.Fatalf("%s: %v", model, err)
		}
		if want := model + " is not loaded on the server; kyro is. Nothing was sent: switch with /model."; err.Error() != want {
			t.Fatalf("the line: %q", err.Error())
		}
		if Transient(err) {
			t.Fatal("a held back request is not tried again")
		}
	}
	if _, err := c.Complete(ctx, Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	// The owner loads nova: the list read again lets it through.
	con.set(consoleRow("kyro", false, true, false), consoleRow("nova", true, false, false))
	if _, err := c.Complete(ctx, Request{Model: "nova", Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatalf("nova once loaded: %v", err)
	}
	if _, err := c.Complete(ctx, Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}}); err == nil || !strings.Contains(err.Error(), "nova is.") {
		t.Fatalf("kyro now: %v", err)
	}
	// No model loaded at all.
	con.set(consoleRow("kyro", false, true, false), consoleRow("nova", false, false, false))
	if _, err := c.Complete(ctx, Request{Model: "kyro", Messages: []Message{{Role: "user", Content: "hi"}}}); err == nil || err.Error() != "kyro is not loaded on the server, and no model is loaded right now. Nothing was sent." {
		t.Fatalf("none loaded: %v", err)
	}
	chats, paths := con.sent()
	var named []string
	for _, b := range chats {
		var model string
		json.Unmarshal(b["model"], &model)
		named = append(named, model)
	}
	if !reflect.DeepEqual(named, []string{"kyro", "nova"}) {
		t.Fatalf("requests named %q: only kyro while it was loaded, then nova once it was", named)
	}
	for _, p := range paths {
		if strings.Contains(p, "load") || p != "GET /v1/models" && p != "POST /v1/chat/completions" {
			t.Errorf("a request to %s", p)
		}
	}
	// A server whose rows do not say is sent to whatever the model.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"qwen"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer plain.Close()
	pc := New(plain.URL+"/v1", "")
	pc.Models(ctx)
	if pc.ReportsLoaded() {
		t.Fatal("a plain server says nothing of what is loaded")
	}
	if _, err := pc.Complete(ctx, Request{Model: "another", Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatalf("a plain server: %v", err)
	}
}

// A request held back reads the list again at most every listAgain: many
// held back at once ask for it once.
func TestHeldBackRequestsReadTheListSparingly(t *testing.T) {
	old := listAgain
	listAgain = time.Hour
	t.Cleanup(func() { listAgain = old })
	con := &console{}
	con.set(consoleRow("kyro", true, true, false), consoleRow("nova", false, false, false))
	c := New(con.serve(t).URL+"/v1", "key")
	c.Models(context.Background())
	for range 5 {
		if _, err := c.Complete(context.Background(), Request{Model: "nova"}); err == nil {
			t.Fatal("sent")
		}
	}
	if _, paths := con.sent(); len(paths) != 1 {
		t.Fatalf("requests: %q", paths)
	}
}

// A client whose list no timer reads (a helper agent's or the vision
// model's own, or one in RPC mode) reads it again before it sends once it
// is older than listFresh: after the console loads another model, a
// request naming the old one is held back, never sent.
func TestOldListIsReadAgainBeforeSending(t *testing.T) {
	con := &console{}
	con.set(consoleRow("kyro", true, true, false), consoleRow("nova", false, false, false))
	c := New(con.serve(t).URL+"/v1", "key")
	ctx := context.Background()
	if _, err := c.Models(ctx); err != nil {
		t.Fatal(err)
	}
	// A list younger than listFresh stands.
	if _, err := c.Complete(ctx, Request{Model: "kyro"}); err != nil {
		t.Fatal(err)
	}
	if _, paths := con.sent(); !reflect.DeepEqual(paths, []string{"GET /v1/models", "POST /v1/chat/completions"}) {
		t.Fatalf("requests: %q", paths)
	}
	// The owner loads nova, and the list Kyro read grows old.
	con.set(consoleRow("kyro", false, true, false), consoleRow("nova", true, false, false))
	c.list.mu.Lock()
	c.list.at = c.list.at.Add(-listFresh)
	c.list.mu.Unlock()
	_, err := c.Complete(ctx, Request{Model: "kyro"})
	var nl *NotLoadedError
	if !errors.As(err, &nl) || err.Error() != "kyro is not loaded on the server; nova is. Nothing was sent: switch with /model." {
		t.Fatalf("kyro once nova is loaded: %v", err)
	}
	if _, err := c.Complete(ctx, Request{Model: "nova"}); err != nil {
		t.Fatalf("nova: %v", err)
	}
	chats, paths := con.sent()
	var named []string
	for _, b := range chats {
		var model string
		json.Unmarshal(b["model"], &model)
		named = append(named, model)
	}
	if !reflect.DeepEqual(named, []string{"kyro", "nova"}) {
		t.Fatalf("requests named %q: kyro only while it was loaded", named)
	}
	if want := []string{"GET /v1/models", "POST /v1/chat/completions", "GET /v1/models", "POST /v1/chat/completions"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("requests: %q", paths)
	}
}

// The console's engine being down is said in plain words, tried again as
// any 503 is, and never shown as the JSON it came in.
func TestEngineUnavailableLine(t *testing.T) {
	quickWaits(t)
	body := `{"error":{"code":"engine_unavailable","type":"server_error","message":"engine_unavailable: the engine is not running"}}`
	con := &console{reply: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, body)
	}}
	c := New(con.serve(t).URL+"/v1", "key")
	var tries []Retry
	_, err := c.Complete(context.Background(), Request{Model: "kyro", OnRetry: func(r Retry) { tries = append(tries, r) }})
	if len(tries) != len(StreamRetryWaits) {
		t.Fatalf("tries: %d", len(tries))
	}
	for _, r := range tries {
		if !r.EngineDown || r.Cause != "the Kyro engine is down" || r.Status != 503 {
			t.Fatalf("a try: %+v", r)
		}
	}
	if err == nil || err.Error() != "The Kyro engine is down. Try again once it is back." || strings.Contains(err.Error(), "{") {
		t.Fatalf("the last error: %v", err)
	}
	other := &APIError{Status: 503, Body: `{"error":{"code":"console_restarting","message":"Restarting."}}`}
	if other.EngineDown() || strings.Contains(Cause(other), "engine") {
		t.Fatal("another 503 is not the engine")
	}
}

// A row's status.value (llama.cpp's router, Kyro's own engine) says what is
// loaded as "loaded" does: the loaded one is taken, and a request naming
// one that is unloaded or still loading is held back, never sent to load it.
func TestRouterStatusSaysWhatIsLoaded(t *testing.T) {
	row := func(id, status string) map[string]any {
		return map[string]any{"id": id, "object": "model", "owned_by": "kyro", "status": map[string]any{"value": status}, "context_length": 1048576}
	}
	if m := parseModel(row("lyra", "loaded")); !m.LoadReported || !m.Loaded {
		t.Fatalf("loaded: %+v", m)
	}
	for _, s := range []string{"unloaded", "loading"} {
		if m := parseModel(row("velo", s)); !m.NotLoaded() {
			t.Fatalf("%s: %+v", s, m)
		}
	}
	if m := parseModel(map[string]any{"id": "x", "status": map[string]any{}}); m.LoadReported {
		t.Fatalf("an empty status: %+v", m)
	}
	var mu sync.Mutex
	var named []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			json.NewEncoder(w).Encode(map[string]any{"data": []any{row("lyra", "loaded"), row("velo", "unloaded"), row("nova", "loading")}})
			return
		}
		var b struct{ Model string }
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		named = append(named, b.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "key")
	ctx := context.Background()
	models, err := c.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mi, ok := RunningModel(models); !ok || mi.ID != "lyra" || !c.ReportsLoaded() {
		t.Fatalf("running: %+v %v", mi, ok)
	}
	for _, m := range []string{"velo", "nova"} {
		var nl *NotLoadedError
		if _, err := c.Complete(ctx, Request{Model: m, Messages: []Message{{Role: "user", Content: "hi"}}}); !errors.As(err, &nl) {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if _, err := c.Complete(ctx, Request{Model: "lyra", Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(named, []string{"lyra"}) {
		t.Fatalf("requests named %q: only the loaded one", named)
	}
}
