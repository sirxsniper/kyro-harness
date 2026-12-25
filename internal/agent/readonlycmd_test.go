package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A command with no edit tools that still changes files with its shell
// commands is checked as any other change: the page it wrote needs its
// pictures. One that changes nothing ends as it did.
func TestShellCommandOfAReadOnlyCommandIsChecked(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "printf '<h1>x</h1>\\n<p>a</p>\\n<p>b</p>\\n' > page.html"}),
		"Generated page.html.",
		"Not verified: no browser here.",
		// the next command
		call("read_file", map[string]string{"file_path": "page.html"}),
		"It has a heading and two lines.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	a.cfg.Checks, a.env.Checks = nil, nil
	gen := &commands.Command{Name: "gen", Tools: []string{"read_file", "run_shell_command"}, Body: "Generate the page."}
	if err := a.RunCommand(context.Background(), gen, ""); err != nil {
		t.Fatal(err)
	}
	notes := proofNotes(seen)
	if len(seen) != 3 || len(notes) != 1 || !strings.Contains(notes[0], "(page.html)") {
		t.Fatalf("the page the command wrote is proven: %d calls, %q", len(seen), notes)
	}
	look := &commands.Command{Name: "look", Tools: []string{"read_file"}, Body: "Say what the page holds."}
	if err := a.RunCommand(context.Background(), look, ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 5 {
		t.Fatalf("a command that only looks ends on its reply: %d calls", len(seen))
	}
}
