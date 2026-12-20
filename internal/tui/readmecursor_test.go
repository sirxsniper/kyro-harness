package tui

import (
	"os"
	"strings"
	"testing"
)

// The README says where the cursor moves: in the message, in the reason
// given with No and in the one-line fields, kyro setup's questions among
// them, and that a click in the message puts it there.
func TestReadmeSaysWhereTheCursorMoves(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	var row string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "| `←` `→`, `home` `end` |") {
			row = l
		}
	}
	for _, want := range []string{"in the message, in the reason you give when you say no, and in the one-line fields (a server's address, a key, `kyro setup`'s questions)", "a word stops at punctuation, so an address moves part by part"} {
		if !strings.Contains(row, want) {
			t.Errorf("the keys row does not say %q:\n%s", want, row)
		}
	}
	if strings.Contains(row, "any field") {
		t.Errorf("the keys row claims any field:\n%s", row)
	}
	if !strings.Contains(string(b), "click in the message to put the cursor there") {
		t.Error("the README does not say a click in the message puts the cursor there")
	}
}
