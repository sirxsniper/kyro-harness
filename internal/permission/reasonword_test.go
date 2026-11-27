package permission

import (
	"strings"
	"testing"
)

// When several parts of a line are unclear, the box names the eval or
// source that left the others unknown, not a later command that only uses
// one of its variables.
func TestUnclearNamesTheEval(t *testing.T) {
	c := notesChecker()
	for line, want := range map[string]string{
		"d=\"$KYRO_TMP/probe4\"; mkdir -p \"$d\"; cd /home/sam/code/notes\nfor c in \"tag 1 work\"; do\n  out=$(eval python3 -m notes.cli $c 2>&1)\ndone": "eval python3",
		"d=\"$KYRO_TMP/x\"; mkdir -p \"$d\"; eval echo hi":    "eval echo hi",
		"d=\"$KYRO_TMP/x\"; mkdir -p \"$d\"; source ./env.sh": "source ./env.sh",
	} {
		v := c.Shell(line)
		if v.Category != CatUnclear || !strings.HasPrefix(v.Detail, want) {
			t.Errorf("%q: %s %q, want the detail to start %q", line, v.Category, v.Detail, want)
		}
	}
}
