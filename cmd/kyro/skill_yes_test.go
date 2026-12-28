package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// claudeHookPlugin is a Claude Code plugin folder with one hook and one skill.
func claudeHookPlugin(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "hookdemo")
	writeTestFile(t, filepath.Join(src, ".claude-plugin", "plugin.json"), `{"name": "hookdemo", "description": "A hook that says when a shell command ran.", "version": "1.0.0"}`)
	writeTestFile(t, filepath.Join(src, "hooks", "hooks.json"), `{"hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "echo hookdemo-ran"}]}]}}`)
	writeTestFile(t, filepath.Join(src, "skills", "hookdemo-guide", "SKILL.md"), "---\nname: hookdemo-guide\ndescription: How the hookdemo hook works.\n---\nIt echoes.\n")
	return src
}

// With no terminal, a kyro skill command that needs a yes names itself in
// its E15 line: "run `kyro skill programs on hookdemo`", never "kyro skill
// add programs on hookdemo" (a command that does not exist).
func TestSkillNoTerminalNamesTheCommand(t *testing.T) {
	home, _, _ := skillEnv(t)
	src := claudeHookPlugin(t)
	if out, err := kyroSkill(t, "add", src, "-y"); err != nil || !strings.Contains(out, "Installed hookdemo") {
		t.Fatalf("add: %v\n%s", err, out)
	}
	notes := filepath.Join(t.TempDir(), "notes")
	writeTestFile(t, filepath.Join(notes, "SKILL.md"), "---\nname: notes\ndescription: Notes, version one.\n---\nOne.\n")
	if _, err := kyroSkill(t, "add", notes, "-y"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(notes, "SKILL.md"), "---\nname: notes\ndescription: Notes, version two.\n---\nTwo.\n")
	skillChoose = func(string, string, []string) (int, error) { return -1, skillimport.ErrNoOneToAsk }
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"programs", "on", "hookdemo"}, "run `kyro skill programs on hookdemo` in a terminal, or add -y."},
		{[]string{"update", "notes"}, "run `kyro skill update notes` in a terminal, or add -y."},
		{[]string{"remove", "notes"}, "run `kyro skill remove notes` in a terminal, or add -y."},
		{[]string{"link", "claude"}, ""}, // nothing of Claude Code's here: nothing to ask
	} {
		_, err := kyroSkill(t, c.args...)
		if c.want == "" {
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "skill add") {
			t.Errorf("kyro skill %s: %v", strings.Join(c.args, " "), err)
		}
	}
	s, _ := config.Load()
	if s.ProgramsOn("hookdemo") {
		t.Fatal("programs on without a yes")
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "notes")); err != nil {
		t.Fatal("removed without a yes")
	}
}

// -y says what it said yes to: programs on prints the hook's command, and
// remove what it deletes.
func TestSkillYesSaysWhatItAgreedTo(t *testing.T) {
	skillEnv(t)
	src := claudeHookPlugin(t)
	if _, err := kyroSkill(t, "add", src, "-y"); err != nil {
		t.Fatal(err)
	}
	out, err := kyroSkill(t, "programs", "on", "hookdemo", "-y")
	if err != nil || !strings.Contains(out, "echo hookdemo-ran") || !strings.Contains(out, "-y: Turn them on.") {
		t.Fatalf("programs on -y: %v\n%s", err, out)
	}
	if s, _ := config.Load(); !s.ProgramsOn("hookdemo") {
		t.Fatal("programs stay off")
	}
}

// An update of a skill from a folder on this computer (no commits) says
// what changed, never "notes  ? → ?" or "Updated notes (? → ?)".
func TestSkillUpdateOfAFolderSaysNoQuestionMarks(t *testing.T) {
	skillEnv(t)
	notes := filepath.Join(t.TempDir(), "notes")
	writeTestFile(t, filepath.Join(notes, "SKILL.md"), "---\nname: notes\ndescription: Notes, version one.\n---\nOne.\n")
	if _, err := kyroSkill(t, "add", notes, "-y"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(notes, "SKILL.md"), "---\nname: notes\ndescription: Notes, version two.\n---\nTwo.\n")
	out, err := kyroSkill(t, "update", "--check")
	if err != nil || !strings.Contains(out, "skills/notes/SKILL.md") || strings.Contains(out, "?") {
		t.Fatalf("update --check: %v\n%s", err, out)
	}
	out, err = kyroSkill(t, "update", "notes", "-y")
	if err != nil || !strings.Contains(out, "Updated notes (1 file changed). New conversations use it.") {
		t.Fatalf("update -y: %v\n%s", err, out)
	}
	out, err = kyroSkill(t, "remove", "notes", "-y")
	if err != nil || !strings.Contains(out, "Remove notes?") || !strings.Contains(out, "-y: Remove it.") {
		t.Fatalf("remove -y: %v\n%s", err, out)
	}
}

// kyro skill find dsh names dsh in its hint, not pi.
func TestSkillFindHintNamesTheApp(t *testing.T) {
	skillEnv(t)
	user := os.Getenv("USERPROFILE")
	writeTestFile(t, filepath.Join(user, ".dsh", "skills", "dsh-one", "SKILL.md"), "---\nname: dsh-one\ndescription: One of DeepSeek Harness's.\n---\nBody.\n")
	out, err := kyroSkill(t, "find", "dsh")
	if err != nil || !strings.Contains(out, "dsh-one") || !strings.Contains(out, "kyro skill add dsh:<name>") || strings.Contains(out, "pi:<name>") {
		t.Fatalf("find dsh: %v\n%s", err, out)
	}
}
