package bench

import (
	"regexp"
	"strings"
	"testing"
)

// reAnyDate is a date as a prompt once said it ("Monday 28 December 2026").
var reAnyDate = regexp.MustCompile(`[A-Z][a-z]+day \d{1,2} [A-Z][a-z]+ \d{4}`)

// The bench's runs and judges build their system prompts as every session
// does: the same bytes every time for a folder, with the fixed # Memory part
// and no date or memory notes in them.
func TestBenchPromptsBuild(t *testing.T) {
	dir := t.TempDir()
	for name, p := range map[string]func() string{
		"task":  func() string { return taskSystem(dir, "/bin/bash", "KYRO.md", "Use tabs.") },
		"bench": func() string { return benchSystem(dir, "/bin/bash", "", "", "$KYRO_TMP is here.\n") },
	} {
		got := p()
		if got != p() || reAnyDate.MatchString(got) || !strings.Contains(got, "\n# Memory\nKyro keeps memory between conversations") || !strings.Contains(got, "Environment: ") {
			t.Errorf("%s prompt:\n%.600s", name, got)
		}
	}
	if !strings.Contains(taskSystem(dir, "/bin/bash", "KYRO.md", "Use tabs."), "Use tabs.") || !strings.Contains(benchSystem(dir, "/bin/bash", "", "", "$KYRO_TMP is here.\n"), "$KYRO_TMP is here.") {
		t.Error("the instructions and the scratch note are in them")
	}
}
