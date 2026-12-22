package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A server added or removed goes into settings.json as it is now: what
// another terminal saved since this process started stays.
func TestEditMCPServersKeepsOthers(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.WriteFile(SettingsPath(), []byte(`{"mode":"auto","mcp_servers":{"a":{"command":"a"}}}`), 0o600)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// Another terminal adds b and changes the mode.
	other, _ := Load()
	other.Mode = "ask"
	if err := other.EditMCPServers(func(m map[string]MCPServer) error { m["b"] = MCPServer{Command: "b"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.EditMCPServers(func(m map[string]MCPServer) error { m["c"] = MCPServer{URL: "https://c.example/mcp"}; return nil }); err != nil {
		t.Fatal(err)
	}
	got, _ := Load()
	if len(got.MCPServers) != 3 || got.Mode != "ask" {
		t.Fatalf("servers %v, mode %q", got.MCPServers, got.Mode)
	}
	// Back to what this process first read: still a change to the file.
	if err := s.EditMCPServers(func(m map[string]MCPServer) error { delete(m, "b"); delete(m, "c"); return nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ = Load(); len(got.MCPServers) != 1 || got.MCPServers["a"].Command != "a" {
		t.Fatalf("after removing: %v", got.MCPServers)
	}
	// An error changes nothing, in the file or in memory.
	if err := s.EditMCPServers(func(m map[string]MCPServer) error { delete(m, "a"); return errors.New("no") }); err == nil {
		t.Fatal("the error was lost")
	}
	if got, _ = Load(); len(got.MCPServers) != 1 || len(s.MCPServers) != 1 {
		t.Fatal("a refused change was saved")
	}
	// The last one goes, and the field with it.
	if err := s.EditMCPServers(func(m map[string]MCPServer) error { delete(m, "a"); return nil }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(SettingsPath()); strings.Contains(string(b), "mcp_servers") {
		t.Errorf("an empty list is left:\n%s", b)
	}
}

// The project's file keeps its other settings, those Kyro does not know
// too, and their order.
func TestProjectMCPServerFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".kyro", "settings.json")
	if err := AddProjectMCPServer(root, "docs", MCPServer{URL: "https://docs.example/mcp?a=1&b=2"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if want := "{\n  \"mcp_servers\": {\n    \"docs\": {\n      \"url\": \"https://docs.example/mcp?a=1&b=2\"\n    }\n  }\n}\n"; string(b) != want {
		t.Fatalf("got\n%s", b)
	}
	os.WriteFile(path, []byte(`{"zeta":1,"mcp_servers":{"z":{"command":"z","note":"mine"}},"permissions":{"allow":["b","a"]}}`), 0o644)
	os.WriteFile(filepath.Join(root, ".kyro", "settings.local.json"), []byte(`{"mcp_servers":{"docs":{"command":"local"}},"hooks":{}}`), 0o644)
	if err := AddProjectMCPServer(root, "docs", MCPServer{Command: "shared"}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	text := string(b)
	at := func(s string) int { return strings.Index(text, s) }
	if !(at("zeta") >= 0 && at("zeta") < at("mcp_servers") && at(`"note": "mine"`) > 0 && at(`"z"`) < at(`"docs"`) && at(`"docs"`) < at("permissions")) {
		t.Fatalf("lost or moved something:\n%s", text)
	}
	s, files, err := ProjectMCPServer(root, "docs")
	if err != nil || s.Command != "local" || len(files) != 2 {
		t.Fatalf("found %+v in %v, %v", s, files, err)
	}
	if err := RemoveProjectMCPServer(root, "docs"); err != nil {
		t.Fatal(err)
	}
	if _, files, _ := ProjectMCPServer(root, "docs"); len(files) != 0 {
		t.Errorf("still in %v", files)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".kyro", "settings.local.json")); !strings.Contains(string(b), "hooks") || strings.Contains(string(b), "mcp_servers") {
		t.Errorf("local file:\n%s", b)
	}
}

func TestProjectMCPServerLeavesBrokenFile(t *testing.T) {
	for _, text := range []string{`{"mcp_servers": {`, `[1]`, `{"mcp_servers": []}`} {
		root := t.TempDir()
		path := filepath.Join(root, ".kyro", "settings.json")
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
		if err := AddProjectMCPServer(root, "a", MCPServer{Command: "a"}); err == nil {
			t.Errorf("%s: no error", text)
		}
		if b, _ := os.ReadFile(path); string(b) != text {
			t.Errorf("%s became %s", text, b)
		}
	}
}
