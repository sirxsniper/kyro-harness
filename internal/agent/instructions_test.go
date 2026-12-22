package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestParentNotesUpToTheRepositoryTop(t *testing.T) {
	top := t.TempDir()
	os.Mkdir(filepath.Join(top, ".git"), 0o755)
	os.WriteFile(filepath.Join(top, "AGENTS.md"), []byte("Use pnpm, never npm."), 0o644)
	proj := filepath.Join(top, "apps", "web")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(top, "apps", "KYRO.md"), []byte("Apps share one tsconfig."), 0o644)
	got := ParentNotes(proj)
	if !strings.Contains(got, "From ../../AGENTS.md") || !strings.Contains(got, "Use pnpm") || !strings.Contains(got, "From ../KYRO.md") {
		t.Fatalf("%q", got)
	}
	if strings.Index(got, "pnpm") > strings.Index(got, "tsconfig") {
		t.Fatal("outermost first")
	}
	if ParentNotes(top) != "" {
		t.Fatal("the top has no folders above it in the repository")
	}
	outside := t.TempDir()
	if ParentNotes(filepath.Join(outside)) != "" {
		t.Fatal("outside a repository, nothing above is read")
	}
}

func TestFolderInstructionsWhenWorkReachesThem(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "pkg/db/conn.go"}),
		call("read_file", map[string]string{"file_path": "pkg/db/pool.go"}),
		"Read both.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.MkdirAll(filepath.Join(root, "pkg", "db"), 0o755)
	os.WriteFile(filepath.Join(root, "pkg", "AGENTS.md"), []byte("Every exported func has a doc comment."), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "db", "conn.go"), []byte("package db\n"), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "db", "pool.go"), []byte("package db\n"), 0o644)
	if err := a.Run(context.Background(), "read the db package"); err != nil {
		t.Fatal(err)
	}
	first := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(first, "pkg/AGENTS.md has instructions for work in pkg/") || !strings.Contains(first, "doc comment") {
		t.Fatalf("the first file in pkg/ brings its instructions: %q", first)
	}
	if second := fmt.Sprint(seen[2][len(seen[2])-1].Content); strings.Contains(second, "doc comment") {
		t.Fatal("given once")
	}
}

func TestEditedInstructionsReachTheModel(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"One.", "Two."}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	notes := filepath.Join(root, "KYRO.md")
	os.WriteFile(notes, []byte("Answer briefly."), 0o644)
	build := func() string {
		b, _ := os.ReadFile(notes)
		return "test system\n\n# Project instructions (KYRO.md)\n" + string(b) + "\n"
	}
	a.cfg.InstructionFiles = func() []string { return InstructionFiles(root, "") }
	a.cfg.Rebuild = build
	a.UpdateProject(build(), permission.Rules{}, nil)
	a.notes.changed(a.cfg.InstructionFiles())
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(notes, []byte("Answer briefly. Use British spelling."), 0o644)
	future := time.Now().Add(2 * time.Second)
	os.Chtimes(notes, future, future)
	if err := a.Run(context.Background(), "colour or color?"); err != nil {
		t.Fatal(err)
	}
	last := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(last, "British spelling") || fmt.Sprint(seen[1][0].Content) != fmt.Sprint(seen[0][0].Content) {
		t.Fatalf("the change is a note, the prompt's start unchanged: %q", last)
	}
}

// Going back in the conversation to before a folder's instructions were
// given: they are given again when the work reaches that folder.
func TestFolderInstructionsAfterARewind(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "pkg/db/conn.go"}), "Read it.",
		call("read_file", map[string]string{"file_path": "pkg/db/conn.go"}), "Read it again.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.MkdirAll(filepath.Join(root, "pkg", "db"), 0o755)
	os.WriteFile(filepath.Join(root, "pkg", "AGENTS.md"), []byte("Every exported func has a doc comment."), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "db", "conn.go"), []byte("package db\n"), 0o644)
	if err := a.Run(context.Background(), "read conn.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Rewind(0, false, true); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "read conn.go once more"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(seen[3][len(seen[3])-1].Content); !strings.Contains(got, "doc comment") {
		t.Fatalf("the folder's instructions are given again: %q", got)
	}
}

// A folder's instructions come whole after the tool's result: the cap on a
// long result applies to the tool's own output only.
func TestFolderInstructionsAreNotCutWithALongResult(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{call("read_file", map[string]string{"file_path": "pkg/data.txt"}), "Read it."}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.MkdirAll(filepath.Join(root, "pkg"), 0o755)
	rules := "RULE-START " + strings.Repeat("Keep every row sorted by its key. ", 750) + "RULE-END" // 25k characters
	os.WriteFile(filepath.Join(root, "pkg", "AGENTS.md"), []byte(rules), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "data.txt"), []byte(strings.Repeat(strings.Repeat("d", 99)+"\n", 150)), 0o644)
	if err := a.Run(context.Background(), "read pkg/data.txt"); err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	for _, want := range []string{"pkg/AGENTS.md has instructions for work in pkg/", "RULE-START", "RULE-END"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing from the result (%d characters)", want, len(got))
		}
	}
	if strings.Contains(got, "characters cut") {
		t.Fatal("nothing of the file or the instructions is cut")
	}
}

// KYRO.md and AGENTS.md both count, KYRO.md first; CLAUDE.md is not read
// beside them; comments (the hints in a new file) are left out.
func TestProjectInstructionFiles(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "KYRO.md"), []byte("# Project instructions\n<!-- hint for people -->\nUse tabs."), 0o644)
	os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("Run make test."), 0o644)
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("CLAUDE-ONLY"), 0o644)
	user := filepath.Join(t.TempDir(), "KYRO.md")
	os.WriteFile(user, []byte("<!-- only a hint -->\n"), 0o644)
	name, text, userText := ProjectNotes(root, user)
	if name != "KYRO.md + AGENTS.md" || !strings.Contains(text, "Use tabs.") || !strings.Contains(text, "## From AGENTS.md\nRun make test.") {
		t.Fatalf("%q %q", name, text)
	}
	if strings.Contains(text, "hint for people") || strings.Contains(text, "CLAUDE-ONLY") || userText != "" {
		t.Fatalf("comments and CLAUDE.md are left out: %q / %q", text, userText)
	}
}

// CLAUDE.md stands in only where a folder has neither of the others, in the
// project, above it and inside it; a KYRO.md that says nothing yet takes no
// place. Its @file lines are text: no instruction file has imports.
func TestClaudeNotesStandIn(t *testing.T) {
	top := t.TempDir()
	root := filepath.Join(top, "app")
	put := func(name, text string) {
		t.Helper()
		p := filepath.Join(top, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".git/HEAD", "x")
	put("secret.md", "IMPORTED")
	put("CLAUDE.md", "Above all.")
	put("app/CLAUDE.md", "<!-- hint -->Run make lint.\n@../secret.md\n\n## Checks\n- make lint\n")
	put("app/pkg/CLAUDE.md", "In pkg.")
	name, text, _ := ProjectNotes(root, "")
	if name != "CLAUDE.md" || !strings.HasPrefix(text, "Run make lint.\n@../secret.md") || strings.Contains(text, "IMPORTED") {
		t.Fatalf("%q %q", name, text)
	}
	if got := ChecksFromNotes(text); len(got) != 1 || got[0] != "make lint" {
		t.Fatalf("its checks count: %v", got)
	}
	if got := ParentNotes(root); !strings.Contains(got, "From ../CLAUDE.md") || !strings.Contains(got, "Above all.") {
		t.Fatalf("above the project: %q", got)
	}
	if n, got := folderNotes(filepath.Join(root, "pkg")); n != "CLAUDE.md" || got != "In pkg." {
		t.Fatalf("inside the project: %q %q", n, got)
	}
	if files := InstructionFiles(root, ""); !slices.Contains(files, filepath.Join(root, "CLAUDE.md")) || !slices.Contains(files, filepath.Join(top, "CLAUDE.md")) {
		t.Fatalf("a change to it is noticed: %v", files)
	}
	if got := NotesShown(name); got != "CLAUDE.md (there is no KYRO.md or AGENTS.md)" || NotesShown("KYRO.md") != "KYRO.md" {
		t.Fatalf("shown as %q", got)
	}
	// A KYRO.md /instructions has just made holds only its heading.
	put("app/KYRO.md", config.ProjectNotesHint)
	if name, _, _ = ProjectNotes(root, ""); name != "CLAUDE.md" {
		t.Fatalf("a KYRO.md that says nothing: %q", name)
	}
	put("app/KYRO.md", config.ProjectNotesHint+"- Use tabs.\n")
	if name, text, _ = ProjectNotes(root, ""); name != "KYRO.md" || strings.Contains(text, "make lint") {
		t.Fatalf("KYRO.md takes its place: %q %q", name, text)
	}
	os.Remove(filepath.Join(root, "KYRO.md"))
	put("app/AGENTS.md", "Shared.")
	put("app/pkg/AGENTS.md", "Shared in pkg.")
	if name, _, _ = ProjectNotes(root, ""); name != "AGENTS.md" {
		t.Fatalf("so does AGENTS.md: %q", name)
	}
	if n, _ := folderNotes(filepath.Join(root, "pkg")); n != "AGENTS.md" {
		t.Fatalf("in a folder too: %q", n)
	}
}
