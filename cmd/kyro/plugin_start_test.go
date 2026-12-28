package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// TestPluginsLoadAtStart starts Kyro headless against a fake model server
// and checks what reaches the model: the plugins' skills, command, hook and
// MCP tools, the project's plugin once trusted, and nothing from a disabled
// or broken plugin.
func TestPluginsLoadAtStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hooks use sh")
	}
	bin := filepath.Join(t.TempDir(), "mcpserver")
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin); err != nil {
		gobin = "go"
	}
	if out, err := exec.Command(gobin, "build", "-o", bin, "../../internal/mcp/testdata/mcpserver").CombinedOutput(); err != nil {
		t.Fatalf("building the test MCP server: %v\n%s", err, out)
	}

	type request struct {
		Messages []provider.Message `json:"messages"`
		Tools    []provider.ToolDef `json:"tools"`
	}
	var mu sync.Mutex
	var seen []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			fmt.Fprint(w, `{"data": [{"id": "qwen3.8-flash-next", "context_length": 262144}]}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var req request
			json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			seen = append(seen, req)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done. Not verified: nothing to check.\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	home, project := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{
  "providers": [{"name": "fake", "base_url": "`+srv.URL+`/v1"}],
  "model": {"provider": "fake", "model": "qwen3.8-flash-next"},
  "plugins_disabled": ["quiet"]
}`)
	kit := filepath.Join(home, "plugins", "kit")
	writeTestFile(t, filepath.Join(kit, "plugin.json"), `{
  "name": "kit",
  "version": "1.0.0",
  "hooks": {"session_start": [{"command": "echo \"kit hook in $KYRO_PLUGIN_DIR\""}]},
  "mcp_servers": {"kit": {"command": "`+bin+`"}}
}`)
	writeTestFile(t, filepath.Join(kit, "skills", "kit-guide", "SKILL.md"), "---\nname: kit-guide\ndescription: How to use the kit. Use when the kit is mentioned.\n---\nUse it well.\n")
	writeTestFile(t, filepath.Join(kit, "commands", "kit-run.md"), "---\ndescription: Run the kit\n---\nRun the kit on $ARGUMENTS.\n")
	quiet := filepath.Join(home, "plugins", "quiet")
	writeTestFile(t, filepath.Join(quiet, "plugin.json"), `{"name": "quiet", "hooks": {"session_start": [{"command": "echo quiet hook"}]}}`)
	writeTestFile(t, filepath.Join(quiet, "skills", "quiet-skill", "SKILL.md"), "---\nname: quiet-skill\ndescription: Should not load.\n---\nx\n")
	writeTestFile(t, filepath.Join(home, "plugins", "broken", "plugin.json"), `{"name": "broken"`)
	writeTestFile(t, filepath.Join(project, ".kyro", "plugins", "team", "plugin.json"), `{"name": "team"}`)
	writeTestFile(t, filepath.Join(project, ".kyro", "plugins", "team", "skills", "team-way", "SKILL.md"), "---\nname: team-way\ndescription: The team's way. Use for team work.\n---\nx\n")

	t.Chdir(project)
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"kyro", "--trust", "-p", "/kit-run 1.2.0"}
	out, err := captureOutput(t, run)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Done.") || !strings.Contains(out, filepath.Join("plugins", "broken")+" is not loaded: plugin.json: line 1") {
		t.Fatalf("output:\n%s", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("the model was never asked")
	}
	first := seen[0]
	system := fmt.Sprint(first.Messages[0].Content)
	for _, want := range []string{"- kit-guide: How to use the kit.", "- team-way: The team's way.", "- create-plugin: ", "# Session start", "kit hook in " + kit} {
		if !strings.Contains(system, want) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
	if strings.Contains(system, "quiet") {
		t.Error("a disabled plugin's skill and hook stay out")
	}
	if last := fmt.Sprint(first.Messages[len(first.Messages)-1].Content); !strings.Contains(last, "Run the kit on 1.2.0.") {
		t.Errorf("the plugin's command did not run: %q", last)
	}
	var names []string
	for _, td := range first.Tools {
		names = append(names, td.Function.Name)
	}
	if list := strings.Join(names, ","); !strings.Contains(list, "kit__echo") || !strings.Contains(list, "skill") {
		t.Errorf("tools lack the plugin's MCP tools or the skill tool: %s", list)
	}
}

// An imported plugin (kyro skill add) loads its skills at once, but its
// hooks and MCP servers only once its programs are on; what its
// session_start hook prints then rides on the first user message, never the
// system prompt (§5.2, §5.9).
func TestImportedPluginAtStart(t *testing.T) {
	type request struct {
		Messages []provider.Message `json:"messages"`
		Tools    []provider.ToolDef `json:"tools"`
	}
	var mu sync.Mutex
	var seen []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			fmt.Fprint(w, `{"data": [{"id": "qwen3.8-flash-next", "context_length": 262144}]}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var req request
			json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			seen = append(seen, req)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done. Not verified: nothing to check.\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{
  "providers": [{"name": "fake", "base_url": "`+srv.URL+`/v1"}],
  "model": {"provider": "fake", "model": "qwen3.8-flash-next"},
  "plugin_programs_on": ["rules"]
}`)
	for _, name := range []string{"rules", "quietrules"} {
		dir := filepath.Join(home, "plugins", name)
		writeTestFile(t, filepath.Join(dir, "plugin.json"), `{"name": "`+name+`", "hooks": {"session_start": [{"command": "echo `+name+` hook says hi"}]}}`)
		writeTestFile(t, filepath.Join(dir, "skills", name+"-guide", "SKILL.md"), "---\nname: "+name+"-guide\ndescription: How "+name+" works.\n---\nx\n")
		writeTestFile(t, filepath.Join(dir, ".kyro-source.json"), `{"kind": "git", "source": "https://github.com/acme/`+name+`.git", "format": "claude-plugin", "harness": "claude"}`)
	}
	t.Chdir(project)
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"kyro", "--trust", "-p", "hello"}
	out, err := captureOutput(t, run)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("the model was never asked")
	}
	system := fmt.Sprint(seen[0].Messages[0].Content)
	last := fmt.Sprint(seen[0].Messages[len(seen[0].Messages)-1].Content)
	for _, want := range []string{"- rules-guide: How rules works.", "- quietrules-guide: How quietrules works."} {
		if !strings.Contains(system, want) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
	if strings.Contains(system, "hook says hi") || strings.Contains(system, "# Session start") {
		t.Errorf("an imported hook's words are not in the system prompt:\n%s", system)
	}
	if !strings.Contains(last, "[Kyro] The plugin rules's session start says: rules hook says hi") {
		t.Errorf("the first message lacks the imported hook's words: %q", last)
	}
	if strings.Contains(last, "quietrules hook") {
		t.Errorf("an import whose programs are off runs no hook: %q", last)
	}
}
