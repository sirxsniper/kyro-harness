package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// writeEvent is the end of a real write of two lines to path, as the agent
// sends it for the project at root.
func writeEvent(t *testing.T, env *tools.Env, path string) agent.Event {
	t.Helper()
	args := map[string]any{"file_path": path, "content": "a\nb\n"}
	r := tools.WriteFile{}.Run(t.Context(), env, args)
	if r.IsError {
		t.Fatal(r.Content)
	}
	return agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: agent.SummariseIn(env.Root, "write_file", args), Display: r.Display}
}

// A headless run's progress line, and the tool records of its JSON result,
// name a written file once: outside the project with forward slashes and
// the home folder as ~, inside it relative.
func TestHeadlessNamesAPathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	env := &tools.Env{Root: root, State: tools.NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(tools.ScratchDir(env), "probe-sim.js"), "  ▸ write_file ~/.kyro/tmp/scratch/probe-sim.js · new, +2 lines\n"},
		{filepath.Join(root, "src", "a.js"), "  ▸ write_file src/a.js · new, +2 lines\n"},
	} {
		e := writeEvent(t, env, c.path)
		ui := &headlessUI{}
		got, _ := captureOutput(t, func() error { ui.Event(e); return nil })
		if got != c.want {
			t.Errorf("progress line: %q, want %q", got, c.want)
		}
		if strings.Count(got, filepath.Base(c.path)) != 1 || strings.Contains(got, home) || strings.Contains(got, filepath.ToSlash(home)) {
			t.Errorf("the file once, with the home folder as ~: %q", got)
		}
		if r := ui.tools[0]; strings.Count(r.Summary+" "+r.Result, filepath.Base(c.path)) != 1 || r.Result != "new, +2 lines" {
			t.Errorf("tool record: %+v", r)
		}
	}
}

// A line with no summary, or with nothing after it, has no stray dot or
// space.
func TestHeadlessToolLineParts(t *testing.T) {
	cases := []struct{ summary, result, want string }{
		{"go test ./...", "exit 0 · 200ms", "  ▸ run_shell_command go test ./... · exit 0 · 200ms"},
		{"go test ./...", "", "  ▸ run_shell_command go test ./..."},
		{"", "unknown tool", "  ▸ run_shell_command · unknown tool"},
	}
	for _, c := range cases {
		if got := toolLine("▸", "run_shell_command", c.summary, c.result); got != c.want {
			t.Errorf("toolLine(%q, %q) = %q, want %q", c.summary, c.result, got, c.want)
		}
	}
}

// The RPC tool_end event names a written file once too: the result goes on
// from the summary.
func TestRPCToolEndNamesAPathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	env := &tools.Env{Root: root, State: tools.NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	var out bytes.Buffer
	u := newJSONUI(&out, true)
	u.Event(writeEvent(t, env, filepath.Join(tools.ScratchDir(env), "probe-sim.js")))
	var ev map[string]any
	if err := json.Unmarshal(out.Bytes(), &ev); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if ev["type"] != "tool_end" || ev["summary"] != "~/.kyro/tmp/scratch/probe-sim.js" || ev["result"] != "new, +2 lines" {
		t.Errorf("tool_end: %v", ev)
	}
}
