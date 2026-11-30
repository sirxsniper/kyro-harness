package tui

import (
	"testing"
	"time"
)

func TestDarkFromReply(t *testing.T) {
	cases := map[string]bool{
		"\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R": true,
		"\x1b]11;rgb:ffff/ffff/ffff\x07\x1b[3;7R":   false,
		"\x1b]11;rgb:fd/f6/e3\x1b\\":                false, // a light theme, two hex digits each
		"\x1b]11;rgb:1e1e/1e1e/2e2e\x1b\\":          true,
		"\x1b[12;40R":                               true, // no colour answer: dark
	}
	for in, want := range cases {
		if got := darkFromReply([]byte(in)); got != want {
			t.Errorf("%q: dark=%v, want %v", in, got, want)
		}
	}
}

func TestTypedKeysSurviveTheQuestion(t *testing.T) {
	reply := []byte("hi\x1b]11;rgb:0000/0000/0000\x1b\\ there\r\x1b[5;1R")
	rest, open := keysOnly(reply)
	if string(rest) != "hi there\r" || open {
		t.Fatalf("rest %q, open %v", rest, open)
	}
	keys := typedKeys(rest)
	if len(keys) != 2 {
		t.Fatalf("keys %v", keys)
	}
}

// Nothing of an answer, whole or cut short, is left as typing, nor any
// other sequence read during the question.
func TestAnswersNeverTyped(t *testing.T) {
	cases := []struct {
		in, typed string
		open      bool
	}{
		{"hi\x1b]11;rgb:1d1d/1d", "hi", true},
		{"hi\x1b]11;rgb:1d1d/1d1d/1d1d\x1b", "hi", true},
		{"hi\x1b]11;rgb:1d1d/1d1d/1d1d\a\x1b[12;4", "hi", true},
		{"a\x1b[12;40Rb", "ab", false},
		{"a\x1b[Ab\x1bOBc", "abc", false},  // arrow keys
		{"a\x1bxb", "ab", false},           // alt+x
		{"a\x1b\x1b[Ab", "ab", false},      // alt+up
		{"a\x1b[<65;54;25Mb", "ab", false}, // a wheel report
		{"a\x1b", "a", true},
		{"a\x1b]11;rgb:1d\rb", "a\rb", false}, // broken by Enter: the Enter is typed
	}
	for _, c := range cases {
		typed, open := keysOnly([]byte(c.in))
		if string(typed) != c.typed || open != c.open {
			t.Errorf("%q: typed %q open %v, want %q %v", c.in, typed, open, c.typed, c.open)
		}
	}
}

// An answer that has begun but not ended when the wait runs out is given
// a little longer, so its rest is not left to arrive as typing; with
// nothing begun the wait ends as it was.
func TestCutAnswerGetsItsRest(t *testing.T) {
	const wait = 30 * time.Millisecond
	chunks := make(chan []byte, 4)
	chunks <- []byte("\x1b]11;rgb:1d1d/1d")
	go func() {
		time.Sleep(wait + 20*time.Millisecond)
		chunks <- []byte("1d/1d1d\x1b\\\x1b[3;1R")
	}()
	reply := readAnswer(chunks, wait, time.Second)
	if rest, open := keysOnly(reply); len(rest) > 0 || open || !darkFromReply(reply) || !cursorReply.Match(reply) {
		t.Fatalf("reply %q, rest %q, open %v", reply, rest, open)
	}

	chunks = make(chan []byte, 4)
	chunks <- []byte("typed")
	start := time.Now()
	reply = readAnswer(chunks, wait, 10*time.Second)
	if string(reply) != "typed" || time.Since(start) > 5*time.Second {
		t.Fatalf("with no answer begun: %q after %v", reply, time.Since(start))
	}

	// A whole answer ends the wait at once.
	chunks = make(chan []byte, 4)
	chunks <- []byte("\x1b]11;rgb:ffff/ffff/ffff\a\x1b[3;1R")
	if reply = readAnswer(chunks, time.Hour, time.Hour); darkFromReply(reply) {
		t.Fatalf("a whole answer: %q", reply)
	}
}
