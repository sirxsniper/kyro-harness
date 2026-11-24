package main

import "testing"

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.9", true}, {"v0.1.10", "v0.1.9", true}, {"v1.0.0", "0.9.9", true},
		{"v0.1.0", "v0.1.0", false}, {"v0.1.0", "v0.2.0", false}, {"v0.2.0", "v0.2.0-test.1", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestDropKyroLines(t *testing.T) {
	bin := "/Users/me/.kyro/bin"
	in := "export EDITOR=vim\n\n# Kyro Harness\nexport PATH=\"/Users/me/.kyro/bin:$PATH\"\nalias ll='ls -l'\n"
	out, changed := dropKyroLines(in, bin)
	if !changed || out != "export EDITOR=vim\nalias ll='ls -l'\n" {
		t.Fatalf("changed=%v out=%q", changed, out)
	}
	if _, changed := dropKyroLines("export PATH=\"/opt/other/bin:$PATH\"\n", bin); changed {
		t.Fatal("other PATH lines must stay")
	}
}
