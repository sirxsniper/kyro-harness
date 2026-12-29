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
	if got.Dir {
		how = "default" // a folder (the home, memory's) in Explorer
	}
	return got.Path, d.OpenPath(api.OpenPathRequest{Path: got.Path, How: how})
}

// setupFolder is a skill or memory request's folder: the project, or this
// app's own home when there is none. The engine's program runs with no
// working folder of its own (runTool sets none), so it is always named: a
// folder of no project's, whose own skills and notes there are none of.
func (d *Desktop) setupFolder(folder string) (string, error) {
	f, err := projectFolder(folder)
	if err != nil || f != "" {
		return f, err
	}
	return filepath.Clean(d.Paths.Home), nil
}

// Skill adds, updates, removes, turns on or off skills from a link or
// another app, as kyro skill does (cmd/kyro/desktop_setup.go deskSkill):
// a question comes back as Ask with its ID, answered by the same request
// with yes and the ids answered (asked, picksFor).
func (d *Desktop) Skill(req api.SkillRequest) (api.SetupResult, error) {
	var out api.SetupResult
	if !slices.Contains(api.SkillActions, req.Action) {
		return out, fmt.Errorf("unknown skill action %q", req.Action)
	}
	if !slices.Contains(api.SkillScopes, req.Scope) {
		return out, fmt.Errorf("unknown scope %q: user, shared or project", req.Scope)
	}
	if (req.Project || req.Scope == "project") && strings.TrimSpace(req.Folder) == "" {
		return out, errors.New("a project's skills need the project's folder")
	}
	f, err := d.setupFolder(req.Folder)
	if err != nil {
		return out, err
	}
	req.Folder = f
	switch req.Action {
	case "add":
		if strings.TrimSpace(req.Source) == "" {
			return out, errors.New("give a link, a folder or another app's skill to add")
		}
	case "link", "unlink":
		if strings.TrimSpace(req.Source) == "" && strings.TrimSpace(req.Name) == "" {
			return out, errors.New("name the folder or the app")
		}
	case "update":
	default:
		if strings.TrimSpace(req.Name) == "" {
			return out, errors.New("name the skill or the import")
		}
	}
	err = d.runTool(toolRequest("skill", req), &out)
	if out.Lines == nil {
		out.Lines = []api.SetupLine{}
	}
	return out, err
}

// SkillList is every skill for a folder, with where each is from and
// whether it is on (kyro skill list's, as data); no session is needed.
func (d *Desktop) SkillList(req api.SkillListRequest) (api.SkillList, error) {
	out := api.SkillList{}
	f, err := d.setupFolder(req.Folder)
	if err != nil {
		return out, err
	}
	err = d.runTool(map[string]any{"op": "skill", "action": "list", "folder": f}, &out)
	if out.Skills == nil {
		out.Skills = []api.SkillRow{}
	}
	if out.Bundles == nil {
		out.Bundles = []api.SkillBundle{}
	}
	if out.Found == nil {
		out.Found = []api.SkillHarness{}
	}
	if out.Folders == nil {
		out.Folders = []api.SkillFolder{}
	}
	return out, err
}

// Memory lists, searches and changes memory notes and machines, and its
// switches (kyro memory's, as data); no session is needed.
func (d *Desktop) Memory(req api.MemoryRequest) (api.MemoryResult, error) {
	out := api.MemoryResult{}
	if req.Action == "" {
		req.Action = "list"
	}
	if !slices.Contains(api.MemoryActions, req.Action) {
		return out, fmt.Errorf("unknown memory action %q", req.Action)
	}
	// The scope each action takes: list, search and stamp "" (yours and
	// this project's), user, project or all; add and move user or project.
	// Without a project open the folder sent is the app's own home, which
	// is no project: its notes are yours, so a note is never saved as
	// that folder's (where no list shows it).
	noProject := strings.TrimSpace(req.Folder) == ""
	switch req.Action {
	case "add", "move":
		if req.Scope == "" && req.Action == "add" && noProject {
			req.Scope = "user"
		}
		if req.Scope != "user" && req.Scope != "project" {
			return out, fmt.Errorf("a note goes to user (yours) or project (this project's), not %q", req.Scope)
		}
		if req.Scope == "project" && noProject {
			return out, errors.New("a project's note needs the project's folder")
		}
	case "list", "search", "stamp":
		if !slices.Contains(api.MemoryScopes, req.Scope) {
			return out, fmt.Errorf("unknown scope %q: user, project or all", req.Scope)
		}
		if req.Scope == "project" && noProject {
			return out, errors.New("a project's notes need the project's folder")
		}
	default:
		if req.Scope != "" {
			return out, fmt.Errorf("%s takes no scope", req.Action)
		}
	}
	switch req.Action {
	case "change", "move", "undo", "delete", "host_forget":
		if strings.TrimSpace(req.ID) == "" {
			return out, errors.New("name the note or the machine")
		}
	case "set_settings":
		if len(req.Value) == 0 {
			return out, errors.New("give the switches to set")
		}
	}
	if req.Kind != nil && *req.Kind != "" && !slices.Contains(api.MemoryKinds, *req.Kind) {
		return out, fmt.Errorf("a note's kind is one of %s", strings.Join(api.MemoryKinds, ", "))
	}
	if req.Limit < 0 || req.HostLimit < 0 {
		return out, errors.New("a list sends a page of at least one, or all (0)")
	}
	f, err := d.setupFolder(req.Folder)
	if err != nil {
		return out, err
	}
	req.Folder = f
	err = d.runTool(toolRequest("memory", req), &out)
	if out.Notes == nil {
		out.Notes = []api.MemoryNote{}
	}
	if out.Hosts == nil {
		out.Hosts = []api.MemoryHost{}
	}
	return out, err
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
