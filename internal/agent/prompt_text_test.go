package agent

import (
	"strings"
	"testing"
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
	if !strings.Contains(without, "\n# Project instructions (none)\nThis project has no KYRO.md or AGENTS.md.\n") {
		t.Fatalf("without one:\n%s", without)
	}
	for _, s := range []string{with, without} {
		if strings.ContainsAny(s, "\u2014\u2013") {
			t.Fatal("no long dashes in the prompt")
		}
	}
}

// What the model is told about reading before editing, and about setting
// variables in a chain, in the main prompt; what each step agent is told
// about its own checks.
func TestPromptRules(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	for _, want := range []string{
		"- Read a file with read_file before editing it (a cat in the shell does not count).",
		`Set a variable as its own statement (d="$KYRO_TMP/x"; cd ... && ...) or write "$KYRO_TMP" directly: one set inside a cd ... && chain is unknown after the chain's ';', so Kyro asks.`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the main prompt lacks %q", want)
		}
	}
	builder := rolePrompts["builder"]
	for _, want := range []string{
		"run them as you go. Do not run a round of planted bugs (changing the code to see whether the tests fail) unless the task asks for one: the critic runs that round after you.",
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
