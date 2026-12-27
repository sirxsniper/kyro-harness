package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The setup requests reach the engine as the core's program takes them
// (cmd/kyro/desktop_setup.go), checked first; its answer comes back whole.
func TestSetupRequests(t *testing.T) {
	var got map[string]any
	d := testDesktop(t, func(req map[string]any, out any) error {
		got = req
		ans := map[string]any{"done": false, "lines": []any{map[string]any{"level": "text", "text": "changelog 1.0.0"}},
			"ask": map[string]any{"title": "Install the plugin changelog?", "detail": "It adds instructions only.", "options": []string{"Yes, install it", "No"}}}
		b, _ := json.Marshal(ans)
		return json.Unmarshal(b, out)
	})
	r, err := d.Plugin(api.PluginRequest{Action: "add", Source: "https://example.com/changelog.git", Folder: `C:\work\shop`})
	if err != nil || r.Ask == nil || r.Ask.Options[0] != "Yes, install it" || len(r.Lines) != 1 {
		t.Fatalf("plugin add: %+v %v", r, err)
	}
	if got["op"] != "plugin" || got["action"] != "add" || got["source"] != "https://example.com/changelog.git" || got["yes"] != nil {
		t.Fatalf("the request: %v", got)
	}
	if _, err := d.Plugin(api.PluginRequest{Action: "explode"}); err == nil {
		t.Fatal("an unknown action was sent")
	}
	if _, err := d.Plugin(api.PluginRequest{Action: "remove", Name: "x", Project: true}); err == nil {
		t.Fatal("a project's plugin without the project")
	}
	if _, err := d.MCPServer(api.MCPRequest{Action: "add", Folder: "relative"}); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Fatalf("a relative folder: %v", err)
	}
	if _, err := d.MCPServer(api.MCPRequest{Action: "remove"}); err == nil {
		t.Fatal("removing no server")
	}
	if _, err := d.MCPServer(api.MCPRequest{Action: "add", Name: "docs", Command: "npx", Args: []string{"-y", "docs"}, Env: map[string]string{"K": "v"}, Yes: true, Answer: 1}); err != nil {
		t.Fatal(err)
	}
	if got["op"] != "mcp" || got["command"] != "npx" || got["answer"] != float64(1) || got["env"].(map[string]any)["K"] != "v" {
		t.Fatalf("the request: %v", got)
	}
	if _, err := d.OpenEngineFile(api.EngineFileRequest{Which: "passwords"}); err == nil {
		t.Fatal("a file the engine does not keep")
	}
	if _, err := d.OpenEngineFile(api.EngineFileRequest{Which: "project_settings"}); err == nil {
		t.Fatal("a project's file without the project")
	}
}

func TestDoctorAndPorts(t *testing.T) {
	d := testDesktop(t, func(req map[string]any, out any) error {
		var ans any
		switch req["op"] {
		case "doctor":
			ans = map[string]any{"lines": []any{map[string]any{"group": "Kyro Desktop", "label": "Engine v0.1.80", "level": "ok"}}}
		case "ports":
			if req["set"] == true {
				ans = req["ports"]
			} else {
				ans = []string{"8080"}
			}
		}
		b, _ := json.Marshal(ans)
		return json.Unmarshal(b, out)
	})
	r, err := d.Doctor("")
	if err != nil || len(r.Lines) != 1 || r.Lines[0].Label != "Engine v0.1.80" {
		t.Fatalf("doctor: %+v %v", r, err)
	}
	if p, err := d.ReservedPorts(); err != nil || len(p) != 1 {
		t.Fatalf("ports: %v %v", p, err)
	}
	if p, err := d.SetReservedPorts(nil); err != nil || p == nil || len(p) != 0 {
		t.Fatalf("no ports: %v %v", p, err)
	}
}
