package agent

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

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// fakeConsole is Kyro's console as the tests see it: a /models list whose
// rows say which model is loaded and which switches each offers, and chat
// replies scripted by the model a request names. It keeps every request.
type fakeConsole struct {
	mu      sync.Mutex
	rows    []map[string]any
	replies map[string][]string // by model; "Done." when none is left
	paths   []string
	bodies  []map[string]json.RawMessage
	headers []http.Header // each chat request's, beside its body
}

func consoleModel(id string, loaded, filters, ultracode bool) map[string]any {
	return map[string]any{
		"id": id, "loaded": loaded, "context_length": 262144,
		"controls": map[string]any{
			"filters":   map[string]any{"type": "toggle", "field": "filters", "default": true, "available": filters},
			"ultracode": map[string]any{"type": "toggle", "field": "ultracode", "default": false, "available": ultracode},
		},
	}
}

func (f *fakeConsole) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			f.mu.Lock()
			json.NewEncoder(w).Encode(map[string]any{"data": f.rows})
			f.mu.Unlock()
			return
		case "/v1/chat/completions":
		default:
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		json.Unmarshal(raw, &b)
		var model string
		json.Unmarshal(b["model"], &model)
		f.mu.Lock()
		f.bodies = append(f.bodies, b)
		f.headers = append(f.headers, r.Header.Clone())
		reply := "Done."
		if q := f.replies[model]; len(q) > 0 {
			reply, f.replies[model] = q[0], q[1:]
		}
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		s, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", s)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

// sent is each request's model, and its value for each field asked for
// ("" when the field was not sent).
func (f *fakeConsole) sent(fields ...string) []map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]string
	for _, b := range f.bodies {
		row := map[string]string{}
		var model string
		json.Unmarshal(b["model"], &model)
		row["model"] = model
		for _, k := range fields {
			row[k] = string(b[k])
		}
		out = append(out, row)
	}
	return out
}

// consoleAgent is an agent on the console's model main, its client having
// read the list as a connection does.
func consoleAgent(t *testing.T, base, main string, options map[string]bool) *Agent {
	t.Helper()
	m := connectTo(t, base, main)
	cfg := Config{Root: t.TempDir(), Main: m, Mode: permission.Full, Headless: true, System: "test system", TmpDir: t.TempDir(), MemDir: t.TempDir()}
	if options != nil {
		cfg.Options = func(server string) map[string]bool {
			if server != "console" {
				return nil
			}
			return options
		}
	}
	return New(cfg, &recUI{})
}

// connectTo reads the console's list and gives its model id, as kyro does
// when it connects.
func connectTo(t *testing.T, base, id string) Model {
	t.Helper()
	c := provider.New(base, "key")
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info := provider.ModelInfo{ID: id}
	for _, m := range ms {
		if m.ID == id {
			info = m
		}
	}
	return Model{Provider: "console", Client: c, Info: info}
}

// The switches the user changed go in every request of the conversation
// and its helpers, as JSON true or false, but only to a model that offers
// each now. A bench run's agent, with no Options, sends none.
func TestTogglesInEveryRequestOfTheConversation(t *testing.T) {
	f := &fakeConsole{
		rows: []map[string]any{consoleModel("kyro", true, true, true), consoleModel("nova", true, true, false)},
		replies: map[string][]string{
			"kyro": {call("agent", map[string]string{"role": "explorer", "task": "Find the config"}), "Done."},
			"nova": {"Found it in config.toml."},
		},
	}
	base := f.serve(t)
	a := consoleAgent(t, base, "kyro", map[string]bool{"ultracode": true, "filters": false})
	sub := connectTo(t, base, "nova")
	a.SetHelpers(&Model{Provider: "console", Client: sub.Client, Info: provider.ModelInfo{ID: "nova", Vision: true}}, &sub)
	a.SetSubagents(2)
	ctx := context.Background()
	if err := a.Run(ctx, "where is the config?"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Aside(ctx, "which file was it?"); err != nil {
		t.Fatal(err)
	}
	if err := a.Compact(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.describe(ctx, tools.Image{MIME: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}, Note: "screenshot"}); err != nil {
		t.Fatal(err)
	}
	rows := f.sent("ultracode", "filters")
	var kyro, nova int
	for _, r := range rows {
		switch r["model"] {
		case "kyro": // the turn's two requests, the side question, the compaction
			kyro++
			if r["ultracode"] != "true" || r["filters"] != "false" {
				t.Errorf("a request to kyro: %v", r)
			}
		case "nova": // the explorer and the picture: no ultracode there
			nova++
			if r["ultracode"] != "" || r["filters"] != "false" {
				t.Errorf("a request to nova: %v", r)
			}
		}
	}
	if kyro != 4 || nova != 2 {
		t.Fatalf("requests: %d to kyro, %d to nova: %v", kyro, nova, rows)
	}

	// The default is not a change: nothing is sent for it.
	f.mu.Lock()
	f.bodies = nil
	f.mu.Unlock()
	plain := consoleAgent(t, base, "kyro", nil)
	if err := plain.Run(ctx, "hi"); err != nil {
		t.Fatal(err)
	}
	same := consoleAgent(t, base, "kyro", map[string]bool{})
	if err := same.Run(ctx, "hi"); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.sent("ultracode", "filters") {
		if r["ultracode"] != "" || r["filters"] != "" {
			t.Errorf("switches sent with none changed: %v", r)
		}
	}
}

// For a server that says which model is loaded, no request names one that
// is not, on any path: the turn, a helper agent, the judge, the side
// question, compaction and the picture description. Each says so in one
// line, and nothing asks the console to load a model. A helper whose model
// is not loaded runs on the main model instead.
func TestNotLoadedModelOnEveryPath(t *testing.T) {
	f := &fakeConsole{
		rows: []map[string]any{consoleModel("kyro", true, true, false), consoleModel("nova", false, false, false)},
		replies: map[string][]string{"kyro": {call("agent", map[string]string{"role": "explorer", "task": "Find the config"}),
			"Report: it is in config.go.", "The config is in config.go."}},
	}
	base := f.serve(t)
	ctx := context.Background()
	want := "nova is not loaded on the server; kyro is. Nothing was sent: switch with /model."
	held := func(what string, err error) {
		t.Helper()
		var nl *provider.NotLoadedError
		if !errors.As(err, &nl) || err.Error() != want {
			t.Errorf("%s: %v", what, err)
		}
	}

	a := consoleAgent(t, base, "nova", map[string]bool{"filters": false})
	held("the turn", a.Run(ctx, "hi"))
	a.LoadMessages([]provider.Message{{Role: "user", Content: "one"}, {Role: "assistant", Content: "two"}, {Role: "user", Content: "three"}, {Role: "assistant", Content: "four"}})
	_, err := a.Aside(ctx, "what was it?")
	held("the side question", err)
	held("compaction", a.Compact(ctx, ""))
	_, err = a.Judge(ctx, "Judge this.", nil)
	held("the judge", err)

	// Helpers on a model that is not loaded: the explorer runs on the main
	// model, saying so, and the picture is held back.
	b := consoleAgent(t, base, "kyro", nil)
	nova := connectTo(t, base, "nova")
	b.SetHelpers(&Model{Provider: "console", Client: nova.Client, Info: provider.ModelInfo{ID: "nova", Vision: true}}, &nova)
	b.SetSubagents(2)
	if err := b.Run(ctx, "where is the config?"); err != nil {
		t.Fatal(err)
	}
	_, err = b.describe(ctx, tools.Image{MIME: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}, Note: "screenshot"})
	held("the picture", err)
	if _, err := nova.Client.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	for _, r := range f.sent() {
		if r["model"] != "kyro" {
			t.Errorf("a request named %s", r["model"])
		}
	}
	if n := len(f.sent()); n != 3 {
		t.Errorf("chat requests: %d, want the main turn's two and the explorer's on the main model", n)
	}
	fell := 0
	for _, e := range b.ui.(*recUI).snapshot() {
		if e.Kind == EvNotice && e.Text == "Helpers run on the main model for now: nova is not loaded on console." {
			fell++
		}
	}
	if fell != 1 {
		t.Errorf("the line that helpers run on the main model, said %d times", fell)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if strings.Contains(p, "load") || p != "GET /v1/models" && p != "POST /v1/chat/completions" {
			t.Errorf("a request to %s", p)
		}
	}
}

// The console's engine being down is one plain line each time Kyro tries
// again, never the JSON it came in.
func TestEngineDownNotice(t *testing.T) {
	quickRetries(t)
	s := &weekServer{replies: []weekReply{
		{status: 503, body: `{"error":{"code":"engine_unavailable","message":"engine_unavailable"}}`},
		{text: "Hello."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	warn := notices(ui, "warn")
	if len(warn) != 1 || warn[0] != "The Kyro engine is down; trying again in 0 s (1/4)…" {
		t.Fatalf("notices: %q", warn)
	}
}
