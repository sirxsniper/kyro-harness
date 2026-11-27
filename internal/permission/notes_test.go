package permission

import (
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// parseWord parses one shell word, as an argument of a command.
func parseWord(s string) (*syntax.Word, error) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader("x "+s), "")
	if err != nil {
		return nil, err
	}
	return f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1], nil
}

// notesChecker judges lines in Auto for a project at /home/sam/code/notes,
// with Kyro's scratch folder for it under ~/.kyro: the paths the lines in
// these tests are written with.
func notesChecker() *Checker {
	return &Checker{Mode: Auto, Root: "/home/sam/code/notes", Home: "/home/sam",
		Scratch: "/home/sam/.kyro/tmp/notes-6a241f3d/scratch", KyroHome: "/home/sam/.kyro"}
}

// allowed fails for each line the checker does not allow.
func allowed(t *testing.T, c *Checker, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if v := c.Shell(l); v.Decision != Allow {
			t.Errorf("should allow %q: %+v", l, v)
		}
	}
}

// notAllowed fails for each line the checker allows.
func notAllowed(t *testing.T, c *Checker, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if v := c.Shell(l); v.Decision == Allow {
			t.Errorf("should not allow %q: %+v", l, v)
		}
	}
}

// asked fails for each line the checker does not ask about.
func asked(t *testing.T, c *Checker, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if v := c.Shell(l); v.Decision != AskUser {
			t.Errorf("should ask about %q: %+v", l, v)
		}
	}
}
