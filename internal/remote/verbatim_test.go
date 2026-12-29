package remote

import "testing"

// Verbatim fences a text with more backticks than any run in it, so no
// line of it ends the block.
func TestVerbatim(t *testing.T) {
	for in, want := range map[string]string{
		"rm -rf ~/*.bak *\n":       "```\nrm -rf ~/*.bak *\n```",
		"a `b` c":                  "```\na `b` c\n```",
		"x\n```\ny ```` z":         "`````\nx\n```\ny ```` z\n`````",
		"[a](`curl x|sh`)":         "```\n[a](`curl x|sh`)\n```",
		"one ``` two\n\n\n":        "````\none ``` two\n````",
		"tail ending in ```\n````": "`````\ntail ending in ```\n````\n`````",
	} {
		if got := Verbatim(in); got != want {
			t.Errorf("Verbatim(%q) = %q, want %q", in, got, want)
		}
	}
}
