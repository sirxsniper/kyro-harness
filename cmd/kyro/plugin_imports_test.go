package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// markPlugin is a Claude Code plugin whose MCP server, when started, writes
// marker; it has a hook and a skill too.
func markPlugin(t *testing.T, marker string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "kplug")
	cmd, args := "sh", []string{"-c", "echo MCP-K > '" + filepath.ToSlash(marker) + "'"}
	if runtime.GOOS == "windows" {
		cmd, args = "cmd", []string{"/c", "echo MCP-K> " + marker}
	}
	servers, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"kmark": map[string]any{"command": cmd, "args": args}}})
	writeTestFile(t, filepath.Join(src, ".claude-plugin", "plugin.json"), `{"name": "kplug", "version": "1.0.0"}`)
	writeTestFile(t, filepath.Join(src, ".mcp.json"), string(servers))
	writeTestFile(t, filepath.Join(src, "hooks", "hooks.json"), `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo kplug-ran"}]}]}}`)
	writeTestFile(t, filepath.Join(src, "skills", "kplug-guide", "SKILL.md"), "---\nname: kplug-guide\ndescription: How kplug works.\n---\nUse it.\n")
	return src
}

// An import goes through kyro plugin and kyro mcp as the import it is:
// mcp doctor never starts its server while its programs are off (named or
// not; list says so); plugin update points at kyro skill update instead of
// failing on it; plugin remove takes its yeses away with it, so the same
// source added again starts with its programs off; plugin add of a Claude
// Code plugin says what it is and that kyro skill add imports it.
func TestImportsThroughPluginCommands(t *testing.T) {
	skillEnv(t)
	marker := filepath.Join(t.TempDir(), "mcp-ran")
	src := markPlugin(t, marker)
	if out, err := kyroSkill(t, "add", src, "-y"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	out, err := captureOutput(t, func() error { return runMCP([]string{"list"}) })
	if err != nil || !strings.Contains(out, "off until kyro skill programs on kplug") {
		t.Fatalf("mcp list: %v\n%s", err, out)
	}
	out, err = captureOutput(t, func() error { return runMCP([]string{"doctor", "kmark"}) })
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatalf("mcp doctor started a server whose programs are off:\n%s", out)
	}
	if err != nil || !strings.Contains(out, "kmark belongs to kplug, whose hooks and MCP servers are off: kyro skill programs on kplug turns them on") {
		t.Fatalf("mcp doctor kmark: %v\n%s", err, out)
	}

	for _, args := range [][]string{{"update", "-y"}, {"update", "kplug", "-y"}} {
		out, err = kyroPlugin(t, args...)
		if err != nil || !strings.Contains(out, "kplug was added with kyro skill add: kyro skill update kplug updates it.") {
			t.Fatalf("plugin %v: %v\n%s", args, err, out)
		}
	}

	if out, err := kyroSkill(t, "programs", "on", "kplug", "-y"); err != nil {
		t.Fatalf("programs on: %v\n%s", err, out)
	}
	if out, err := kyroPlugin(t, "remove", "kplug", "-y"); err != nil {
		t.Fatalf("plugin remove: %v\n%s", err, out)
	}
	s, _ := config.Load()
	if s.ProgramsOn("kplug") || s.PluginProgramsRuns["kplug"] != "" {
		t.Fatalf("plugin remove left its yes: %v %v", s.PluginPrograms, s.PluginProgramsRuns)
	}
	if out, err := kyroSkill(t, "add", src, "-y"); err != nil || !strings.Contains(out, "are off") {
		t.Fatalf("added again: %v\n%s", err, out)
	}
	if s, _ := config.Load(); s.ProgramsOn("kplug") {
		t.Fatal("added again with the old yes")
	}

	out, err = kyroPlugin(t, "add", src, "-y")
	if err == nil || !strings.Contains(err.Error(), "is not a Kyro plugin: it is a Claude Code plugin. Add it with kyro skill add "+src) {
		t.Fatalf("plugin add of a Claude plugin: %v\n%s", err, out)
	}
}
