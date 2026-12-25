package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A subagent's report carries Kyro's record of its calls: the files they
// changed and the writes that changed nothing, so a report that speaks of
// a change Kyro refused is not passed on as done.
func TestSubagentReportCarriesWhatItsCallsDid(t *testing.T) {
	var seen [][]provider.Message
	report := "Checks extended in a.txt; wrote b.txt.\nNot verified: nothing here runs them."
	srv := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("edit", map[string]string{"file_path": "a.txt", "old_string": "no such text", "new_string": "beta"}),
		call("edit", map[string]string{"file_path": "a.txt", "old_string": "no such text", "new_string": "beta"}),
		call("write_file", map[string]string{"file_path": "b.txt", "content": "bee\n"}),
		report, report, report, report,
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0o644)
	a.SetSubagents(1)
	a.SetAgents([]CustomAgent{{Name: "fixer", Description: "fixes", Prompt: "You fix.", Tools: map[string]bool{"read_file": true, "edit": true, "write_file": true}, MaxSteps: 20}})
	rep, err := a.spawn(context.Background(), "fixer", "extend the checks in a.txt and write b.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[Kyro] What Kyro saw its calls do, beside its words. It changed b.txt.",
		"Writes that changed nothing: a.txt, 2 times (",
		"The report speaks of a.txt, but it is as it was: no write of it went through. Do not pass on what the report says was done to it; say it was not done.",
	} {
		if !strings.Contains(rep, want) {
			t.Fatalf("%q is not in the report:\n%s", want, rep)
		}
	}
	if !strings.HasPrefix(rep, "Checks extended in a.txt") {
		t.Fatalf("the report comes first, as written: %q", rep)
	}
}

// A command Kyro refused before it ran is named, with why; a subagent whose
// calls changed nothing and were refused nothing reports as it wrote.
func TestSubagentReportNamesRefusedCommands(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "echo 1 > votes.json"}),
		"Reset votes.json.",
		call("read_file", map[string]string{"file_path": "a.txt"}),
		"No findings.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0o644)
	a.SetSubagents(1)
	rep, err := a.spawn(context.Background(), "reviewer", "review a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep, "Commands refused, never run: `echo 1 > votes.json` (Refused: the reviewer changes nothing in the project, and this command writes a file in it).") {
		t.Fatalf("the refused command: %s", rep)
	}
	if _, err := os.Stat(filepath.Join(root, "votes.json")); err == nil {
		t.Fatal("the command was refused")
	}
	rep, err = a.spawn(context.Background(), "reviewer", "review a.txt")
	if err != nil || rep != "No findings." {
		t.Fatalf("nothing to add: %q %v", rep, err)
	}
}

func TestMentions(t *testing.T) {
	for _, c := range []struct {
		text, rel string
		want      bool
	}{
		{"`01-index.sh`: ?error[]=x returns the form", ".kyro/checks/01-index.sh", true},
		{"extended .kyro/checks/02-vote.sh.", ".kyro/checks/02-vote.sh", true},
		{"changed 01-index.php", "index.php", false},
		{"nothing about it", "a.txt", false},
		{"data.txt", "a.txt", false},
	} {
		if got := mentions(c.text, c.rel); got != c.want {
			t.Errorf("mentions(%q, %q) = %v, want %v", c.text, c.rel, got, c.want)
		}
	}
}
