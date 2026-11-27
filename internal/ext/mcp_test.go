package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// serverBin is the test MCP server from internal/mcp/testdata, built once.
var serverBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kyro-ext-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	serverBin = filepath.Join(dir, "mcpserver")
	if runtime.GOOS == "windows" {
		serverBin += ".exe"
	}
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin); err != nil {
		gobin = "go"
	}
	if out, err := exec.Command(gobin, "build", "-o", serverBin, "../mcp/testdata/mcpserver").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the test server: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func off() *bool { f := false; return &f }

// serverProcs counts the running test servers (0 where pgrep is missing).
func serverProcs() int {
	out, _ := exec.Command("pgrep", "-f", serverBin).Output()
	return len(strings.Fields(string(out)))
}

func toolMap(ts []tools.Tool) map[string]tools.Tool {
	m := map[string]tools.Tool{}
	for _, t := range ts {
		m[t.Name()] = t
	}
	return m
}

func TestMCPManager(t *testing.T) {
	root, logs := t.TempDir(), t.TempDir()
	m := NewMCP(root, logs)
	defer m.Close()
	t.Setenv("KYRO_TEST_SECRET", "expanded-value")
	m.Start(map[string]config.MCPServer{
		"local":    {Command: serverBin, Env: map[string]string{"MCP_TEST_VALUE": "${KYRO_TEST_SECRET}"}},
		"broken":   {Command: serverBin, Args: []string{"--fail-init"}},
		"missing":  {Command: filepath.Join(root, "no-such-binary")},
		"disabled": {Command: serverBin, Enabled: off()},
		"empty":    {},
	}, "user")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ts := m.Wait(ctx)
	byName := toolMap(ts)
	if len(ts) != 10 {
		t.Fatalf("got %d tools: %v", len(ts), keysOf(byName))
	}
	for _, n := range []string{"local__echo", "local__vault_code", "local__picture", "local__wipe", "local__odd_tool_"} {
		if byName[n] == nil {
			t.Fatalf("missing %s in %v", n, keysOf(byName))
		}
	}
	if more := m.Wait(ctx); len(more) != 0 {
		t.Fatalf("tools are handed out once, got %d again", len(more))
	}

	cat := func(name string) permission.Category {
		return byName[name].(interface{ Category() permission.Category }).Category()
	}
	if cat("local__echo") != permission.CatRead || cat("local__wipe") != permission.CatDelete || cat("local__fail") != "" {
		t.Fatalf("categories: echo=%q wipe=%q fail=%q", cat("local__echo"), cat("local__wipe"), cat("local__fail"))
	}

	// The schema with $defs and a nullable type was cleaned.
	sch := byName["local__vault_code"].Schema()
	person := sch["properties"].(map[string]any)["person"].(map[string]any)
	if _, has := sch["$defs"]; has || person["type"] != "string" || person["description"] != "The person's first name." {
		t.Fatalf("schema = %v", sch)
	}

	run := func(name string, args map[string]any) tools.Result {
		return byName[name].Run(ctx, &tools.Env{}, args)
	}
	if r := run("local__echo", map[string]any{"text": "hi"}); r.IsError || r.Content != "hi" {
		t.Fatalf("echo = %+v", r)
	}
	if r := run("local__env", nil); r.Content != "expanded-value" {
		t.Fatalf("${VAR} in env not expanded: %+v", r)
	}
	r := run("local__picture", nil)
	if r.IsError || r.Content != "A red dot." || len(r.Images) != 1 || r.Images[0].MIME != "image/png" || len(r.Images[0].Data) < 60 || !strings.Contains(r.Images[0].Note, "local__picture") {
		t.Fatalf("picture = %+v", r)
	}
	if r := run("local__fail", nil); !r.IsError || r.Content != "it broke" {
		t.Fatalf("fail = %+v", r)
	}
	if r := run("local__crash", nil); !r.IsError || !strings.Contains(r.Content, "crashing now") {
		t.Fatalf("crash = %+v", r)
	}

	st := map[string]ServerStatus{}
	for _, s := range m.Status() {
		st[s.Name] = s
	}
	if s := st["local"]; s.State != StateConnected || len(s.Tools) != 10 || s.Transport != "stdio" || s.Source != "user" {
		t.Fatalf("local = %+v", s)
	}
	if s := st["broken"]; s.State != StateFailed || !strings.Contains(s.Err, "bad configuration") {
		t.Fatalf("broken = %+v", s)
	}
	if s := st["missing"]; s.State != StateFailed || !strings.Contains(s.Err, "cannot start") {
		t.Fatalf("missing = %+v", s)
	}
	if st["disabled"].State != StateOff || st["empty"].State != StateFailed {
		t.Fatalf("disabled = %+v, empty = %+v", st["disabled"], st["empty"])
	}
	if m.Connected() != 1 {
		t.Fatalf("connected = %d", m.Connected())
	}

	notes := m.TakeNotices()
	if len(notes) != 3 {
		t.Fatalf("one notice per failed server, got %q", notes)
	}
	if len(m.TakeNotices()) != 0 {
		t.Fatal("notices are given once")
	}

	logText, err := os.ReadFile(st["local"].Log)
	if err != nil || !strings.Contains(string(logText), "mcpserver: started") {
		t.Fatalf("stderr log %q: %s %v", st["local"].Log, logText, err)
	}
	if filepath.Dir(st["local"].Log) != logs {
		t.Fatalf("log outside the log folder: %s", st["local"].Log)
	}
}

func TestMCPUserServerWinsAndStartIsIdempotent(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	m.Start(map[string]config.MCPServer{"tools": {Command: serverBin}}, "user")
	m.Start(map[string]config.MCPServer{"tools": {Command: "/bin/false"}, "extra": {Command: serverBin}}, "project")
	m.Start(map[string]config.MCPServer{"tools": {Command: serverBin}}, "user")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ts := m.Wait(ctx)
	if len(ts) != 20 {
		t.Fatalf("got %d tools", len(ts))
	}
	st := m.Status()
	if len(st) != 2 || st[0].Name != "tools" || st[0].Source != "user" || st[0].State != StateConnected || st[1].Source != "project" {
		t.Fatalf("status = %+v", st)
	}
	notes := m.TakeNotices()
	if len(notes) != 1 || !strings.Contains(notes[0], "same name") {
		t.Fatalf("notices = %q", notes)
	}
}

func TestMCPCloseStopsServers(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	m.Start(map[string]config.MCPServer{"a": {Command: serverBin}}, "user")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ts := m.Wait(ctx)
	if len(ts) == 0 {
		t.Fatal("not connected")
	}
	start := time.Now()
	m.Close()
	if time.Since(start) > 3*time.Second {
		t.Fatalf("close took %s", time.Since(start))
	}
	before := serverProcs()
	r := toolMap(ts)["a__echo"].Run(ctx, &tools.Env{}, map[string]any{"text": "x"})
	// A tool of a stopped server answers with an error at once and does not
	// start a server process that nothing would stop.
	if !r.IsError || !strings.Contains(r.Content, "stopped") {
		t.Fatalf("a tool call after Close: %+v", r)
	}
	if after := serverProcs(); after > before {
		t.Fatalf("a tool call after Close started the server again: %d -> %d processes", before, after)
	}
	m.Start(map[string]config.MCPServer{"b": {Command: serverBin}}, "user")
	if len(m.Status()) != 1 {
		t.Fatal("no new servers start after Close")
	}
}

// A problem found outside the manager (a project settings file that cannot
// be read) is reported once with the servers' own notices.
func TestMCPAddNotice(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	m.AddNotice("Not used until fixed: .kyro/settings.local.json")
	if n := m.TakeNotices(); len(n) != 1 || !strings.Contains(n[0], "settings.local.json") {
		t.Fatalf("notices = %q", n)
	}
	if n := m.TakeNotices(); len(n) != 0 {
		t.Fatalf("reported twice: %q", n)
	}
	var none *MCP
	none.AddNotice("ignored") // a session without extensions
}

func TestMCPHangingServerTimesOut(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	if m.timeout != 10*time.Second {
		t.Fatalf("the connect limit is %s, want 10 s", m.timeout)
	}
	m.timeout = time.Second
	start := time.Now()
	m.Start(map[string]config.MCPServer{"slow": {Command: serverBin, Args: []string{"--hang"}}}, "user")
	if time.Since(start) > time.Second {
		t.Fatal("Start must not wait for the connection")
	}
	m.WaitAll(context.Background())
	took := time.Since(start)
	if took < m.timeout || took > m.timeout+5*time.Second {
		t.Fatalf("connect limit: took %s", took)
	}
	s := m.Status()[0]
	if s.State != StateFailed || !strings.Contains(s.Err, "no answer within 1 seconds") {
		t.Fatalf("status = %+v", s)
	}
}

func keysOf(m map[string]tools.Tool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestMCPOverHTTP(t *testing.T) {
	t.Setenv("KYRO_TEST_TOKEN", "t0ken")
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		gotAuth = r.Header.Get("Authorization")
		if len(msg.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "search", "description": "Search the docs.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
				"annotations": map[string]any{"readOnlyHint": true}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "found it"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer srv.Close()

	m := NewMCP(t.TempDir(), t.TempDir())
	defer m.Close()
	m.Start(map[string]config.MCPServer{"docs": {URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer ${KYRO_TEST_TOKEN}"}}}, "project")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ts := m.Wait(ctx)
	if len(ts) != 1 || ts[0].Name() != "docs__search" {
		t.Fatalf("tools = %v", ts)
	}
	if r := ts[0].Run(ctx, &tools.Env{}, map[string]any{"q": "x"}); r.Content != "found it" {
		t.Fatalf("call = %+v", r)
	}
	if gotAuth != "Bearer t0ken" {
		t.Fatalf("${VAR} in headers not expanded: %q", gotAuth)
	}
	s := m.Status()[0]
	if s.Transport != "http" || s.Target != srv.URL || s.Log != "" || s.State != StateConnected {
		t.Fatalf("status = %+v", s)
	}
}

func TestCutKeepsCharacters(t *testing.T) {
	s := strings.Repeat("é", 10) // two bytes each
	got := cut(s, 5)
	if !utf8.ValidString(got) || got != "éé..." {
		t.Fatalf("cut = %q", got)
	}
}
