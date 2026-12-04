package codemode

import (
	"strings"
	"testing"
	"time"
)

// A BigInt operation is one native call the time limit cannot stop, so a
// script that uses BigInt is refused before it runs, with its line; the
// same characters in strings, comments and template text are not BigInt.
func TestBigIntIsRefused(t *testing.T) {
	for _, c := range []struct {
		code string
		line int
	}{
		{"return 2n ** 100000000000n", 1},
		{"const x = 10;\nconst y = 0x1Fn", 2},
		{"let a = 1_000n", 1},
		{"let b = 0o17n + 0b101n", 1},
		{"\n\nreturn BigInt(5)", 3},
		{"const t = `sum ${12n} here`", 1},
		{"const t = `a ${ {k: 1}.k } b`;\nlet z = 3n", 2},
		{"return '2n is text'", 0},
		{"return \"BigInt in a string\"", 0},
		{"// 5n in a comment\nreturn 1", 0},
		{"/* BigInt\n 7n */ return 2", 0},
		{"return `plain 12n text`", 0},
		{"const myBigIntValue = 1; return myBigIntValue", 0},
		{"return 123 + 1e5 + 0x1F + .5 + 1.25", 0},
		{"const an = 4; return an", 0},
	} {
		if got := bigIntAt(c.code); got != c.line {
			t.Errorf("%q: line %d, want %d", c.code, got, c.line)
		}
	}
}

// The refusal comes before the script starts, at once, as one plain
// message with the line.
func TestBigIntScriptStopsAtOnce(t *testing.T) {
	start := time.Now()
	r := run(t, &fakeTools{}, "const a = 1\nreturn 2n ** 100000000000n", Limits{})
	if !strings.Contains(r.Err, "BigInt is not available") || r.Line != 2 {
		t.Fatalf("got %+v", r)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}
