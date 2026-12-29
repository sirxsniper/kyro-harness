package ui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// Skill and Memory reach the engine with the folder always named (the
// project, else the app's own home: the core's program has no working
// folder of its own), and the answers to its questions as it asked them.
func TestSkillAndMemoryRequests(t *testing.T) {
	var got map[string]any
	d := testDesktop(t, func(req map[string]any, out any) error {
		got = req
		var ans any
		switch {
		case req["op"] == "skill" && req["action"] == "list":
			ans = map[string]any{"skills": []any{map[string]any{"name": "pdf", "description": "PDF files", "source": "plugin pdf", "bundle": "pdf", "origin": "anthropic", "from": "https://github.com/anthropics/skills/tree/main/skills/pdf", "state": "off", "hidden": false, "dir": `C:\p\pdf`}},
				"promptBytes": 1200, "promptBudget": 32768, "unshared": 2}
		case req["op"] == "skill":
			ans = map[string]any{"done": false, "lines": []any{}, "ask": map[string]any{"title": "Which of anthropics/skills?", "detail": "", "options": []string{"Install", "No"}, "multi": true, "id": "abc",
				"items": []any{map[string]any{"label": "pdf", "detail": "PDF files", "on": false}}}}
		case req["op"] == "memory":
			ans = map[string]any{"notes": []any{map[string]any{"id": "u-20261228-120000", "scope": "user", "kind": "host", "subject": "ct132", "text": "CT 132 runs the page.", "saved": 1, "updated": 0, "hosts": []string{}, "tags": []string{}, "source": "user", "project": ""}},
				"settings": map[string]any{"on": true, "auto": true, "where": `C:\home\memory`, "codeNotes": 3, "codeImports": 2}, "counts": map[string]any{"yours": 1}, "moreNotes": 4, "stamp": "s1"}
		}
		b, _ := json.Marshal(ans)
		return json.Unmarshal(b, out)
	})
	home := filepath.Clean(d.Paths.Home)

	l, err := d.SkillList(api.SkillListRequest{})
	if err != nil || len(l.Skills) != 1 || l.Skills[0].State != "off" || l.PromptBudget != 32768 || l.Unshared != 2 || l.Found == nil || l.Folders == nil || l.Bundles == nil {
		t.Fatalf("skill list: %+v %v", l, err)
	}
	if got["op"] != "skill" || got["action"] != "list" || got["folder"] != home {
		t.Fatalf("the list's request (the folder: the app's home): %v", got)
	}
	r, err := d.Skill(api.SkillRequest{Action: "add", Source: "https://github.com/anthropics/skills", Folder: `C:\work\shop`})
	if err != nil || r.Ask == nil || !r.Ask.Multi || r.Ask.ID != "abc" || len(r.Ask.Items) != 1 {
		t.Fatalf("skill add: %+v %v", r, err)
	}
	if got["folder"] != `C:\work\shop` || got["picks"] != nil || got["yes"] != nil {
		t.Fatalf("the first add (nothing answered, picks null): %v", got)
	}
	// the pick list answered: picks and the list's id; an empty pick is a pick, not "none yet"
	if _, err := d.Skill(api.SkillRequest{Action: "add", Source: "x", Yes: true, Picks: []int{0}, PicksFor: "abc", Answers: []int{1}, Asked: []string{"q1"}}); err != nil {
		t.Fatal(err)
	}
	if got["picksFor"] != "abc" || len(got["picks"].([]any)) != 1 || got["asked"].([]any)[0] != "q1" || got["answers"].([]any)[0] != float64(1) || got["folder"] != home {
		t.Fatalf("the answers sent: %v", got)
	}
	if _, err := d.Skill(api.SkillRequest{Action: "add", Source: "x", Yes: true, Picks: []int{}}); err != nil {
		t.Fatal(err)
	}
	if p, ok := got["picks"].([]any); !ok || len(p) != 0 {
		t.Fatalf("an empty pick: %v", got["picks"])
	}
	for _, bad := range []api.SkillRequest{{Action: "list"}, {Action: "explode"}, {Action: "add"}, {Action: "off"}, {Action: "link"}, {Action: "on", Name: "x", Folder: "relative"}, {Action: "add", Source: "x", Project: true}} {
		if _, err := d.Skill(bad); err == nil {
			t.Errorf("refused nothing for %+v", bad)
		}
	}

	m, err := d.Memory(api.MemoryRequest{})
	if err != nil || len(m.Notes) != 1 || m.Hosts == nil || m.Settings.Where == "" || m.Counts.Yours != 1 || m.Settings.CodeNotes != 3 || m.Settings.CodeImports != 2 || m.MoreNotes != 4 || m.Stamp != "s1" {
		t.Fatalf("memory list: %+v %v", m, err)
	}
	if got["op"] != "memory" || got["action"] != "list" || got["folder"] != home {
		t.Fatalf("the memory request: %v", got)
	}
	empty, kind := "", "host"
	if _, err := d.Memory(api.MemoryRequest{Action: "change", ID: "u-1", Subject: &empty, Kind: &kind, Folder: `C:\work\shop`}); err != nil {
		t.Fatal(err)
	}
	if s, ok := got["subject"]; !ok || s != "" || got["kind"] != "host" || got["text"] != nil {
		t.Fatalf("a change sends what changes, an emptied subject too, and leaves the text out: %v", got)
	}
	if _, err := d.Memory(api.MemoryRequest{Action: "set_settings", Value: json.RawMessage(`{"auto":false}`)}); err != nil || got["value"].(map[string]any)["auto"] != false {
		t.Fatalf("the switches: %v %v", got, err)
	}
	bogus := "password"
	for _, bad := range []api.MemoryRequest{{Action: "forget everything"}, {Action: "delete"}, {Action: "set_settings"}, {Action: "add", Scope: "project", Text: &empty}, {Action: "add", Kind: &bogus}} {
		if _, err := d.Memory(bad); err == nil {
			t.Errorf("refused nothing for %+v", bad)
		}
	}
}

// A request names its scope as each action takes it: a memory note goes to
// yours or this project's (with no project open it is yours, never the
// app's own home's "project", where no list shows it), a list asks for
// "", user, project or all, and anything else is refused before the core
// is asked; a skill request's bundle copy is user, shared or project. A
// skill request may take longer than the engine's 3 minutes to fetch.
func TestRequestScopes(t *testing.T) {
	var got map[string]any
	d := testDesktop(t, func(req map[string]any, out any) error {
		got = req
		return json.Unmarshal([]byte(`{"notes":[],"hosts":[],"settings":{"on":true},"counts":{},"done":true,"lines":[]}`), out)
	})
	text := "The page runs in CT 132."
	if _, err := d.Memory(api.MemoryRequest{Action: "add", Text: &text}); err != nil || got["scope"] != "user" {
		t.Fatalf("a note added with no project: %v %v", got, err)
	}
	if _, err := d.Memory(api.MemoryRequest{Action: "add", Text: &text, Folder: `C:\work\shop`, Scope: "project"}); err != nil || got["scope"] != "project" {
		t.Fatalf("this project's: %v %v", got, err)
	}
	for _, bad := range []api.MemoryRequest{
		{Action: "add", Text: &text, Scope: "../../x"},
		{Action: "add", Text: &text, Scope: "project"},
		{Action: "add", Text: &text, Folder: `C:\work\shop`},
		{Action: "move", ID: "u-1", Scope: ""},
		{Action: "move", ID: "u-1", Scope: "all"},
		{Action: "list", Scope: "everyone"},
		{Action: "list", Scope: "project"},
		{Action: "delete", ID: "u-1", Scope: "user"},
	} {
		if _, err := d.Memory(bad); err == nil {
			t.Errorf("refused nothing for %+v (sent %v)", bad, got)
		}
	}
	if _, err := d.Skill(api.SkillRequest{Action: "remove", Name: "pdf", Scope: "shared"}); err != nil || got["scope"] != "shared" {
		t.Fatalf("a shared bundle's remove: %v %v", got, err)
	}
	for _, bad := range []api.SkillRequest{{Action: "remove", Name: "pdf", Scope: "everyone"}, {Action: "remove", Name: "pdf", Scope: "project"}} {
		if _, err := d.Skill(bad); err == nil {
			t.Errorf("refused nothing for %+v", bad)
		}
	}
	if toolWaitFor("skill") <= 3*time.Minute || toolWaitFor("memory") != toolWait {
		t.Fatalf("waits %v, %v", toolWaitFor("skill"), toolWaitFor("memory"))
	}
	// a page of the list, and the stamp the window's focus asks for (of the scope the list shows)
	if _, err := d.Memory(api.MemoryRequest{Action: "list", Scope: "all", Limit: 50, HostLimit: 20}); err != nil || got["limit"] != float64(50) || got["hostLimit"] != float64(20) {
		t.Fatalf("a page: %v %v", got, err)
	}
	if _, err := d.Memory(api.MemoryRequest{Action: "stamp", Scope: "all"}); err != nil || got["action"] != "stamp" || got["scope"] != "all" {
		t.Fatalf("the stamp: %v %v", got, err)
	}
	if _, err := d.Memory(api.MemoryRequest{Action: "hosts", ID: "192.0.2.4#ct132"}); err != nil || got["id"] != "192.0.2.4#ct132" {
		t.Fatalf("a machine's visits: %v %v", got, err)
	}
	for _, bad := range []api.MemoryRequest{{Action: "list", Limit: -1}, {Action: "stamp", Scope: "everyone"}} {
		if _, err := d.Memory(bad); err == nil {
			t.Errorf("refused nothing for %+v", bad)
		}
	}
}
