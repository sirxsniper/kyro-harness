package main

import "testing"

func TestSetupTopic(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"setup", "terminal"}, "terminal"},
		{[]string{"-C", "/home/sam/code", "setup", "terminal"}, "terminal"},
		{[]string{"setup"}, ""},
		{[]string{"doctor"}, ""},
	} {
		if got := setupTopic(c.args); got != c.want {
			t.Errorf("%q: got %q, want %q", c.args, got, c.want)
		}
	}
}
