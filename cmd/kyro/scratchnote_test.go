package main

import (
	"strings"
	"testing"
)

// The system prompt names the session's real scratch folder, so the model
// never guesses where $KYRO_TMP is.
func TestSystemPromptNamesTheScratchFolder(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	s := systemFor(root, "/bin/sh", "", "", "", "", nil)
	if !strings.Contains(s, "$KYRO_TMP, the scratch folder, is ") || !strings.Contains(s, "/scratch here; write_file, edit and read_file take $KYRO_TMP/name as a path.") {
		t.Fatalf("prompt: %s", s)
	}
}
