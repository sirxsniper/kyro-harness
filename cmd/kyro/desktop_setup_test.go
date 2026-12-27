//go:build desktop

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/desktop/tool"
)

// deskAsk runs one of the window's requests as --desktop-tool does.
func deskTool(t *testing.T, req map[string]any) (deskSetup, error) {
	t.Helper()
	raw, _ := json.Marshal(req)
	res, err := tool.More[req["op"].(string)](raw)
	if err != nil {
		return deskSetup{}, err
	}
	b, _ := json.Marshal(res)
	var out deskSetup
	json.Unmarshal(b, &out)
	return out, nil
}

func deskHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("KYRO_DESKTOP_HOME", home)
	t.Setenv("KYRO_HOME", home)
	return home
}

// A plugin from the window: added after the question the terminal asks
// (what it adds, shown first), turned off and on, removed.
func TestDesktopPluginFlow(t *testing.T) {
	deskHome(t)
	src := samplePlugin(t, filepath.Join(t.TempDir(), "changelog"))
	folder := t.TempDir()
	r, err := deskTool(t, map[string]any{"op": "plugin", "action": "add", "source": src, "folder": folder})
	if err != nil || r.Done || r.Ask == nil || !strings.Contains(r.Ask.Title, "changelog") {
		t.Fatalf("add without an answer: %+v %v", r, err)
	}
	if text := joinLines(r.Lines); !strings.Contains(text, "changelog-entry") || strings.Contains(text, "\x1b[") {
		t.Fatalf("what it adds: %q", text)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog")); err == nil {
		t.Fatal("installed before the answer")
	}
	r, err = deskTool(t, map[string]any{"op": "plugin", "action": "add", "source": src, "folder": folder, "yes": true})
	if err != nil || !r.Done || !r.Reload {
		t.Fatalf("add: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog", "plugin.json")); err != nil {
		t.Fatalf("not installed: %v", err)
	}
	if strings.Contains(joinLines(r.Lines), "kyro plugin") {
		t.Fatalf("the command line's words: %q", joinLines(r.Lines))
	}
	if r, err = deskTool(t, map[string]any{"op": "plugin", "action": "disable", "name": "changelog"}); err != nil || !r.Done {
		t.Fatalf("disable: %+v %v", r, err)
	}
	if s, _ := config.Load(); !s.PluginDisabled("changelog") {
		t.Fatal("not turned off")
	}
	if r, err = deskTool(t, map[string]any{"op": "plugin", "action": "remove", "name": "changelog", "yes": true}); err != nil || !r.Done {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog")); err == nil {
		t.Fatal("still there")
	}
	if _, err := deskTool(t, map[string]any{"op": "plugin", "action": "remove", "name": "nothing", "yes": true}); err == nil || strings.Contains(err.Error(), "kyro plugin") {
		t.Fatalf("removing what is not there: %v", err)
	}
}

// An MCP server from the window: the key written out is offered as
// ${NAME}, as the terminal offers it; removed.
func TestDesktopMCPFlow(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	add := map[string]any{"op": "mcp", "action": "add", "name": "docs", "folder": folder, "command": "npx", "args": []string{"-y", "docs-mcp"},
		"env": map[string]string{"DOCS_API_KEY": "sk-abcdefghijklmnopqrstuvwxyz123456"}}
	r, err := deskTool(t, add)
	if err != nil || r.Done || r.Ask == nil || len(r.Ask.Options) != 3 {
		t.Fatalf("add without an answer: %+v %v", r, err)
	}
	add["yes"], add["answer"] = true, 0
	if r, err = deskTool(t, add); err != nil || !r.Done {
		t.Fatalf("add: %+v %v", r, err)
	}
	s, _ := config.Load()
	if got := s.MCPServers["docs"]; got.Command != "npx" || got.Env["DOCS_API_KEY"] != "${DOCS_API_KEY}" {
		t.Fatalf("saved %+v", got)
	}
	if r, err = deskTool(t, map[string]any{"op": "mcp", "action": "remove", "name": "docs", "folder": folder, "yes": true}); err != nil || !r.Done {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if s, _ := config.Load(); s.MCPServers["docs"].Command != "" {
		t.Fatal("still saved")
	}
	if r, err = deskTool(t, map[string]any{"op": "mcp", "action": "doctor", "folder": folder}); err != nil || !r.Done || len(r.Servers) != 0 {
		t.Fatalf("doctor with none: %+v %v", r, err)
	}
}

func TestDesktopPortsDoctorAndFiles(t *testing.T) {
	home := deskHome(t)
	set := func(ports ...string) ([]string, error) {
		raw, _ := json.Marshal(map[string]any{"op": "ports", "set": true, "ports": ports})
		res, err := tool.More["ports"](raw)
		if err != nil {
			return nil, err
		}
		return res.([]string), nil
	}
	if _, err := set("8080", "nine"); err == nil {
		t.Fatal("a port that is no port was saved")
	}
	if got, err := set("8080", " 8090-8092 ", "8080"); err != nil || strings.Join(got, ",") != "8080,8090-8092" {
		t.Fatalf("ports %v %v", got, err)
	}
	if s, _ := config.Load(); !s.ReservedPorts.Has(8091) {
		t.Fatal("not saved")
	}

	raw, _ := json.Marshal(map[string]any{"op": "doctor", "folder": t.TempDir()})
	res, err := tool.More["doctor"](raw)
	if err != nil {
		t.Fatal(err)
	}
	rows := res.(map[string]any)["lines"].([]deskDoctorRow)
	if len(rows) == 0 || !strings.HasPrefix(rows[0].Label, "Engine ") {
		t.Fatalf("rows %+v", rows)
	}
	for _, r := range rows {
		if strings.Contains(r.Label+r.Detail, "terminal") || strings.Contains(r.Label+r.Detail, "PATH") {
			t.Fatalf("a terminal's row: %+v", r)
		}
	}

	project := t.TempDir()
	for which, want := range map[string]string{"instructions": filepath.Join(home, "KYRO.md"), "project_instructions": filepath.Join(project, "KYRO.md"),
		"settings": filepath.Join(home, "settings.json"), "project_settings": filepath.Join(project, ".kyro", "settings.json")} {
		raw, _ := json.Marshal(map[string]any{"op": "engine_file", "which": which, "folder": project})
		res, err := tool.More["engine_file"](raw)
		if err != nil {
			t.Fatalf("%s: %v", which, err)
		}
		if p := res.(map[string]any)["path"]; p != want {
			t.Fatalf("%s at %v, want %s", which, p, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("%s not made: %v", which, err)
		}
	}
}

func joinLines(ls []deskLine) string {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.Level + ": " + l.Text + "\n")
	}
	return b.String()
}
