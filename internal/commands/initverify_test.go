package commands

import (
	"strings"
	"testing"
)

// /init can run the Checks list it writes, and says it is done only when
// that run passes or names what cannot run. The list is given to verify as
// its checks: a KYRO.md written in this turn is not what verify runs on its
// own.
func TestInitRunsItsChecks(t *testing.T) {
	c := Load("", "")["init"]
	names, prefixes := c.ToolNames()
	if !names["verify"] || !names["write_file"] || strings.Join(prefixes, ",") != "git,ls" {
		t.Fatalf("/init tools: %v %v", names, prefixes)
	}
	if !strings.Contains(c.Body, "Done when KYRO.md is written and verify, called with the commands of your Checks list as its checks, passes, or says which check cannot run here and why.") {
		t.Fatalf("/init body:\n%s", c.Body)
	}
	if strings.Contains(c.Body, "with no checks") {
		t.Fatalf("/init must not say verify with no checks runs the new list:\n%s", c.Body)
	}
}
