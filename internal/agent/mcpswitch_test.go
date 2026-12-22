package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// /mcp connects a server again, and turns one off and on, in the middle of
// a conversation: the tool list in the requests never changes, so the
// server's prompt cache holds, and the model hears of it only while the
// tools are really gone.
func TestMCPReconnectKeepsTheListSent(t *testing.T) {
	docs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			result = map[string]any{"tools": []any{map[string]any{"name": "search", "description": "Search the docs.", "inputSchema": map[string]any{"type": "object"}}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer docs.Close()
	srv, seen := fakeModel(t, []string{"One.", "Two.", "Three.", "Four."})
	defer srv.Close()
	root := t.TempDir()
	ex := ext.New(root, "", "sh")
	defer ex.MCP.Close()
	ex.MCP.Start(map[string]config.MCPServer{"docs": {URL: docs.URL}}, "user")
	a, _ := extAgent(t, srv.URL, root, permission.Full, ex, permission.Rules{})
	turn := func(text string) (names []string, said string) {
		t.Helper()
		if err := a.Run(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		all := seen()
		last := all[len(all)-1]
		return last.tools, toolText(last.msgs[len(last.msgs)-1])
	}
	first, _ := turn("one")
	if !slices.Contains(first, "docs__search") {
		t.Fatalf("tools: %v", first)
	}

	gone, err := ex.MCP.Reconnect("docs")
	if err != nil {
		t.Fatal(err)
	}
	a.DropTools(gone)
	if names, said := turn("two"); !slices.Equal(names, first) || strings.Contains(said, "docs__search") {
		t.Fatalf("after a reconnect: tools %v, said %q", names, said)
	}

	gone, _ = ex.MCP.SetOn("docs", false, true)
	a.DropTools(gone)
	if names, said := turn("three"); !slices.Equal(names, first) || !strings.Contains(said, "docs__search") {
		t.Fatalf("turned off: tools %v, said %q", names, said)
	}
	ex.MCP.SetOn("docs", true, true)
	if names, said := turn("four"); !slices.Equal(names, first) || !strings.Contains(said, "docs__search") {
		t.Fatalf("turned on again: tools %v, said %q", names, said)
	}
}
