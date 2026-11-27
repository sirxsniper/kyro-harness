package commands

import (
	"strings"
	"testing"
)

// /plan follows the project's own patterns, and its check scripts clean up
// after themselves.
func TestPlanGuidance(t *testing.T) {
	body := Load("", "")["plan"].Body
	for _, want := range []string{
		"Never ask what the code already answers. A choice the project already makes one way elsewhere (what a command prints on success, its error messages and exit codes, how items are numbered) is not open: follow it and list it under Decisions as a default. Ask only what the user would notice and could want either way, most important first.",
		"   - ## Decisions: each question asked and the user's answer, and each default taken from the project's own patterns.\n",
		`exits 0 only when the work is right, makes its temporary files with d=$(TMPDIR="${KYRO_TMP:-/tmp}" mktemp -d) and removes them with trap 'rm -rf "$d"' EXIT, so a failing run leaves nothing behind, and its line runs it`,
		"one per line as - `command`: what it proves, in a few plain words.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/plan lacks %q", want)
		}
	}
	for name, c := range Load("", "") {
		if strings.ContainsAny(c.Body+c.Description, "—–") {
			t.Errorf("/%s: no long dashes", name)
		}
	}
}
