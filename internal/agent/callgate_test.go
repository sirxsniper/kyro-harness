package agent

import "testing"

func TestCallGateHidesTextToolCalls(t *testing.T) {
	var g callGate
	shown := g.feed("Let me read it.\n<to") + g.feed("ol_call>\n<function=read_file>") + g.feed("</tool_call>")
	if shown != "Let me read it.\n" {
		t.Fatalf("shown %q", shown)
	}
	if rest := g.end(true); rest != "" {
		t.Fatalf("a call was read: nothing more to show, got %q", rest)
	}
	shown = g.feed("a < b and x <") + g.feed(" y")
	if shown+g.end(false) != "a < b and x < y" {
		t.Fatalf("plain text is shown whole: %q", shown)
	}
	shown = g.feed("Write <function=x> like this")
	if shown != "Write " || g.end(false) != "<function=x> like this" {
		t.Fatal("no call read from it: the rest is shown at the end")
	}
}
