package coretest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// tool runs the built core's --desktop-tool as the window does (one JSON
// request on stdin) and decodes its result strictly into out: a field the
// core names differently from the window's types fails the test, as the
// doctor's "rows" (the window reads "lines") once did.
func tool(t *testing.T, h *Home, req map[string]any, out any) {
	t.Helper()
	in, _ := json.Marshal(req)
	cmd := exec.Command(CoreExe(t), "--desktop-tool")
	cmd.Env = h.Env("KYRO_NO_LOCAL_SCAN=1")
	cmd.Dir = h.Project
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	hideWindow(cmd)
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("the %v request did not end", req["op"])
	}
	var ans struct {
		Error  string          `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &ans); err != nil {
		t.Fatalf("the %v answer could not be read: %v\n%s\n%s", req["op"], err, stdout.String(), stderr.String())
	}
	if ans.Error != "" {
		t.Fatalf("the %v request: %s", req["op"], ans.Error)
	}
	d := json.NewDecoder(bytes.NewReader(ans.Result))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		t.Fatalf("the %v result does not match the window's type: %v\n%s", req["op"], err, ans.Result)
	}
}

// The setup tool's answers have the fields the window reads.
func TestTheSetupToolSpeaksTheWindowsTypes(t *testing.T) {
	h := NewHome(t, HomeOptions{Trust: true, Files: map[string]string{"a.go": "package a\n"}})

	var doc api.DoctorReport
	tool(t, h, map[string]any{"op": "doctor", "folder": h.Project}, &doc)
	if len(doc.Lines) == 0 {
		t.Fatal("the doctor found nothing to say")
	}
	for _, l := range doc.Lines {
		if l.Label == "" || l.Level == "" {
			t.Errorf("a doctor line without its label or level: %+v", l)
		}
	}

	var ports []string
	tool(t, h, map[string]any{"op": "ports", "set": true, "ports": []string{"8123", "9000-9002"}}, &ports)
	tool(t, h, map[string]any{"op": "ports"}, &ports)
	if len(ports) < 2 {
		t.Fatalf("reserved ports after setting two: %v", ports)
	}

	var mcp api.SetupResult
	tool(t, h, map[string]any{"op": "mcp", "action": "doctor", "folder": h.Project}, &mcp)
	if !mcp.Done && mcp.Ask == nil {
		t.Fatalf("checking the MCP servers did not finish: %+v", mcp)
	}

	skillAndMemoryTypes(t, h)
}

// skillAndMemoryTypes: skills and memory as the window asks for them (no
// session): the list, an add that asks first with its question's id (a
// yes for another id is asked again; the yes for this one installs), and
// memory's notes, machines and switches, each decoded strictly into the
// window's types.
func skillAndMemoryTypes(t *testing.T, h *Home) {
	t.Helper()
	src := filepath.Join(h.Root, "kd-demo")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: kd-demo\ndescription: Checks the window's skill types.\n---\nDo the check.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var list api.SkillList
	tool(t, h, map[string]any{"op": "skill", "action": "list", "folder": h.Project}, &list)
	if list.PromptBudget == 0 || list.Skills == nil || list.Bundles == nil || list.Found == nil || list.Folders == nil {
		t.Fatalf("the skill list: %+v", list)
	}
	for _, s := range list.Skills {
		if s.Name == "" || s.State == "" || s.Source == "" {
			t.Errorf("a skill without its name, state or source: %+v", s)
		}
	}

	add := map[string]any{"op": "skill", "action": "add", "source": src, "folder": h.Project}
	var first api.SetupResult
	tool(t, h, add, &first)
	if first.Done || first.Ask == nil || first.Ask.ID == "" || len(first.Ask.Options) < 2 || !strings.Contains(first.Ask.Detail, "kd-demo") {
		t.Fatalf("adding a skill did not ask first, with the question's id and what it adds: %+v", first)
	}
	// a yes given for another question: asked again, nothing installed
	var again api.SetupResult
	tool(t, h, merge(add, map[string]any{"yes": true, "answers": []int{0}, "asked": []string{"not-this-question"}}), &again)
	if again.Done || again.Ask == nil || again.Ask.ID != first.Ask.ID {
		t.Fatalf("a yes for another question installed: %+v", again)
	}
	var done api.SetupResult
	tool(t, h, merge(add, map[string]any{"yes": true, "answers": []int{0}, "asked": []string{first.Ask.ID}}), &done)
	if !done.Done || done.Ask != nil || !done.Reload {
		t.Fatalf("the yes for the question asked did not install: %+v", done)
	}
	tool(t, h, map[string]any{"op": "skill", "action": "list", "folder": h.Project}, &list)
	found := false
	for _, s := range list.Skills {
		found = found || s.Name == "kd-demo" && s.State == "on" && s.Bundle != ""
	}
	if !found {
		t.Fatalf("the installed skill is not listed on, in its bundle: %+v", list.Skills)
	}
	var off api.SetupResult
	tool(t, h, map[string]any{"op": "skill", "action": "off", "name": "kd-demo", "folder": h.Project}, &off)
	if !off.Done {
		t.Fatalf("turning it off: %+v", off)
	}

	var mem api.MemoryResult
	tool(t, h, map[string]any{"op": "memory", "action": "add", "folder": h.Project, "scope": "user", "kind": "host", "subject": "ct132 charades", "text": "The charades page runs in CT 132 on 192.0.2.4.", "hosts": []string{"192.0.2.4"}}, &mem)
	if len(mem.Notes) != 1 || mem.Notes[0].Scope != "user" || mem.Notes[0].Kind != "host" || mem.Counts.Yours != 1 || mem.Settings.Where == "" || mem.Line == "" {
		t.Fatalf("a note added: %+v", mem)
	}
	tool(t, h, map[string]any{"op": "memory", "action": "list", "folder": h.Project}, &mem)
	if len(mem.Notes) != 1 || mem.Hosts == nil || !mem.Settings.On {
		t.Fatalf("memory listed: %+v", mem)
	}
	tool(t, h, map[string]any{"op": "memory", "action": "search", "query": "CT 132", "folder": h.Project}, &mem)
	if len(mem.Notes) != 1 {
		t.Fatalf("a search for CT 132 found %+v", mem.Notes)
	}
	tool(t, h, map[string]any{"op": "memory", "action": "set_settings", "folder": h.Project, "value": map[string]any{"auto": false}}, &mem)
	if mem.Settings.Auto || !mem.Settings.On {
		t.Fatalf("automatic saving switched off: %+v", mem.Settings)
	}
}

// merge is a request with more fields.
func merge(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
