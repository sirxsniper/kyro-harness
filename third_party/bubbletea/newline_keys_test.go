package tea

import "testing"

func TestShiftAndCtrlEnterSequences(t *testing.T) {
	for _, seq := range []string{"\x1b[13;2u", "\x1b[27;2;13~", "\x1b[13;5u", "\x1b[27;5;13~"} {
		w, msg := detectOneMsg([]byte(seq), false)
		k, ok := msg.(KeyMsg)
		if !ok || w != len(seq) || k.String() != "alt+enter" {
			t.Errorf("%q: %d %#v", seq, w, msg)
		}
	}
	if _, msg := detectOneMsg([]byte("\r"), false); msg.(KeyMsg).String() != "enter" {
		t.Errorf("plain Enter: %#v", msg)
	}
}
