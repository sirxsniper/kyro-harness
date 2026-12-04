package ext

import (
	"strings"
	"testing"
)

// The git skill asks the user who to commit as, in their own words, never
// takes an author from the history, and leaves the commit undone when no
// one can answer.
func TestGitSkillIdentity(t *testing.T) {
	b, err := builtinFS.ReadFile("builtin/git/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"If `git config user.name` or `user.email` prints nothing, ask with ask_user and no options: \"Git has no name and email set here. What name and email should this commit use?\"",
		"If ask_user brings no answer (where no one can answer, as in a headless run, it tells you to choose yourself), do not choose: leave the commit undone and tell the user to set them (`git config user.name` and `git config user.email`), then ask for the commit again.",
		"Set exactly what the user types, for this repository only (`git config user.name \"…\"`, `git config user.email \"…\"`).",
		"Never look an author up in git log or offer one as a choice (that commits as someone else), never make one up, and never change the global settings.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the git skill lacks %q", want)
		}
	}
	if strings.Contains(s, "answered in their own words") || strings.ContainsAny(s, "—–") {
		t.Error("the old identity sentence, or a long dash")
	}
}
