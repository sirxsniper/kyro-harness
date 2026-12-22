package agent

import (
	"strings"
	"testing"
)

// When the project's instructions appear, change or go during a session,
// the note to the model says so truly: the new text under its own heading,
// and the part that no longer applies named as it was.
func TestInstructionsChangeMidSessionNote(t *testing.T) {
	root := t.TempDir()
	none := SystemPrompt(root, "/bin/sh", "", "", "", nil, "")
	tabs := SystemPrompt(root, "/bin/sh", "KYRO.md", "## Checks\n- go test ./...", "", nil, "")
	spaces := SystemPrompt(root, "/bin/sh", "KYRO.md", "## Checks\n- go vet ./...", "", nil, "")

	// A KYRO.md written during the session (by /init, say).
	added := systemChanges(none, tabs)
	if !strings.Contains(added, "# Project instructions (KYRO.md, as Kyro last read them") || !strings.Contains(added, "- go test ./...") {
		t.Fatalf("a new KYRO.md: %q", added)
	}
	if !strings.Contains(added, "These parts no longer apply: Project instructions (none).") {
		t.Fatalf("the part that said there are none: %q", added)
	}
	if strings.Contains(added, "session began") || strings.Contains(added, "no longer apply: Project instructions.") {
		t.Fatalf("a new KYRO.md is not dropped: %q", added)
	}

	// An edit of it: the new text, nothing gone.
	edited := systemChanges(tabs, spaces)
	if !strings.Contains(edited, "- go vet ./...") || strings.Contains(edited, "no longer apply") || strings.Contains(edited, "session began") {
		t.Fatalf("an edited KYRO.md: %q", edited)
	}

	// Removed: the model is told there are none now.
	removed := systemChanges(tabs, none)
	if !strings.Contains(removed, "# Project instructions (none)\nThis project has no KYRO.md, AGENTS.md or CLAUDE.md.") || !strings.Contains(removed, "These parts no longer apply: Project instructions (KYRO.md, ") {
		t.Fatalf("a removed KYRO.md: %q", removed)
	}

	// The same instructions again: nothing to tell.
	if got := systemChanges(tabs, SystemPrompt(root, "/bin/sh", "KYRO.md", "## Checks\n- go test ./...", "", nil, "")); got != "" {
		t.Fatalf("no change: %q", got)
	}
}
