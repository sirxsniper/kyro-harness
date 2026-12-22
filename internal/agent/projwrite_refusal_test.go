package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// callTool runs one tool call as the model would send it and returns what
// the model is told and the last event the screen got.
func callTool(t *testing.T, a *Agent, ui *recUI, name string, args map[string]any) (string, Event) {
	t.Helper()
	b, _ := json.Marshal(args)
	var out provider.Message
	a.execTool(context.Background(), provider.ToolCall{ID: "1", Function: provider.FuncCall{Name: name, Arguments: string(b)}}, &out)
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.events) == 0 {
		t.Fatalf("%s: no event", name)
	}
	content, _ := out.Content.(string)
	return content, ui.events[len(ui.events)-1]
}

func setPhase(a *Agent, phase string) {
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: phase, Started: now, Results: map[string]string{},
		PhaseStart: map[string]time.Time{phase: now}, PhaseEnd: map[string]time.Time{}}
}

// A reviewer, critic or explorer changes nothing in the project: a shell
// command or try_checks call of theirs that writes a file there is
// refused with where to write instead, and the same written under
// $KYRO_TMP runs. A builder's runs as before.
func TestReadOnlyRolesRefuseProjectWrites(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	scratch := tools.ScratchDir(a.env)
	inProject := "cd " + filepath.ToSlash(root) + " && echo x > o.txt"
	for _, role := range []string{"reviewer", "critic", "explorer"} {
		ui := &recUI{}
		c := a.child(role, ui)
		got, ev := callTool(t, c, ui, "run_shell_command", map[string]any{"command": inProject})
		want := "Refused: the " + role + " changes nothing in the project, and this command writes a file in it. Write output and copies under $KYRO_TMP (cd \"$KYRO_TMP\" first, or write to \"$KYRO_TMP/out.txt\"), or keep short output in a variable."
		if got != want {
			t.Fatalf("%s: %q\nwant %q", role, got, want)
		}
		if ev.Kind != EvToolEnd || !ev.IsError || ev.Display != "not allowed for the "+role || ev.Sub != role {
			t.Fatalf("%s: the event: %+v", role, ev)
		}
		if _, err := os.Stat(filepath.Join(root, "o.txt")); err == nil {
			t.Fatalf("%s: the command ran", role)
		}

		got, ev = callTool(t, c, ui, "try_checks", map[string]any{"checks": []any{"true", "echo x > o.txt"}})
		want = "Refused: the " + role + " changes nothing in the project, and these checks write a file in it. Run them with where: copy (a fresh copy of the project as it is now) or where: head (the last commit), and write any output under $KYRO_TMP."
		if got != want || !ev.IsError || ev.Display != "not allowed for the "+role {
			t.Fatalf("%s: try_checks: %q\nwant %q", role, got, want)
		}
		if _, err := os.Stat(filepath.Join(root, "o.txt")); err == nil {
			t.Fatalf("%s: the checks ran", role)
		}
		// Plan files are the project's too: theirs go in the report.
		if got, ev := callTool(t, c, ui, "run_shell_command", map[string]any{"command": "cd " + filepath.ToSlash(root) + " && echo x >> .kyro/plans/p.md"}); !ev.IsError || !strings.HasPrefix(got, "Refused: the "+role+" changes nothing") {
			t.Fatalf("%s: a plan file: %q", role, got)
		}

		// Output under $KYRO_TMP, and commands that write nothing, run.
		out := filepath.Join(scratch, role+".txt")
		if got, ev := callTool(t, c, ui, "run_shell_command", map[string]any{"command": `echo x > "$KYRO_TMP/` + role + `.txt"`}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: a write under $KYRO_TMP: %q", role, got)
		}
		if _, err := os.Stat(out); err != nil {
			t.Fatalf("%s: the write under $KYRO_TMP did not run: %v", role, err)
		}
		copyDir := filepath.Join(scratch, role+"-copy")
		os.MkdirAll(copyDir, 0o755)
		if got, ev := callTool(t, c, ui, "try_checks", map[string]any{"checks": []any{"echo x > o.txt"}, "where": copyDir}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: checks in a copy under $KYRO_TMP: %q", role, got)
		}
		if _, err := os.Stat(filepath.Join(copyDir, "o.txt")); err != nil {
			t.Fatalf("%s: the checks in the copy did not run: %v", role, err)
		}
		if got, ev := callTool(t, c, ui, "run_shell_command", map[string]any{"command": "cd " + filepath.ToSlash(root) + " && ls"}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: a command that writes nothing: %q", role, got)
		}
	}

	// A builder writes the project, in any phase.
	for _, phase := range []string{"", "build", "review"} {
		if phase != "" {
			setPhase(a, phase)
		}
		ui := &recUI{}
		b := a.child("builder", ui)
		if got, ev := callTool(t, b, ui, "run_shell_command", map[string]any{"command": inProject}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("builder in %q: %q", phase, got)
		}
		if _, err := os.Stat(filepath.Join(root, "o.txt")); err != nil {
			t.Fatalf("builder in %q: the command did not run: %v", phase, err)
		}
		os.Remove(filepath.Join(root, "o.txt"))
	}
}

// In the review and critique phases the main agent changes no project
// files either: a shell command or try_checks call that writes one is
// refused, worded for the phase. In every other phase, and outside a
// workflow, it runs as before.
func TestReviewPhasesRefuseProjectWrites(t *testing.T) {
	ui := &recUI{}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, true)
	inProject := "cd " + filepath.ToSlash(root) + " && echo x > o.txt"
	plan := filepath.Join(root, ".kyro", "plans", "p.md")
	if err := os.MkdirAll(filepath.Dir(plan), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"review", "critique"} {
		setPhase(a, phase)
		got, ev := callTool(t, a, ui, "run_shell_command", map[string]any{"command": inProject})
		want := "Refused: the " + phase + " phase changes no project files (plan files are fine), and this command writes a file in the project. Write output and copies under $KYRO_TMP (cd \"$KYRO_TMP\" first, or write to \"$KYRO_TMP/out.txt\"); to change the project, advance to fix first."
		if got != want {
			t.Fatalf("%s: %q\nwant %q", phase, got, want)
		}
		if ev.Kind != EvToolEnd || !ev.IsError || ev.Display != "not allowed in the "+phase+" phase" || ev.Sub != "" {
			t.Fatalf("%s: the event: %+v", phase, ev)
		}
		got, ev = callTool(t, a, ui, "try_checks", map[string]any{"checks": []any{"echo x > o.txt"}})
		want = "Refused: the " + phase + " phase changes no project files (plan files are fine), and these checks write a file in the project. Run them with where: copy (a fresh copy of the project as it is now) or where: head (the last commit), and write any output under $KYRO_TMP; to change the project, advance to fix first."
		if got != want || !ev.IsError {
			t.Fatalf("%s: try_checks: %q\nwant %q", phase, got, want)
		}
		if _, err := os.Stat(filepath.Join(root, "o.txt")); err == nil {
			t.Fatalf("%s: the write ran", phase)
		}
		// Under $KYRO_TMP it runs.
		if got, ev := callTool(t, a, ui, "run_shell_command", map[string]any{"command": `echo x > "$KYRO_TMP/` + phase + `.txt"`}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: a write under $KYRO_TMP: %q", phase, got)
		}
		// A plan file is written here, through the shell as with write_file;
		// with another project file in the same line it is not.
		os.Remove(plan)
		if got, ev := callTool(t, a, ui, "run_shell_command", map[string]any{"command": "cd " + filepath.ToSlash(root) + " && printf '%s\\n' '- finding' >> .kyro/plans/p.md"}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: a plan file: %q", phase, got)
		}
		if b, _ := os.ReadFile(plan); string(b) != "- finding\n" {
			t.Fatalf("%s: the plan file: %q", phase, b)
		}
		if got, ev := callTool(t, a, ui, "run_shell_command", map[string]any{"command": "cd " + filepath.ToSlash(root) + " && echo x >> .kyro/plans/p.md && echo x > o.txt"}); !ev.IsError || !strings.HasPrefix(got, "Refused: the "+phase+" phase") {
			t.Fatalf("%s: a plan file and another: %q", phase, got)
		}
		if got, ev := callTool(t, a, ui, "try_checks", map[string]any{"checks": []any{"echo x >> .kyro/plans/p.md"}}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("%s: checks writing a plan file: %q", phase, got)
		}
	}
	for _, phase := range []string{"", "build", "fix", "final_checks", "done"} {
		if phase == "" {
			a.State().Workflow = nil
		} else {
			setPhase(a, phase)
		}
		if got, ev := callTool(t, a, ui, "run_shell_command", map[string]any{"command": inProject}); ev.IsError || strings.HasPrefix(got, "Refused") {
			t.Fatalf("main agent in %q: %q", phase, got)
		}
		if _, err := os.Stat(filepath.Join(root, "o.txt")); err != nil {
			t.Fatalf("main agent in %q: the command did not run: %v", phase, err)
		}
		os.Remove(filepath.Join(root, "o.txt"))
	}
}
