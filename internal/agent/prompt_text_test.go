package agent

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The project's instructions are already in the prompt: the header says
// so, and says when there are none.
func TestProjectInstructionsHeader(t *testing.T) {
	root := t.TempDir()
	with := SystemPrompt(root, "/bin/sh", "KYRO.md", "Use tabs.", "", nil, "")
	if !strings.Contains(with, "\n# Project instructions (KYRO.md, as Kyro last read them, without <!-- --> comments; Kyro reads them again whenever they change, so read the file only to change it)\nUse tabs.\n") {
		t.Fatalf("with KYRO.md:\n%s", with)
	}
	if strings.Contains(with, "session began") {
		t.Fatalf("the instructions are read again when they change:\n%s", with)
	}
	without := SystemPrompt(root, "/bin/sh", "", "", "", nil, "")
	if !strings.Contains(without, "\n# Project instructions (none)\nThis project has no KYRO.md, AGENTS.md or CLAUDE.md.\n") {
		t.Fatalf("without one:\n%s", without)
	}
	for _, s := range []string{with, without} {
		if strings.ContainsAny(s, "\u2014\u2013") {
			t.Fatal("no long dashes in the prompt")
		}
	}
}

// Reading before editing is said where the model edits, in the edit and
// write_file tools, and not again in the main prompt, which keeps the
// smallest change; what each step agent is told about its own checks.
func TestPromptRules(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	if !strings.Contains(p, "read, search and run it with the tools. Make the smallest change that does the job and match the project's style.\n") || strings.Contains(p, "before editing it") {
		t.Errorf("the main prompt:\n%s", p)
	}
	for _, d := range []string{tools.Edit{}.Description(), tools.WriteFile{}.Description()} {
		if !strings.Contains(d, "with read_file") || !strings.Contains(d, "cat") || !strings.Contains(d, "does not count") {
			t.Errorf("read before editing: %q", d)
		}
	}
	builder := rolePrompts["builder"]
	for _, want := range []string{
		"Write the plan's tests first, or update the tests that prove the change; use a throwaway script only to understand a failure. Make all the changes first, then run verify: it runs every check and the tests, so do not run them in the shell after each edit",
		"Do not run a round of planted bugs (changing the code to see whether the tests fail) unless the task asks for one: the critic runs that round after you.",
		"The verify tool shows each check's last output lines; once it passes, do not run the same commands again in the shell.",
		"a for loop over commands written out in full is fine",
	} {
		if !strings.Contains(builder, want) {
			t.Errorf("the builder's prompt lacks %q", want)
		}
	}
	critic := rolePrompts["critic"]
	for _, want := range []string{
		"to programs of your own: Kyro cannot see what a script does, so a script too must write only under $KYRO_TMP.",
		"run each as written (a for loop over commands written out in full is fine).",
	} {
		if !strings.Contains(critic, want) {
			t.Errorf("the critic's prompt lacks %q", want)
		}
	}
	for role, text := range rolePrompts {
		if strings.ContainsAny(text, "\u2014\u2013") {
			t.Errorf("%s: no long dashes", role)
		}
	}
}
