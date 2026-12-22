package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

const mcpKey = "s3cr3t9f8e7d6c5b4a3210"

// mcpCmd runs `kyro mcp args…` and returns what it printed. The key never
// shows, whatever was asked for.
func mcpCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, err := captureOutput(t, func() error { return runMCP(args) })
	if strings.Contains(out, mcpKey) || err != nil && strings.Contains(err.Error(), mcpKey) {
		t.Fatalf("kyro mcp %v shows the key:\n%s\n%v", args, out, err)
	}
	return out, err
}

// answerChoice answers the question with several answers.
func answerChoice(t *testing.T, i int) *[]string {
	t.Helper()
	old, seen := choose, new([]string)
	choose = func(title, detail string, options []string) (int, error) {
		*seen = options
		return i, nil
	}
	t.Cleanup(func() { choose = old })
	return seen
}

func savedServers(t *testing.T) map[string]config.MCPServer {
	t.Helper()
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return s.MCPServers
}

func TestMCPAddShowsAsksAndSaves(t *testing.T) {
	_, _, answer, asked := pluginEnv(t)
	*answer = false
	out, err := mcpCmd(t, "add", "files", "--env", "LANG=en_GB", "--", "npx", "-y", "thing", "--env", "x=1")
	if err != nil || *asked != 1 || len(savedServers(t)) != 0 || !strings.Contains(out, "Not added.") {
		t.Fatalf("said no: %v, asked %d, saved %v\n%s", err, *asked, savedServers(t), out)
	}
	for _, want := range []string{`"files": {`, `"command": "npx"`, `"LANG": "en_GB"`, `"--env"`} {
		if !strings.Contains(out, want) {
			t.Errorf("not shown: %s\n%s", want, out)
		}
	}
	*answer = true
	if _, err := mcpCmd(t, "add", "files", "--env", "LANG=en_GB", "--", "npx", "-y", "thing", "--env", "x=1"); err != nil {
		t.Fatal(err)
	}
	got := savedServers(t)["files"]
	if got.Command != "npx" || !slices.Equal(got.Args, []string{"-y", "thing", "--env", "x=1"}) || got.Env["LANG"] != "en_GB" {
		t.Fatalf("saved %+v", got)
	}
	if _, err := mcpCmd(t, "add", "files", "-y", "--", "other"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("added twice: %v", err)
	}
	if savedServers(t)["files"].Command != "npx" {
		t.Error("the first one was written over")
	}
	*asked = 0
	out, err = mcpCmd(t, "add", "docs", "--url=http://docs.example.com/mcp", "--header", "X-Team: a b", "-y")
	if got := savedServers(t)["docs"]; err != nil || *asked != 0 || got.URL != "http://docs.example.com/mcp" || got.Headers["X-Team"] != "a b" {
		t.Fatalf("asked %d, saved %+v, %v", *asked, got, err)
	}
	if !strings.Contains(out, "http, not https") {
		t.Errorf("plain http is not named:\n%s", out)
	}
}

// A key written out is offered as ${NAME}: taken, kept as it is, or not
// added; -y keeps it and says so.
func TestMCPAddKeepsAKeyOut(t *testing.T) {
	home, _, _, asked := pluginEnv(t)
	t.Setenv("DOCS_TOKEN", "")
	os.Unsetenv("DOCS_TOKEN")
	add := func(name string, more ...string) (string, error) {
		return mcpCmd(t, append([]string{"add", name, "--url", "https://docs.example.com/mcp", "--header", "Authorization=Bearer " + mcpKey}, more...)...)
	}
	seen := answerChoice(t, 2)
	if out, err := add("docs"); err != nil || len(savedServers(t)) != 0 || !strings.Contains(out, "Bearer ••••3210") {
		t.Fatalf("cancelled: %v, %v\n%s", err, savedServers(t), out)
	}
	if len(*seen) != 3 || !strings.Contains((*seen)[0], "${DOCS_TOKEN}") || *asked != 0 {
		t.Fatalf("offered %q, other questions %d", *seen, *asked)
	}
	answerChoice(t, 0)
	out, err := add("docs")
	if err != nil || savedServers(t)["docs"].Headers["Authorization"] != "Bearer ${DOCS_TOKEN}" {
		t.Fatalf("saved %v, %v", savedServers(t), err)
	}
	if !strings.Contains(out, "DOCS_TOKEN is not set in your environment") {
		t.Errorf("not said that it has to be set:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "settings.json")); strings.Contains(string(b), mcpKey) {
		t.Fatalf("the key is in the file:\n%s", b)
	}
	answerChoice(t, 1)
	if _, err := add("docs2"); err != nil || savedServers(t)["docs2"].Headers["Authorization"] != "Bearer "+mcpKey {
		t.Fatalf("saved %v, %v", savedServers(t), err)
	}
	if out, err := add("docs3", "-y"); err != nil || savedServers(t)["docs3"].Headers["Authorization"] != "Bearer "+mcpKey || !strings.Contains(out, "A key is saved in the file as it is.") {
		t.Fatalf("saved %v, %v\n%s", savedServers(t), err, out)
	}
	if out, _ := mcpCmd(t, "list"); !strings.Contains(out, "3 MCP servers") {
		t.Errorf("list:\n%s", out)
	}
}

func TestMCPProjectServers(t *testing.T) {
	_, project, _, _ := pluginEnv(t)
	file := filepath.Join(project, ".kyro", "settings.json")
	writeTestFile(t, file, `{"allow": ["Bash(ls)"], "mcp_servers": {"team": {"command": "team-server"}}}`)
	out, err := mcpCmd(t, "add", "more", "--project", "-y", "--", "more-server")
	if err != nil || !strings.Contains(out, "once the folder is trusted") || config.IsTrusted(project) {
		t.Fatalf("%v\n%s", err, out)
	}
	var f struct {
		Allow   []string                    `json:"allow"`
		Servers map[string]config.MCPServer `json:"mcp_servers"`
	}
	b, _ := os.ReadFile(file)
	if err := json.Unmarshal(b, &f); err != nil || len(f.Servers) != 2 || f.Servers["more"].Command != "more-server" || len(f.Allow) != 1 {
		t.Fatalf("file: %v\n%s", err, b)
	}
	if len(savedServers(t)) != 0 {
		t.Fatalf("in the user's settings: %v", savedServers(t))
	}

	// Before the folder is trusted its servers are not shown or started.
	out, _ = mcpCmd(t, "list")
	if strings.Contains(out, "team-server") || !strings.Contains(out, saidUntrusted) {
		t.Errorf("list, not trusted:\n%s", out)
	}
	if _, err := mcpCmd(t, "doctor", "team"); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Errorf("doctor, not trusted: %v", err)
	}
	if err := config.Trust(project); err != nil {
		t.Fatal(err)
	}
	if out, _ := mcpCmd(t, "list"); !strings.Contains(out, "team-server") || !strings.Contains(out, "project · stdio · on") {
		t.Errorf("list, trusted:\n%s", out)
	}
	// One of the user's own with the same name wins, as at a start.
	if _, err := mcpCmd(t, "add", "team", "-y", "--", "mine"); err != nil {
		t.Fatal(err)
	}
	if out, _ := mcpCmd(t, "list"); !strings.Contains(out, "not used: yours has the same name") {
		t.Errorf("list, both:\n%s", out)
	}

	if _, err := mcpCmd(t, "remove", "more"); err == nil || !strings.Contains(err.Error(), "--project") {
		t.Errorf("removed the project's without --project: %v", err)
	}
	if _, err := mcpCmd(t, "remove", "team", "--project", "-y"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(file)
	if strings.Contains(string(b), "team-server") || !strings.Contains(string(b), "more-server") || savedServers(t)["team"].Command != "mine" {
		t.Errorf("after remove:\n%s\n%v", b, savedServers(t))
	}
}

func TestMCPRemoveAsks(t *testing.T) {
	_, _, answer, asked := pluginEnv(t)
	mcpCmd(t, "add", "docs", "-y", "--", "docs-server", "--token", mcpKey)
	*answer = false
	if out, err := mcpCmd(t, "remove", "docs"); err != nil || *asked != 1 || len(savedServers(t)) != 1 || !strings.Contains(out, "Kept docs.") {
		t.Fatalf("%v, asked %d\n%s", err, *asked, out)
	}
	if _, err := mcpCmd(t, "rm", "docs", "-y"); err != nil || *asked != 1 || len(savedServers(t)) != 0 {
		t.Fatalf("%v, asked %d, left %v", err, *asked, savedServers(t))
	}
	if _, err := mcpCmd(t, "remove", "docs"); err == nil || !strings.Contains(err.Error(), "no MCP server called docs") {
		t.Errorf("%v", err)
	}
}

// answerMCP is an MCP server over HTTP with one tool.
func answerMCP(w http.ResponseWriter, r *http.Request) {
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
}

func TestMCPDoctor(t *testing.T) {
	pluginEnv(t)
	docs := httptest.NewServer(http.HandlerFunc(answerMCP))
	defer docs.Close()
	if out, err := mcpCmd(t, "doctor"); err != nil || !strings.Contains(out, "No MCP servers to try.") {
		t.Fatalf("%v\n%s", err, out)
	}
	mcpCmd(t, "add", "docs", "-y", "--url", docs.URL)
	if out, err := mcpCmd(t, "doctor"); err != nil || !strings.Contains(out, "connected in") || !strings.Contains(out, "docs__search") {
		t.Fatalf("%v\n%s", err, out)
	}
	mcpCmd(t, "add", "bad", "-y", "--", "git", "no-such-word-"+mcpKey)
	out, err := mcpCmd(t, "doctor", "bad")
	if err == nil || !strings.Contains(err.Error(), "1 MCP server could not be used") || !strings.Contains(out, "the last lines it wrote:") || !strings.Contains(out, "not a git command") {
		t.Errorf("%v\n%s", err, out)
	}
	// One that is off is left alone, unless it is named.
	s, _ := config.Load()
	s.EditMCPServers(func(all map[string]config.MCPServer) error {
		off := false
		all["bad"] = config.MCPServer{Command: "git", Enabled: &off}
		return nil
	})
	if out, err := mcpCmd(t, "doctor"); err != nil || !strings.Contains(out, "off, not tried") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := mcpCmd(t, "doctor", "bad"); err == nil {
		t.Error("the named one was not tried")
	}
	if _, err := mcpCmd(t, "doctor", "none"); err == nil || !strings.Contains(err.Error(), "no MCP server called none") {
		t.Errorf("%v", err)
	}
}

// What is wrong with a command line is said before anything is asked.
func TestMCPArguments(t *testing.T) {
	_, _, _, asked := pluginEnv(t)
	for line, want := range map[string]string{
		"add":                                  "usage: kyro mcp add",
		"add x":                                "say what to run",
		"add x --":                             "say what to run",
		"add x npx -y thing":                   "kyro mcp add x -- npx",
		"add x npx thing":                      "kyro mcp add x -- npx",
		"add x --url docs.example.com":         "full address",
		"add x --url ftp://docs.example.com":   "full address",
		"add x --url https://a.example -- npx": "not both",
		"add x --url https://a.example --env A=1":  "--env goes with a command",
		"add x --header A=1 -- npx":                "--header goes with --url",
		"add x --client-id a -- npx":               "--client-id goes with --url",
		"login x --client-id a":                    "are for kyro mcp add",
		"login":                                    "usage: kyro mcp login",
		"logout x y":                               "usage: kyro mcp logout",
		"add x --env A -- npx":                     "--env needs NAME=value",
		"add x --url https://a.example --header A": "--header needs NAME=value",
		"add x --url":                              "--url needs a value",
		"add x --port 1 -- npx":                    "unknown option --port",
		"add ../x -- npx":                          "a server's name is",
		"list x":                                   "usage: kyro mcp list",
		"remove":                                   "usage: kyro mcp remove",
		"remove x --url https://a.example":         "are for kyro mcp add",
		"doctor a b":                               "usage: kyro mcp doctor",
		"start":                                    "unknown mcp command",
	} {
		if _, err := mcpCmd(t, strings.Fields(line)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("kyro mcp %s: %v, want %q", line, err, want)
		}
	}
	if *asked != 0 || len(savedServers(t)) != 0 {
		t.Errorf("asked %d, saved %v", *asked, savedServers(t))
	}
	for _, line := range []string{"", "help", "add x --help"} {
		if out, err := mcpCmd(t, strings.Fields(line)...); err != nil || !strings.Contains(out, "kyro mcp doctor [name]") {
			t.Errorf("kyro mcp %s: %v\n%s", line, err, out)
		}
	}
}
