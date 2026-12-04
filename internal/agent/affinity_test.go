package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Each conversation names itself to the server by one stable id: the main
// one by its session's (the side question and the compaction too, as they
// read its cache), each helper by an id of its own, and a picture's
// description, which continues no conversation, by none. kyro -c goes on
// under the same id; a new session has another.
func TestOneSessionIDPerConversation(t *testing.T) {
	f := &fakeConsole{
		rows: []map[string]any{consoleModel("kyro", true, true, true), consoleModel("nova", true, true, false)},
		replies: map[string][]string{
			"kyro": {call("agent", map[string]string{"role": "explorer", "task": "Find the config"}) + "\n" + call("agent", map[string]string{"role": "explorer", "task": "Find the tests"}), "Done."},
			"nova": {"Found it in config.toml.", "Found them in tests/."},
		},
	}
	base := f.serve(t)
	dir := t.TempDir()
	log, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := connectTo(t, base, "kyro")
	cfg := Config{Root: t.TempDir(), Main: m, Mode: permission.Full, Headless: true, System: "test system", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log}
	a := New(cfg, &recUI{})
	sub := connectTo(t, base, "nova")
	a.SetHelpers(&Model{Provider: "console", Client: sub.Client, Info: provider.ModelInfo{ID: "nova", Vision: true}}, &sub)
	a.SetSubagents(2)
	ctx := context.Background()
	if err := a.Run(ctx, "where are the config and the tests?"); err != nil {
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
	main := log.ID()
	if !strings.HasPrefix(main, "kyro-") {
		t.Fatalf("the session's id: %q", main)
	}
	f.mu.Lock()
	var kyro, helpers, pictures []string
	for i, b := range f.bodies {
		var model string
		json.Unmarshal(b["model"], &model)
		id := f.headers[i].Get("x-session-affinity")
		switch {
		case model == "kyro":
			kyro = append(kyro, id)
		case strings.Contains(string(b["messages"]), "Describe this image"):
			pictures = append(pictures, id)
		default:
			helpers = append(helpers, id)
		}
	}
	f.mu.Unlock()
	if len(kyro) != 4 {
		t.Fatalf("requests to the main model: %v", kyro)
	}
	for _, id := range kyro { // the turn's two, the side question, the compaction
		if id != main {
			t.Errorf("the main conversation sent %q, want %q", id, main)
		}
	}
	if len(helpers) != 2 || helpers[0] == helpers[1] {
		t.Fatalf("each helper its own id: %v", helpers)
	}
	for _, id := range helpers {
		if !strings.HasPrefix(id, main+":explorer-") {
			t.Errorf("a helper sent %q", id)
		}
	}
	if len(pictures) != 1 || pictures[0] != "" {
		t.Fatalf("the picture's description named a conversation: %q", pictures)
	}

	// kyro -c: the same session, the same id.
	log.Close()
	again, err := session.Append(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Log = again
	if got := sessionID(t, f, New(cfg, &recUI{})); got != main {
		t.Fatalf("reopened: %q, want %q", got, main)
	}
	again.Close()
	// A new session (or a bench run, which has a log of its own): another.
	other, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	cfg.Log = other
	if got := sessionID(t, f, New(cfg, &recUI{})); got == main || got != other.ID() {
		t.Fatalf("a new session: %q (the first was %q)", got, main)
	}
}

// sessionID is the id a's next turn sends.
func sessionID(t *testing.T, f *fakeConsole, a *Agent) string {
	t.Helper()
	f.mu.Lock()
	n := len(f.headers)
	f.mu.Unlock()
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.headers) == n {
		t.Fatal("no request")
	}
	return f.headers[n].Get("x-session-affinity")
}

// Without a session log a conversation still keeps one id of its own, and
// two conversations have two.
func TestSessionIDWithoutALog(t *testing.T) {
	f := &fakeConsole{rows: []map[string]any{consoleModel("kyro", true, false, false)}}
	base := f.serve(t)
	a, b := consoleAgent(t, base, "kyro", nil), consoleAgent(t, base, "kyro", nil)
	first, second, other := sessionID(t, f, a), sessionID(t, f, a), sessionID(t, f, b)
	if first == "" || first != second || first == other || other == "" {
		t.Fatalf("ids: %q %q, another conversation %q", first, second, other)
	}
}

// answeringServer streams each reply as the model named next in models
// (the last one once they run out), whatever model the request asked for.
func answeringServer(t *testing.T, replies, models []string) string {
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		reply, model := "Done.", models[min(i, len(models)-1)]
		if i < len(replies) {
			reply = replies[i]
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"model\":%q,\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", model, b)
		fmt.Fprintf(w, "data: {\"model\":%q,\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n", model)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// When the server says another model answered than the one asked for, one
// line says so, once for each change: not at every step, and again only
// after the model asked for answered in between.
func TestTheModelThatAnsweredIsSaidOnce(t *testing.T) {
	url := answeringServer(t,
		[]string{call("read_file", map[string]string{"file_path": "a.txt"}), "It says hi.", "Still here.", "Back.", "Again."},
		[]string{"nova", "nova", "nova", "kyro", "nova"})
	ui := &recUI{}
	a, root := newTestAgent(t, url, permission.Full, ui, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("hi\n"), 0o644)
	m := a.Model()
	m.Info.ID = "kyro"
	a.SetModel(m)
	for _, task := range []string{"read a.txt", "and now?", "back?", "again?"} {
		if err := a.Run(context.Background(), task); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string
	ui.mu.Lock()
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "The reply came from") {
			if e.Level != "info" {
				t.Errorf("level %q", e.Level)
			}
			lines = append(lines, e.Text)
		}
	}
	ui.mu.Unlock()
	if len(lines) != 2 || lines[0] != "The reply came from nova, not kyro." || lines[1] != lines[0] {
		t.Fatalf("lines: %q", lines)
	}
}

func TestSameModel(t *testing.T) {
	for _, c := range []struct {
		asked, answered string
		same            bool
	}{
		{"kyro", "kyro", true}, {"Kyro", "kyro", true}, {"kyro", "nova", false},
		{"gpt-4o", "gpt-4o-2024-08-06", true}, {"gemini-2.0-flash", "models/gemini-2.0-flash", true},
		{"openai/gpt-4o", "gpt-4o", true}, {"", "nova", true}, {"nova", "nova-2", true}, {"kryo", "kyro", false},
	} {
		if got := sameModel(c.asked, c.answered); got != c.same {
			t.Errorf("sameModel(%q, %q) = %v", c.asked, c.answered, got)
		}
	}
}
