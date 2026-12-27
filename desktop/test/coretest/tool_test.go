package coretest

import (
	"bytes"
	"encoding/json"
	"os/exec"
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
}
