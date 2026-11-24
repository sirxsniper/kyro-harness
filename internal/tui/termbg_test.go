package tui

import "testing"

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
	rest := cursorReply.ReplaceAll(bgReplyFull.ReplaceAll(reply, nil), nil)
	if string(rest) != "hi there\r" {
		t.Fatalf("rest %q", rest)
	}
	keys := typedKeys(rest)
	if len(keys) != 2 {
		t.Fatalf("keys %v", keys)
	}
}
