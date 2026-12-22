package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// runInOrder is runCmds for commands that follow each other too.
func runInOrder(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if f, ok := msg.(funcMsg); ok {
		runInOrder(m, f(m))
		return
	}
	// tea.Sequence's message is a list of commands of a type of its own.
	if v := reflect.ValueOf(msg); v.IsValid() && v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
		for i := range v.Len() {
			runInOrder(m, v.Index(i).Interface().(tea.Cmd))
		}
	}
}

// docsServer is an MCP server over HTTP with one tool; while down it
// answers 503.
func docsServer(t *testing.T) (url string, down *atomic.Bool) {
	down = new(atomic.Bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down for repairs", http.StatusServiceUnavailable)
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if len(msg.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
		if msg.Method == "tools/list" {
			result = map[string]any{"tools": []any{map[string]any{"name": "search", "inputSchema": map[string]any{"type": "object"}}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv.URL, down
}

// mcpModel is a screen with a server "docs" of the user's own, saved in
// settings, and a project's server "team".
func mcpModel(t *testing.T) (*model, *atomic.Bool) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	url, down := docsServer(t)
	m := memoryModel(t)
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EditMCPServers(func(all map[string]config.MCPServer) error { all["docs"] = config.MCPServer{URL: url}; return nil }); err != nil {
		t.Fatal(err)
	}
	m.o.Settings = s
	m.o.Ext = ext.New(t.TempDir(), "", "sh")
	t.Cleanup(m.o.Ext.MCP.Close)
	m.o.Ext.MCP.Start(s.MCPServers, "user")
	m.o.Ext.MCP.Start(map[string]config.MCPServer{"team": {URL: url}}, "project")
	runInOrder(m, m.extWatch())
	return m, down
}

func savedOn(t *testing.T, name string) bool {
	t.Helper()
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return s.MCPServers[name].IsEnabled()
}

// pickLabel presses enter on the item with this label.
func pickLabel(t *testing.T, m *model, label string) {
	t.Helper()
	if m.pick == nil {
		t.Fatalf("no list open to pick %q from", label)
	}
	for i, it := range m.pick.items {
		if it.Label == label {
			m.pick.sel = i
			_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			runInOrder(m, cmd)
			return
		}
	}
	t.Fatalf("no %q in %+v", label, m.pick.items)
}

func TestMCPScreenTurnsServersOnAndOff(t *testing.T) {
	m, _ := mcpModel(t)
	m.slash("/mcp")
	if m.pick == nil || len(m.pick.items) != 3 || !strings.Contains(m.pick.items[0].Detail, "1 tool · user") || !strings.Contains(m.pick.items[1].Detail, "project") {
		t.Fatalf("list: %+v", m.pick)
	}
	// The user's own server: saved.
	pickLabel(t, m, "docs")
	pickLabel(t, m, "Turn off")
	if st, _ := m.mcpServer("docs"); st.State != ext.StateOff || savedOn(t, "docs") {
		t.Fatalf("docs is %s, saved on: %v", st.State, savedOn(t, "docs"))
	}
	if out := screenText(m); !strings.Contains(out, "The MCP server docs is off.") {
		t.Fatalf("not said:\n%s", out)
	}
	m.slash("/mcp docs")
	pickLabel(t, m, "Turn on")
	if st, _ := m.mcpServer("docs"); st.State != ext.StateConnected || !savedOn(t, "docs") {
		t.Fatalf("docs is %s", st.State)
	}
	if out := screenText(m); !strings.Contains(out, "docs is connected: 1 tool, ready for your next message.") {
		t.Fatalf("not said:\n%s", out)
	}
	// The project's: for this run, its file and the user's untouched.
	runInOrder(m, m.slash("/mcp off team"))
	if st, _ := m.mcpServer("team"); st.State != ext.StateOff {
		t.Fatalf("team is %s", st.State)
	}
	if s, _ := config.Load(); len(s.MCPServers) != 1 {
		t.Errorf("saved %v", s.MCPServers)
	}
	if out := screenText(m); !strings.Contains(out, "team is off until you close Kyro Code") {
		t.Fatalf("not said:\n%s", out)
	}
}

// A failed server shows why, and connects again once it is back.
func TestMCPScreenShowsAFailureAndReconnects(t *testing.T) {
	m, down := mcpModel(t)
	down.Store(true)
	runInOrder(m, m.slash("/mcp reconnect docs"))
	if out := screenText(m); !strings.Contains(out, "Connecting the MCP server docs again.") || !strings.Contains(out, `"docs" is not available`) {
		t.Fatalf("not said:\n%s", out)
	}
	m.slash("/mcp docs")
	pickLabel(t, m, "Show why it failed")
	if out := screenText(m); !strings.Contains(out, "Failed: ") || !strings.Contains(out, "503") {
		t.Fatalf("why:\n%s", out)
	}
	down.Store(false)
	m.slash("/mcp docs")
	pickLabel(t, m, "Reconnect")
	if st, _ := m.mcpServer("docs"); st.State != ext.StateConnected {
		t.Fatalf("docs is %s: %s", st.State, st.Err)
	}
	m.slash("/mcp docs")
	pickLabel(t, m, "Show its tools")
	if out := screenText(m); !strings.Contains(out, "1 tool: docs__search") {
		t.Fatalf("tools:\n%s", out)
	}
}

// Nothing changes under a turn, and a wrong word says what to type.
func TestMCPScreenWords(t *testing.T) {
	m, _ := mcpModel(t)
	m.running = true
	for _, c := range []string{"/mcp off docs", "/mcp reconnect docs"} {
		runInOrder(m, m.slash(c))
	}
	if st, _ := m.mcpServer("docs"); st.State != ext.StateConnected || !savedOn(t, "docs") || strings.Count(screenText(m), "Wait for Kyro to finish first.") != 2 {
		t.Fatalf("changed while Kyro works: %+v", st)
	}
	m.running = false
	for c, want := range map[string]string{
		"/mcp off":            "Give the server's name: /mcp off <name>",
		"/mcp on docs":        "already on",
		"/mcp none":           "No MCP server called none.",
		"/mcp off none":       "No MCP server called none.",
		"/mcp reconnect none": "No MCP server called none.",
		"/mcp turn docs":      "Use /mcp [name]",
		"/mcp list":           "kyro mcp add",
	} {
		m.printed = nil
		runInOrder(m, m.slash(c))
		if out := strings.Join(strings.Fields(screenText(m)), " "); !strings.Contains(out, want) {
			t.Errorf("%s: %s", c, out)
		}
	}
	// With no servers of one's own the view says how to add one.
	empty := memoryModel(t)
	empty.slash("/mcp")
	if out := screenText(empty); empty.pick != nil || !strings.Contains(out, "No servers of your own yet.") {
		t.Fatalf("empty:\n%s", out)
	}
}
