package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsKeepExtensionsOnSave(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.WriteFile(SettingsPath(), []byte(`{
  "providers": [{"name": "local", "base_url": "http://127.0.0.1:1/v1"}],
  "mcp_servers": {
    "files": {"command": "files-mcp", "args": ["--root", "."], "env": {"A": "${B}"}},
    "docs": {"url": "https://example.com/mcp", "headers": {"X-Key": "${K}"}, "enabled": false}
  },
  "hooks": {"pre_tool": [{"match": "run_shell_command", "command": "./guard.sh"}], "stop": [{"command": "true"}]}
}`), 0o600)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !s.MCPServers["files"].IsEnabled() || s.MCPServers["docs"].IsEnabled() || s.MCPServers["files"].Args[1] != "." {
		t.Fatalf("servers = %+v", s.MCPServers)
	}
	if s.Hooks.Count() != 2 || s.Hooks.PreTool[0].Match != "run_shell_command" {
		t.Fatalf("hooks = %+v", s.Hooks)
	}
	s.Effort = "low" // any change made in /settings
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(again.MCPServers) != 2 || again.MCPServers["docs"].Headers["X-Key"] != "${K}" || again.MCPServers["docs"].IsEnabled() || again.Hooks.Count() != 2 {
		t.Fatalf("lost on save: %+v %+v", again.MCPServers, again.Hooks)
	}

	// Settings without extensions do not grow empty keys.
	s2 := &Settings{}
	s2.defaults()
	if err := s2.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if strings.Contains(string(b), "hooks") || strings.Contains(string(b), "mcp_servers") {
		t.Fatalf("empty extensions were written: %s", b)
	}
}

func TestProjectExtensions(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".kyro"), 0o755)
	os.WriteFile(filepath.Join(root, ".kyro", "settings.json"), []byte(`{"mcp_servers": {"db": {"command": "db-mcp"}, "web": {"url": "https://a"}}, "hooks": {"post_tool": [{"command": "lint"}]}, "permissions": {"allow": ["glob"]}}`), 0o644)
	os.WriteFile(filepath.Join(root, ".kyro", "settings.local.json"), []byte(`{"mcp_servers": {"db": {"command": "db-mcp", "args": ["--local"]}}, "hooks": {"post_tool": [{"command": "local-lint"}]}}`), 0o644)
	servers, hooks, err := ProjectExtensions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || len(servers["db"].Args) != 1 || servers["web"].URL != "https://a" {
		t.Fatalf("servers = %+v", servers)
	}
	if len(hooks.PostTool) != 2 || hooks.PostTool[0].Command != "lint" || hooks.PostTool[1].Command != "local-lint" {
		t.Fatalf("hooks = %+v", hooks)
	}
	if s, h, err := ProjectExtensions(t.TempDir()); len(s) != 0 || h.Count() != 0 || err != nil {
		t.Fatal("a folder without settings has no extensions")
	}
	user := Hooks{Stop: []Hook{{Command: "a"}}}
	all := user.Append(Hooks{Stop: []Hook{{Command: "b"}}})
	if len(all.Stop) != 2 || len(user.Stop) != 1 {
		t.Fatal("Append must not change the receiver")
	}
}

func TestPluginSettings(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.PluginDisabled("tools") || s.SetPluginEnabled("tools", true) {
		t.Fatal("plugins are on unless listed")
	}
	if !s.SetPluginEnabled("tools", false) || !s.PluginDisabled("Tools") || s.SetPluginEnabled("TOOLS", false) {
		t.Fatalf("turning off: %v", s.PluginsDisabled)
	}
	s.SetPluginEnabled("other", false)
	// A plugin's hooks never reach the settings file.
	s.Hooks = Hooks{Stop: []Hook{{Command: "echo", Plugin: "tools", Dir: "/x"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(b), `"plugins_disabled": [`) || strings.Contains(string(b), "/x") {
		t.Fatalf("saved:\n%s", b)
	}
	again, _ := Load()
	if !again.PluginDisabled("tools") || !again.SetPluginEnabled("tools", true) || again.PluginDisabled("tools") || !again.PluginDisabled("other") {
		t.Fatalf("after load: %v", again.PluginsDisabled)
	}
	if PluginsDir() != filepath.Join(Dir(), "plugins") || ProjectPluginsDir("/p") != filepath.Join("/p", ".kyro", "plugins") {
		t.Fatal("plugin folders")
	}
}
