package tools

import (
	"strings"
	"testing"
)

// The agent tool tells the main agent what the other roles may do: they
// change no project files, and write throwaway scripts in their scratch
// folder only.
func TestAgentToolSaysWhatTheOtherRolesWrite(t *testing.T) {
	d := AgentTool{}.Description()
	if !strings.Contains(d, "Other subagents read and run commands and change no project files (they write throwaway scripts under $KYRO_TMP only).") {
		t.Fatalf("description: %s", d)
	}
	if strings.Contains(d, "never edit") || strings.ContainsAny(d, "—–") {
		t.Fatalf("the old sentence, or a long dash: %s", d)
	}
}
