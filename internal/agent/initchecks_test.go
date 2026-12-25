package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /init writes KYRO.md and runs the Checks list it wrote in the same turn,
// by giving verify those commands as its checks, as /init's text says.
func TestInitRunsTheChecksItWrote(t *testing.T) {
	check := "sh -c 'echo x >> ran.count'"
	notes := "# Notes\n\nA small tool.\n\n## Checks\n- " + check + "\n"
	given, _ := json.Marshal([]string{check})
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "KYRO.md", "content": notes}),
		call("verify", map[string]string{"checks": string(given)}),
		"KYRO.md is written and its check passes.",
	}, &seen)
	defer srv.Close()
	// Writing KYRO.md is asked every time: the user allows it.
	ui := &recUI{answers: []PermissionAnswer{{Allow: true}, {Allow: true}}}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, false)
	// A project with no checks of its own until KYRO.md lists some.
	a.cfg.Checks, a.env.Checks = nil, nil
	a.cfg.InstructionFiles = func() []string { return InstructionFiles(root, "") }
	a.cfg.Rebuild = func() string {
		_, text, _ := ProjectNotes(root, "")
		return "test system\n\n# Project instructions (KYRO.md)\n" + text + "\n"
	}
	a.notes.changed(a.cfg.InstructionFiles())

	init := commands.Load("", "")["init"]
	if !strings.Contains(init.Body, "verify, called with the commands of your Checks list as its checks") {
		t.Fatalf("/init does not say to give verify the list:\n%s", init.Body)
	}
	if err := a.RunCommand(context.Background(), init, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "KYRO.md")); string(b) != notes {
		t.Fatalf("KYRO.md: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "ran.count")); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the check KYRO.md lists runs once in the turn that wrote it: %q", b)
	}
	passed := false
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "verify" && !e.Auto {
			if e.IsError {
				t.Fatalf("verify failed: %+v", e)
			}
			passed = true
		}
	}
	if !passed || a.State().Unverified() {
		t.Fatal("the verify /init asked for passes and the work is verified")
	}
}
