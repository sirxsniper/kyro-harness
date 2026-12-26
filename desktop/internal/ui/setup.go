package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The engine's setup outside a session: what kyro plugin, kyro mcp and kyro
// doctor do, the reserved ports, the engine's own files. The core's program
// answers each with the command line's own code (--desktop-tool,
// cmd/kyro/desktop_setup.go), so the window links none of it.

// toolRequest is a request struct as the tool takes it: its fields and op.
func toolRequest(op string, v any) map[string]any {
	req := map[string]any{}
	if b, err := json.Marshal(v); err == nil {
		json.Unmarshal(b, &req)
	}
	req["op"] = op
	return req
}

// projectFolder checks a request's folder: "" or absolute.
func projectFolder(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "", nil
	}
	if !filepath.IsAbs(folder) {
		return "", errors.New("the project's folder must be a full path")
	}
	return filepath.Clean(folder), nil
}

// Plugin adds, updates, removes, turns on or off a plugin, as kyro plugin
// does.
func (d *Desktop) Plugin(req api.PluginRequest) (api.SetupResult, error) {
	var out api.SetupResult
	if !slices.Contains(api.PluginActions, req.Action) {
		return out, fmt.Errorf("unknown plugin action %q", req.Action)
	}
	f, err := projectFolder(req.Folder)
	if err != nil {
		return out, err
	}
	req.Folder = f
	if req.Project && f == "" {
		return out, errors.New("a project's plugin needs the project's folder")
	}
	err = d.runTool(toolRequest("plugin", req), &out)
	return out, err
}

// MCPServer adds or removes an MCP server, or tries them, as kyro mcp
// add, remove and doctor do.
func (d *Desktop) MCPServer(req api.MCPRequest) (api.SetupResult, error) {
	var out api.SetupResult
	if !slices.Contains(api.MCPActions, req.Action) {
		return out, fmt.Errorf("unknown MCP server action %q", req.Action)
	}
	f, err := projectFolder(req.Folder)
	if err != nil {
		return out, err
	}
	req.Folder = f
	if req.Project && f == "" {
		return out, errors.New("a project's MCP server needs the project's folder")
	}
	if req.Action != "doctor" && strings.TrimSpace(req.Name) == "" {
		return out, errors.New("name the server")
	}
	err = d.runTool(toolRequest("mcp", req), &out)
	return out, err
}

// Doctor checks this setup, as kyro doctor does: one line a finding.
func (d *Desktop) Doctor(folder string) (api.DoctorReport, error) {
	var out api.DoctorReport
	f, err := projectFolder(folder)
	if err != nil {
		return out, err
	}
	err = d.runTool(map[string]any{"op": "doctor", "folder": f}, &out)
	if out.Lines == nil {
		out.Lines = []api.DoctorLine{}
	}
	return out, err
}

// ReservedPorts are the ports Kyro's commands keep off (reserved_ports in
// your settings).
func (d *Desktop) ReservedPorts() ([]string, error) {
	out := []string{}
	err := d.runTool(map[string]any{"op": "ports"}, &out)
	return out, err
}

// SetReservedPorts saves them: each a port or a range ("8090-8092"); a
// sessions applies them from its next start.
func (d *Desktop) SetReservedPorts(ports []string) ([]string, error) {
	if ports == nil {
		ports = []string{}
	}
	out := []string{}
	err := d.runTool(map[string]any{"op": "ports", "set": true, "ports": ports}, &out)
	return out, err
}

// OpenEngineFile opens one of the engine's files in the user's editor (made
// first when missing, as the engine makes it) and returns its path.
func (d *Desktop) OpenEngineFile(req api.EngineFileRequest) (string, error) {
	if !slices.Contains(api.EngineFiles, req.Which) {
		return "", fmt.Errorf("Kyro keeps no file called %q", req.Which)
	}
	f, err := projectFolder(req.Folder)
	if err != nil {
		return "", err
	}
	req.Folder = f
	if strings.HasPrefix(req.Which, "project_") && f == "" {
		return "", errors.New("name the project")
	}
	var got struct {
		Path string `json:"path"`
		Dir  bool   `json:"dir"`
	}
	if err := d.runTool(toolRequest("engine_file", req), &got); err != nil {
		return "", err
	}
	if got.Path == "" {
		return "", errors.New("the engine gave no file")
	}
	how := "editor"
	if got.Dir && req.Which == "home" {
		how = "default" // the folder in Explorer
	}
	return got.Path, d.OpenPath(api.OpenPathRequest{Path: got.Path, How: how})
}

// CaptureScreen lets the user choose part of the screen with the system's
// own snipping and attaches it as a picture (as AttachData does); an empty
// path when nothing was chosen in time.
func (d *Desktop) CaptureScreen() (api.AttachFile, error) {
	b, err := capturePNG()
	if err != nil || b == nil {
		return api.AttachFile{}, err
	}
	return d.attachBytes("capture "+time.Now().Format("2006-01-02 15-04-05")+".png", "image/png", b)
}

// ClipboardPicture attaches the picture on the clipboard now (the attach
// menu's "Paste from the clipboard", without the page asking for leave to
// read the clipboard); an empty path when there is none.
func (d *Desktop) ClipboardPicture() (api.AttachFile, error) {
	b, err := clipboardPNG()
	if err != nil || b == nil {
		return api.AttachFile{}, err
	}
	return d.attachBytes("pasted "+time.Now().Format("2006-01-02 15-04-05")+".png", "image/png", b)
}
