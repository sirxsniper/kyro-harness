package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func writeAgent(t *testing.T, dir, file, text string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
}

func TestLoadAgents(t *testing.T) {
	user, proj := t.TempDir(), t.TempDir()
	writeAgent(t, user, "docs.md", "---\ndescription: Writes docs\ntools: read, grep, edit, write\nmax_steps: 30\n---\nYou write the docs.\n")
	writeAgent(t, proj, "docs.md", "---\ndescription: The project's docs writer\ntools: [read, glob]\n---\nProject docs only.\n")
	writeAgent(t, proj, "bad.md", "---\nname: reviewer\ndescription: x\n---\nbody\n")
	writeAgent(t, proj, "empty.md", "---\ndescription: nothing\n---\n")
	list, problems := LoadAgents(user, proj)
	if len(list) != 1 || list[0].Name != "docs" || list[0].Description != "The project's docs writer" || list[0].Edits() {
		t.Fatalf("the project's agent replaces the user's of the same name: %+v", list)
	}
	if !list[0].Tools["read_file"] || !list[0].Tools["glob"] || len(list[0].Tools) != 2 {
		t.Fatalf("tools: %v", list[0].Tools)
	}
	if len(problems) != 2 || !strings.Contains(strings.Join(problems, "\n"), "built-in") || !strings.Contains(strings.Join(problems, "\n"), "needs a body") {
		t.Fatalf("problems: %v", problems)
	}
	if p := AgentsPrompt(list); !strings.Contains(p, "- docs: The project's docs writer") {
		t.Fatalf("%q", p)
	}
}

func TestCustomAgentGetsItsRoleAndTools(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "docs", "task": "fix the README typo"}),
		call("write_file", map[string]string{"file_path": "x.txt", "content": "no"}), // not its tool
		"Report: could not write; read-only.",
		"The docs agent reported.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	list, _ := func() ([]CustomAgent, []string) {
		d := t.TempDir()
		writeAgent(t, d, "docs.md", "---\ndescription: Docs\ntools: read, grep\n---\nYou are the docs agent. DOCS-ROLE-MARK.\n")
		return LoadAgents(d)
	}()
	a.SetAgents(list)
	if err := a.Run(context.Background(), "use the docs agent"); err != nil {
		t.Fatal(err)
	}
	sub := seen[1] // the subagent's first request
	if fmt.Sprint(sub[0].Content) != fmt.Sprint(seen[0][0].Content) || !strings.Contains(fmt.Sprint(sub[1].Content), "DOCS-ROLE-MARK") {
		t.Fatalf("it starts with the main system prompt and gets its role in its first message: %q", sub[1].Content)
	}
	refused := fmt.Sprint(seen[2][len(seen[2])-1].Content)
	if !strings.Contains(refused, "not one of your tools as the docs") {
		t.Fatalf("a tool not in its list is refused: %q", refused)
	}
}
